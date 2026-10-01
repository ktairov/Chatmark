use futures_util::StreamExt;
use genai::{
    adapter::AdapterKind,
    chat::{ChatMessage, ChatOptions, ChatRequest, ChatStreamEvent, ReasoningEffort},
    resolver::{AuthData, Endpoint},
    Client as GenAiClient, Headers as GenAiHeaders, ModelIden, ServiceTarget,
};
use reqwest::{
    header::{HeaderMap, HeaderName, HeaderValue, AUTHORIZATION, CONTENT_TYPE},
    Client as HttpClient,
};
use serde::Serialize;
use serde_json::Value;
use std::{
    collections::HashMap,
    path::Path,
    sync::{
        atomic::{AtomicBool, Ordering},
        Arc, Mutex,
    },
    time::{Duration, Instant},
};
use tauri::{AppHandle, Emitter, State};

use crate::{
    conversations::{
        apply_compact, load_from_root, raw_for_id, save_loaded, Conversation, Message, MessageRole,
        MessageState,
    },
    crypto::UnlockedChats,
    settings::{
        cache_provider_models, compact_prompt, ollama_connections, provider, ProviderConnection,
        ProviderInput, ProviderKind,
    },
    state::WorkspaceState,
};

#[derive(Default)]
pub(crate) struct GenerationState {
    running: Mutex<HashMap<String, Arc<AtomicBool>>>,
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
    interrupted: bool,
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

fn chat_request(conversation: &Conversation) -> ChatRequest {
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
        .map(|message| {
            let mut content = message.content.clone();
            if !message.attachments.is_empty() {
                content.push_str("\n\nAttachments:\n");
                for attachment in &message.attachments {
                    content.push_str(&format!(
                        "- {} ({}, {})\n",
                        attachment.name, attachment.kind, attachment.path
                    ));
                }
            }
            match message.role {
                MessageRole::User => ChatMessage::user(content),
                MessageRole::System => ChatMessage::system(content),
                MessageRole::Tool => ChatMessage::tool(content),
                _ => ChatMessage::assistant(content),
            }
        })
        .collect();
    let request = ChatRequest::new(messages);
    if conversation.context.include_system_prompt && !conversation.system_prompt.is_empty() {
        request.with_system(conversation.system_prompt.clone())
    } else {
        request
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

fn reasoning_effort(kind: &ProviderKind, mode: &str) -> ReasoningEffort {
    if mode == "off" {
        return ReasoningEffort::Zero;
    }
    if matches!(kind, ProviderKind::Ollama) {
        // Ollama models commonly accept a boolean `think` value. A budget makes
        // genai emit `think: true`, while named efforts emit string values.
        return ReasoningEffort::Budget(1);
    }
    match mode {
        "low" => ReasoningEffort::Low,
        "medium" => ReasoningEffort::Medium,
        "high" => ReasoningEffort::High,
        "maximum" => ReasoningEffort::Max,
        _ => ReasoningEffort::Medium,
    }
}

fn chat_options(connection: &ProviderConnection, conversation: &Conversation) -> ChatOptions {
    let mut options = ChatOptions::default()
        .with_capture_usage(true)
        .with_capture_reasoning_content(true)
        .with_normalize_reasoning_content(true)
        .with_reasoning_effort(reasoning_effort(
            &connection.kind,
            &conversation.meta.thinking_mode,
        ));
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

async fn stream_completion(
    connection: &ProviderConnection,
    conversation: &Conversation,
    model: &str,
    app: &AppHandle,
    event_id: &str,
    stop: &AtomicBool,
    mut checkpoint: Option<StreamCheckpoint<'_>>,
) -> Result<CompletionResult, String> {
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
    let request = chat_request(conversation);
    let options = chat_options(connection, conversation);
    let response = client
        .exec_chat_stream(service_target(connection, model), request, Some(&options))
        .await
        .map_err(|error| error.to_string())?;
    let mut stream = response.stream;
    let mut content = String::new();
    let mut reasoning = String::new();
    let mut stream_failed = false;
    let mut first_token_at = None;
    let mut input_tokens = None;
    let mut output_tokens = None;
    while let Some(event) = stream.next().await {
        if stop.load(Ordering::SeqCst) {
            break;
        }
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
                stream_failed = true;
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
    let interrupted = stop.load(Ordering::SeqCst) || stream_failed;
    if content.trim().is_empty() {
        return Err(if interrupted {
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
        interrupted,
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
    let stop = Arc::new(AtomicBool::new(false));
    generations
        .running
        .lock()
        .map_err(|_| "Generation lock is unavailable.".to_string())?
        .insert(conversation_id.clone(), stop.clone());
    app.emit(
        "generation-status",
        GenerationStatus {
            conversation_id: conversation_id.clone(),
            status: "started".into(),
        },
    )
    .map_err(|e| e.to_string())?;
    let completion = stream_completion(
        &connection,
        &request,
        &model,
        &app,
        &conversation_id,
        &stop,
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
    generations
        .running
        .lock()
        .map_err(|_| "Generation lock is unavailable.".to_string())?
        .remove(&conversation_id);
    let completion = match completion {
        Ok(value) => value,
        Err(error) => {
            conversation.messages[message_index].error = Some(error.clone());
            conversation.messages[message_index].interrupted = true;
            save_loaded(&root, &conversation, &unlocks)?;
            return Err(error);
        }
    };
    let interrupted = completion.interrupted;
    conversation.messages[message_index].input_tokens = completion.input_tokens;
    conversation.messages[message_index].output_tokens = completion.output_tokens;
    conversation.messages[message_index].tokens_per_second = completion.tokens_per_second;
    save_loaded(&root, &conversation, &unlocks)?;
    let _ = app.emit(
        "generation-status",
        GenerationStatus {
            conversation_id,
            status: if interrupted {
                "stopped".into()
            } else {
                "complete".into()
            },
        },
    );
    Ok(conversation)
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
    let mut conversation = if meta.encrypted {
        crate::crypto::load_unlocked(&root, &conversation_id, &unlocks)?
    } else {
        load_from_root(&root, &conversation_id)?
    };
    let index = conversation
        .messages
        .iter()
        .position(|message| message.id == message_id && message.role == MessageRole::Assistant)
        .ok_or("Interrupted assistant response not found.")?;
    if !conversation.messages[index].interrupted {
        return Err("Only an interrupted response can be continued.".into());
    }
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
    let mut request = conversation.clone();
    request.messages.truncate(index + 1);
    request.messages.push(crate::conversations::Message{id:uuid::Uuid::new_v4().to_string(),role:MessageRole::User,content:"Continue the immediately preceding assistant response exactly where it stopped. Do not repeat existing text and do not add a preamble.".into(),reasoning:String::new(),created_at:chrono::Utc::now().to_rfc3339(),author:None,provider:None,model:None,thinking_mode:None,attachments:vec![],state:MessageState::Active,error:None,interrupted:false,input_tokens:None,output_tokens:None,tokens_per_second:None,cost:None,source_message_ids:vec![],compact_prompt:None,summary_edits:vec![],inconsistent:false});
    let stop = Arc::new(AtomicBool::new(false));
    generations
        .running
        .lock()
        .map_err(|_| "Generation lock is unavailable.".to_string())?
        .insert(conversation_id.clone(), stop.clone());
    app.emit(
        "generation-status",
        GenerationStatus {
            conversation_id: conversation_id.clone(),
            status: "started".into(),
        },
    )
    .map_err(|e| e.to_string())?;
    let prefix = conversation.messages[index].content.clone();
    let reasoning_prefix = conversation.messages[index].reasoning.clone();
    let completion = stream_completion(
        &connection,
        &request,
        &model,
        &app,
        &conversation_id,
        &stop,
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
    generations
        .running
        .lock()
        .map_err(|_| "Generation lock is unavailable.".to_string())?
        .remove(&conversation_id);
    let completion = completion?;
    let interrupted = completion.interrupted;
    conversation.messages[index].provider = Some(provider_id);
    conversation.messages[index].model = Some(model);
    conversation.messages[index].thinking_mode = Some(conversation.meta.thinking_mode.clone());
    conversation.messages[index].input_tokens = completion.input_tokens;
    conversation.messages[index].output_tokens = completion.output_tokens;
    conversation.messages[index].tokens_per_second = completion.tokens_per_second;
    save_loaded(&root, &conversation, &unlocks)?;
    let _ = app.emit(
        "generation-status",
        GenerationStatus {
            conversation_id,
            status: if interrupted {
                "stopped".into()
            } else {
                "complete".into()
            },
        },
    );
    Ok(conversation)
}

#[tauri::command]
pub(crate) async fn compact_range(
    conversation_id: String,
    message_ids: Vec<String>,
    app: AppHandle,
    workspace: State<'_, WorkspaceState>,
    generations: State<'_, GenerationState>,
    unlocks: State<'_, UnlockedChats>,
) -> Result<Conversation, String> {
    if message_ids.is_empty() {
        return Err("Select a continuous message range first.".into());
    }
    let root = workspace.root()?;
    let (_, meta, _) = raw_for_id(&root, &conversation_id)?;
    let source = if meta.encrypted {
        crate::crypto::load_unlocked(&root, &conversation_id, &unlocks)?
    } else {
        load_from_root(&root, &conversation_id)?
    };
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
    let provider_id = source
        .meta
        .default_provider
        .clone()
        .ok_or("Choose a provider connection first.")?;
    let connection = provider(&app, &provider_id)?;
    let model = source
        .meta
        .default_model
        .clone()
        .or(connection.default_model.clone())
        .ok_or("Choose a model first.")?;
    let operation_id = format!("compact:{conversation_id}");
    let stop = Arc::new(AtomicBool::new(false));
    generations
        .running
        .lock()
        .map_err(|_| "Generation lock is unavailable.".to_string())?
        .insert(operation_id.clone(), stop.clone());
    let _ = app.emit(
        "generation-status",
        GenerationStatus {
            conversation_id: operation_id.clone(),
            status: "started".into(),
        },
    );
    let completion = stream_completion(
        &connection,
        &request,
        &model,
        &app,
        &operation_id,
        &stop,
        None,
    )
    .await;
    generations
        .running
        .lock()
        .map_err(|_| "Generation lock is unavailable.".to_string())?
        .remove(&operation_id);
    let completion = completion?;
    if completion.interrupted {
        return Err("Compact was stopped; the original messages were not changed.".into());
    }
    let compacted = apply_compact(
        &root,
        &conversation_id,
        message_ids,
        completion.content,
        prompt,
        &unlocks,
    )?;
    let _ = app.emit(
        "generation-status",
        GenerationStatus {
            conversation_id: operation_id,
            status: "complete".into(),
        },
    );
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
        stop.store(true, Ordering::SeqCst)
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn normalizes_ollama_openai_compatible_base_url() {
        let connection = ProviderConnection {
            id: "ollama".into(),
            name: "Ollama".into(),
            kind: ProviderKind::Ollama,
            base_url: "http://127.0.0.1:11434/v1/".into(),
            api_key: String::new(),
            models: vec![],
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
    fn uses_boolean_compatible_reasoning_for_ollama() {
        assert!(matches!(
            reasoning_effort(&ProviderKind::Ollama, "medium"),
            ReasoningEffort::Budget(1)
        ));
        assert!(matches!(
            reasoning_effort(&ProviderKind::Ollama, "off"),
            ReasoningEffort::Zero
        ));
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
}

#[tauri::command]
pub(crate) async fn list_provider_models(
    provider_id: String,
    app: AppHandle,
) -> Result<Vec<String>, String> {
    let connection = provider(&app, &provider_id)?;
    fetch_provider_models(&connection, Duration::from_secs(connection.timeout_seconds)).await
}

#[tauri::command]
pub(crate) async fn preview_provider_models(
    input: ProviderInput,
    app: AppHandle,
) -> Result<Vec<String>, String> {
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
        if cache_provider_models(&app, connection, models.clone())? {
            catalogs.push(ModelCatalog {
                provider_id: connection.id.clone(),
                models,
            });
        }
    }
    Ok(catalogs)
}

async fn fetch_provider_models(
    connection: &ProviderConnection,
    timeout: Duration,
) -> Result<Vec<String>, String> {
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
    let mut models: Vec<String> = match connection.kind {
        ProviderKind::Gemini => value
            .get("models")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(|model| model.get("name").and_then(Value::as_str))
            .map(|name| name.trim_start_matches("models/").to_string())
            .collect(),
        _ => value
            .get("data")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(|model| model.get("id").and_then(Value::as_str))
            .map(str::to_string)
            .collect(),
    };
    models.sort();
    models.dedup();
    Ok(models)
}
