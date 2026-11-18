use super::{
    checkpoint::StreamDraft,
    retry,
    stream::{CompletionResult, StreamEnvironment},
    tool_markup::{leaked_tool_markup, finish_after_markup, MarkupRecovery, RecoveryAction},
};
use crate::{chatgpt_inference, conversations::Conversation, settings::ProviderConnection};
use base64::{engine::general_purpose::STANDARD, Engine as _};
use genai::chat::{Binary, BinarySource, ChatRequest, ChatRole, ContentPart, ToolCall, ToolName};
use serde_json::{json, Value};
use std::time::{Duration, Instant};

#[cfg(test)]
#[path = "chatgpt_images_tests.rs"]
mod image_tests;

#[derive(Default)]
struct GenerationUsage {
    tokens: u64,
    elapsed: Duration,
    incomplete: bool,
    reported: bool,
}

impl GenerationUsage {
    fn record(&mut self, output: &chatgpt_inference::Output, elapsed: Duration) {
        self.elapsed += elapsed;
        self.tokens += output.output_tokens.unwrap_or(0);
        self.reported |= output.output_tokens.is_some();
        self.incomplete |= !output.completed || output.failure.is_some() || output.output_tokens.is_none();
    }

    fn tokens(&self) -> Option<u64> {
        (!self.incomplete).then_some(self.tokens)
    }

    fn speed(&self, estimated_tokens: u64) -> Option<f64> {
        Some(self.tokens().unwrap_or(estimated_tokens)).filter(|tokens| *tokens > 0).and_then(|tokens| {
            let seconds = self.elapsed.as_secs_f64();
            (seconds > 0.0).then_some(tokens as f64 / seconds)
        })
    }
}

fn input_image(binary: Binary) -> Result<Value, String> {
    let mime = binary.content_type.trim().to_ascii_lowercase();
    if !matches!(mime.as_str(), "image/png" | "image/jpeg" | "image/webp" | "image/gif") {
        return Err("ChatGPT Plan image attachments must be PNG, JPEG, WebP or GIF. Use file-reading tools for other documents.".into());
    }
    let BinarySource::Base64(data) = binary.source else {
        return Err("ChatGPT Plan images must be attached as local copies, not remote image URLs.".into());
    };
    const MAX_BYTES: usize = 10_000_000;
    if data.len() > MAX_BYTES.div_ceil(3) * 4 {
        return Err("Image exceeds the 10 MB limit.".into());
    }
    let bytes = STANDARD.decode(data.as_bytes()).map_err(|_| "Image contains invalid base64 data.")?;
    if bytes.is_empty() { return Err("Image is empty.".into()); }
    if bytes.len() > MAX_BYTES { return Err("Image exceeds the 10 MB limit.".into()); }
    Ok(json!({"type":"input_image","image_url":format!("data:{mime};base64,{data}"),"detail":"auto"}))
}

// Build from an allowlist rather than forwarding API-key adapter parameters.
// In particular, system items, temperature, max_output_tokens and persistent
// response IDs are not accepted by the ChatGPT plan HTTP route.
fn request_body(request: &ChatRequest, model: &str, thinking: &str) -> Result<Value, String> {
    if model.trim().is_empty() {
        return Err("Choose a ChatGPT model first.".into());
    }
    let thinking = if thinking.is_empty() {
        "auto"
    } else {
        thinking
    };
    super::openai_thinking_capabilities(model).validate(thinking)?;
    let mut input = Vec::new();
    for message in &request.messages {
        let role = match message.role {
            ChatRole::System => "developer",
            ChatRole::User => "user",
            ChatRole::Assistant => "assistant",
            ChatRole::Tool => return Err("ChatGPT Plan tool history is not supported yet.".into()),
        };
        let mut content = Vec::new();
        let mut has_images = false;
        for part in message.content.clone().into_parts() {
            match part {
                ContentPart::Text(value) => content.push(json!({"type":"input_text","text":value})),
                ContentPart::ReasoningContent(_) | ContentPart::ThoughtSignature(_) => {},
                ContentPart::Binary(binary) => {
                    if role != "user" { return Err("ChatGPT Plan image attachments are only supported in user messages.".into()); }
                    content.push(input_image(binary)?);
                    has_images = true;
                }
                _ => return Err("ChatGPT Plan tool content is not supported yet. Choose another provider for this conversation.".into()),
            }
        }
        if has_images {
            input.push(json!({"role":role,"content":content}));
        } else {
            let text = content.iter().filter_map(|part| part["text"].as_str()).collect::<Vec<_>>().join("\n");
            if !text.is_empty() { input.push(json!({"role":role,"content":text})); }
        }
    }
    let mut body = json!({"model":model,"input":input,"store":false,"stream":true});
    if thinking != "auto" {
        body["reasoning"] = json!({"effort":if thinking=="off"{"none"}else{thinking}});
    }
    if let Some(system) = &request.system {
        body["instructions"] = system.clone().into();
    }
    if let Some(tools) = request.tools.as_ref().filter(|tools| !tools.is_empty()) {
        let tools=tools.iter().map(|tool| {
            if !matches!(tool.name,ToolName::Custom(_))||tool.custom_format.is_some() {return Err("Only local JSON-schema function tools are supported by this connection.".to_string());}
            Ok(json!({"type":"function","name":tool.name.as_str(),"description":tool.description,"parameters":tool.schema.clone().unwrap_or_else(||json!({"type":"object","properties":{}})),"strict":false}))
        }).collect::<Result<Vec<_>,String>>()?;
        body["tools"] = json!([{"type":"namespace","name":"chatmark","description":"Local Chatmark workspace, skills, memory, Python, date and web tools.","tools":tools}]);
    }
    Ok(body)
}

fn tool_calls(output: &chatgpt_inference::Output) -> Result<Vec<ToolCall>, String> {
    if !output.completed || output.failure.is_some() {
        return Err("Incomplete ChatGPT output cannot execute tools.".into());
    }
    let mut seen = std::collections::HashSet::new();
    let mut calls = Vec::new();
    for item in &output.items {
        let kind = item["type"]
            .as_str()
            .ok_or("ChatGPT output item has no type.")?;
        if kind != "function_call" {
            if !matches!(kind, "message" | "reasoning") {
                return Err(format!("Unsupported ChatGPT output item: {kind}."));
            }
            continue;
        }
        let id = item["call_id"]
            .as_str()
            .filter(|id| !id.is_empty())
            .ok_or("ChatGPT tool call has no call ID.")?;
        if !seen.insert(id) {
            return Err("ChatGPT repeated a call ID in the same response.".into());
        }
        if item["namespace"]
            .as_str()
            .is_some_and(|namespace| namespace != "chatmark" && !namespace.is_empty())
        {
            return Err("ChatGPT requested an unknown tool namespace.".into());
        }
        let name = item["name"]
            .as_str()
            .filter(|name| !name.is_empty())
            .ok_or("ChatGPT tool call has no name.")?;
        let name = name.strip_prefix("chatmark.").unwrap_or(name);
        if name.contains('.') {
            return Err("ChatGPT requested an unknown tool namespace.".into());
        }
        let args = item["arguments"]
            .as_str()
            .ok_or("ChatGPT tool arguments must be JSON text.")?;
        let args: Value =
            serde_json::from_str(args).map_err(|_| "ChatGPT tool arguments are not valid JSON.")?;
        if !args.is_object() {
            return Err("ChatGPT tool arguments must be a JSON object.".into());
        }
        calls.push(ToolCall {
            call_id: id.into(),
            fn_name: name.into(),
            fn_arguments: args,
            thought_signatures: None,
        });
    }
    if calls.len() > 100 {
        return Err("ChatGPT requested an excessively large tool batch.".into());
    }
    Ok(calls)
}

async fn request_turn(
    connection: &ProviderConnection,
    execution: &crate::execution::ExecutionContext,
    body: &Value,
    stop: &mut tokio::sync::watch::Receiver<bool>,
    emit: impl FnMut(&str, &str) -> Result<(), String>,
) -> chatgpt_inference::Output {
    let timeout = Duration::from_secs(connection.timeout_seconds);
    #[cfg(test)]
    if let Some((api, token)) = &execution.chatgpt_test_transport {
        return chatgpt_inference::run_mock(api, token, body, timeout, stop, emit).await;
    }
    let result = async {
        let directory = execution
            .chatgpt_auth_folder
            .as_deref()
            .ok_or("ChatGPT credential folder is unavailable.")?;
        crate::chatgpt_auth::access_token(directory, &connection.id).await
    };
    let token = tokio::select! {token=result=>match token {Ok(token)=>token,Err(error)=>{let mut output=chatgpt_inference::Output::default();output.failure=Some(chatgpt_inference::Failure::local(error));return output;}},_ = stop.changed()=>return chatgpt_inference::Output::default()};
    chatgpt_inference::run(&token, body, timeout, stop, emit).await
}

pub(super) async fn stream_completion(
    connection: &ProviderConnection,
    conversation: &Conversation,
    mut request: ChatRequest,
    model: &str,
    environment: StreamEnvironment<'_>,
    mut draft: Option<StreamDraft<'_>>,
) -> Result<CompletionResult, String> {
    let StreamEnvironment {
        execution,
        event_id,
        mut stop,
        tools: tool_access,
        message_id,
    } = environment;
    if let Some(access) = &tool_access {
        request = super::request::prepare_tool_request(request, conversation, access)?;
    }
    let mut wire_input = request_body(&request, model, &conversation.meta.thinking_mode)?["input"]
        .as_array()
        .cloned()
        .unwrap_or_default();
    let mut budget = super::tool_session::ToolBudget::new(
        tool_access
            .as_ref()
            .is_some_and(|access| access.web_enabled),
    );
    let mut completed_calls = std::collections::HashSet::new();
    let mut recovered = false;
    let mut final_answer_only = false;
    let mut final_answer_retry_used = false;
    let mut plan_retry = false;
    let mut finished = false;
    let mut content = String::new();
    let mut reasoning = String::new();
    let mut attempts = 0;
    let mut markup_recovery = MarkupRecovery::default();
    let mut finalization_backup = None;
    let mut failure = None;
    let mut input_tokens = None;
    let mut usage = GenerationUsage::default();
    for _ in 0..(super::tool_session::MAX_TOOL_CALLS * 3 + 10) {
        if *stop.borrow() {
            break;
        }
        let mut body = request_body(
            &ChatRequest {
                messages: vec![],
                ..request.clone()
            },
            model,
            &conversation.meta.thinking_mode,
        )?;
        body["input"] = json!(wire_input);
        let round_start = content.len();
        // Include hidden reasoning and argument generation, but exclude tool
        // execution and retry backoff between model requests.
        let request_started = Instant::now();
        let output = request_turn(connection, execution, &body, &mut stop, |kind, text| {
            if kind == "status" {
                execution.emit("generation-chunk", json!({"conversation_id":event_id,"kind":"status","delta":text}));
                return Ok(());
            }
            if kind == "content" {
                content.push_str(text);
            } else {
                reasoning.push_str(text);
            }
            if let Some(draft) = draft.as_mut() {
                draft.update(&content, &reasoning, true)?;
            }
            execution.emit(
                "generation-chunk",
                json!({"conversation_id":event_id,"kind":kind,"delta":text}),
            );
            Ok(())
        })
        .await;
        usage.record(&output, request_started.elapsed());
        if let Some(tokens)=output.input_tokens {input_tokens=Some(input_tokens.unwrap_or(0)+tokens);}
        execution.emit("generation-chunk", json!({"conversation_id":event_id,"kind":"status","delta":""}));
        if *stop.borrow() {
            break;
        }
        if let Some(offset) = leaked_tool_markup(&content[round_start..]) {
            content.truncate(round_start + offset);
            if let Some(draft) = draft.as_mut() {
                draft.update(&content, &reasoning, true)?;
            }
            execution.emit(
                "generation-chunk",
                json!({"conversation_id":event_id,"kind":"content-reset","delta":content}),
            );
            if let Some(error) = output.failure.as_ref() {
                // A format correction must not turn a quota/permission failure
                // into an additional inference request.
                failure = Some(error.message.clone());
                break;
            }
            match if final_answer_retry_used { RecoveryAction::Fail } else { markup_recovery.next(budget.rounds, final_answer_only) } {
                RecoveryAction::Correct(_) => {},
                RecoveryAction::Finish => {
                    finish_after_markup(&mut request);
                    final_answer_only = true;
                    recovered = true;
                    finalization_backup = Some(content.clone());
                    content.clear();
                    if let Some(draft) = draft.as_mut() { draft.update(&content, &reasoning, true)?; }
                    execution.emit("generation-chunk", json!({"conversation_id":event_id,"kind":"content-reset","delta":""}));
                    execution.emit("generation-chunk", json!({"conversation_id":event_id,"kind":"status","delta":"Finishing answer from collected results"}));
                    continue;
                }
                RecoveryAction::Fail => {
                    failure = Some("ChatGPT returned tool protocol markup after formatting recovery. The partial answer was saved.".into());
                    break;
                }
            }
            recovered = true;
            let system = request.system.take().unwrap_or_default();
            request.system = Some(format!("{system}\nYour previous response contained tool protocol instead of an answer. This is the only format-correction retry before another completed tool round: use a real offered function call if available, otherwise return a normal final answer or explain what is missing. Earlier completed tool results remain valid: never repeat a successful write or article creation. Never print raw tool protocol or just promise to fetch information."));
            content.truncate(round_start);
            if let Some(draft) = draft.as_mut() {
                draft.update(&content, &reasoning, true)?;
            }
            execution.emit(
                "generation-chunk",
                json!({"conversation_id":event_id,"kind":"content-reset","delta":content}),
            );
            continue;
        }
        if output.incomplete_reason.as_deref() == Some("max_output_tokens")
            && budget.rounds > 0 && content[round_start..].trim().is_empty()
            && !*stop.borrow() && !final_answer_retry_used && !markup_recovery.attempted() {
            final_answer_retry_used = true;
            final_answer_only = true;
            super::tool_session::retry_final_answer(&mut request);
            execution.emit("generation-chunk", json!({"conversation_id":event_id,"kind":"status","delta":"Writing final report after output token limit · retry 1/1"}));
            continue;
        }
        if let Some(error) = output.failure {
            if error.retryable
                && attempts < retry::MAX_RETRIES
                && !error
                    .after
                    .is_some_and(|after| after > Duration::from_secs(300))
            {
                attempts += 1;
                let delay = retry::delay(attempts, error.after);
                execution.emit("generation-chunk",json!({"conversation_id":event_id,"kind":"status","delta":format!("Restoring connection · {attempts}/{} · retrying in {}s",retry::MAX_RETRIES,delay.as_secs())}));
                if !retry::wait(&mut stop, delay).await {
                    break;
                }
                retry::continue_partial(&mut request, &content[round_start..]);
                if !content[round_start..].is_empty() {
                    wire_input.push(json!({"role":"assistant","content":&content[round_start..]}));
                    wire_input.push(json!({"role":"user","content":"Continue the interrupted answer without repeating it. Already completed tool results remain valid; never repeat a completed mutation."}));
                }
                recovered = true;
                execution.emit(
                    "generation-chunk",
                    json!({"conversation_id":event_id,"kind":"status","delta":""}),
                );
                continue;
            }
            failure = Some(error.message);
            break;
        }
        if !output.completed {
            failure = Some("ChatGPT stream ended without response.completed.".into());
            break;
        }
        let calls = match tool_calls(&output) {
            Ok(calls) => calls,
            Err(error) => {
                failure = Some(error);
                break;
            }
        };
        if !calls.is_empty() {
            let Some(access) = &tool_access else {
                failure = Some(
                    "ChatGPT requested a tool while Tools are off. No tool was executed.".into(),
                );
                break;
            };
            if final_answer_only {
                failure = Some(
                    "ChatGPT requested another tool after the tool budget was exhausted.".into(),
                );
                break;
            }
            if calls.iter().any(|call| {
                !request.tools.as_ref().is_some_and(|tools| {
                    tools.iter().any(|tool| tool.name.as_str() == call.fn_name)
                })
            }) {
                failure=Some("ChatGPT requested a tool that was not offered. No tool in this batch was executed.".into());
                break;
            }
            if calls.iter().any(|call| {
                completed_calls.contains(&call.call_id)
                    || (recovered && retry::repeats_completed_action(&request, call))
            }) {
                failure = Some(
                    "ChatGPT repeated an already completed tool action. It was not executed again."
                        .into(),
                );
                break;
            }
            completed_calls.extend(calls.iter().map(|call| call.call_id.clone()));
            wire_input.extend(output.items);
            let start = request.messages.len();
            match super::tool_session::execute_tool_round(
                &mut request,
                calls,
                None,
                &mut budget,
                crate::providers::tool_session::ToolRoundEnvironment {
                    access,
                    conversation,
                    execution,
                    event_id,
                    message_id,
                    stop: &mut stop,
                },
            )
            .await
            {
                Ok(allowed) => final_answer_only = !allowed,
                Err(error) => {
                    if !*stop.borrow() {
                        failure = Some(error);
                    }
                    break;
                }
            }
            for message in &request.messages[start..] {
                for part in message.content.clone().into_parts() {
                    if let ContentPart::ToolResponse(response) = part {
                        wire_input.push(json!({"type":"function_call_output","call_id":response.call_id,"output":response.content}));
                    }
                }
            }
            plan_retry = false;
            continue;
        }
        if tool_access.is_some()
            && !final_answer_only
            && (content[round_start..].trim().is_empty()
                || super::tool_session::unfinished_tool_plan(&content[round_start..]))
        {
            if plan_retry {
                let reason = if !content[round_start..].trim().is_empty() { "an unfinished plan" }
                    else if !output.reasoning.trim().is_empty() || output.items.iter().any(|item| item["type"] == "reasoning") { "reasoning without an answer" }
                    else { "an empty answer" };
                failure = Some(format!("ChatGPT did not call a tool or provide a final answer after a correction: {reason}. Completed tool calls: {}. Check the run's saved progress for details.", completed_calls.len()));
                break;
            }
            plan_retry = true;
            recovered = true;
            wire_input.extend(output.items);
            request.system.get_or_insert_with(String::new).push_str("\nYour last response only described work or had no visible answer. Call a real offered function now, or provide the final answer based on known results. Do not repeat a plan.");
            content.truncate(round_start);
            if let Some(draft) = draft.as_mut() {
                draft.update(&content, &reasoning, true)?;
            }
            execution.emit(
                "generation-chunk",
                json!({"conversation_id":event_id,"kind":"content-reset","delta":content}),
            );
            continue;
        }
        let unfinished_final = content[round_start..].trim().is_empty()
            || super::tool_session::unfinished_tool_plan(&content[round_start..]);
        if final_answer_only && unfinished_final && !final_answer_retry_used && !markup_recovery.attempted() {
            final_answer_retry_used = true;
            super::tool_session::retry_final_answer(&mut request);
            content.truncate(round_start);
            if let Some(draft) = draft.as_mut() { draft.update(&content, &reasoning, true)?; }
            execution.emit("generation-chunk", json!({"conversation_id":event_id,"kind":"content-reset","delta":content}));
            execution.emit("generation-chunk", json!({"conversation_id":event_id,"kind":"status","delta":"Writing final report from collected results · retry 1/1"}));
            continue;
        }
        if content[round_start..].trim().is_empty() || (final_answer_only && unfinished_final) {
            failure = Some("ChatGPT completed without a final text answer.".into());
            break;
        }
        if markup_recovery.attempted() && super::tool_session::unfinished_tool_plan(&content[round_start..]) {
            failure =
                Some("ChatGPT did not provide a final answer after the format correction.".into());
        }
        finished = true;
        break;
    }
    execution.emit(
        "generation-chunk",
        json!({"conversation_id":event_id,"kind":"status","delta":""}),
    );
    if !finished && failure.is_none() && !*stop.borrow() {
        failure = Some("ChatGPT exceeded the tool continuation limit.".into());
    }
    let interrupted = *stop.borrow() || failure.is_some();
    if interrupted && content.trim().is_empty() {
        if let Some(partial) = finalization_backup {
            content = partial;
            execution.emit("generation-chunk", json!({"conversation_id":event_id,"kind":"content-reset","delta":content}));
        }
    }
    if content.trim().is_empty() && !interrupted {
        failure=Some("ChatGPT completed without a final text answer.".into());
    }
    let interrupted=interrupted || failure.is_some();
    if let Some(draft) = draft.as_mut() {
        draft.update(&content, &reasoning, interrupted)?;
    }
    // Prefer complete provider usage; otherwise estimate from visible output.
    let measured = usage.tokens().or_else(|| (interrupted && usage.reported).then_some(usage.tokens)).unwrap_or_else(|| {
        ((content.chars().count() + reasoning.chars().count()) as u64).div_ceil(4)
    });
    let speed = usage.speed(measured);
    Ok(CompletionResult {
        content,
        reasoning,
        interrupted,
        failure,
        input_tokens,
        output_tokens: if interrupted {usage.reported.then_some(usage.tokens)} else {Some(measured)},
        tokens_per_second: speed,
        cost: None,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{execution::ExecutionContext, tools::ToolAccess};
    use genai::chat::ChatMessage;
    use std::sync::{Arc, Mutex};

    #[test]
    fn generation_rate_uses_all_model_rounds_including_hidden_output() {
        let mut usage = GenerationUsage::default();
        let mut tool_round = chatgpt_inference::Output::default();
        tool_round.completed = true;
        tool_round.output_tokens = Some(300);
        let mut answer_round = chatgpt_inference::Output::default();
        answer_round.completed = true;
        answer_round.text = "Done.".into();
        answer_round.output_tokens = Some(100);
        // Only model request durations are recorded; tool work and retry waits
        // between these requests must not dilute the rate.
        usage.record(&tool_round, Duration::from_secs(6));
        usage.record(&answer_round, Duration::from_secs(2));
        assert_eq!(usage.tokens(), Some(400));
        assert_eq!(usage.speed(1), Some(50.0));
    }

    #[test]
    fn generation_rate_falls_back_to_estimated_tokens_when_usage_is_incomplete() {
        let mut missing = chatgpt_inference::Output::default();
        missing.completed = true;
        let mut interrupted = chatgpt_inference::Output::default();
        interrupted.output_tokens = Some(50);
        for output in [missing, interrupted] {
            let mut usage = GenerationUsage::default();
            usage.record(&output, Duration::from_secs(1));
            let mut recovered = chatgpt_inference::Output::default();
            recovered.completed = true;
            recovered.output_tokens = Some(100);
            usage.record(&recovered, Duration::from_secs(2));
            assert_eq!(usage.tokens(), None);
            assert_eq!(usage.speed(60), Some(20.0));
        }
        assert_eq!(GenerationUsage::default().speed(60), None);
    }

    fn event(value: Value) -> String {
        format!("data: {value}\n\n")
    }
    fn response(text: &str, items: Vec<Value>) -> String {
        format!(
            "{}{}",
            event(json!({"type":"response.output_text.delta","delta":text})),
            event(
                json!({"type":"response.completed","response":{"status":"completed","output":items}})
            )
        )
    }
    fn call(id: &str, name: &str, args: Value) -> Value {
        json!({"type":"function_call","id":format!("fc_{id}"),"call_id":id,"namespace":"chatmark","name":name,"arguments":args.to_string()})
    }
    fn server(responses: Vec<String>) -> (String, Arc<Mutex<Vec<Value>>>, std::thread::JoinHandle<()>) {
        use crate::test_support::{serve, Response};
        let requests = Arc::new(Mutex::new(vec![]));
        let captured = requests.clone();
        let (url, worker) = serve(responses.into_iter().map(Response::sse).collect(), move |request| {
            assert_eq!(request.header("authorization"), Some("Bearer mock-token"));
            captured.lock().unwrap().push(request.json());
        });
        (url, requests, worker)
    }
    fn conversation() -> Conversation {
        serde_json::from_value(json!({"chatmark_version":1,"id":"chat","title":"Tools test","created_at":"2026-10-23T00:00:00Z","updated_at":"2026-10-23T00:00:00Z"})).unwrap()
    }
    fn connection() -> ProviderConnection {
        serde_json::from_value(json!({"id":"mock","name":"Mock","kind":"chatgpt","base_url":"https://api.openai.com/v1","timeout_seconds":5})).unwrap()
    }
    async fn run_mock(
        responses: Vec<String>,
        tools: bool,
    ) -> (Result<CompletionResult, String>, Vec<Value>, Vec<Value>) {
        run_mock_with_thinking(responses, tools, "mock-model", "auto").await
    }
    async fn run_mock_with_thinking(
        responses: Vec<String>,
        tools: bool,
        model: &str,
        thinking: &str,
    ) -> (Result<CompletionResult, String>, Vec<Value>, Vec<Value>) {
        run_mock_request(responses, tools, model, thinking, ChatRequest::from_user("Check the workspace")).await
    }
    async fn run_mock_request(
        responses: Vec<String>, tools: bool, model: &str, thinking: &str, request: ChatRequest,
    ) -> (Result<CompletionResult, String>, Vec<Value>, Vec<Value>) {
        let (url, requests, worker) = server(responses);
        let directory = tempfile::tempdir().unwrap();
        crate::conversations::ensure_layout(directory.path()).unwrap();
        let activities = Arc::new(Mutex::new(vec![]));
        let captured = activities.clone();
        let mut execution = ExecutionContext::headless_with_events(
            directory.path().into(),
            directory.path().into(),
            move |name, payload| {
                if name == "tool-activity" {
                    captured.lock().unwrap().push(payload);
                }
            },
        );
        execution.chatgpt_test_transport = Some((url, "mock-token".into()));
        let (_sender, stop) = tokio::sync::watch::channel(false);
        let mut chat = conversation();
        chat.meta.thinking_mode = thinking.into();
        let result = stream_completion(
            &connection(),
            &chat,
            request,
            model,
            StreamEnvironment {
                execution: &execution,
                event_id: "chat",
                message_id: "reply",
                stop,
                tools: tools.then_some(ToolAccess {
                    root: directory.path(),
                    brave_key: "",
                    files_enabled: true,
                    web_enabled: false,
                }),
            },
            None,
        )
        .await;
        worker.join().unwrap();
        let requests = requests.lock().unwrap().clone();
        let activities = activities.lock().unwrap().clone();
        (result, requests, activities)
    }
    #[tokio::test]
    async fn streamed_article_arguments_finish_with_one_saved_document_and_a_final_answer() {
        let args = json!({"title":"Research article","content":"# Research article\n\nDetailed evidence. ".repeat(100),"folder":"Articles"});
        let first = format!("{}{}{}{}",
            event(json!({"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","name":"create_article","call_id":"article"}})),
            event(json!({"type":"response.function_call_arguments.delta","output_index":0,"delta":args.to_string()})),
            event(json!({"type":"response.output_item.done","output_index":0,"item":call("article","create_article",args)})),
            event(json!({"type":"response.completed","response":{"status":"completed","output":[]}})));
        let (result,requests,activities) = run_mock(vec![first,response("The article is ready.",vec![])],true).await;
        let result = result.unwrap();assert_eq!(result.content,"The article is ready.");
        assert!(result.tokens_per_second.is_some_and(|speed| speed.is_finite() && speed > 0.0));
        assert!(result.reasoning.is_empty());assert!(!result.interrupted);assert!(result.failure.is_none());
        assert_eq!(requests.len(),2);
        let saved:Value = serde_json::from_str(requests[1]["input"].as_array().unwrap().iter().find(|item|item["type"]=="function_call_output").unwrap()["output"].as_str().unwrap()).unwrap();
        assert_eq!(saved["created"],true);assert!(saved["path"].as_str().unwrap().starts_with("Articles/"));
        assert_eq!(activities.iter().filter(|item|item["name"]=="create_article"&&item["status"]=="completed").count(),1);
    }

    #[tokio::test]
    async fn preserves_generation_speed_when_a_tool_round_omits_usage() {
        let text = "The workspace check is complete.";
        let final_response = format!("{}{}",
            event(json!({"type":"response.output_text.delta","delta":text})),
            event(json!({"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":100,"output_tokens":40}}})));
        let (result, requests, activities) = run_mock(vec![
            response("", vec![call("clock", "get_current_datetime", json!({}))]),
            final_response,
        ], true).await;
        let result = result.unwrap();
        assert_eq!(result.content, text);
        assert!(result.failure.is_none());
        assert!(!result.interrupted);
        assert!(result.tokens_per_second.is_some_and(|speed| speed.is_finite() && speed > 0.0));
        // The missing first-round usage prevents treating the final round as a complete total.
        assert_eq!(result.output_tokens, Some((text.chars().count() as u64).div_ceil(4)));
        assert_eq!(requests.len(), 2);
        assert_eq!(activities.iter().filter(|item| item["status"] == "completed").count(), 1);
    }

    #[tokio::test]
    async fn executes_sequential_native_calls_and_replays_results_and_encrypted_reasoning() {
        let reasoning = json!({"type":"reasoning","id":"rs_test","encrypted_content":"opaque-test-reasoning","summary":[]});
        let first = call("clock", "get_current_datetime", json!({}));
        let (result, requests, activities) = run_mock(
            vec![
                response("", vec![reasoning.clone(), first.clone()]),
                response("", vec![call("files", "list_files", json!({}))]),
                response("Workspace checked.", vec![]),
            ],
            true,
        )
        .await;
        assert_eq!(result.unwrap().content, "Workspace checked.");
        assert_eq!(requests.len(), 3);
        assert_eq!(requests[0]["tools"][0]["type"], "namespace");
        let input = requests[1]["input"].as_array().unwrap();
        assert!(input.contains(&reasoning));
        assert!(input.contains(&first));
        assert!(input
            .iter()
            .any(|item| item["type"] == "function_call_output"
                && item["call_id"] == "clock"
                && !item["output"].as_str().unwrap().is_empty()));
        assert!(requests[2]["input"]
            .as_array()
            .unwrap()
            .iter()
            .any(|item| item["call_id"] == "files" && item["type"] == "function_call_output"));
        assert_eq!(
            activities
                .iter()
                .filter(|item| item["status"] == "completed")
                .count(),
            2
        );
    }
    #[tokio::test]
    async fn executes_finalized_stream_calls_when_terminal_output_is_empty_without_duplicates() {
        let reasoning = json!({"type":"reasoning","id":"rs_test","encrypted_content":"final-reasoning","summary":[]});
        let clock = call("clock", "get_current_datetime", json!({}));
        for terminal in [vec![], vec![reasoning.clone(), clock.clone()]] {
            let first = format!(
                "{}{}{}",
                event(
                    json!({"type":"response.output_item.done","output_index":0,"item":reasoning})
                ),
                event(json!({"type":"response.output_item.done","output_index":1,"item":clock})),
                response("", terminal)
            );
            let (result, requests, activities) = run_mock(
                vec![first, response("The clock was checked.", vec![])],
                true,
            )
            .await;
            assert!(result.as_ref().unwrap().failure.is_none());
            assert_eq!(result.unwrap().content, "The clock was checked.");
            assert_eq!(requests.len(), 2);
            let input = requests[1]["input"].as_array().unwrap();
            assert_eq!(
                input
                    .iter()
                    .filter(|item| item["type"] == "function_call")
                    .count(),
                1
            );
            assert_eq!(
                input
                    .iter()
                    .filter(
                        |item| item["type"] == "function_call_output" && item["call_id"] == "clock"
                    )
                    .count(),
                1
            );
            assert!(input.contains(&reasoning));
            assert_eq!(
                activities
                    .iter()
                    .filter(|item| item["status"] == "completed")
                    .count(),
                1
            );
        }
    }

    #[tokio::test]
    async fn reasoning_only_turn_gets_one_correction_then_executes_a_real_call() {
        let reasoning = json!({"type":"reasoning","id":"rs_plan","encrypted_content":"opaque-plan","summary":[]});
        let (result, requests, activities) = run_mock(
            vec![
                response("", vec![reasoning.clone()]),
                response("", vec![call("clock", "get_current_datetime", json!({}))]),
                response("The current date was checked.", vec![]),
            ],
            true,
        )
        .await;
        assert!(result.unwrap().failure.is_none());
        assert_eq!(requests.len(), 3);
        assert!(requests[1]["instructions"]
            .as_str()
            .unwrap()
            .contains("Call a real offered function now"));
        assert!(requests[1]["input"]
            .as_array()
            .unwrap()
            .contains(&reasoning));
        assert_eq!(
            activities
                .iter()
                .filter(|item| item["status"] == "completed")
                .count(),
            1
        );
    }

    #[tokio::test]
    async fn repeated_empty_turns_fail_after_one_correction_without_running_any_tool() {
        let (result, requests, activities) =
            run_mock(vec![response("", vec![]), response("", vec![])], true).await;
        assert!(result.unwrap().failure.unwrap().contains("after a correction"));
        assert_eq!(requests.len(), 2);
        assert!(activities.is_empty());
        let (result, requests, activities) = run_mock(vec![response("", vec![])], false).await;
        assert!(result
            .unwrap().failure.unwrap()
            .contains("without a final text answer"));
        assert_eq!(requests.len(), 1);
        assert!(activities.is_empty());
    }

    #[tokio::test]
    async fn correction_after_an_empty_turn_does_not_repeat_a_completed_write() {
        let args = json!({"path":"outputs/note.txt","content":"Saved once"});
        let (result, requests, activities) = run_mock(
            vec![
                response("", vec![call("write", "write_file", args.clone())]),
                response("", vec![]),
                response("", vec![call("repeat", "write_file", args)]),
            ],
            true,
        )
        .await;
        assert!(result.unwrap().failure.unwrap().contains("already completed"));
        assert_eq!(requests.len(), 3);
        assert_eq!(
            activities
                .iter()
                .filter(|item| item["status"] == "completed")
                .count(),
            1
        );
    }

    #[tokio::test]
    async fn incomplete_stream_items_never_execute_as_a_fallback() {
        let first = format!(
            "{}{}{}",
            event(
                json!({"type":"response.output_item.added","output_index":0,"item":call("write","write_file",json!({"path":"outputs/note.txt","content":"Never write"}))})
            ),
            event(
                json!({"type":"response.function_call_arguments.done","output_index":0,"item_id":"fc_write","arguments":"{}"})
            ),
            response("", vec![])
        );
        let (result, requests, activities) =
            run_mock(vec![first, response("No file was written.", vec![])], true).await;
        assert_eq!(result.unwrap().content, "No file was written.");
        assert_eq!(requests.len(), 2);
        assert!(activities.is_empty());
        assert!(!requests[1]["input"]
            .as_array()
            .unwrap()
            .iter()
            .any(|item| item["type"] == "function_call"));
    }

    #[tokio::test]
    async fn budget_exhaustion_requests_a_final_answer_without_tools() {
        let calls = (0..26)
            .map(|id| call(&id.to_string(), "get_current_datetime", json!({})))
            .collect();
        let (result, requests, activities) = run_mock(
            vec![
                response("", calls),
                response("Checked the available results.", vec![]),
            ],
            true,
        )
        .await;
        assert!(result.unwrap().failure.is_none());
        assert!(requests[1].get("tools").is_none());
        assert_eq!(
            activities
                .iter()
                .filter(|item| item["status"] == "completed")
                .count(),
            25
        );
        assert_eq!(
            requests[1]["input"]
                .as_array()
                .unwrap()
                .iter()
                .filter(|item| item["type"] == "function_call_output")
                .count(),
            26
        );
    }
    #[tokio::test]
    async fn disabled_unknown_and_invalid_calls_never_execute() {
        for (tools, item) in [
            (false, call("one", "get_current_datetime", json!({}))),
            (true, call("one", "unknown", json!({}))),
            (
                true,
                json!({"type":"function_call","call_id":"bad","name":"write_file","arguments":"not-json"}),
            ),
        ] {
            let (result, _, activities) =
                run_mock(vec![response("Partial answer.", vec![item])], tools).await;
            let result = result.unwrap();
            assert!(result.failure.is_some());
            assert!(result.interrupted);
            assert!(activities.is_empty());
        }
    }
    #[tokio::test]
    async fn failed_stream_with_a_call_never_executes_it() {
        let body = format!(
            "{}{}{}",
            event(json!({"type":"response.output_text.delta","delta":"Partial answer."})),
            event(
                json!({"type":"response.output_item.done","output_index":0,"item":call("one","get_current_datetime",json!({}))})
            ),
            event(
                json!({"type":"response.failed","response":{"error":{"code":"invalid_request_error","message":"Rejected"}}})
            )
        );
        let (result, _, activities) = run_mock(vec![body], true).await;
        assert!(result.unwrap().failure.is_some());
        assert!(activities.is_empty());
    }
    #[tokio::test]
    async fn markup_correction_does_not_repeat_completed_mutations() {
        let args = json!({"path":"outputs/note.txt","content":"Saved once"});
        let (result, requests, activities) = run_mock(
            vec![
                response("", vec![call("write", "write_file", args.clone())]),
                response("Partial. <|DSML|tool_calls>", vec![]),
                response("", vec![call("repeat", "write_file", args)]),
            ],
            true,
        )
        .await;
        assert!(result.unwrap().failure.unwrap().contains("already completed"));
        assert_eq!(requests.len(), 3);
        assert_eq!(
            activities
                .iter()
                .filter(|item| item["status"] == "completed")
                .count(),
            1
        );
    }
    #[tokio::test]
    async fn failed_inference_preserves_usage_from_incomplete_terminal_events() {
        let incomplete=event(json!({"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":17,"output_tokens":4}}}));
        let (result,requests,activities)=run_mock(vec![incomplete],false).await;
        let result=result.unwrap();assert!(result.failure.as_deref().unwrap().contains("max_output_tokens"));
        assert_eq!(result.input_tokens,Some(17));assert_eq!(result.output_tokens,Some(4));assert!(result.cost.is_none());
        assert_eq!(requests.len(),1);assert!(activities.is_empty());
    }

    #[tokio::test]
    async fn token_limited_reasoning_after_tools_retries_only_the_final_report() {
        let incomplete = event(json!({"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"}}}));
        for succeeds in [true, false] {
            let final_response = if succeeds {response("Report from the collected evidence.",vec![])} else {incomplete.clone()};
            let (result,requests,activities) = run_mock(vec![
                response("",vec![call("clock","get_current_datetime",json!({}))]),
                incomplete.clone(),final_response,
            ],true).await;
            if succeeds {assert!(result.unwrap().failure.is_none());}
            else {assert!(result.unwrap().failure.unwrap().contains("max_output_tokens"));}
            assert_eq!(requests.len(),3);
            assert!(requests[2].get("tools").is_none());
            assert_eq!(activities.iter().filter(|item|item["status"]=="completed").count(),1);
        }
    }

    #[tokio::test]
    async fn exhausted_budget_retries_reasoning_only_report_once() {
        for succeeds in [true, false] {
            let reasoning = json!({"type":"reasoning","id":"rs_final","encrypted_content":"opaque","summary":[]});
            let final_response = if succeeds { response("Final report from the checked sources.", vec![]) }
                else { response("", vec![reasoning.clone()]) };
            let (result, requests, activities) = run_mock(vec![
                response("", (0..25).map(|id|call(&id.to_string(),"get_current_datetime",json!({}))).collect()),
                response("", vec![reasoning]), final_response,
            ], true).await;
            if succeeds { assert!(result.unwrap().failure.is_none()); }
            else { assert!(result.is_err() || result.as_ref().is_ok_and(|result|result.failure.is_some())); }
            assert_eq!(requests.len(), 3);
            assert!(requests[1].get("tools").is_none());
            assert!(requests[2].get("tools").is_none());
            assert!(requests[2]["instructions"].as_str().unwrap().contains("only final-answer retry"));
            assert_eq!(activities.iter().filter(|item|item["status"]=="completed").count(),25);
        }
    }

    #[tokio::test]
    async fn repeated_markup_finishes_from_existing_results_without_reexecuting_tools() {
        let (result, requests, activities) = run_mock(vec![
            response("", vec![call("clock", "get_current_datetime", json!({}))]),
            response("Let me read the sources. <|DSML|tool_calls>", vec![]),
            response("<|DSML|tool_calls>", vec![]),
            response("Here is the report from the checked results; the remaining source is unverified.", vec![]),
        ], true).await;
        let result = result.unwrap();
        assert!(result.failure.is_none()); assert!(!result.interrupted);
        assert!(result.content.starts_with("Here is the report")); assert!(!result.content.contains("DSML"));
        assert_eq!(requests.len(), 4); assert!(requests[3].get("tools").is_none());
        assert_eq!(requests[3]["input"].as_array().unwrap().iter().filter(|item| item["type"] == "function_call_output").count(), 1);
        assert_eq!(activities.iter().filter(|activity| activity["status"] == "completed").count(), 1);
    }

    #[tokio::test]
    async fn invalid_final_format_recovery_stays_failed() {
        for final_output in [response("Still reading. <|DSML|tool_calls>", vec![]), response("Let me read the next source.", vec![])] {
            let (result, requests, activities) = run_mock(vec![
                response("", vec![call("clock", "get_current_datetime", json!({}))]),
                response("<|DSML|tool_calls>", vec![]), response("<|DSML|tool_calls>", vec![]), final_output,
            ], true).await;
            assert!(result.is_err() || result.as_ref().is_ok_and(|result| result.interrupted && result.failure.is_some()));
            assert_eq!(requests.len(), 4);
            assert_eq!(activities.iter().filter(|activity| activity["status"] == "completed").count(), 1);
        }
    }
    #[test]
    fn request_uses_full_history_developer_roles_and_only_supported_parameters() {
        let mut request = ChatRequest::new(vec![
            ChatMessage::system("Recovery instruction"),
            ChatMessage::user("First"),
            ChatMessage::assistant("Answer"),
            ChatMessage::user("Next"),
        ])
        .with_system("Application instructions");
        request.store = Some(true);
        request.previous_response_id = Some("must-not-send".into());
        let body = request_body(&request, "account-model", "auto").unwrap();
        assert_eq!(
            body,
            json!({"model":"account-model","instructions":"Application instructions","store":false,"stream":true,"input":[{"role":"developer","content":"Recovery instruction"},{"role":"user","content":"First"},{"role":"assistant","content":"Answer"},{"role":"user","content":"Next"}]})
        );
    }

    #[test]
    fn thinking_uses_the_same_model_allowlist_as_the_picker() {
        let request = ChatRequest::from_user("Hello");
        for model in [
            "gpt-6.1-sol",
            "gpt-6-astra",
            "gpt-6-sol",
            "gpt-6-luna",
            "gpt-5.4",
            "gpt-4.1",
            "unknown-model",
        ] {
            let capabilities = super::super::openai_thinking_capabilities(model);
            for mode in [
                "auto", "off", "minimal", "low", "medium", "high", "xhigh", "max", "on", "invalid",
            ] {
                let body = request_body(&request, model, mode);
                assert_eq!(
                    body.is_ok(),
                    capabilities.validate(mode).is_ok(),
                    "{model}: {mode}"
                );
                if let Ok(body) = body {
                    if mode == "auto" {
                        assert!(body.get("reasoning").is_none());
                    } else {
                        assert_eq!(
                            body["reasoning"]["effort"],
                            if mode == "off" { "none" } else { mode }
                        );
                    }
                }
            }
        }
    }

    #[tokio::test]
    async fn chosen_thinking_effort_is_preserved_through_tool_rounds() {
        let (result, requests, _) = run_mock_with_thinking(
            vec![
                response("", vec![call("clock", "get_current_datetime", json!({}))]),
                response("Clock checked.", vec![]),
            ],
            true,
            "gpt-6.1-sol",
            "high",
        )
        .await;
        assert!(result.unwrap().failure.is_none());
        assert_eq!(requests.len(), 2);
        for request in requests {
            assert_eq!(request["reasoning"], json!({"effort":"high"}));
        }
    }

    #[tokio::test]
    async fn scheduled_report_and_monitor_use_native_tools_and_save_real_outcomes() {
        use crate::{
            conversations::{create_conversation, load_from_root, save_loaded, NewConversation},
            crypto::UnlockedChats,
            state::WorkspaceState,
        };
        use tauri::Manager;
        for (mode, failed) in [("report", false), ("monitor", false), ("report", true)] {
            let directory = tempfile::tempdir().unwrap();
            let root = directory.path();
            crate::conversations::ensure_layout(root).unwrap();
            let app = tauri::test::mock_app();
            app.manage(WorkspaceState::new(root.into()));
            app.manage(UnlockedChats::default());
            let mut chat = create_conversation(
                NewConversation {
                    title: Some("Scheduled OAuth report".into()),
                    parent_conversation_id: None,
                    forked_from_message_id: None,
                    default_provider: Some("mock".into()),
                    default_model: Some("mock-model".into()),
                    system_prompt: None,
                    folder: String::new(),
                    tags: vec![],
                },
                app.state(),
            )
            .unwrap();
            let task:crate::tasks::ScheduledTask=serde_json::from_value(json!({"id":"native-task","name":"Report","conversation_id":chat.meta.id,"prompt":"Check the computer clock","provider_id":"mock","model":"gpt-6.1-sol","thinking_mode":"high","files_enabled":true,"web_enabled":false,"include_last_result":false,"result_mode":mode,"enabled":true,"schedule":{"frequency":"daily","time":"09:00","days":[]}})).unwrap();
            chat.messages.push(serde_json::from_value(json!({"id":"task-native-task-run-user","role":"user","content":task.prompt,"created_at":"2026-10-23T00:00:00Z"})).unwrap());
            save_loaded(root, &chat, &UnlockedChats::default()).unwrap();
            let last = if failed {
                format!(
                    "{}{}",
                    event(json!({"type":"response.output_text.delta","delta":"Partial report."})),
                    event(
                        json!({"type":"response.failed","response":{"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"Limit reached"}}})
                    )
                )
            } else {
                response("The clock was checked.", vec![])
            };
            let (url, requests, worker) = server(vec![
                response("", vec![call("clock", "get_current_datetime", json!({}))]),
                last,
            ]);
            let mut execution = ExecutionContext::headless(root.into(), root.into());
            execution.chatgpt_test_transport = Some((url, "mock-token".into()));
            let (_sender, stop) = tokio::sync::watch::channel(false);
            let result = crate::providers::generate_scheduled_reply(
                root,
                chat.clone(),
                &task,
                "run",
                crate::providers::ScheduledReplyEnvironment {
                    connection: &connection(),
                    brave_key: "",
                    execution: &execution,
                    stop,
                },
            )
            .await;
            worker.join().unwrap();
            assert_eq!(requests.lock().unwrap().len(), 2);
            for request in requests.lock().unwrap().iter() {assert_eq!(request["reasoning"],json!({"effort":"high"}));}
            assert_eq!(result.is_err(), failed);
            let saved = load_from_root(root, &chat.meta.id).unwrap();
            let answer = saved.messages.last().unwrap();
            assert_eq!(
                answer.content,
                if failed {
                    "Partial report."
                } else {
                    "The clock was checked."
                }
            );
            assert_eq!(answer.interrupted, failed);
            assert_eq!(answer.error.is_some(), failed);
        }
    }
    #[test]
    fn rejects_unsupported_options_instead_of_silently_dropping_context() {
        assert!(request_body(&ChatRequest::from_user("Hello"), "model", "high").is_err());
        assert!(request_body(&ChatRequest::from_user("Hello"), "", "auto").is_err());
        let request = ChatRequest::new(vec![ChatMessage::user(vec![
            ContentPart::from_binary_base64("application/pdf", "AA==", None),
        ])]);
        assert!(request_body(&request, "model", "auto")
            .unwrap_err()
            .contains("Use file-reading tools"));
    }

    #[tokio::test]
    async fn retains_images_and_history_through_tools_and_stream_recovery() {
        let request = ChatRequest::new(vec![
            ChatMessage::user(vec![ContentPart::from_text("Describe this image"), ContentPart::from_binary_base64("image/png", "iVBORw0KGgo=", None)]),
            ChatMessage::assistant("Earlier answer"),
            ChatMessage::user("Check the date, then explain the image again"),
        ]);
        let (result, requests, _) = run_mock_request(vec![
            response("", vec![call("clock", "get_current_datetime", json!({}))]),
            event(json!({"type":"response.output_text.delta","delta":"Partial description. "})),
            response("Completed description.", vec![]),
        ], true, "mock-model", "auto", request).await;
        assert_eq!(result.unwrap().content, "Partial description. Completed description.");
        assert_eq!(requests.len(), 3);
        for request in &requests {
            assert_eq!(request["input"][0]["content"][1]["image_url"], "data:image/png;base64,iVBORw0KGgo=");
            assert_eq!(request["input"][1]["content"], "Earlier answer");
            assert_eq!(request["input"][2]["content"], "Check the date, then explain the image again");
        }
        assert!(requests[2]["input"].as_array().unwrap().iter().any(|item| item["type"] == "function_call_output" && item["call_id"] == "clock"));
    }
}
