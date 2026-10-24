mod checkpoint;
mod compact;
mod request;
mod stream;
mod retry;
mod tool_session;
mod tool_markup;
mod chatgpt;

use checkpoint::{save_completion, save_failure, StreamCheckpoint};
use request::chat_request;
use crate::execution::ExecutionContext;
use stream::{stream_completion, StreamEnvironment};
#[cfg(test)]
use request::{reference_content, MAX_REFERENCE_CONTEXT_CHARS};
#[cfg(test)]
use tool_session::{display_tool_arguments, may_be_text_tool_call, text_tool_call, tool_result_summary, tool_target, unfinished_tool_plan, ToolBudget};

use genai::{
    adapter::AdapterKind,
    chat::{ChatOptions, ReasoningEffort},
    resolver::{AuthData, Endpoint},
    Headers as GenAiHeaders, ModelIden, ServiceTarget,
};
use reqwest::{
    header::{HeaderMap, HeaderName, HeaderValue, CONTENT_TYPE},
    Client as HttpClient,
};
use serde::Serialize;
use serde_json::Value;
use std::{
    path::Path,
    collections::HashMap,
    sync::{
        Mutex,
    },
    time::Duration,
};

pub(crate) async fn generate_scheduled_reply(
    root: &Path,
    mut conversation: Conversation,
    task: &crate::tasks::ScheduledTask,
    run_id: &str,
    connection: &ProviderConnection,
    brave_key: &str,
    execution: &ExecutionContext,
    stop: watch::Receiver<bool>,
) -> Result<bool, String> {
    let unlocks = UnlockedChats::default();
    let request = crate::tasks::execution_context(root, &conversation, task, run_id)?;
    let baseline = task.include_last_result && request.messages[0].content != task.prompt;
    let monitoring = task.result_mode == "monitor";
    let mut prepared = chat_request(&request, root, &unlocks)?;
    if monitoring {
        prepared = prepared.append_message(genai::chat::ChatMessage::system(format!("This is a monitoring run. Compare findings with the previous successful result when available. If there are no significant changes and a baseline is available, reply with exactly {} and nothing else. Otherwise produce the updated report, preserving enough state to compare on the next run. Never declare no changes without performing the requested checks. A run without a baseline must produce an initial report.", crate::tasks::NO_CHANGE)));
    }
    let response: Message = serde_json::from_value(serde_json::json!({
        "id":format!("task-{}-{run_id}-assistant", task.id),"role":"assistant","content":"",
        "task_id":task.id,"run_id":run_id,
        "created_at":chrono::Utc::now().to_rfc3339(),"author":connection.name,
        "provider":task.provider_id,"model":task.model,"thinking_mode":task.thinking_mode,
        "interrupted":true,"skill_ids":task.skill_ids,
    })).map_err(|error| error.to_string())?;
    conversation.messages.push(response);
    conversation.meta.updated_at=chrono::Utc::now().to_rfc3339();
    let index = conversation.messages.len() - 1;
    let response_id = conversation.messages[index].id.clone();
    if !monitoring {save_loaded(root, &conversation, &unlocks)?;}
    let completion = stream_completion(connection, &request, prepared, &task.model,
        StreamEnvironment { execution, event_id: &task.conversation_id, message_id: &response_id, stop,
            tools: (task.files_enabled || task.web_enabled).then_some(ToolAccess { root, brave_key,
                files_enabled:task.files_enabled, web_enabled:task.web_enabled }) },
        if monitoring {None} else {Some(StreamCheckpoint { root, conversation:&mut conversation, message_index:index, unlocks:&unlocks,
            prefix:String::new(), reasoning_prefix:String::new() })},
    ).await;
    match completion {
        Ok(completion) => {
            if monitoring {
                if completion.failure.is_none() && !completion.interrupted && completion.content.trim() == crate::tasks::NO_CHANGE {
                    if !baseline {return Err("Monitoring needs an initial report before declaring no changes.".into());}
                    return Ok(false);
                }
                conversation.messages[index].content = completion.content.clone();
                conversation.messages[index].reasoning = completion.reasoning.clone();
            }
            save_completion(root, &mut conversation, index, &completion, &unlocks)?;
            if let Some(error) = completion.failure { return Err(error); }
            if completion.interrupted { return Err("Scheduled task was stopped; its partial answer was saved.".into()); }
            Ok(true)
        },
        Err(error) => { save_failure(root, &mut conversation, index, &error, &unlocks)?; Err(error) },
    }
}
use tauri::{AppHandle, Emitter, State};
use tokio::sync::watch;
#[cfg(test)]
use std::fs;
#[cfg(test)]
use genai::chat::{ChatMessage, ChatRequest};

use crate::{
    conversations::{
        apply_compact, compact_positions, load_from_root, raw_for_id, require_editable, save_loaded, Conversation, Message, MessageRole,
        MessageState,
    },
    crypto::UnlockedChats,
    openai_thinking_registry,
    settings::{
        compact_prompt, provider, ProviderConnection, ProviderKind,
    },
    state::WorkspaceState,
    tools::ToolAccess,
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
struct GenerationStatus {
    conversation_id: String,
    status: String,
}




pub(crate) fn endpoint(base: &str, suffix: &str) -> String {
    format!(
        "{}/{}",
        base.trim_end_matches('/'),
        suffix.trim_start_matches('/')
    )
}

pub(crate) fn headers(connection: &ProviderConnection) -> Result<HeaderMap, String> {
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


fn adapter_kind(kind: &ProviderKind) -> AdapterKind {
    match kind {
        ProviderKind::Ollama => AdapterKind::Ollama,
        ProviderKind::Openrouter => AdapterKind::OpenRouter,
        ProviderKind::Anthropic => AdapterKind::Anthropic,
        ProviderKind::Gemini => AdapterKind::Gemini,
        ProviderKind::Openai | ProviderKind::OpenaiCompatible => AdapterKind::OpenAI,
        ProviderKind::Chatgpt => AdapterKind::OpenAIResp,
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






#[tauri::command]
pub(crate) async fn generate_reply(
    conversation_id: String,
    tools_enabled: bool,
    web_tools_enabled: bool,
    app: AppHandle,
    workspace: State<'_, WorkspaceState>,
    generations: State<'_, GenerationState>,
    unlocks: State<'_, UnlockedChats>,
) -> Result<Conversation, String> {
    let root = workspace.root_for_conversation(&conversation_id)?;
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
    let request = conversation.clone();
    let prepared = chat_request(&request, &root, &unlocks)?;
    let brave_key = if web_tools_enabled { crate::settings::brave_search_key(&app)? } else { String::new() };
    let (mut operation, stop) = GenerationOperation::start(&generations, &app, conversation_id.clone())?;
    let stop_status = stop.clone();
    let response = Message {
        task_id: None, run_id: None,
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
        skill_ids: request.messages.iter().rev().find(|message| message.role == MessageRole::User).map(|message| message.skill_ids.clone()).unwrap_or_default(),
    };
    conversation.messages.push(response);
    let message_index = conversation.messages.len() - 1;
    let response_id = conversation.messages[message_index].id.clone();
    save_loaded(&root, &conversation, &unlocks)?;
    let execution = ExecutionContext::desktop(&app)?;
    let completion = stream_completion(
        &connection,
        &request,
        prepared,
        &model,
        StreamEnvironment { execution: &execution, event_id: &conversation_id, message_id: &response_id, stop, tools: (tools_enabled || web_tools_enabled).then_some(ToolAccess { root: &root, brave_key: &brave_key, files_enabled: tools_enabled, web_enabled: web_tools_enabled }) },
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
            save_failure(&root, &mut conversation, message_index, &error, &unlocks)?;
            operation.finish(if *stop_status.borrow() { "stopped" } else { "failed" });
            return Err(error);
        }
    };
    operation.finish(save_completion(&root, &mut conversation, message_index, &completion, &unlocks)?);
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
    tools_enabled: bool,
    web_tools_enabled: bool,
    app: AppHandle,
    workspace: State<'_, WorkspaceState>,
    generations: State<'_, GenerationState>,
    unlocks: State<'_, UnlockedChats>,
) -> Result<Conversation, String> {
    let root = workspace.root_for_conversation(&conversation_id)?;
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
        task_id: None, run_id: None,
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
        skill_ids: conversation.messages[index].skill_ids.clone(),
    });
    let prefix = continuation_prefix(&conversation.messages[index]);
    let response_id = conversation.messages[index].id.clone();
    let reasoning_prefix = conversation.messages[index].reasoning.clone();
    let prepared = chat_request(&request, &root, &unlocks)?;
    let brave_key = if web_tools_enabled { crate::settings::brave_search_key(&app)? } else { String::new() };
    let execution = ExecutionContext::desktop(&app)?;
    let completion = stream_completion(
        &connection,
        &request,
        prepared,
        &model,
        StreamEnvironment { execution: &execution, event_id: &conversation_id, message_id: &response_id, stop, tools: (tools_enabled || web_tools_enabled).then_some(ToolAccess { root: &root, brave_key: &brave_key, files_enabled: tools_enabled, web_enabled: web_tools_enabled }) },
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
            save_failure(&root, &mut conversation, index, &error, &unlocks)?;
            operation.finish(if *stop_status.borrow() { "stopped" } else { "failed" });
            return Err(error);
        }
    };
    conversation.messages[index].provider = Some(provider_id);
    conversation.messages[index].model = Some(model);
    conversation.messages[index].thinking_mode = Some(conversation.meta.thinking_mode.clone());
    operation.finish(save_completion(&root, &mut conversation, index, &completion, &unlocks)?);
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
    let root = workspace.root_for_conversation(&conversation_id)?;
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
    request.context.skill_ids.clear();
    request.messages = selected;
    for message in &mut request.messages { message.skill_ids.clear(); }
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
    let prepared = compact::prepare(&request, &root, &unlocks)?;
    let operation_id = format!("compact:{conversation_id}");
    let (mut operation, stop) = GenerationOperation::start(&generations, &app, operation_id.clone())?;
    let stop_status = stop.clone();
    let execution = ExecutionContext::desktop(&app)?;
    let completion = compact::generate(&connection, &request, prepared, &model, &execution, &operation_id, stop).await;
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
    use crate::provider_catalog::model_options_from_response;

    #[test]
    fn text_tool_calls_require_an_exact_offered_invocation() {
        let call = text_tool_call("{\"tool_name\":\"list_files\",\"arguments\":{}}", false).unwrap();
        assert_eq!(call.fn_name, "list_files");
        assert_eq!(call.fn_arguments, serde_json::json!({}));
        assert!(text_tool_call("```json\n{\"tool_name\":\"list_files\",\"arguments\":{}}\n```", false).is_some());
        let actual_response = "**Tool Call:**\n```json\n{\n  \"tool_name\": \"list_files\",\n  \"arguments\": {}\n}\n```";
        assert!(text_tool_call(actual_response, false).is_some());
        for partial in ["*", "**Tool", "**Tool Call:**", "**Tool Call:**\n`", "**Tool Call:**\n```json\n{"] {
            assert!(may_be_text_tool_call(partial), "{partial:?}");
        }
        assert!(!may_be_text_tool_call("The files are:"));
        assert!(text_tool_call("Here is a tool call: {\"tool_name\":\"list_files\",\"arguments\":{}}", false).is_none());
        assert!(text_tool_call("{\"tool_name\":\"list_files\",\"arguments\":{},\"extra\":1}", false).is_none());
        assert!(text_tool_call("{\"tool_name\":\"web_search\",\"arguments\":{\"query\":\"test\"}}", false).is_none());
        assert!(text_tool_call("{\"tool_name\":\"web_search\",\"arguments\":{\"query\":\"test\"}}", true).is_some());
        assert!(text_tool_call("{\"tool_name\":\"get_current_datetime\",\"arguments\":{}}", false).is_some());
        assert!(text_tool_call("{\"tool_name\":\"search_conversations\",\"arguments\":{\"query\":\"Buffett\"}}", false).is_some());
        assert!(text_tool_call("{\"tool_name\":\"write_file\",\"arguments\":{\"path\":\"outputs/note.md\",\"content\":\"Note\"}}", false).is_some());
        let long_write = serde_json::json!({"tool_name":"write_file","arguments":{"path":"outputs/article.md","content":"A".repeat(20_000)}}).to_string();
        assert!(text_tool_call(&long_write, false).is_some());
        assert!(text_tool_call("{\"tool_name\":\"delete_file\",\"arguments\":{\"path\":\"outputs/note.md\"}}", false).is_some());
        assert!(text_tool_call("{\"tool_name\":\"run_python\",\"arguments\":{\"code\":\"print(1)\"}}", false).is_some());
    }

    #[test]
    fn file_and_web_permissions_are_independent() {
        let root = tempfile::tempdir().unwrap();
        let files = ToolAccess { root: root.path(), brave_key: "", files_enabled: true, web_enabled: false };
        assert!(files.allows("read_file"));
        assert!(files.allows("search_conversations"));
        assert!(files.allows("write_file"));
        assert!(files.allows("delete_file"));
        assert!(files.allows("get_current_datetime"));
        assert!(!files.allows("read_web_page"));
        assert!(!files.allows("web_search"));
        let web = ToolAccess { root: root.path(), brave_key: "key", files_enabled: false, web_enabled: true };
        assert!(!web.allows("read_file"));
        assert!(!web.allows("search_conversations"));
        assert!(!web.allows("write_file"));
        assert!(!web.allows("delete_file"));
        assert!(web.allows("read_web_page"));
        assert!(web.allows("get_current_datetime"));
        assert!(web.allows("web_search"));
        let disabled = ToolAccess { root: root.path(), brave_key: "key", files_enabled: false, web_enabled: false };
        assert!(!disabled.allows("get_current_datetime"));
        assert_eq!(tool_target("list_files", &serde_json::json!({})), "Workspace root");
        assert_eq!(tool_target("list_files", &serde_json::json!({"path":"Research","pattern":"*.md"})), "Research · *.md");
        assert_eq!(tool_target("write_file", &serde_json::json!({"path":"value-investor/SKILL.md"})), "outputs/value-investor/SKILL.md");
        assert_eq!(tool_target("delete_file", &serde_json::json!({"path":"outputs/article.md"})), "outputs/article.md");
        assert_eq!(tool_target("read_web_page", &serde_json::json!({"url":"https://example.com"})), "https://example.com/");
        assert_eq!(tool_target("get_current_datetime", &serde_json::json!({})), "Computer clock");
        assert_eq!(tool_target("search_conversations", &serde_json::json!({"query":"Buffett"})), "Buffett");
        assert_eq!(tool_target("write_file", &serde_json::json!({"path":"outputs/note.md","content":"private"})), "outputs/note.md");
        assert_eq!(tool_target("read_web_page", &serde_json::json!({"url":"https://user:secret@example.com/private?token=hidden#part"})), "https://example.com/private");
    }
    #[test]
    fn tool_activity_arguments_are_allowlisted_and_bounded() {
        let visible = display_tool_arguments("web_search", &serde_json::json!({"query":"Buffett letters","api_key":"private"}));
        assert_eq!(visible, serde_json::json!({"query":"Buffett letters"}));
        let page = display_tool_arguments("read_web_page", &serde_json::json!({"url":"https://user:secret@example.com/private?token=hidden#part","offset":12000,"unused":"private"}));
        assert_eq!(page, serde_json::json!({"url":"https://example.com/private","offset":12000}));
        let long = display_tool_arguments("search_files", &serde_json::json!({"query":"x".repeat(500)}));
        assert!(long["query"].as_str().unwrap().chars().count() <= 201);
        assert_eq!(display_tool_arguments("write_file", &serde_json::json!({"path":"outputs/note.md","content":"private"})), serde_json::json!({"path":"outputs/note.md"}));
    }
    #[test]
    fn tool_activity_summaries_report_counts_without_raw_content() {
        let files = serde_json::json!({"returned":2,"total_matches":5,"next_offset":2,"entries":[{"path":"private.md"}]}).to_string();
        assert_eq!(tool_result_summary("list_files", &files), "2 of 5 matching entries · more available");
        let page = serde_json::json!({"content":"long private content","total_chars":100,"next_offset":20}).to_string();
        assert_eq!(tool_result_summary("read_web_page", &page), "20 of 100 characters · more available");
        assert!(!tool_result_summary("read_web_page", &page).contains("private content"));
        let excerpts = serde_json::json!({"selection_only":true,"returned_chars":500,"total_chars":200000,"matched_chunks":3,"content":"Private excerpt"}).to_string();
        assert_eq!(tool_result_summary("read_web_page", &excerpts), "500 selected characters of 200000 · 3 matching chunks");
        assert_eq!(display_tool_arguments("read_web_page", &serde_json::json!({"url":"https://example.com","query":"processor benchmark"}))["query"], "processor benchmark");
        assert_eq!(tool_result_summary("web_search", "Title\nhttps://example.com\nSnippet"), "1 web results");
        assert_eq!(tool_result_summary("write_file", &serde_json::json!({"bytes_written":5,"overwritten":true}).to_string()), "5 bytes overwritten");
        assert_eq!(tool_result_summary("delete_file", &serde_json::json!({"deleted":true}).to_string()), "File deleted");
    }

    #[test]
    fn recognizes_unfinished_tool_plans_after_a_tool_result() {
        assert!(unfinished_tool_plan("I found two files.\n\nI will read `Folder/nested.md` next."));
        assert!(unfinished_tool_plan("I'll read the next file."));
        assert!(unfinished_tool_plan("I'll search the other folder next."));
        assert!(!unfinished_tool_plan("I read the file and found the requested answer."));
    }

    #[tokio::test]
    async fn tool_chain_retries_a_plan_and_reads_a_second_file() {
        use std::io::{Read, Write};
        use std::net::TcpListener;
        use tauri::Manager;

        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let address = listener.local_addr().unwrap();
        let server = std::thread::spawn(move || {
            for request_number in 0..6 {
                let (mut socket, _) = listener.accept().unwrap();
                socket.set_read_timeout(Some(Duration::from_secs(5))).unwrap();
                let mut header = Vec::new();
                while !header.ends_with(b"\r\n\r\n") {
                    let mut byte = [0];
                    socket.read_exact(&mut byte).unwrap();
                    header.push(byte[0]);
                }
                let header = String::from_utf8(header).unwrap();
                let length = header.lines().find_map(|line| {
                    line.to_ascii_lowercase().strip_prefix("content-length:")
                        .and_then(|value| value.trim().parse::<usize>().ok())
                }).unwrap_or(0);
                let mut request_body = vec![0; length];
                socket.read_exact(&mut request_body).unwrap();
                let body = if request_number == 0 {
                    assert!(header.starts_with("POST /api/show"));
                    "{\"capabilities\":[\"completion\",\"tools\"]}".to_owned()
                } else if request_number == 1 {
                    assert!(header.starts_with("POST /api/chat"));
                    let request: Value = serde_json::from_slice(&request_body).unwrap();
                    assert!(request["tools"].is_array());
                    assert!(request["messages"].as_array().unwrap().iter().any(|message| {
                        message["role"] == "system" && message["content"].as_str().is_some_and(|text| {
                            text.contains("The workspace contains conversation Markdown files")
                                && text.contains("The active task is the most recent user message")
                        })
                    }));
                    assert_eq!(request["messages"].as_array().unwrap().iter().filter(|message| message["role"] == "user").count(), 2);
                    format!("{}\n{}\n",
                        serde_json::json!({"message":{"role":"assistant","content":"**Tool Call:**\n```json\n{\"tool_name\":\"list_files\",\"arguments\":{}}\n```"},"done":false}),
                        serde_json::json!({"message":{"role":"assistant","content":""},"done":true}))
                } else if request_number == 2 {
                    let request: Value = serde_json::from_slice(&request_body).unwrap();
                    assert!(request["messages"].as_array().unwrap().iter().any(|message| {
                        message["role"] == "tool" && message["content"].as_str().is_some_and(|text| text.contains("Folder/nested.md"))
                    }));
                    format!("{}\n", serde_json::json!({"message":{"role":"assistant","content":"I will read `Folder/nested.md` next."},"done":true}))
                } else if request_number == 3 {
                    let request: Value = serde_json::from_slice(&request_body).unwrap();
                    assert!(request["messages"].as_array().unwrap().iter().any(|message| {
                        message["role"] == "system" && message["content"].as_str().is_some_and(|text| text.contains("call the appropriate offered tool now"))
                    }));
                    format!("{}\n", serde_json::json!({"message":{"role":"assistant","content":"{\"tool_name\":\"read_file\",\"arguments\":{\"path\":\"Folder/nested.md\"}}"},"done":true}))
                } else if request_number == 4 {
                    let request: Value = serde_json::from_slice(&request_body).unwrap();
                    assert!(request["messages"].as_array().unwrap().iter().any(|message| {
                        message["role"] == "tool" && message["content"].as_str().is_some_and(|text| text.contains("nested file body"))
                    }));
                    "{\"error\":\"error parsing tool call: invalid arguments\"}".to_owned()
                } else {
                    let request: Value = serde_json::from_slice(&request_body).unwrap();
                    assert!(request.get("tools").is_none());
                    assert!(request["messages"].as_array().unwrap().iter().any(|message| {
                        message["role"] == "system" && message["content"].as_str().is_some_and(|text| text.contains("Tool calls are unavailable"))
                    }));
                    format!("{}\n", serde_json::json!({"message":{"role":"assistant","content":"Found Folder/nested.md: nested file body"},"done":true}))
                };
                let status = if request_number == 4 { "500 Internal Server Error" } else { "200 OK" };
                write!(socket, "HTTP/1.1 {status}\r\nContent-Type: application/x-ndjson\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{}", body.len(), body).unwrap();
            }
        });

        let directory = tempfile::tempdir().unwrap();
        crate::conversations::ensure_layout(directory.path()).unwrap();
        fs::create_dir(directory.path().join("Folder")).unwrap();
        fs::write(directory.path().join("Folder/nested.md"), "nested file body").unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(directory.path().to_path_buf()));
        let conversation = crate::conversations::create_conversation(
            crate::conversations::NewConversation {
                title: Some("Tool test".into()), parent_conversation_id: None,
                forked_from_message_id: None, default_provider: None, default_model: None,
                system_prompt: None, folder: String::new(), tags: vec![],
            }, app.state(),
        ).unwrap();
        let connection: ProviderConnection = serde_json::from_value(serde_json::json!({
            "id":"ollama", "name":"Ollama", "kind":"ollama",
            "base_url":format!("http://{address}/v1"), "models":[], "headers":{},
            "thinking_modes":["auto"], "local":true
        })).unwrap();
        let (_sender, stop) = watch::channel(false);

    let completion = stream_completion(
            &connection, &conversation, ChatRequest::from_messages(vec![
                ChatMessage::user("Find the Buffett conversation."),
                ChatMessage::assistant("Earlier task noted."),
                ChatMessage::user("Find the T-34 conversation."),
            ]), "mock",
            StreamEnvironment {
                execution: &ExecutionContext::headless(directory.path().join("runtime"), directory.path().join("cache")), event_id: "test", message_id: "test-message", stop,
                tools: Some(ToolAccess { root: directory.path(), brave_key: "", files_enabled: true, web_enabled: false }),
            }, None,
        ).await.unwrap();
        server.join().unwrap();
        assert_eq!(completion.content, "Found Folder/nested.md: nested file body");
        assert!(completion.failure.is_none());
    }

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

    #[test]
    fn generation_registry_allows_different_conversations_at_once() {
        let app = tauri::test::mock_app();
        let handle = app.handle();
        let state = GenerationState::default();
        let (mut first, _) = GenerationOperation::start(&state, handle, "first".into()).unwrap();
        let (mut second, _) = GenerationOperation::start(&state, handle, "second".into()).unwrap();
        assert_eq!(state.running.lock().unwrap().len(), 2);
        first.finish("completed");
        drop(first);
        assert!(state.running.lock().unwrap().contains_key("second"));
        second.finish("completed");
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
        let completion = stream::CompletionResult {
            content: "partial answer".into(), reasoning: "reasoning".into(),
            interrupted: false, failure: None, input_tokens: Some(12),
            output_tokens: Some(3), tokens_per_second: Some(6.0),
        };
        assert_eq!(save_completion(directory.path(), &mut conversation, 0, &completion, &unlocks).unwrap(), "completed");
        let complete = load_from_root(directory.path(), &id).unwrap();
        assert_eq!(complete.messages[0].output_tokens, Some(3));
        assert_eq!(complete.messages[0].tokens_per_second, Some(6.0));
        save_failure(directory.path(), &mut conversation, 0, "Connection closed", &unlocks).unwrap();
        let failed = load_from_root(directory.path(), &id).unwrap();
        assert_eq!(failed.messages[0].content, "partial answer");
        assert!(failed.messages[0].interrupted);
        assert_eq!(failed.messages[0].error.as_deref(), Some("Connection closed"));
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
    fn selected_skill_is_added_to_system_without_changing_user_text() {
        let root = tempfile::tempdir().unwrap();
        let folder = root.path().join(".chatmark/skills/explain-code");
        fs::create_dir_all(&folder).unwrap();
        fs::write(folder.join("SKILL.md"), "---\nname: explain-code\ndescription: Explain code\n---\nExplain with examples.").unwrap();
        let conversation: Conversation = serde_json::from_value(serde_json::json!({
            "chatmark_version":1,"id":"chat","title":"Chat","created_at":"2026-10-01T09:00:00Z","updated_at":"2026-10-01T09:00:00Z",
            "context":{"include_system_prompt":false,"skill_ids":["explain-code"]},
            "messages":[{"id":"question","role":"user","content":"What does this do?","created_at":"2026-10-01T09:00:00Z"}]
        })).unwrap();
        let request = chat_request(&conversation, root.path(), &UnlockedChats::default()).unwrap();
        let json = serde_json::to_string(&request).unwrap();
        assert!(json.contains("Explain with examples."));
        assert!(json.contains("What does this do?"));
        assert!(!json.contains("description: Explain code"));
    }

    #[test]
    fn conversation_and_message_references_include_selected_content() {
        let root = tempfile::tempdir().unwrap();
        let source: Conversation = serde_json::from_value(serde_json::json!({
            "chatmark_version":1,"id":"source","title":"Source chat",
            "created_at":"2026-10-01T09:00:00Z","updated_at":"2026-10-01T09:00:00Z",
            "messages":[
                {"id":"question","role":"user","content":"How does this work?","created_at":"2026-10-01T09:00:00Z"},
                {"id":"answer","role":"assistant","content":"The answer is 42.","created_at":"2026-10-01T09:00:01Z",
                 "attachments":[{"id":"document","name":"design.md","kind":"file","path":".chatmark/assets/source/design.md","copied":true}]}
            ]
        })).unwrap();
        fs::write(root.path().join("source.md"), crate::conversation_format::render(&source).unwrap()).unwrap();
        let conversation: Conversation = serde_json::from_value(serde_json::json!({
            "chatmark_version":1,"id":"current","title":"Current chat",
            "created_at":"2026-10-01T09:00:00Z","updated_at":"2026-10-01T09:00:00Z",
            "messages":[{"id":"request","role":"user","content":"Explain these references","created_at":"2026-10-01T09:00:00Z",
                "attachments":[
                    {"id":"whole","name":"Source chat","kind":"conversation","path":"source","copied":false},
                    {"id":"single","name":"Source chat answer","kind":"message","path":"source/answer","copied":false}
                ]}]
        })).unwrap();
        let request = chat_request(&conversation, root.path(), &UnlockedChats::default()).unwrap();
        let json = serde_json::to_string(&request).unwrap();
        assert!(json.contains("Referenced conversation: Source chat"));
        assert!(json.contains("user: How does this work?"));
        assert!(json.contains("Referenced message: Source chat"));
        assert!(json.contains("assistant: The answer is 42."));
        assert!(json.contains("Source file: source.md"));
        assert!(json.contains(".chatmark/assets/source/design.md"));
        let mut reference_budget = MAX_REFERENCE_CONTEXT_CHARS;
        assert!(reference_content("message", "source/missing", root.path(), &UnlockedChats::default(), &mut reference_budget).is_err());
        let mut encrypted = source.clone();
        encrypted.meta.id = "encrypted".into();
        encrypted.meta.encrypted = true;
        fs::write(root.path().join("encrypted.md"), crate::conversation_format::render_frontmatter(&encrypted.meta).unwrap()).unwrap();
        assert!(reference_content("conversation", "encrypted", root.path(), &UnlockedChats::default(), &mut reference_budget).unwrap_err().contains("Encrypted conversations"));
    }

    #[test]
    fn references_share_one_context_budget() {
        let root = tempfile::tempdir().unwrap();
        let source: Conversation = serde_json::from_value(serde_json::json!({
            "chatmark_version":1,"id":"source","title":"Large source",
            "created_at":"2026-10-01T09:00:00Z","updated_at":"2026-10-01T09:00:00Z",
            "messages":[{"id":"body","role":"user","content":"x".repeat(40_000),"created_at":"2026-10-01T09:00:00Z"}]
        })).unwrap();
        fs::write(root.path().join("source.md"), crate::conversation_format::render(&source).unwrap()).unwrap();
        let mut remaining = MAX_REFERENCE_CONTEXT_CHARS;
        let first = reference_content("conversation", "source", root.path(), &UnlockedChats::default(), &mut remaining).unwrap();
        let second = reference_content("conversation", "source", root.path(), &UnlockedChats::default(), &mut remaining).unwrap();
        assert!(first.contains("Large source"));
        assert!(second.contains("shared reference budget reached"));
        assert_eq!(first.chars().count() + second.split("\n[Reference truncated:").next().unwrap().chars().count(), MAX_REFERENCE_CONTEXT_CHARS);
        assert_eq!(remaining, 0);
    }

    #[test]
    fn tool_budget_limits_total_calls_and_result_size_not_batch_size() {
        let mut budget = ToolBudget::new(false);
        assert_eq!(budget.remaining_calls,25);
        assert!(budget.can_run());
        budget.rounds = 20;
        budget.remaining_calls = 1;
        assert!(budget.can_run());
        budget.remaining_calls=0;
        assert!(!budget.can_run());
        budget.remaining_calls=1;
        budget.remaining_chars = 0;
        assert!(!budget.can_run());
        assert_eq!(ToolBudget::new(true).remaining_chars, 120_000);
    }

    #[test]
    fn prior_textual_tool_calls_do_not_contaminate_new_prompts() {
        let root = tempfile::tempdir().unwrap();
        let conversation: Conversation = serde_json::from_value(serde_json::json!({
            "chatmark_version":1,"id":"chat","title":"Chat",
            "created_at":"2026-10-01T09:00:00Z","updated_at":"2026-10-01T09:00:00Z",
            "messages":[
                {"id":"first","role":"user","content":"List all files","created_at":"2026-10-01T09:00:00Z"},
                {"id":"pseudo","role":"assistant","content":"**Tool Call:**\n```json\n{\"tool_name\":\"list_files\",\"arguments\":{}}\n```","created_at":"2026-10-01T09:00:01Z"},
                {"id":"second","role":"user","content":"Try again","created_at":"2026-10-01T09:00:02Z"}
            ]
        })).unwrap();
        let request = chat_request(&conversation, root.path(), &UnlockedChats::default()).unwrap();
        assert_eq!(request.messages.len(), 2);
        assert!(!serde_json::to_string(&request).unwrap().contains("Tool Call"));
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

    #[tokio::test]
    async fn chatgpt_thinking_modes_are_model_specific_not_user_overrides() {
        let connection:ProviderConnection=serde_json::from_value(serde_json::json!({"id":"chatgpt","name":"Plan","kind":"chatgpt","base_url":"https://api.openai.com/v1","thinking_modes":["on","off","invalid"]})).unwrap();
        let known=resolve_thinking_capabilities(&connection,"gpt-6.1-sol").await;
        assert_eq!(known.modes,["auto","low","medium","high","xhigh","max"]);
        assert_eq!(known.status,CapabilityStatus::Verified);
        assert!(known.validate("off").is_err());
        let unknown=resolve_thinking_capabilities(&connection,"unknown-model").await;
        assert_eq!(unknown.modes,["auto"]);assert_eq!(unknown.status,CapabilityStatus::Unknown);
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

    #[tokio::test]
    #[ignore = "requires a local Ollama model"]
    async fn ollama_gpt_oss_tool_round_trip_smoke_test() {
        use tauri::Manager;
        let directory = tempfile::tempdir().unwrap();
        crate::conversations::ensure_layout(directory.path()).unwrap();
        fs::write(directory.path().join("tank.md"), "A conversation about T-34 tank design.").unwrap();
        fs::write(directory.path().join("investment.md"), "A conversation about Warren Buffett and investing.").unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(directory.path().to_path_buf()));
        let conversation = crate::conversations::create_conversation(
            crate::conversations::NewConversation {
                title: Some("Tool test".into()), parent_conversation_id: None,
                forked_from_message_id: None, default_provider: None, default_model: None,
                system_prompt: None, folder: String::new(), tags: vec![],
            }, app.state(),
        ).unwrap();
        let connection: ProviderConnection = serde_json::from_value(serde_json::json!({
            "id":"ollama", "name":"Ollama", "kind":"ollama",
            "base_url":"http://127.0.0.1:11434/v1", "models":[], "headers":{},
            "thinking_modes":["auto"], "local":true
        })).unwrap();
        let (_sender, stop) = watch::channel(false);

    let completion = stream_completion(
            &connection, &conversation,
            ChatRequest::from_messages(vec![
                ChatMessage::user("Find the conversation about Warren Buffett."),
                ChatMessage::assistant("I found a possible investment conversation."),
                ChatMessage::user("Now find the conversation about the T-34 tank and give its file name."),
            ]),
            "gpt-oss:20b",
            StreamEnvironment {
                execution: &ExecutionContext::headless(directory.path().join("runtime"), directory.path().join("cache")), event_id: "test", message_id: "test-message", stop,
                tools: Some(ToolAccess { root: directory.path(), brave_key: "", files_enabled: true, web_enabled: false }),
            }, None,
        ).await.unwrap();
        assert!(completion.content.contains("tank.md"), "{}", completion.content);
        assert!(!completion.content.contains("investment.md"), "{}", completion.content);
    }

    #[tokio::test]
    #[ignore = "requires a local Ollama model"]
    async fn ollama_gpt_oss_largest_files_smoke_test() {
        use tauri::Manager;
        let directory = tempfile::tempdir().unwrap();
        crate::conversations::ensure_layout(directory.path()).unwrap();
        fs::write(directory.path().join("largest.md"), format!("ALPHA_MARKER {}", "a".repeat(1024))).unwrap();
        fs::write(directory.path().join("second.md"), format!("BETA_MARKER {}", "b".repeat(800))).unwrap();
        fs::write(directory.path().join("small.md"), "SMALL_MARKER").unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(directory.path().to_path_buf()));
        let conversation = crate::conversations::create_conversation(
            crate::conversations::NewConversation {
                title: Some("File sizes".into()), parent_conversation_id: None,
                forked_from_message_id: None, default_provider: None, default_model: None,
                system_prompt: None, folder: String::new(), tags: vec![],
            }, app.state(),
        ).unwrap();
        let connection: ProviderConnection = serde_json::from_value(serde_json::json!({
            "id":"ollama", "name":"Ollama", "kind":"ollama",
            "base_url":"http://127.0.0.1:11434/v1", "models":[], "headers":{},
            "thinking_modes":["auto"], "local":true
        })).unwrap();
        let (_sender, stop) = watch::channel(false);

    let completion = stream_completion(
            &connection, &conversation,
            ChatRequest::from_user("List workspace files, identify the two largest by byte size, read both, and reply with only the first marker word from each file. Do not quote any other file content."),
            "gpt-oss:20b",
            StreamEnvironment {
                execution: &ExecutionContext::headless(directory.path().join("runtime"), directory.path().join("cache")), event_id: "test", message_id: "test-message", stop,
                tools: Some(ToolAccess { root: directory.path(), brave_key: "", files_enabled: true, web_enabled: false }),
            }, None,
        ).await.unwrap();
        assert!(completion.content.contains("ALPHA_MARKER"), "{}", completion.content);
        assert!(completion.content.contains("BETA_MARKER"), "{}", completion.content);
        assert!(!completion.content.contains("SMALL_MARKER"), "{}", completion.content);
    }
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

fn openai_thinking_capabilities(model: &str) -> ThinkingCapabilities {
    match openai_thinking_registry::modes(model) {
        Some(modes) => ThinkingCapabilities::known(modes.iter().map(|mode| (*mode).into())),
        None => ThinkingCapabilities::unknown(),
    }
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
        ProviderKind::Openai | ProviderKind::Chatgpt => Ok(openai_thinking_capabilities(model)),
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
