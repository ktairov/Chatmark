use futures_util::StreamExt;
use genai::{
    adapter::AdapterKind,
    chat::{ChatMessage, ChatOptions, ChatRequest, ChatStreamEvent, ContentPart, ReasoningEffort},
    resolver::{AuthData, Endpoint},
    Client as GenAiClient, Headers as GenAiHeaders, ModelIden, ServiceTarget,
};
use reqwest::{
    header::{HeaderMap, HeaderName, HeaderValue, AUTHORIZATION, CONTENT_TYPE},
    Client as HttpClient,
};
use serde::Serialize;
use serde_json::Value;
use base64::{engine::general_purpose::STANDARD, Engine as _};
use std::{
    collections::HashMap,
    fs,
    path::Path,
    sync::{
        Mutex,
    },
    time::{Duration, Instant},
};
use tauri::{AppHandle, Emitter, State};
use tokio::sync::watch;

use crate::{
    conversations::{
        apply_compact, compact_positions, load_from_root, raw_for_id, require_editable, save_loaded, Conversation, Message, MessageRole,
        MessageState,
    },
    crypto::UnlockedChats,
    openai_thinking_registry,
    settings::{
        compact_prompt, ollama_connections, provider, ProviderConnection,
        ProviderInput, ProviderKind,
    },
    state::WorkspaceState,
};

#[derive(Default)]
pub(crate) struct GenerationState {
    running: Mutex<HashMap<String, watch::Sender<bool>>>,
}

struct GenerationOperation<'a, R: tauri::Runtime> {
    state: &'a GenerationState,
    app: &'a tauri::AppHandle<R>,
    id: String,
    finished: bool,
}

impl<'a, R: tauri::Runtime> GenerationOperation<'a, R> {
    fn start(state: &'a GenerationState, app: &'a tauri::AppHandle<R>, id: String) -> Result<(Self, watch::Receiver<bool>), String> {
        let (sender, receiver) = watch::channel(false);
        let mut running = state.running.lock().map_err(|_| "Generation lock is unavailable.")?;
        let conversation_id = id.strip_prefix("compact:").unwrap_or(&id);
        if running.contains_key(conversation_id) || running.contains_key(&format!("compact:{conversation_id}")) {
            return Err("A generation is already running for this conversation.".into());
        }
        running.insert(id.clone(), sender);
        drop(running);
        let _ = app.emit("generation-status", GenerationStatus { conversation_id: id.clone(), status: "running".into() });
        Ok((Self { state, app, id, finished: false }, receiver))
    }

    fn finish(&mut self, status: &str) {
        let _ = self.app.emit("generation-status", GenerationStatus { conversation_id: self.id.clone(), status: status.into() });
        self.finished = true;
    }
}

impl<R: tauri::Runtime> Drop for GenerationOperation<'_, R> {
    fn drop(&mut self) {
        if let Ok(mut running) = self.state.running.lock() { running.remove(&self.id); }
        if !self.finished {
            let _ = self.app.emit("generation-status", GenerationStatus { conversation_id: self.id.clone(), status: "failed".into() });
        }
    }
}

#[derive(Clone, Serialize)]
struct GenerationChunk {
    conversation_id: String,
    kind: String,
    delta: String,
}

#[derive(Clone, Serialize)]
struct GenerationStatus {
    conversation_id: String,
    status: String,
}

struct CompletionResult {
    content: String,
    reasoning: String,
    interrupted: bool,
    failure: Option<String>,
    input_tokens: Option<u64>,
    output_tokens: Option<u64>,
    tokens_per_second: Option<f64>,
}

struct StreamCheckpoint<'a> {
    root: &'a Path,
    conversation: &'a mut Conversation,
    message_index: usize,
    unlocks: &'a UnlockedChats,
    prefix: String,
    reasoning_prefix: String,
}

impl StreamCheckpoint<'_> {
    fn save(&mut self, generated: &str, reasoning: &str, interrupted: bool) -> Result<(), String> {
        let message = self
            .conversation
            .messages
            .get_mut(self.message_index)
            .ok_or("Streaming response disappeared from the conversation.")?;
        message.content = format!("{}{}", self.prefix, generated);
        message.reasoning = format!("{}{}", self.reasoning_prefix, reasoning);
        message.interrupted = interrupted;
        self.conversation.meta.updated_at = chrono::Utc::now().to_rfc3339();
        save_loaded(self.root, self.conversation, self.unlocks)
    }
}

fn endpoint(base: &str, suffix: &str) -> String {
    format!(
        "{}/{}",
        base.trim_end_matches('/'),
        suffix.trim_start_matches('/')
    )
}

fn headers(connection: &ProviderConnection) -> Result<HeaderMap, String> {
    let mut headers = HeaderMap::new();
    headers.insert(CONTENT_TYPE, HeaderValue::from_static("application/json"));
    for (name, value) in &connection.headers {
        headers.insert(
            HeaderName::from_bytes(name.as_bytes()).map_err(|e| e.to_string())?,
            HeaderValue::from_str(value).map_err(|e| e.to_string())?,
        );
    }
    Ok(headers)
}

fn image_mime(name: &str) -> Option<&'static str> {
    match Path::new(name).extension()?.to_str()?.to_ascii_lowercase().as_str() {
        "png" => Some("image/png"),
        "jpg" | "jpeg" => Some("image/jpeg"),
        "webp" => Some("image/webp"),
        "gif" => Some("image/gif"),
        _ => None,
    }
}

fn chat_request(conversation: &Conversation, root: &Path, unlocks: &UnlockedChats) -> Result<ChatRequest, String> {
    let messages = conversation
        .messages
        .iter()
        .filter(|message| {
            message.state == MessageState::Active
                && !conversation
                    .context
                    .excluded_message_ids
                    .contains(&message.id)
                && message.role != MessageRole::Note
        })
        .filter(|message| {
            conversation.context.include_summaries || message.role != MessageRole::Summary
        })
        .map(|message| -> Result<ChatMessage, String> {
            let mut content = message.content.clone();
            let mut images = Vec::new();
            if !message.attachments.is_empty() {
                content.push_str("\n\nAttachments:\n");
                for attachment in &message.attachments {
                    if message.role == MessageRole::User && attachment.copied {
                        if let Some(mime) = image_mime(&attachment.name) {
                            let path = crate::conversations::copied_asset_path(root, &conversation.meta.id, &attachment.path)?;
                            let bytes = fs::read(&path).map_err(|error| format!("Cannot read image {}: {error}", attachment.name))?;
                            let bytes = if conversation.meta.encrypted { crate::crypto::decrypt_asset(&conversation.meta.id, &bytes, unlocks)? } else { bytes };
                            if bytes.len() > 10_000_000 { return Err(format!("Image {} exceeds the 10 MB limit.", attachment.name)); }
                            images.push(ContentPart::from_binary_base64(mime, STANDARD.encode(bytes), Some(attachment.name.clone())));
                        }
                    }
                    content.push_str(&format!(
                        "- {} ({}, {})\n",
                        attachment.name, attachment.kind, attachment.path
                    ));
                }
            }
            Ok(match message.role {
                MessageRole::User if !images.is_empty() => { let mut parts = vec![ContentPart::from_text(content)]; parts.extend(images); ChatMessage::user(parts) },
                MessageRole::User => ChatMessage::user(content),
                MessageRole::System => ChatMessage::system(content),
                MessageRole::Tool => ChatMessage::tool(content),
                _ => ChatMessage::assistant(content),
            })
        })
        .collect::<Result<Vec<_>, String>>()?;
    let request = ChatRequest::new(messages);
    if conversation.context.include_system_prompt && !conversation.system_prompt.is_empty() {
        Ok(request.with_system(conversation.system_prompt.clone()))
    } else {
        Ok(request)
    }
}

fn adapter_kind(kind: &ProviderKind) -> AdapterKind {
    match kind {
        ProviderKind::Ollama => AdapterKind::Ollama,
        ProviderKind::Openrouter => AdapterKind::OpenRouter,
        ProviderKind::Anthropic => AdapterKind::Anthropic,
        ProviderKind::Gemini => AdapterKind::Gemini,
        ProviderKind::Openai | ProviderKind::OpenaiCompatible => AdapterKind::OpenAI,
    }
}

fn normalized_base_url(connection: &ProviderConnection) -> String {
    let base = connection.base_url.trim_end_matches('/');
    let base = if matches!(connection.kind, ProviderKind::Ollama) {
        base.strip_suffix("/v1").unwrap_or(base)
    } else {
        base
    };
    format!("{base}/")
}

fn service_target(connection: &ProviderConnection, model: &str) -> ServiceTarget {
    ServiceTarget {
        endpoint: Endpoint::from_owned(normalized_base_url(connection)),
        auth: if matches!(connection.kind, ProviderKind::Ollama) || connection.api_key.is_empty() {
            AuthData::None
        } else {
            AuthData::from_single(connection.api_key.clone())
        },
        model: ModelIden::new(adapter_kind(&connection.kind), model.to_owned()),
    }
}

fn reasoning_effort(mode: &str) -> Option<ReasoningEffort> {
    match mode {
        "auto" => None,
        "off" => Some(ReasoningEffort::Zero),
        "on" => Some(ReasoningEffort::Budget(1)),
        "minimal" => Some(ReasoningEffort::Minimal),
        "low" => Some(ReasoningEffort::Low),
        "medium" => Some(ReasoningEffort::Medium),
        "high" => Some(ReasoningEffort::High),
        "xhigh" => Some(ReasoningEffort::XHigh),
        "max" | "maximum" => Some(ReasoningEffort::Max),
        _ => None,
    }
}

fn chat_options(
    connection: &ProviderConnection,
    mode: &str,
) -> ChatOptions {
    let mut options = ChatOptions::default()
        .with_capture_usage(true)
        .with_capture_reasoning_content(true)
        .with_normalize_reasoning_content(true);
    if let Some(effort) = reasoning_effort(mode) {
        options = options.with_reasoning_effort(effort);
    }
    if !connection.headers.is_empty() {
        options = options.with_extra_headers(GenAiHeaders::from(
            connection
                .headers
                .iter()
                .map(|(name, value)| (name.clone(), value.clone()))
                .collect::<Vec<_>>(),
        ));
    }
    options
}

struct StreamEnvironment<'a> {
    app: &'a AppHandle,
    event_id: &'a str,
    stop: watch::Receiver<bool>,
    root: &'a Path,
    unlocks: &'a UnlockedChats,
}

async fn stream_completion(
    connection: &ProviderConnection,
    conversation: &Conversation,
    model: &str,
    environment: StreamEnvironment<'_>,
    mut checkpoint: Option<StreamCheckpoint<'_>>,
) -> Result<CompletionResult, String> {
    let StreamEnvironment { app, event_id, mut stop, root, unlocks } = environment;
    if !connection.local && connection.api_key.is_empty() {
        return Err("This provider requires an API key.".into());
    }
    let http_client = HttpClient::builder()
        .timeout(Duration::from_secs(connection.timeout_seconds))
        .build()
        .map_err(|error| error.to_string())?;
    let client = GenAiClient::builder()
        .with_reqwest(http_client)
        .build()
        .map_err(|error| error.to_string())?;
    let request = chat_request(conversation, root, unlocks)?;
    let capabilities = tokio::select! {
        result = resolve_thinking_capabilities(connection, model) => result,
        _ = stop.changed() => return Err("Generation stopped before the stream started.".into()),
    };
    capabilities.validate(&conversation.meta.thinking_mode)?;
    let options = chat_options(connection, &conversation.meta.thinking_mode);
    let response = tokio::select! {
        response = client.exec_chat_stream(service_target(connection, model), request, Some(&options)) => response.map_err(|error| error.to_string())?,
        _ = stop.changed() => return Err("Generation stopped before the stream started.".into()),
    };
    let mut stream = response.stream;
    let mut content = String::new();
    let mut reasoning = String::new();
    let mut stream_failure = None;
    let mut first_token_at = None;
    let mut input_tokens = None;
    let mut output_tokens = None;
    loop {
        let event = tokio::select! {
            event = stream.next() => event,
            _ = stop.changed() => break,
        };
        let Some(event) = event else { break };
        let delta = match event {
            Ok(ChatStreamEvent::Chunk(chunk)) if !chunk.content.is_empty() => {
                Some(("content", chunk.content))
            }
            Ok(ChatStreamEvent::ReasoningChunk(chunk)) if !chunk.content.is_empty() => {
                Some(("reasoning", chunk.content))
            }
            Ok(ChatStreamEvent::End(end)) => {
                if let Some(usage) = end.captured_usage {
                    input_tokens = usage.prompt_tokens.and_then(|value| value.try_into().ok());
                    output_tokens = usage
                        .completion_tokens
                        .and_then(|value| value.try_into().ok());
                }
                None
            }
            Ok(_) => None,
            Err(error) => {
                if content.is_empty() && reasoning.is_empty() {
                    return Err(error.to_string());
                }
                stream_failure = Some(error.to_string());
                break;
            }
        };
        let Some((kind, text)) = delta else {
            continue;
        };
        first_token_at.get_or_insert_with(Instant::now);
        if kind == "content" {
            content.push_str(&text);
        } else {
            reasoning.push_str(&text);
        }
        if let Some(value) = checkpoint.as_mut() {
            value.save(&content, &reasoning, true)?
        }
        let _ = app.emit(
            "generation-chunk",
            GenerationChunk {
                conversation_id: event_id.into(),
                kind: kind.into(),
                delta: text,
            },
        );
    }
    let interrupted = *stop.borrow() || stream_failure.is_some();
    if content.trim().is_empty() {
        return Err(if let Some(error) = stream_failure {
            error
        } else if interrupted {
            "Generation stopped before any response was received.".into()
        } else {
            "Provider returned an empty response.".into()
        });
    }
    if let Some(value) = checkpoint.as_mut() {
        value.save(&content, &reasoning, interrupted)?
    }
    let measured_output_tokens = output_tokens.unwrap_or_else(|| {
        ((content.chars().count() + reasoning.chars().count()) as u64).div_ceil(4)
    });
    let tokens_per_second = first_token_at.and_then(|started| {
        let seconds = started.elapsed().as_secs_f64();
        (seconds > 0.0).then_some(measured_output_tokens as f64 / seconds)
    });
    Ok(CompletionResult {
        content,
        reasoning,
        interrupted,
        failure: stream_failure,
        input_tokens,
        output_tokens: Some(measured_output_tokens),
        tokens_per_second,
    })
}

#[tauri::command]
pub(crate) async fn generate_reply(
    conversation_id: String,
    app: AppHandle,
    workspace: State<'_, WorkspaceState>,
    generations: State<'_, GenerationState>,
    unlocks: State<'_, UnlockedChats>,
) -> Result<Conversation, String> {
    let root = workspace.root()?;
    let (_, meta, _) = raw_for_id(&root, &conversation_id)?;
    require_editable(&meta)?;
    let mut conversation = if meta.encrypted {
        crate::crypto::load_unlocked(&root, &conversation_id, &unlocks)?
    } else {
        load_from_root(&root, &conversation_id)?
    };
    let provider_id = conversation
        .meta
        .default_provider
        .clone()
        .ok_or("Choose a provider connection first.")?;
    let connection = provider(&app, &provider_id)?;
    let model = conversation
        .meta
        .default_model
        .clone()
        .or(connection.default_model.clone())
        .ok_or("Choose a model first.")?;
    let (mut operation, stop) = GenerationOperation::start(&generations, &app, conversation_id.clone())?;
    let stop_status = stop.clone();
    let request = conversation.clone();
    let response = Message {
        id: uuid::Uuid::new_v4().to_string(),
        role: MessageRole::Assistant,
        content: String::new(),
        reasoning: String::new(),
        created_at: chrono::Utc::now().to_rfc3339(),
        author: Some(connection.name.clone()),
        provider: Some(provider_id.clone()),
        model: Some(model.clone()),
        thinking_mode: Some(conversation.meta.thinking_mode.clone()),
        attachments: vec![],
        state: MessageState::Active,
        error: None,
        interrupted: true,
        input_tokens: None,
        output_tokens: None,
        tokens_per_second: None,
        cost: None,
        source_message_ids: vec![],
        compact_prompt: None,
        summary_edits: vec![],
        inconsistent: false,
    };
    conversation.messages.push(response);
    let message_index = conversation.messages.len() - 1;
    save_loaded(&root, &conversation, &unlocks)?;
    let completion = stream_completion(
        &connection,
        &request,
        &model,
        StreamEnvironment { app: &app, event_id: &conversation_id, stop, root: &root, unlocks: &unlocks },
        Some(StreamCheckpoint {
            root: &root,
            conversation: &mut conversation,
            message_index,
            unlocks: &unlocks,
            prefix: String::new(),
            reasoning_prefix: String::new(),
        }),
    )
    .await;
    let completion = match completion {
        Ok(value) => value,
        Err(error) => {
            conversation.messages[message_index].error = Some(error.clone());
            conversation.messages[message_index].interrupted = true;
            save_loaded(&root, &conversation, &unlocks)?;
            operation.finish(if *stop_status.borrow() { "stopped" } else { "failed" });
            return Err(error);
        }
    };
    let interrupted = completion.interrupted;
    conversation.messages[message_index].input_tokens = completion.input_tokens;
    conversation.messages[message_index].output_tokens = completion.output_tokens;
    conversation.messages[message_index].tokens_per_second = completion.tokens_per_second;
    conversation.messages[message_index].error = completion.failure.clone();
    save_loaded(&root, &conversation, &unlocks)?;
    operation.finish(if completion.failure.is_some() { "failed" } else if interrupted { "stopped" } else { "completed" });
    Ok(conversation)
}

fn validate_continuation(conversation: &Conversation, index: usize) -> Result<(), String> {
    let message = &conversation.messages[index];
    if message.state != MessageState::Active
        || conversation
            .context
            .excluded_message_ids
            .contains(&message.id)
    {
        return Err("This response is not in the active conversation.".into());
    }
    if !message.interrupted {
        let latest = conversation.messages.iter().rposition(|item| {
            item.state == MessageState::Active
                && !conversation.context.excluded_message_ids.contains(&item.id)
                && matches!(item.role, MessageRole::User | MessageRole::Assistant)
        });
        if latest != Some(index) {
            return Err("Only the latest assistant response can be continued.".into());
        }
    }
    Ok(())
}

fn continuation_prefix(message: &crate::conversations::Message) -> String {
    let mut prefix = message.content.clone();
    if !message.interrupted && !prefix.is_empty() {
        if prefix.ends_with("\n\n") {
            // Already separated from the next paragraph.
        } else if prefix.ends_with('\n') {
            prefix.push('\n');
        } else {
            prefix.push_str("\n\n");
        }
    }
    prefix
}

fn validate_continuation_model(
    message: &crate::conversations::Message,
    provider_id: &str,
    model: &str,
) -> Result<(), String> {
    if message
        .provider
        .as_deref()
        .is_some_and(|id| id != provider_id)
        || message.model.as_deref().is_some_and(|name| name != model)
    {
        return Err("Select the original provider and model to continue this response. A different model cannot be merged into the same message.".into());
    }
    Ok(())
}

#[tauri::command]
pub(crate) async fn continue_reply(
    conversation_id: String,
    message_id: String,
    app: AppHandle,
    workspace: State<'_, WorkspaceState>,
    generations: State<'_, GenerationState>,
    unlocks: State<'_, UnlockedChats>,
) -> Result<Conversation, String> {
    let root = workspace.root()?;
    let (_, meta, _) = raw_for_id(&root, &conversation_id)?;
    require_editable(&meta)?;
    let mut conversation = if meta.encrypted {
        crate::crypto::load_unlocked(&root, &conversation_id, &unlocks)?
    } else {
        load_from_root(&root, &conversation_id)?
    };
    let index = conversation
        .messages
        .iter()
        .position(|message| message.id == message_id && message.role == MessageRole::Assistant)
        .ok_or("Assistant response not found.")?;
    validate_continuation(&conversation, index)?;
    let provider_id = conversation
        .meta
        .default_provider
        .clone()
        .ok_or("Choose a provider connection first.")?;
    let connection = provider(&app, &provider_id)?;
    let model = conversation
        .meta
        .default_model
        .clone()
        .or(connection.default_model.clone())
        .ok_or("Choose a model first.")?;
    validate_continuation_model(&conversation.messages[index], &provider_id, &model)?;
    let (mut operation, stop) = GenerationOperation::start(&generations, &app, conversation_id.clone())?;
    let stop_status = stop.clone();
    let mut request = conversation.clone();
    request.messages.truncate(index + 1);
    let continuation_prompt = if conversation.messages[index].interrupted {
        "Continue the immediately preceding assistant response exactly where it stopped. Do not repeat existing text and do not add a preamble."
    } else {
        "Continue the immediately preceding assistant response with additional useful detail. Do not repeat existing text and do not add a preamble."
    };
    request.messages.push(crate::conversations::Message {
        id: uuid::Uuid::new_v4().to_string(),
        role: MessageRole::User,
        content: continuation_prompt.into(),
        reasoning: String::new(),
        created_at: chrono::Utc::now().to_rfc3339(),
        author: None,
        provider: None,
        model: None,
        thinking_mode: None,
        attachments: vec![],
        state: MessageState::Active,
        error: None,
        interrupted: false,
        input_tokens: None,
        output_tokens: None,
        tokens_per_second: None,
        cost: None,
        source_message_ids: vec![],
        compact_prompt: None,
        summary_edits: vec![],
        inconsistent: false,
    });
    let prefix = continuation_prefix(&conversation.messages[index]);
    let reasoning_prefix = conversation.messages[index].reasoning.clone();
    let completion = stream_completion(
        &connection,
        &request,
        &model,
        StreamEnvironment { app: &app, event_id: &conversation_id, stop, root: &root, unlocks: &unlocks },
        Some(StreamCheckpoint {
            root: &root,
            conversation: &mut conversation,
            message_index: index,
            unlocks: &unlocks,
            prefix,
            reasoning_prefix,
        }),
    )
    .await;
    let completion = match completion {
        Ok(value) => value,
        Err(error) => {
            conversation.messages[index].interrupted = true;
            conversation.messages[index].error = Some(error.clone());
            save_loaded(&root, &conversation, &unlocks)?;
            operation.finish(if *stop_status.borrow() { "stopped" } else { "failed" });
            return Err(error);
        }
    };
    let interrupted = completion.interrupted;
    conversation.messages[index].provider = Some(provider_id);
    conversation.messages[index].model = Some(model);
    conversation.messages[index].thinking_mode = Some(conversation.meta.thinking_mode.clone());
    conversation.messages[index].input_tokens = completion.input_tokens;
    conversation.messages[index].output_tokens = completion.output_tokens;
    conversation.messages[index].tokens_per_second = completion.tokens_per_second;
    conversation.messages[index].error = completion.failure.clone();
    save_loaded(&root, &conversation, &unlocks)?;
    operation.finish(if completion.failure.is_some() { "failed" } else if interrupted { "stopped" } else { "completed" });
    Ok(conversation)
}

#[tauri::command]
pub(crate) async fn compact_range(
    conversation_id: String,
    message_ids: Vec<String>,
    provider_id: String,
    model: String,
    app: AppHandle,
    workspace: State<'_, WorkspaceState>,
    generations: State<'_, GenerationState>,
    unlocks: State<'_, UnlockedChats>,
) -> Result<Conversation, String> {
    let root = workspace.root()?;
    let (_, meta, _) = raw_for_id(&root, &conversation_id)?;
    require_editable(&meta)?;
    let source = if meta.encrypted {
        crate::crypto::load_unlocked(&root, &conversation_id, &unlocks)?
    } else {
        load_from_root(&root, &conversation_id)?
    };
    compact_positions(&source, &message_ids)?;
    let selected: Vec<_> = source
        .messages
        .iter()
        .filter(|message| message_ids.contains(&message.id))
        .cloned()
        .collect();
    if selected.len() != message_ids.len() {
        return Err("One or more selected messages no longer exist.".into());
    }
    let prompt = compact_prompt(&app)?;
    let mut request = source.clone();
    request.system_prompt = prompt.clone();
    request.context.include_system_prompt = true;
    request.messages = selected;
    // The conversation's thinking choice belongs to its selected model. A
    // one-off Compact model must not inherit an incompatible explicit effort.
    if source.meta.default_provider.as_deref() != Some(provider_id.as_str())
        || source.meta.default_model.as_deref() != Some(model.as_str()) {
        request.meta.thinking_mode = "auto".into();
    }
    if provider_id.trim().is_empty() {
        return Err("Choose a provider connection first.".into());
    }
    let connection = provider(&app, &provider_id)?;
    if model.trim().is_empty() {
        return Err("Choose a model first.".into());
    }
    let operation_id = format!("compact:{conversation_id}");
    let (mut operation, stop) = GenerationOperation::start(&generations, &app, operation_id.clone())?;
    let stop_status = stop.clone();
    let completion = stream_completion(
        &connection,
        &request,
        &model,
        StreamEnvironment { app: &app, event_id: &operation_id, stop, root: &root, unlocks: &unlocks },
        None,
    )
    .await;
    let completion = match completion {
        Ok(value) => value,
        Err(error) => { operation.finish(if *stop_status.borrow() { "stopped" } else { "failed" }); return Err(error) }
    };
    if let Some(error) = completion.failure {
        operation.finish("failed");
        return Err(error);
    }
    if completion.interrupted {
        operation.finish("stopped");
        return Err("Compact was stopped; the original messages were not changed.".into());
    }
    let compacted = apply_compact(
        &root,
        &conversation_id,
        message_ids,
        completion.content,
        prompt,
        Some(provider_id),
        Some(model),
        completion.reasoning,
        completion.output_tokens,
        completion.tokens_per_second,
        &unlocks,
    )?;
    operation.finish("completed");
    Ok(compacted)
}

#[tauri::command]
pub(crate) fn stop_generation(
    conversation_id: String,
    generations: State<GenerationState>,
) -> Result<(), String> {
    if let Some(stop) = generations
        .running
        .lock()
        .map_err(|_| "Generation lock is unavailable.".to_string())?
        .get(&conversation_id)
    {
        let _ = stop.send(true);
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn generation_registry_rejects_duplicates_and_releases_finished_operations() {
        let app = tauri::test::mock_app();
        let handle = app.handle();
        let state = GenerationState::default();
        let (mut operation, receiver) = GenerationOperation::start(&state, handle, "chat".into()).unwrap();
        assert!(!*receiver.borrow());
        assert!(GenerationOperation::start(&state, handle, "chat".into()).is_err());
        assert!(GenerationOperation::start(&state, handle, "compact:chat".into()).is_err());
        let sender = state.running.lock().unwrap().get("chat").unwrap().clone();
        sender.send(true).unwrap();
        assert!(*receiver.borrow());
        operation.finish("stopped");
        drop(operation);
        assert!(state.running.lock().unwrap().is_empty());
        assert!(GenerationOperation::start(&state, handle, "chat".into()).is_ok());
    }

    #[tokio::test]
    async fn cancellation_wakes_a_pending_stream_wait() {
        let (sender, mut receiver) = watch::channel(false);
        let wait = async {
            tokio::select! {
                _ = std::future::pending::<()>() => false,
                _ = receiver.changed() => *receiver.borrow(),
            }
        };
        sender.send(true).unwrap();
        assert!(wait.await);
    }

    #[test]
    fn streaming_checkpoint_persists_partial_and_final_answer() {
        use tauri::Manager;
        let directory = tempfile::tempdir().unwrap();
        crate::conversations::ensure_layout(directory.path()).unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(directory.path().to_path_buf()));
        let unlocks = UnlockedChats::default();
        let mut conversation = crate::conversations::create_conversation(
            crate::conversations::NewConversation {
                title: Some("Checkpoint".into()), parent_conversation_id: None,
                forked_from_message_id: None, default_provider: None, default_model: None,
                system_prompt: None, folder: String::new(), tags: vec![],
            }, app.state(),
        ).unwrap();
        conversation.messages.push(serde_json::from_value(serde_json::json!({
            "id":"answer", "role":"assistant", "content":"", "created_at":"2026-10-03T00:00:00Z"
        })).unwrap());
        save_loaded(directory.path(), &conversation, &unlocks).unwrap();
        let id = conversation.meta.id.clone();
        let mut checkpoint = StreamCheckpoint {
            root: directory.path(), conversation: &mut conversation, message_index: 0,
            unlocks: &unlocks, prefix: String::new(), reasoning_prefix: String::new(),
        };
        checkpoint.save("partial", "reasoning", true).unwrap();
        let partial = load_from_root(directory.path(), &id).unwrap();
        assert_eq!(partial.messages[0].content, "partial");
        assert!(partial.messages[0].interrupted);
        checkpoint.save("partial answer", "reasoning", false).unwrap();
        let complete = load_from_root(directory.path(), &id).unwrap();
        assert_eq!(complete.messages[0].content, "partial answer");
        assert!(!complete.messages[0].interrupted);
    }

    #[test]
    fn copied_image_is_sent_as_binary_content() {
        let root = tempfile::tempdir().unwrap();
        let directory = crate::conversations::assets_dir(root.path()).join("chat");
        fs::create_dir_all(&directory).unwrap();
        fs::write(directory.join("picture.png"), b"\x89PNG\r\n\x1a\n").unwrap();
        let conversation: Conversation = serde_json::from_value(serde_json::json!({
            "chatmark_version": 1, "id": "chat", "title": "Chat",
            "created_at": "2026-10-01T09:00:00Z", "updated_at": "2026-10-01T09:00:00Z",
            "messages": [{"id": "question", "role": "user", "content": "What is this?", "created_at": "2026-10-01T09:00:00Z",
                "attachments": [{"id": "image", "name": "picture.png", "kind": "image", "path": ".chatmark/assets/chat/picture.png", "copied": true}]}]
        })).unwrap();
        let request = chat_request(&conversation, root.path(), &UnlockedChats::default()).unwrap();
        let json = serde_json::to_string(&request).unwrap();
        assert!(json.contains("image/png"));
        assert!(json.contains("iVBORw0KGgo="));
    }

    #[test]
    fn complete_response_can_only_continue_when_it_is_latest() {
        let mut conversation: Conversation = serde_json::from_value(serde_json::json!({
            "chatmark_version": 1,
            "id": "chat",
            "title": "Chat",
            "created_at": "2026-10-01T09:00:00Z",
            "updated_at": "2026-10-01T09:00:00Z",
            "messages": [
                {"id": "question", "role": "user", "content": "Why?", "created_at": "2026-10-01T09:00:00Z"},
                {"id": "answer", "role": "assistant", "content": "Because.", "created_at": "2026-10-01T09:00:01Z"}
            ]
        })).unwrap();
        assert!(validate_continuation(&conversation, 1).is_ok());
        conversation.messages.push(serde_json::from_value(serde_json::json!({
            "id": "follow-up", "role": "user", "content": "And?", "created_at": "2026-10-01T09:00:02Z"
        })).unwrap());
        assert!(validate_continuation(&conversation, 1).is_err());
    }

    #[test]
    fn continuing_a_complete_answer_separates_paragraphs_and_keeps_model_identity() {
        let mut message: crate::conversations::Message =
            serde_json::from_value(serde_json::json!({
                "id": "answer", "role": "assistant", "content": "Original answer.",
                "created_at": "2026-10-01T09:00:00Z", "provider": "openai", "model": "model-a"
            }))
            .unwrap();
        assert_eq!(continuation_prefix(&message), "Original answer.\n\n");
        assert!(validate_continuation_model(&message, "openai", "model-a").is_ok());
        assert!(validate_continuation_model(&message, "openai", "model-b").is_err());
        message.interrupted = true;
        assert_eq!(continuation_prefix(&message), "Original answer.");
    }

    #[test]
    fn normalizes_ollama_openai_compatible_base_url() {
        let connection = ProviderConnection {
            id: "ollama".into(),
            name: "Ollama".into(),
            kind: ProviderKind::Ollama,
            base_url: "http://127.0.0.1:11434/v1/".into(),
            api_key: String::new(),
            models: vec![],
            model_names: Default::default(),
            context_windows: Default::default(),
            default_model: None,
            headers: Default::default(),
            timeout_seconds: 120,
            thinking_modes: vec![],
            local: true,
        };
        assert_eq!(normalized_base_url(&connection), "http://127.0.0.1:11434/");
    }

    #[test]
    fn preserves_ollama_thinking_levels() {
        assert!(matches!(
            reasoning_effort("medium"),
            Some(ReasoningEffort::Medium)
        ));
        assert!(matches!(
            reasoning_effort("on"),
            Some(ReasoningEffort::Budget(1))
        ));
        assert!(reasoning_effort("auto").is_none());
    }

    #[tokio::test]
    async fn one_resolver_controls_ui_modes_and_outgoing_request_options() {
        let connection: ProviderConnection = serde_json::from_value(serde_json::json!({
            "id":"openai", "name":"OpenAI", "kind":"openai", "base_url":"https://api.openai.com/v1",
            "api_key":"test", "models":[], "headers":{}, "thinking_modes":[], "local":false
        })).unwrap();
        let known = resolve_thinking_capabilities(&connection, "gpt-5.4").await;
        assert_eq!(known.status, CapabilityStatus::Verified);
        assert!(known.validate("low").is_ok());
        assert!(matches!(chat_options(&connection, "low").reasoning_effort, Some(ReasoningEffort::Low)));
        assert!(known.validate("on").is_err());

        let unknown = resolve_thinking_capabilities(&connection, "unlisted-model").await;
        assert_eq!(unknown.status, CapabilityStatus::Unknown);
        assert!(unknown.validate("auto").is_ok());
        assert!(unknown.validate("low").is_err());
        assert!(chat_options(&connection, "auto").reasoning_effort.is_none());

        let unavailable = ThinkingCapabilities::unavailable();
        assert_eq!(unavailable.status, CapabilityStatus::Unavailable);
        assert!(unavailable.validate("low").unwrap_err().contains("Could not verify"));
        assert!(unavailable.validate("auto").is_ok());
        assert_eq!(serde_json::to_value(&unavailable).unwrap()["status"], "unavailable");
    }

    #[test]
    fn configured_modes_remain_unverified_but_are_allowed() {
        let capabilities = ThinkingCapabilities::configured(&["off".into(), "low".into(), "low".into()]);
        assert_eq!(capabilities.status, CapabilityStatus::Unknown);
        assert_eq!(capabilities.modes, ["auto", "off", "low"]);
        assert!(capabilities.validate("low").is_ok());
        assert!(capabilities.validate("high").is_err());
    }

    #[tokio::test]
    async fn discovery_failure_is_reported_as_unavailable() {
        let connection: ProviderConnection = serde_json::from_value(serde_json::json!({
            "id":"ollama", "name":"Ollama", "kind":"ollama", "base_url":"not a URL",
            "models":[], "headers":{}, "thinking_modes":["off"], "local":true
        })).unwrap();
        let capabilities = resolve_thinking_capabilities(&connection, "missing-model").await;
        assert_eq!(capabilities.status, CapabilityStatus::Unavailable);
        assert_eq!(capabilities.modes, ["auto"]);
        assert!(capabilities.validate("off").is_err());
    }

    #[test]
    fn separates_allocated_context_from_model_capability() {
        let running = serde_json::json!({"models":[
            {"name":"other", "context_length":4096},
            {"name":"gemma4:26b", "context_length":32768}
        ]});
        let details = serde_json::json!({"model_info":{"gemma4.context_length":262144}});
        let result = model_context_from_responses("gemma4:26b", &running, &details);
        assert_eq!(result.allocated_context, Some(32768));
        assert_eq!(result.model_limit, Some(262144));
        let unloaded = model_context_from_responses("gemma4:26b", &Value::Null, &details);
        assert_eq!(unloaded.allocated_context, None);
        assert_eq!(unloaded.model_limit, Some(262144));
    }

    #[test]
    fn reads_ollama_thinking_values_without_inventing_off() {
        assert_eq!(ollama_thinking_capabilities(&serde_json::json!({
            "capabilities": ["tools", "completion", "vision"], "thinking": null
        })).modes, ["auto"]);
        assert_eq!(ollama_thinking_capabilities(&serde_json::json!({
            "capabilities": ["completion", "thinking"],
            "thinking": {"values": ["low", "medium", "high"], "default": "medium"}
        })).modes, ["auto", "low", "medium", "high"]);
        assert_eq!(ollama_thinking_capabilities(&serde_json::json!({
            "thinking": {"values": [false, true], "default": true}
        })).modes, ["auto", "off", "on"]);
    }

    #[test]
    fn reads_openrouter_reasoning_capabilities() {
        assert_eq!(openrouter_thinking_capabilities(&serde_json::json!({
            "reasoning": {"supported_efforts": ["high", "medium", "low"], "mandatory": true}
        })).modes, ["auto", "high", "medium", "low"]);
        assert_eq!(openrouter_thinking_capabilities(&serde_json::json!({
            "reasoning": {"supported_efforts": ["medium", "none"], "mandatory": false}
        })).modes, ["auto", "off", "medium"]);
        assert_eq!(openrouter_thinking_capabilities(&serde_json::json!({
            "reasoning": {"mandatory": false}
        })).modes, ["auto"]);
    }

    #[test]
    fn openrouter_model_catalog_keeps_name_and_request_id_separate() {
        let response = serde_json::json!({"data": [
            {"id": "openai/gpt-4", "name": "GPT-4"},
            {"id": "vendor/unnamed", "name": " "}
        ]});
        let models = model_options_from_response(&ProviderKind::Openrouter, &response);
        assert_eq!(models.len(), 2);
        assert_eq!(models[0].id, "openai/gpt-4");
        assert_eq!(models[0].name, "GPT-4");
        assert_eq!(models[1].name, "vendor/unnamed");
    }

    #[test]
    fn provider_catalogs_use_human_names_when_available() {
        let anthropic = serde_json::json!({"data":[{"id":"claude-test","display_name":"Claude Friendly"}]});
        assert_eq!(model_options_from_response(&ProviderKind::Anthropic, &anthropic)[0].name, "Claude Friendly");
        let gemini = serde_json::json!({"models":[{"name":"models/gemini-test","displayName":"Gemini Friendly"}]});
        let model = &model_options_from_response(&ProviderKind::Gemini, &gemini)[0];
        assert_eq!(model.id, "gemini-test");
        assert_eq!(model.name, "Gemini Friendly");
    }
}

#[tauri::command]
pub(crate) async fn list_provider_models(
    provider_id: String,
    app: AppHandle,
) -> Result<Vec<String>, String> {
    let connection = provider(&app, &provider_id)?;
    Ok(
        fetch_provider_models(&connection, Duration::from_secs(connection.timeout_seconds))
            .await?
            .into_iter()
            .map(|model| model.id)
            .collect(),
    )
}

#[tauri::command]
pub(crate) async fn preview_provider_models(
    input: ProviderInput,
    app: AppHandle,
) -> Result<Vec<ModelOption>, String> {
    let saved_key = input
        .id
        .as_deref()
        .and_then(|id| provider(&app, id).ok())
        .map(|connection| connection.api_key)
        .unwrap_or_default();
    let connection = ProviderConnection {
        id: input.id.unwrap_or_default(),
        name: input.name,
        kind: input.kind,
        base_url: input.base_url,
        api_key: if input.remove_api_key {
            String::new()
        } else {
            input
                .api_key
                .filter(|key| !key.is_empty())
                .unwrap_or(saved_key)
        },
        models: input.models,
        model_names: input.model_names,
        context_windows: input.context_windows,
        default_model: input.default_model,
        headers: input.headers,
        timeout_seconds: input.timeout_seconds,
        thinking_modes: input.thinking_modes,
        local: input.local,
    };
    if connection.base_url.trim().is_empty() {
        return Err("Set the provider Base URL before loading models.".into());
    }
    fetch_provider_models(
        &connection,
        Duration::from_secs(connection.timeout_seconds.clamp(1, 30)),
    )
    .await
}

#[derive(Serialize)]
pub(crate) struct ModelCatalog {
    provider_id: String,
    models: Vec<String>,
}

#[derive(Clone, Serialize)]
pub(crate) struct ModelOption {
    id: String,
    name: String,
}

#[derive(Serialize)]
pub(crate) struct ModelContext {
    allocated_context: Option<u64>,
    model_limit: Option<u64>,
}

fn model_context_from_responses(model: &str, running: &Value, details: &Value) -> ModelContext {
    let allocated_context = running
        .get("models")
        .and_then(Value::as_array)
        .and_then(|models| {
            models.iter().find(|item| {
                item.get("name")
                    .or_else(|| item.get("model"))
                    .and_then(Value::as_str)
                    == Some(model)
            })
        })
        .and_then(|item| item.get("context_length"))
        .and_then(Value::as_u64)
        .filter(|limit| *limit > 0);
    let model_limit = details
        .get("model_info")
        .and_then(Value::as_object)
        .and_then(|info| {
            info.iter()
                .filter(|(key, _)| key.ends_with(".context_length"))
                .filter_map(|(_, value)| value.as_u64())
                .filter(|limit| *limit > 0)
                .max()
        });
    ModelContext {
        allocated_context,
        model_limit,
    }
}

#[derive(Clone, Debug, Serialize, PartialEq)]
pub(crate) struct ThinkingCapabilities {
    modes: Vec<String>,
    status: CapabilityStatus,
}

#[derive(Clone, Debug, Serialize, PartialEq)]
#[serde(rename_all = "snake_case")]
enum CapabilityStatus {
    Verified,
    Unknown,
    Unavailable,
}

impl ThinkingCapabilities {
    fn unknown() -> Self {
        Self { modes: vec!["auto".into()], status: CapabilityStatus::Unknown }
    }

    fn unavailable() -> Self {
        Self { modes: vec!["auto".into()], status: CapabilityStatus::Unavailable }
    }

    fn known(modes: impl IntoIterator<Item = String>) -> Self {
        let mut values = vec!["auto".into()];
        for mode in modes {
            if mode != "auto" && !values.contains(&mode) {
                values.push(mode);
            }
        }
        Self { modes: values, status: CapabilityStatus::Verified }
    }

    fn configured(modes: &[String]) -> Self {
        let mut result = Self::unknown();
        for mode in modes {
            if mode != "auto" && !result.modes.contains(mode) {
                result.modes.push(mode.clone());
            }
        }
        result
    }

    fn validate(&self, mode: &str) -> Result<(), String> {
        if self.modes.iter().any(|available| available == mode) {
            return Ok(());
        }
        if self.status == CapabilityStatus::Unavailable {
            return Err("Could not verify this model's thinking modes. Select Auto and try again.".into());
        }
        Err(format!("Thinking mode '{mode}' is not supported by this model. Select Auto or another available mode."))
    }
}

fn ollama_thinking_capabilities(details: &Value) -> ThinkingCapabilities {
    if let Some(values) = details.pointer("/thinking/values").and_then(Value::as_array) {
        return ThinkingCapabilities::known(values.iter().filter_map(|value| match value {
            Value::Bool(false) => Some("off".into()),
            Value::Bool(true) => Some("on".into()),
            Value::String(level) if matches!(level.as_str(), "low" | "medium" | "high" | "max") => Some(level.clone()),
            _ => None,
        }));
    }
    if details.get("capabilities").and_then(Value::as_array)
        .is_some_and(|items| !items.iter().any(|item| item.as_str() == Some("thinking"))) {
        return ThinkingCapabilities::known([]);
    }
    ThinkingCapabilities::unknown()
}

fn openrouter_thinking_capabilities(details: &Value) -> ThinkingCapabilities {
    let Some(reasoning) = details.get("reasoning").filter(|value| value.is_object()) else {
        return ThinkingCapabilities::known([]);
    };
    // An omitted field means the model does not expose effort selection.
    if reasoning.get("supported_efforts").is_none() {
        return ThinkingCapabilities::known([]);
    }
    let mandatory = reasoning.get("mandatory").and_then(Value::as_bool).unwrap_or(false);
    let efforts = reasoning.get("supported_efforts");
    let mut modes = Vec::new();
    if !mandatory {
        modes.push("off".into());
    }
    if let Some(values) = efforts.and_then(Value::as_array) {
        for value in values {
            if let Some(level) = value.as_str() {
                let mode = if level == "none" { "off" } else { level };
                if matches!(mode, "off" | "minimal" | "low" | "medium" | "high" | "xhigh" | "max") && (mode != "off" || !mandatory) {
                    modes.push(mode.into());
                }
            }
        }
    } else if efforts.is_some_and(Value::is_null) {
        modes.extend(["minimal", "low", "medium", "high", "xhigh", "max"].map(String::from));
    }
    ThinkingCapabilities::known(modes)
}

async fn ollama_thinking_capabilities_for(
    connection: &ProviderConnection,
    model: &str,
) -> Result<ThinkingCapabilities, String> {
    let client = HttpClient::builder()
        .timeout(Duration::from_secs(4))
        .build()
        .map_err(|error| error.to_string())?;
    let response = client
        .post(endpoint(&normalized_base_url(connection), "api/show"))
        .headers(headers(connection)?)
        .json(&serde_json::json!({"model": model}))
        .send()
        .await
        .map_err(|error| error.to_string())?
        .error_for_status()
        .map_err(|error| error.to_string())?;
    let details = response
        .json::<Value>()
        .await
        .map_err(|error| error.to_string())?;
    Ok(ollama_thinking_capabilities(&details))
}

#[tauri::command]
pub(crate) async fn get_model_thinking_options(
    provider_id: String,
    model: String,
    app: AppHandle,
) -> Result<ThinkingCapabilities, String> {
    let connection = provider(&app, &provider_id)?;
    Ok(resolve_thinking_capabilities(&connection, &model).await)
}

async fn resolve_thinking_capabilities(connection: &ProviderConnection, model: &str) -> ThinkingCapabilities {
    if model.is_empty() { return ThinkingCapabilities::unknown(); }
    fetch_thinking_capabilities(connection, model).await.unwrap_or_else(|_| ThinkingCapabilities::unavailable())
}

async fn fetch_thinking_capabilities(connection: &ProviderConnection, model: &str) -> Result<ThinkingCapabilities, String> {
    match connection.kind {
        ProviderKind::Ollama => ollama_thinking_capabilities_for(connection, model).await,
        ProviderKind::Openrouter => {
            if matches!(model, "openrouter/auto" | "openrouter/free") {
                return Ok(ThinkingCapabilities::unknown());
            }
            // GET /model/:author/:slug returns one model's metadata, avoiding a
            // download of OpenRouter's complete catalog on every selection.
            let mut url = reqwest::Url::parse(&endpoint(&connection.base_url, "model"))
                .map_err(|error| error.to_string())?;
            {
                let mut segments = url.path_segments_mut().map_err(|_| "Invalid OpenRouter URL.")?;
                for segment in model.split('/') {
                    segments.push(segment);
                }
            }
            let response = HttpClient::builder()
                .timeout(Duration::from_secs(connection.timeout_seconds.clamp(1, 8)))
                .build().map_err(|error| error.to_string())?
                .get(url)
                .bearer_auth(&connection.api_key)
                .headers(headers(connection)?)
                .send().await.map_err(|error| error.to_string())?
                .error_for_status().map_err(|error| error.to_string())?;
            let details: Value = response.json().await.map_err(|error| error.to_string())?;
            Ok(openrouter_thinking_capabilities(details.get("data").unwrap_or(&details)))
        }
        ProviderKind::Openai => Ok(match openai_thinking_registry::modes(model) {
            Some(modes) => ThinkingCapabilities::known(modes.iter().map(|mode| (*mode).into())),
            None => ThinkingCapabilities::unknown(),
        }),
        _ => Ok(ThinkingCapabilities::configured(&connection.thinking_modes)),
    }
}

#[tauri::command]
pub(crate) async fn get_model_context(
    provider_id: String,
    model: String,
    app: AppHandle,
) -> Result<ModelContext, String> {
    let connection = provider(&app, &provider_id)?;
    if !matches!(connection.kind, ProviderKind::Ollama) || model.is_empty() {
        return Ok(ModelContext {
            allocated_context: None,
            model_limit: None,
        });
    }
    let base = normalized_base_url(&connection);
    let client = HttpClient::builder()
        .timeout(Duration::from_secs(4))
        .build()
        .map_err(|error| error.to_string())?;
    let request_headers = headers(&connection)?;
    let running = client
        .get(endpoint(&base, "api/ps"))
        .headers(request_headers.clone())
        .send();
    let details = client
        .post(endpoint(&base, "api/show"))
        .headers(request_headers)
        .json(&serde_json::json!({"model": model}))
        .send();
    let (running, details) = futures_util::join!(running, details);
    let running = match running {
        Ok(response) if response.status().is_success() => {
            response.json::<Value>().await.unwrap_or(Value::Null)
        }
        _ => Value::Null,
    };
    let details = match details {
        Ok(response) if response.status().is_success() => {
            response.json::<Value>().await.unwrap_or(Value::Null)
        }
        _ => Value::Null,
    };
    Ok(model_context_from_responses(&model, &running, &details))
}

#[tauri::command]
pub(crate) async fn refresh_ollama_models(app: AppHandle) -> Result<Vec<ModelCatalog>, String> {
    let connections = ollama_connections(&app)?;
    let results = futures_util::future::join_all(connections.iter().map(|connection| {
        fetch_provider_models(
            connection,
            Duration::from_secs(connection.timeout_seconds.min(5)),
        )
    }))
    .await;
    let mut catalogs = Vec::new();
    for (connection, result) in connections.iter().zip(results) {
        let Ok(models) = result else { continue };
        let models: Vec<String> = models.into_iter().map(|model| model.id).collect();
        catalogs.push(ModelCatalog {
            provider_id: connection.id.clone(),
            models,
        });
    }
    Ok(catalogs)
}

async fn fetch_provider_models(
    connection: &ProviderConnection,
    timeout: Duration,
) -> Result<Vec<ModelOption>, String> {
    let mut request_headers = headers(connection)?;
    let url = match connection.kind {
        ProviderKind::Anthropic => {
            request_headers.insert(
                "x-api-key",
                HeaderValue::from_str(&connection.api_key).map_err(|e| e.to_string())?,
            );
            request_headers.insert("anthropic-version", HeaderValue::from_static("2023-06-01"));
            endpoint(&connection.base_url, "models")
        }
        ProviderKind::Gemini => {
            request_headers.insert(
                "x-goog-api-key",
                HeaderValue::from_str(&connection.api_key).map_err(|e| e.to_string())?,
            );
            endpoint(&connection.base_url, "models")
        }
        _ => {
            if !connection.api_key.is_empty() {
                request_headers.insert(
                    AUTHORIZATION,
                    HeaderValue::from_str(&format!("Bearer {}", connection.api_key))
                        .map_err(|e| e.to_string())?,
                );
            }
            endpoint(&connection.base_url, "models")
        }
    };
    let response = HttpClient::builder()
        .timeout(timeout)
        .build()
        .map_err(|e| e.to_string())?
        .get(url)
        .headers(request_headers)
        .send()
        .await
        .map_err(|e| e.to_string())?;
    if !response.status().is_success() {
        return Err(format!("Could not list models: {}", response.status()));
    }
    let value: Value = response.json().await.map_err(|e| e.to_string())?;
    Ok(model_options_from_response(&connection.kind, &value))
}

fn model_options_from_response(kind: &ProviderKind, value: &Value) -> Vec<ModelOption> {
    let mut models: Vec<ModelOption> = match kind {
        ProviderKind::Gemini => value
            .get("models")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(|model| {
                let name = model.get("name").and_then(Value::as_str)?;
                let id = name.trim_start_matches("models/").to_string();
                Some(ModelOption {
                    name: model.get("displayName").and_then(Value::as_str).map(str::trim).filter(|name| !name.is_empty()).unwrap_or(&id).to_string(),
                    id,
                })
            })
            .collect(),
        _ => value
            .get("data")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(|model| {
                let id = model.get("id")?.as_str()?.to_string();
                let name = if matches!(kind, ProviderKind::Openrouter | ProviderKind::Anthropic) {
                    model
                        .get(if matches!(kind, ProviderKind::Anthropic) { "display_name" } else { "name" })
                        .and_then(Value::as_str)
                        .map(str::trim)
                        .filter(|name| !name.is_empty())
                        .unwrap_or(&id)
                        .to_string()
                } else {
                    id.clone()
                };
                Some(ModelOption { id, name })
            })
            .collect(),
    };
    models.sort_by(|a, b| a.id.cmp(&b.id));
    models.dedup_by(|a, b| a.id == b.id);
    models
}
