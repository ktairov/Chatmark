use futures_util::StreamExt;
use reqwest::{
    header::{HeaderMap, HeaderName, HeaderValue, AUTHORIZATION, CONTENT_TYPE},
    Client,
};
use serde::Serialize;
use serde_json::{json, Value};
use std::{
    collections::HashMap,
    path::Path,
    sync::{
        atomic::{AtomicBool, Ordering},
        Arc, Mutex,
    },
    time::Duration,
};
use tauri::{AppHandle, Emitter, State};

use crate::{
    conversations::{
        apply_compact, load_from_root, raw_for_id, save_loaded, Conversation, Message, MessageRole,
        MessageState,
    },
    crypto::UnlockedChats,
    settings::{compact_prompt, provider, ProviderConnection, ProviderKind},
    state::WorkspaceState,
};

#[derive(Default)]
pub(crate) struct GenerationState {
    running: Mutex<HashMap<String, Arc<AtomicBool>>>,
}

#[derive(Clone, Serialize)]
struct GenerationChunk {
    conversation_id: String,
    delta: String,
}

#[derive(Clone, Serialize)]
struct GenerationStatus {
    conversation_id: String,
    status: String,
}

struct StreamCheckpoint<'a> {
    root: &'a Path,
    conversation: &'a mut Conversation,
    message_index: usize,
    unlocks: &'a UnlockedChats,
    prefix: String,
}

impl StreamCheckpoint<'_> {
    fn save(&mut self, generated: &str, interrupted: bool) -> Result<(), String> {
        let message = self
            .conversation
            .messages
            .get_mut(self.message_index)
            .ok_or("Streaming response disappeared from the conversation.")?;
        message.content = format!("{}{}", self.prefix, generated);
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

fn active_messages(conversation: &Conversation) -> Vec<(String, String)> {
    conversation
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
            let role = match message.role {
                MessageRole::User => "user",
                MessageRole::System => "system",
                MessageRole::Tool => "tool",
                _ => "assistant",
            };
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
            (role.into(), content)
        })
        .collect()
}

fn openai_request(
    connection: &ProviderConnection,
    conversation: &Conversation,
    model: &str,
) -> (String, Value) {
    let mut messages: Vec<Value> = vec![];
    if conversation.context.include_system_prompt && !conversation.system_prompt.is_empty() {
        messages.push(json!({"role":"system","content":conversation.system_prompt}));
    }
    messages.extend(
        active_messages(conversation)
            .into_iter()
            .map(|(role, content)| json!({"role":role,"content":content})),
    );
    let mut body = json!({"model":model,"messages":messages,"stream":true});
    if conversation.meta.thinking_mode != "off" {
        body["reasoning_effort"] = json!(if conversation.meta.thinking_mode == "maximum" {
            "high"
        } else {
            &conversation.meta.thinking_mode
        });
    }
    (endpoint(&connection.base_url, "chat/completions"), body)
}

fn anthropic_request(
    connection: &ProviderConnection,
    conversation: &Conversation,
    model: &str,
) -> (String, Value) {
    let messages:Vec<Value>=active_messages(conversation).into_iter().map(|(role,content)|json!({"role":if role=="user"{"user"}else{"assistant"},"content":content})).collect();
    let mut body = json!({"model":model,"messages":messages,"max_tokens":8192,"stream":true});
    if conversation.context.include_system_prompt && !conversation.system_prompt.is_empty() {
        body["system"] = json!(conversation.system_prompt)
    }
    if conversation.meta.thinking_mode != "off" {
        body["thinking"] = json!({"type":"enabled","budget_tokens":match conversation.meta.thinking_mode.as_str(){"low"=>1024,"medium"=>4096,"high"=>8192,_=>16000}})
    }
    (endpoint(&connection.base_url, "messages"), body)
}

fn gemini_request(
    connection: &ProviderConnection,
    conversation: &Conversation,
    model: &str,
) -> (String, Value) {
    let contents:Vec<Value>=active_messages(conversation).into_iter().map(|(role,content)|json!({"role":if role=="user"{"user"}else{"model"},"parts":[{"text":content}]})).collect();
    let mut body = json!({"contents":contents});
    if conversation.context.include_system_prompt && !conversation.system_prompt.is_empty() {
        body["systemInstruction"] = json!({"parts":[{"text":conversation.system_prompt}]})
    }
    if conversation.meta.thinking_mode != "off" {
        body["generationConfig"] = json!({"thinkingConfig":{"thinkingBudget":match conversation.meta.thinking_mode.as_str(){"low"=>1024,"medium"=>4096,"high"=>8192,_=>16000}}})
    }
    (
        format!(
            "{}/models/{}:streamGenerateContent?alt=sse",
            connection.base_url.trim_end_matches('/'),
            model
        ),
        body,
    )
}

trait LlmProvider: Send + Sync {
    fn request(
        &self,
        connection: &ProviderConnection,
        conversation: &Conversation,
        model: &str,
    ) -> (String, Value);
    fn authenticate(
        &self,
        connection: &ProviderConnection,
        headers: &mut HeaderMap,
    ) -> Result<(), String>;
    fn parse_delta(&self, data: &str) -> Option<String>;
}
struct OpenAiCompatibleProvider;
struct AnthropicProvider;
struct GeminiProvider;
impl LlmProvider for OpenAiCompatibleProvider {
    fn request(
        &self,
        connection: &ProviderConnection,
        conversation: &Conversation,
        model: &str,
    ) -> (String, Value) {
        openai_request(connection, conversation, model)
    }
    fn authenticate(
        &self,
        connection: &ProviderConnection,
        headers: &mut HeaderMap,
    ) -> Result<(), String> {
        if !connection.api_key.is_empty() {
            headers.insert(
                AUTHORIZATION,
                HeaderValue::from_str(&format!("Bearer {}", connection.api_key))
                    .map_err(|e| e.to_string())?,
            );
        }
        Ok(())
    }
    fn parse_delta(&self, data: &str) -> Option<String> {
        delta(&ProviderKind::OpenaiCompatible, data)
    }
}
impl LlmProvider for AnthropicProvider {
    fn request(
        &self,
        connection: &ProviderConnection,
        conversation: &Conversation,
        model: &str,
    ) -> (String, Value) {
        anthropic_request(connection, conversation, model)
    }
    fn authenticate(
        &self,
        connection: &ProviderConnection,
        headers: &mut HeaderMap,
    ) -> Result<(), String> {
        headers.insert(
            "x-api-key",
            HeaderValue::from_str(&connection.api_key).map_err(|e| e.to_string())?,
        );
        headers.insert("anthropic-version", HeaderValue::from_static("2023-06-01"));
        Ok(())
    }
    fn parse_delta(&self, data: &str) -> Option<String> {
        delta(&ProviderKind::Anthropic, data)
    }
}
impl LlmProvider for GeminiProvider {
    fn request(
        &self,
        connection: &ProviderConnection,
        conversation: &Conversation,
        model: &str,
    ) -> (String, Value) {
        gemini_request(connection, conversation, model)
    }
    fn authenticate(
        &self,
        connection: &ProviderConnection,
        headers: &mut HeaderMap,
    ) -> Result<(), String> {
        headers.insert(
            "x-goog-api-key",
            HeaderValue::from_str(&connection.api_key).map_err(|e| e.to_string())?,
        );
        Ok(())
    }
    fn parse_delta(&self, data: &str) -> Option<String> {
        delta(&ProviderKind::Gemini, data)
    }
}
fn adapter(kind: &ProviderKind) -> Box<dyn LlmProvider> {
    match kind {
        ProviderKind::Anthropic => Box::new(AnthropicProvider),
        ProviderKind::Gemini => Box::new(GeminiProvider),
        _ => Box::new(OpenAiCompatibleProvider),
    }
}

fn delta(kind: &ProviderKind, data: &str) -> Option<String> {
    if data == "[DONE]" {
        return None;
    }
    let value: Value = serde_json::from_str(data).ok()?;
    match kind {
        ProviderKind::Anthropic => value
            .pointer("/delta/text")
            .and_then(Value::as_str)
            .map(str::to_string),
        ProviderKind::Gemini => value
            .pointer("/candidates/0/content/parts/0/text")
            .and_then(Value::as_str)
            .map(str::to_string),
        _ => value
            .pointer("/choices/0/delta/content")
            .and_then(Value::as_str)
            .map(str::to_string),
    }
}

async fn stream_completion(
    connection: &ProviderConnection,
    conversation: &Conversation,
    model: &str,
    app: &AppHandle,
    event_id: &str,
    stop: &AtomicBool,
    mut checkpoint: Option<StreamCheckpoint<'_>>,
) -> Result<(String, bool), String> {
    if !connection.local && connection.api_key.is_empty() {
        return Err("This provider requires an API key.".into());
    }
    let adapter = adapter(&connection.kind);
    let (url, body) = adapter.request(connection, conversation, model);
    let mut request_headers = headers(connection)?;
    adapter.authenticate(connection, &mut request_headers)?;
    let response = Client::builder()
        .timeout(Duration::from_secs(connection.timeout_seconds))
        .build()
        .map_err(|e| e.to_string())?
        .post(url)
        .headers(request_headers)
        .json(&body)
        .send()
        .await
        .map_err(|e| e.to_string())?;
    if !response.status().is_success() {
        let status = response.status();
        let message = response.text().await.unwrap_or_default();
        return Err(format!("Provider returned {status}: {message}"));
    }
    let mut stream = response.bytes_stream();
    let mut buffer = String::new();
    let mut content = String::new();
    let mut stream_failed = false;
    while let Some(chunk) = stream.next().await {
        if stop.load(Ordering::SeqCst) {
            break;
        }
        let bytes = match chunk {
            Ok(value) => value,
            Err(error) => {
                if content.is_empty() {
                    return Err(error.to_string());
                }
                stream_failed = true;
                break;
            }
        };
        buffer.push_str(&String::from_utf8_lossy(&bytes));
        while let Some(newline) = buffer.find('\n') {
            let line = buffer[..newline].trim().to_string();
            buffer.drain(..=newline);
            if let Some(data) = line.strip_prefix("data: ") {
                if let Some(text) = adapter.parse_delta(data) {
                    content.push_str(&text);
                    if let Some(value) = checkpoint.as_mut() {
                        value.save(&content, true)?
                    }
                    let _ = app.emit(
                        "generation-chunk",
                        GenerationChunk {
                            conversation_id: event_id.into(),
                            delta: text,
                        },
                    );
                }
            }
        }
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
        value.save(&content, interrupted)?
    }
    Ok((content, interrupted))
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
        }),
    )
    .await;
    generations
        .running
        .lock()
        .map_err(|_| "Generation lock is unavailable.".to_string())?
        .remove(&conversation_id);
    let (_, interrupted) = match completion {
        Ok(value) => value,
        Err(error) => {
            conversation.messages[message_index].error = Some(error.clone());
            conversation.messages[message_index].interrupted = true;
            save_loaded(&root, &conversation, &unlocks)?;
            return Err(error);
        }
    };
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
    request.messages.push(crate::conversations::Message{id:uuid::Uuid::new_v4().to_string(),role:MessageRole::User,content:"Continue the immediately preceding assistant response exactly where it stopped. Do not repeat existing text and do not add a preamble.".into(),created_at:chrono::Utc::now().to_rfc3339(),author:None,provider:None,model:None,thinking_mode:None,attachments:vec![],state:MessageState::Active,error:None,interrupted:false,input_tokens:None,output_tokens:None,cost:None,source_message_ids:vec![],compact_prompt:None,summary_edits:vec![],inconsistent:false});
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
        }),
    )
    .await;
    generations
        .running
        .lock()
        .map_err(|_| "Generation lock is unavailable.".to_string())?
        .remove(&conversation_id);
    let (_, interrupted) = completion?;
    conversation.messages[index].provider = Some(provider_id);
    conversation.messages[index].model = Some(model);
    conversation.messages[index].thinking_mode = Some(conversation.meta.thinking_mode.clone());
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
    let (summary, interrupted) = completion?;
    if interrupted {
        return Err("Compact was stopped; the original messages were not changed.".into());
    }
    let compacted = apply_compact(
        &root,
        &conversation_id,
        message_ids,
        summary,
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

#[tauri::command]
pub(crate) async fn list_provider_models(
    provider_id: String,
    app: AppHandle,
) -> Result<Vec<String>, String> {
    let connection = provider(&app, &provider_id)?;
    let mut request_headers = headers(&connection)?;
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
    let response = Client::builder()
        .timeout(Duration::from_secs(connection.timeout_seconds))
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
