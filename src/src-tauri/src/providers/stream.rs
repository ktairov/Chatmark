use super::checkpoint::StreamCheckpoint;
use super::retry;
use super::tool_markup::leaked_tool_markup;
use super::request::prepare_tool_request;
use super::tool_session::{
    execute_tool_round, finish_from_tool_results, malformed_provider_tool_call,
    may_be_text_tool_call, text_tool_call, unfinished_tool_plan, ToolBudget,
    MAX_TEXT_TOOL_CALL_BYTES, MAX_TOOL_CALLS,
};
use super::{chat_options, resolve_thinking_capabilities, service_target};
use crate::{conversations::Conversation, settings::ProviderConnection, tools::ToolAccess};
use futures_util::StreamExt;
use genai::{
    chat::{ChatMessage, ChatRequest, ChatStreamEvent, ContentPart, MessageContent, ToolCall},
    Client as GenAiClient,
};
use reqwest::Client as HttpClient;
use serde::Serialize;
use std::time::{Duration, Instant};
use crate::execution::ExecutionContext;
use tokio::sync::watch;

#[derive(Clone, Serialize)]
struct GenerationChunk {
    conversation_id: String,
    kind: String,
    delta: String,
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::{json, Value};
    use std::{io::{Read, Write}, sync::{Arc, Mutex}};

    fn sse(delta: Value, complete: bool) -> String {
        let chunk = json!({"id":"mock","object":"chat.completion.chunk","created":0,"model":"mock-model","choices":[{"index":0,"delta":delta,"finish_reason":null}]});
        format!("data: {chunk}\n\n{}", if complete {"data: [DONE]\n\n"} else {""})
    }
    fn server(responses: Vec<(u16, String)>) -> (ProviderConnection, Arc<Mutex<Vec<Value>>>, std::thread::JoinHandle<()>) {
        let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        let address = listener.local_addr().unwrap();
        let requests = Arc::new(Mutex::new(vec![]));
        let captured = requests.clone();
        let worker = std::thread::spawn(move || {
            listener.set_nonblocking(true).unwrap();
            for (status, body) in responses {
                let deadline = Instant::now() + Duration::from_secs(20);
                let mut socket = loop {
                    match listener.accept() {
                        Ok((socket, _)) => break socket,
                        Err(error) if error.kind() == std::io::ErrorKind::WouldBlock && Instant::now() < deadline => std::thread::sleep(Duration::from_millis(5)),
                        Err(error) => panic!("Mock provider did not receive its request: {error}"),
                    }
                };
                socket.set_nonblocking(false).unwrap();
                socket.set_read_timeout(Some(Duration::from_secs(5))).unwrap();
                let mut header = vec![];
                while !header.ends_with(b"\r\n\r\n") { let mut byte = [0]; socket.read_exact(&mut byte).unwrap(); header.push(byte[0]); }
                let header = String::from_utf8(header).unwrap();
                let length = header.lines().find_map(|line| line.to_ascii_lowercase().strip_prefix("content-length:").and_then(|value| value.trim().parse::<usize>().ok())).unwrap();
                let mut payload = vec![0; length]; socket.read_exact(&mut payload).unwrap();
                captured.lock().unwrap().push(serde_json::from_slice(&payload).unwrap());
                write!(socket, "HTTP/1.1 {status} Mock\r\nContent-Type: {}\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{body}", if status == 200 {"text/event-stream"} else {"application/json"}, body.len()).unwrap();
            }
        });
        let connection = serde_json::from_value(json!({"id":"mock","name":"Mock","kind":"openai_compatible","base_url":format!("http://{address}/v1"),"local":true,"api_key":"test-key","timeout_seconds":10})).unwrap();
        (connection, requests, worker)
    }
    fn conversation() -> Conversation {
        serde_json::from_value(json!({"chatmark_version":1,"id":"chat","title":"Recovery test","created_at":"2026-10-12T00:00:00Z","updated_at":"2026-10-12T00:00:00Z"})).unwrap()
    }
    async fn run(connection: &ProviderConnection, execution: &ExecutionContext, stop: watch::Receiver<bool>, tools: Option<ToolAccess<'_>>) -> Result<CompletionResult, String> {
        stream_completion(connection, &conversation(), ChatRequest::new(vec![ChatMessage::user("Complete the task")]), "mock-model", StreamEnvironment { execution, event_id:"chat", message_id:"reply", stop, tools }, None).await
    }
    const LEAKED_DSML: &str = "Let me read the sources.\n<|DSML|tool_calls><|DSML|invoke name=\"read_web_page\"><|DSML|parameter name=\"url\">https://example.com/news</|DSML|parameter></|DSML|invoke></|DSML|tool_calls>";

    #[tokio::test]
    async fn corrects_leaked_markup_even_when_split_across_stream_chunks() {
        let first = format!("{}{}", sse(json!({"content":"Let me read the sources.\n<｜DS"}), false), sse(json!({"content":"ML｜tool_calls><｜DSML｜invoke name=\"read_web_page\">"}), true));
        let (connection, requests, worker) = server(vec![(200, first), (200, sse(json!({"content":"Here is the verified report."}), true))]);
        let directory = tempfile::tempdir().unwrap();
        let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let (_sender, stop) = watch::channel(false);
        let result = run(&connection, &execution, stop, None).await.unwrap();
        worker.join().unwrap();
        assert!(result.failure.is_none());
        assert!(result.content.contains("verified report"));
        assert!(!result.content.contains("DSML"));
        let requests = requests.lock().unwrap();
        assert_eq!(requests.len(), 2);
        assert!(requests[1]["messages"].to_string().contains("only format-correction retry"));
        assert!(requests[1]["messages"].to_string().contains("Tools are unavailable"));
    }

    #[tokio::test]
    async fn preserves_partial_text_and_fails_after_one_markup_correction() {
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":LEAKED_DSML}), true)), (200, sse(json!({"content":"<|DSML|tool_calls>"}), true))]);
        let directory = tempfile::tempdir().unwrap();
        let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let (_sender, stop) = watch::channel(false);
        let result = run(&connection, &execution, stop, None).await.unwrap();
        worker.join().unwrap();
        assert!(result.interrupted);
        assert!(result.failure.unwrap().contains("after one correction"));
        assert_eq!(result.content, "Let me read the sources.\n");
        assert_eq!(requests.lock().unwrap().len(), 2);
    }

    #[tokio::test]
    async fn accepts_a_real_tool_call_after_markup_without_executing_the_markup() {
        let call = json!({"tool_calls":[{"index":0,"id":"clock","type":"function","function":{"name":"get_current_datetime","arguments":"{}"}}]});
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":LEAKED_DSML}), true)), (200, sse(call, true)), (200, sse(json!({"content":"The current date was checked."}), true))]);
        let directory = tempfile::tempdir().unwrap();
        let activities = Arc::new(Mutex::new(vec![]));let captured = activities.clone();
        let execution = ExecutionContext::headless_with_events(directory.path().into(), directory.path().into(), move |name, payload| {
            if name == "tool-activity" { captured.lock().unwrap().push(payload); }
        });
        let (_sender, stop) = watch::channel(false);
        let access = ToolAccess { root: directory.path(), brave_key:"", files_enabled:true, web_enabled:false };
        let result = run(&connection, &execution, stop, Some(access)).await.unwrap();
        worker.join().unwrap();
        assert!(result.failure.is_none());
        assert!(result.content.contains("date was checked"));
        assert!(!result.content.contains("DSML"));
        let activities = activities.lock().unwrap();
        assert!(activities.iter().any(|event| event["name"] == "get_current_datetime" && event["status"] == "completed"));
        assert!(!activities.iter().any(|event| event["name"] == "read_web_page"));
        assert_eq!(requests.lock().unwrap().len(), 3);
    }

    #[tokio::test]
    async fn does_not_accept_another_promise_as_a_corrected_final_answer() {
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":LEAKED_DSML}), true)), (200, sse(json!({"content":"Let me read those pages."}), true))]);
        let directory = tempfile::tempdir().unwrap();let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let (_sender, stop) = watch::channel(false);
        let result = run(&connection, &execution, stop, None).await.unwrap();worker.join().unwrap();
        assert!(result.failure.is_some());assert!(result.interrupted);
        assert_eq!(requests.lock().unwrap().len(), 2);
    }

    #[tokio::test]
    async fn format_correction_does_not_repeat_a_completed_file_write() {
        let write = json!({"tool_calls":[{"index":0,"id":"write","type":"function","function":{"name":"write_file","arguments":"{\"path\":\"outputs/note.txt\",\"content\":\"Saved once\"}"}}]});
        let (connection, requests, worker) = server(vec![(200, sse(write.clone(), true)), (200, sse(json!({"content":LEAKED_DSML}), true)), (200, sse(write, true))]);
        let directory = tempfile::tempdir().unwrap();let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let (_sender, stop) = watch::channel(false);
        let access = ToolAccess { root:directory.path(), brave_key:"", files_enabled:true, web_enabled:false };
        let result = run(&connection, &execution, stop, Some(access)).await.unwrap();worker.join().unwrap();
        assert!(result.failure.unwrap().contains("already completed"));
        assert_eq!(std::fs::read_to_string(directory.path().join(".chatmark/outputs/note.txt")).unwrap(), "Saved once");
        let requests = requests.lock().unwrap();assert_eq!(requests.len(), 3);
        assert_eq!(requests[2]["messages"].as_array().unwrap().iter().filter(|message| message["role"] == "tool").count(), 1);
    }

    #[tokio::test]
    async fn does_not_retry_protocol_examples_inside_code() {
        let answer = "Example syntax:\n```xml\n<|DSML|tool_calls>\n```";
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":answer}), true))]);
        let directory = tempfile::tempdir().unwrap();let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let (_sender, stop) = watch::channel(false);
        let result = run(&connection, &execution, stop, None).await.unwrap();worker.join().unwrap();
        assert!(result.failure.is_none());assert_eq!(result.content, answer);
        assert_eq!(requests.lock().unwrap().len(), 1);
    }

    #[tokio::test]
    async fn stop_prevents_the_format_correction_request() {
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":LEAKED_DSML}), true))]);
        let directory = tempfile::tempdir().unwrap();let (sender, stop) = watch::channel(false);
        let execution = ExecutionContext::headless_with_events(directory.path().into(), directory.path().into(), move |_, event| {
            if event["kind"] == "status" && event["delta"] == "Correcting tool-call format · 1/1" {let _ = sender.send(true);}
        });
        let result = run(&connection, &execution, stop, None).await.unwrap();worker.join().unwrap();
        assert!(result.interrupted);assert!(result.failure.is_none());
        assert!(!result.content.contains("DSML"));
        assert_eq!(requests.lock().unwrap().len(), 1);
    }
    fn compact_source() -> Conversation {
        let mut source = conversation();
        source.system_prompt = crate::settings::DEFAULT_COMPACT_PROMPT.into();
        source.messages = vec![serde_json::from_value(json!({"id":"source","role":"assistant","content":"Distinct important evidence and constraints. ".repeat(150),"created_at":""})).unwrap()];
        source
    }
    #[tokio::test]
    async fn compact_retries_a_tiny_summary_with_the_original_transcript() {
        let detailed = "Detailed preserved facts and decisions. ".repeat(70);
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":"A generic paragraph."}), true)), (200, sse(json!({"content":detailed}), true))]);
        let directory = tempfile::tempdir().unwrap();
        let events = Arc::new(Mutex::new(vec![]));
        let captured = events.clone();
        let execution = ExecutionContext::headless_with_events(directory.path().into(), directory.path().into(), move |name, payload| captured.lock().unwrap().push((name.to_owned(), payload)));
        let (_sender, stop) = watch::channel(false);
        let source = compact_source();
        let prepared = super::super::compact::prepare(&source, directory.path(), &crate::crypto::UnlockedChats::default()).unwrap();
        let result = super::super::compact::generate(&connection, &source, prepared, "mock-model", &execution, "compact:chat", stop).await.unwrap();
        worker.join().unwrap();
        assert_eq!(result.content, detailed);
        let requests = requests.lock().unwrap();
        assert_eq!(requests.len(), 2);
        assert_eq!(requests[0]["messages"][1], requests[1]["messages"][1]);
        assert!(requests[1]["messages"].to_string().contains("Quality correction"));
        assert!(!requests[1]["messages"].to_string().contains("A generic paragraph."));
        assert!(events.lock().unwrap().iter().any(|(_, payload)| payload["kind"] == "content-reset"));
        assert!(events.lock().unwrap().iter().any(|(_, payload)| payload["kind"] == "reasoning-reset"));
    }
    #[tokio::test]
    async fn compact_refuses_two_tiny_results_without_saving_anything() {
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":"Too short."}), true)), (200, sse(json!({"content":"Still too short."}), true))]);
        let directory = tempfile::tempdir().unwrap();
        let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let source = compact_source();
        let prepared = super::super::compact::prepare(&source, directory.path(), &crate::crypto::UnlockedChats::default()).unwrap();
        let (_sender, stop) = watch::channel(false);
        let error = super::super::compact::generate(&connection, &source, prepared, "mock-model", &execution, "compact:chat", stop).await.err().unwrap();
        worker.join().unwrap();
        assert!(error.contains("original messages were not changed"));
        assert_eq!(requests.lock().unwrap().len(), 2);
        assert_eq!(source.messages[0].state, crate::conversations::MessageState::Active);
        assert!(!directory.path().join("chat.md").exists());
    }
    #[tokio::test]
    async fn compact_does_not_retry_after_stop() {
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":"Too short."}), true))]);
        let directory = tempfile::tempdir().unwrap();
        let (sender, stop) = watch::channel(false);
        let execution = ExecutionContext::headless_with_events(directory.path().into(), directory.path().into(), move |_, payload| {
            if payload["kind"] == "content-reset" { let _ = sender.send(true); }
        });
        let source = compact_source();
        let prepared = super::super::compact::prepare(&source, directory.path(), &crate::crypto::UnlockedChats::default()).unwrap();
        let error = super::super::compact::generate(&connection, &source, prepared, "mock-model", &execution, "compact:chat", stop).await.err().unwrap();
        worker.join().unwrap();
        assert!(error.contains("stopped"));
        assert_eq!(requests.lock().unwrap().len(), 1);
    }
    #[tokio::test]
    async fn retries_a_temporary_start_failure_without_duplicating_the_request() {
        let (connection, requests, worker) = server(vec![(503, "{}".into()), (200, sse(json!({"content":"Recovered answer"}), true))]);
        let directory = tempfile::tempdir().unwrap();
        let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let (_sender, stop) = watch::channel(false);
        let result = run(&connection, &execution, stop, None).await.unwrap();
        worker.join().unwrap();
        assert_eq!(result.content, "Recovered answer"); assert!(!result.interrupted);
        let requests = requests.lock().unwrap(); assert_eq!(requests.len(), 2); assert_eq!(requests[0], requests[1]);
    }
    #[tokio::test]
    async fn continues_partial_text_in_the_same_response_after_eof() {
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":"First part. "}), false)), (200, sse(json!({"content":"Second part."}), true))]);
        let directory = tempfile::tempdir().unwrap();
        let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let (_sender, stop) = watch::channel(false);
        let result = run(&connection, &execution, stop, None).await.unwrap(); worker.join().unwrap();
        assert_eq!(result.content, "First part. Second part."); assert!(!result.interrupted);
        let requests = requests.lock().unwrap();
        assert_eq!(requests[1]["messages"][1]["role"], "assistant");
        assert_eq!(requests[1]["messages"][1]["content"], "First part. ");
        assert!(requests[1]["messages"][2]["content"].as_str().unwrap().contains("Continue exactly"));
    }
    #[tokio::test]
    async fn preserves_an_unfinished_code_block_during_recovery() {
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":"```python\nprint("}), false)), (200, sse(json!({"content":"42)\n```"}), true))]);
        let directory = tempfile::tempdir().unwrap();
        let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let (_sender, stop) = watch::channel(false);
        let result = run(&connection, &execution, stop, None).await.unwrap(); worker.join().unwrap();
        assert_eq!(result.content, "```python\nprint(42)\n```");
        assert_eq!(requests.lock().unwrap()[1]["messages"][1]["content"], "```python\nprint(");
    }

    #[tokio::test]
    async fn keeps_completed_tool_results_when_the_following_request_fails() {
        let call = json!({"tool_calls":[{"index":0,"id":"write-once","type":"function","function":{"name":"write_file","arguments":"{\"path\":\"once.txt\",\"content\":\"written once\"}"}}]});
        let (connection, requests, worker) = server(vec![(200, sse(call, true)), (503, "{}".into()), (200, sse(json!({"content":"File saved."}), true))]);
        let directory = tempfile::tempdir().unwrap();
        let events = Arc::new(Mutex::new(vec![])); let captured = events.clone();
        let execution = ExecutionContext::headless_with_events(directory.path().into(), directory.path().into(), move |event, payload| { if event == "tool-activity" {captured.lock().unwrap().push(payload);} });
        let (_sender, stop) = watch::channel(false);
        let result = run(&connection, &execution, stop, Some(ToolAccess { root:directory.path(), brave_key:"", files_enabled:true, web_enabled:false })).await.unwrap(); worker.join().unwrap();
        assert_eq!(result.content, "File saved.");
        assert_eq!(std::fs::read_to_string(directory.path().join(".chatmark/outputs/once.txt")).unwrap(), "written once");
        assert_eq!(events.lock().unwrap().iter().filter(|event| event["status"] == "started").count(), 1);
        let requests = requests.lock().unwrap(); assert_eq!(requests[1], requests[2]);
        assert!(requests[2]["messages"].as_array().unwrap().iter().any(|message| message["role"] == "tool"));
    }
    #[tokio::test]
    async fn discards_unfinished_tool_calls_on_a_broken_stream() {
        let call = json!({"tool_calls":[{"index":0,"id":"unfinished","type":"function","function":{"name":"write_file","arguments":"{\"path\":\"unsafe.txt\""}}]});
        let (connection, _, worker) = server(vec![(200, sse(call, false)), (200, sse(json!({"content":"Recovered without a tool action."}), true))]);
        let directory = tempfile::tempdir().unwrap();
        let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let (_sender, stop) = watch::channel(false);
        let result = run(&connection, &execution, stop, Some(ToolAccess { root:directory.path(), brave_key:"", files_enabled:true, web_enabled:false })).await.unwrap(); worker.join().unwrap();
        assert!(!result.interrupted);
        assert!(!directory.path().join(".chatmark/outputs/unsafe.txt").exists());
    }
    #[tokio::test]
    async fn does_not_retry_authentication_errors_and_preserves_partial_output() {
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":"Saved partial."}), false)), (401, "{}".into())]);
        let directory = tempfile::tempdir().unwrap();
        let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let (_sender, stop) = watch::channel(false);
        let result = run(&connection, &execution, stop, None).await.unwrap(); worker.join().unwrap();
        assert_eq!(result.content, "Saved partial."); assert!(result.interrupted);
        let failure = result.failure.unwrap();
        assert!(failure.contains("401"), "Unexpected failure: {failure}"); assert_eq!(requests.lock().unwrap().len(), 2);
    }
    #[tokio::test]
    async fn limits_recovery_to_two_attempts_and_retains_all_partial_text() {
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":"One. "}), false)), (200, sse(json!({"content":"Two. "}), false)), (200, sse(json!({"content":"Three."}), false))]);
        let directory = tempfile::tempdir().unwrap();
        let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let (_sender, stop) = watch::channel(false);
        let result = run(&connection, &execution, stop, None).await.unwrap(); worker.join().unwrap();
        assert_eq!(result.content, "One. Two. Three."); assert!(result.interrupted); assert!(result.failure.is_some());
        assert_eq!(requests.lock().unwrap().len(), 3);
    }
    #[tokio::test]
    async fn stop_during_recovery_prevents_the_next_network_request() {
        let (connection, requests, worker) = server(vec![(200, sse(json!({"content":"Partial."}), false))]);
        let directory = tempfile::tempdir().unwrap(); let (sender, stop) = watch::channel(false);
        let execution = ExecutionContext::headless_with_events(directory.path().into(), directory.path().into(), move |_, payload| { if payload["kind"] == "status" && payload["delta"].as_str().is_some_and(|value|value.contains("Restoring")) {sender.send(true).unwrap();} });
        let result = run(&connection, &execution, stop, None).await.unwrap(); worker.join().unwrap();
        assert_eq!(result.content, "Partial."); assert!(result.interrupted); assert_eq!(requests.lock().unwrap().len(), 1);
    }
}

async fn recover(execution: &ExecutionContext, event_id: &str, stop: &mut watch::Receiver<bool>, attempts: &mut usize, after: Option<Duration>) -> bool {
    if *attempts >= retry::MAX_RETRIES || *stop.borrow() || after.is_some_and(|value| value > Duration::from_secs(300)) { return false; }
    *attempts += 1;
    let delay = retry::delay(*attempts, after);
    execution.emit("generation-chunk", GenerationChunk { conversation_id: event_id.into(), kind: "status".into(), delta: format!("Restoring connection · {}/{} · retrying in {}s", attempts, retry::MAX_RETRIES, delay.as_secs()) });
    retry::wait(stop, delay).await
}

pub(super) struct CompletionResult {
    pub(super) content: String,
    pub(super) reasoning: String,
    pub(super) interrupted: bool,
    pub(super) failure: Option<String>,
    pub(super) input_tokens: Option<u64>,
    pub(super) output_tokens: Option<u64>,
    pub(super) tokens_per_second: Option<f64>,
}

pub(super) struct StreamEnvironment<'a> {
    pub(super) execution: &'a ExecutionContext,
    pub(super) event_id: &'a str,
    pub(super) message_id: &'a str,
    pub(super) stop: watch::Receiver<bool>,
    pub(super) tools: Option<ToolAccess<'a>>,
}

pub(super) async fn stream_completion(
    connection: &ProviderConnection,
    conversation: &Conversation,
    mut request: ChatRequest,
    model: &str,
    environment: StreamEnvironment<'_>,
    mut checkpoint: Option<StreamCheckpoint<'_>>,
) -> Result<CompletionResult, String> {
    let StreamEnvironment {
        execution,
        event_id,
        message_id,
        mut stop,
        tools: tool_access,
    } = environment;
    if matches!(connection.kind, crate::settings::ProviderKind::Chatgpt) {
        return Err("ChatGPT Plan sign-in is available, but inference is not enabled in this version. No API-key fallback was used.".into());
    }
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
    let capabilities = tokio::select! {
        result = resolve_thinking_capabilities(connection, model) => result,
        _ = stop.changed() => return Err("Generation stopped before the stream started.".into()),
    };
    capabilities.validate(&conversation.meta.thinking_mode)?;
    let mut options = chat_options(connection, &conversation.meta.thinking_mode);
    if let Some(access) = &tool_access {
        request = prepare_tool_request(request, conversation, access)?;
        options = options.with_capture_tool_calls(true);
    }
    let mut content = String::new();
    let mut reasoning = String::new();
    let mut stream_failure = None;
    let mut first_token_at = None;
    let mut input_tokens = None;
    let mut output_tokens = None;
    let mut tool_budget = ToolBudget::new(
        tool_access
            .as_ref()
            .is_some_and(|access| access.web_enabled),
    );
    let mut empty_retry_used = false;
    let mut plan_retry_used = false;
    let mut tool_continuation_added = false;
    let mut final_answer_only = false;
    let mut recovery_attempts = 0;
    let mut recovered = false;
    let mut markup_retry_used = false;
    // Allow single-call rounds, a plan retry for each, recovery, and the final answer.
    for _ in 0..((MAX_TOOL_CALLS * 2 + 4) * (retry::MAX_RETRIES + 1)) {
        if *stop.borrow() { break; }
        let round_content_start = content.len();
        let response = tokio::select! {
            response = client.exec_chat_stream(service_target(connection, model), request.clone(), Some(&options)) => response,
            _ = stop.changed() => break,
        };
        let response = match response {
            Ok(response) => response,
            Err(error)
                if tool_budget.rounds > 0
                    && !final_answer_only
                    && malformed_provider_tool_call(&error.to_string()) =>
            {
                finish_from_tool_results(&mut request);
                final_answer_only = true;
                continue;
            }
            Err(error) => {
                let temporary = retry::transient(&error);
                stream_failure = Some(error.to_string());
                if temporary && recover(execution, event_id, &mut stop, &mut recovery_attempts, retry::retry_after(&error)).await {
                    recovered = true;
                    stream_failure = None;
                    continue;
                }
                break;
            }
        };
        execution.emit("generation-chunk", GenerationChunk { conversation_id: event_id.into(), kind: "status".into(), delta: String::new() });
        let mut stream = response.stream;
        let mut calls: Vec<ToolCall> = Vec::new();
        let mut assistant_tool_turn = None;
        let mut pending_tool_text = String::new();
        let mut buffering_tool_text = true;
        let mut completed = false;
        let mut temporary_failure = false;
        let mut retry_after = None;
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
                Ok(ChatStreamEvent::ToolCallChunk(chunk)) if tool_access.is_none() => {
                    return Err(format!(
                        "The model tried to call {}, but Tools are off. Enable Tools and retry.",
                        chunk.tool_call.fn_name
                    ));
                }
                Ok(ChatStreamEvent::End(end)) => {
                    completed = true;
                    if let Some(usage) = end.captured_usage {
                        if let Some(value) = usage
                            .prompt_tokens
                            .and_then(|value| u64::try_from(value).ok())
                        {
                            input_tokens = Some(input_tokens.unwrap_or(0) + value);
                        }
                        if let Some(value) = usage
                            .completion_tokens
                            .and_then(|value| u64::try_from(value).ok())
                        {
                            output_tokens = Some(output_tokens.unwrap_or(0) + value);
                        }
                    }
                    if let Some(captured) = end.captured_content {
                        let parts = captured.into_parts();
                        calls.extend(parts.iter().filter_map(|part| match part {
                            ContentPart::ToolCall(call) => Some(call.clone()),
                            _ => None,
                        }));
                        if !calls.is_empty() {
                            assistant_tool_turn =
                                Some(ChatMessage::assistant(MessageContent::from_parts(parts)));
                        }
                    }
                    None
                }
                Ok(_) => None,
                Err(error) => {
                    temporary_failure = retry::transient(&error);
                    retry_after = retry::retry_after(&error);
                    let error = error.to_string();
                    if tool_budget.rounds > 0
                        && !final_answer_only
                        && malformed_provider_tool_call(&error)
                    {
                        stream_failure = Some(error);
                        break;
                    }
                    stream_failure = Some(error);
                    break;
                }
            };
            let Some((kind, text)) = delta else {
                continue;
            };
            first_token_at.get_or_insert_with(Instant::now);
            if kind == "content" && buffering_tool_text {
                pending_tool_text.push_str(&text);
                if pending_tool_text.len() <= MAX_TEXT_TOOL_CALL_BYTES
                    && may_be_text_tool_call(&pending_tool_text)
                {
                    continue;
                }
                buffering_tool_text = false;
                let visible = std::mem::take(&mut pending_tool_text);
                content.push_str(&visible);
                if let Some(value) = checkpoint.as_mut() {
                    value.save(&content, &reasoning, true)?
                }
                execution.emit(
                    "generation-chunk",
                    GenerationChunk {
                        conversation_id: event_id.into(),
                        kind: "content".into(),
                        delta: visible,
                    },
                );
                continue;
            }
            if kind == "content" {
                content.push_str(&text);
            } else {
                reasoning.push_str(&text);
            }
            if let Some(value) = checkpoint.as_mut() {
                value.save(&content, &reasoning, true)?
            }
            execution.emit(
                "generation-chunk",
                GenerationChunk {
                    conversation_id: event_id.into(),
                    kind: kind.into(),
                    delta: text,
                },
            );
        }
        if !completed && stream_failure.is_none() && !*stop.borrow() {
            stream_failure = Some("Provider stream ended before its completion marker.".into());
            temporary_failure = true;
        }
        // An incomplete textual tool invocation is not visible output and must
        // never be executed or fed back as an assistant action during recovery.
        let explicit_tool_text = pending_tool_text.contains("\"tool_name\"")
            || pending_tool_text.trim_start().starts_with("Tool Call:")
            || pending_tool_text.trim_start().starts_with("**Tool Call:");
        if stream_failure.is_some() && buffering_tool_text && explicit_tool_text {
            pending_tool_text.clear();
        }
        if !pending_tool_text.is_empty() {
            let parsed = if calls.is_empty() && !*stop.borrow() && stream_failure.is_none() {
                text_tool_call(
                    &pending_tool_text,
                    tool_access
                        .as_ref()
                        .is_some_and(|access| access.web_enabled && !access.brave_key.is_empty()),
                )
            } else {
                None
            };
            if let Some(call) = parsed {
                let Some(access) = &tool_access else {
                    return Err(format!(
                        "The model tried to call {}, but Tools are off. Enable Tools and retry.",
                        call.fn_name
                    ));
                };
                if call.fn_name == "web_search" && access.brave_key.is_empty() {
                    return Err(
                        "Web search requires a Brave Search API key in Tools settings.".into(),
                    );
                }
                assistant_tool_turn = Some(ChatMessage::from(vec![call.clone()]));
                calls.push(call);
            } else {
                content.push_str(&pending_tool_text);
                if let Some(value) = checkpoint.as_mut() {
                    value.save(&content, &reasoning, true)?
                }
                execution.emit(
                    "generation-chunk",
                    GenerationChunk {
                        conversation_id: event_id.into(),
                        kind: "content".into(),
                        delta: pending_tool_text,
                    },
                );
            }
        }
        if let Some(start) = leaked_tool_markup(&content[round_content_start..]) {
            // Keep useful partial prose but remove non-executed protocol from
            // the live preview and checkpoint. A retry or explicit failure is
            // mandatory: stripping markup alone must never count as success.
            content.truncate(round_content_start + start);
            if let Some(value) = checkpoint.as_mut() {
                value.save(&content, &reasoning, true)?;
            }
            execution.emit("generation-chunk", GenerationChunk {
                conversation_id: event_id.into(), kind: "content-reset".into(), delta: content.clone(),
            });
            if *stop.borrow() || stream_failure.is_some() { break; }
            if markup_retry_used {
                stream_failure = Some("The model returned tool-call markup instead of a valid tool call or final answer after one correction. The partial response was saved; the requested tool calls were not executed.".into());
                break;
            }
            markup_retry_used = true;
            recovered = true;
            let action = if tool_access.is_some() && !final_answer_only {
                "Use the native structured tool-calling API with one of the offered tools if more evidence is needed. Otherwise provide the final answer from the results already available."
            } else {
                "Tools are unavailable for the rest of this response. Provide the final answer using only the results already available, and state any limitations."
            };
            let existing_system = request.system.take().unwrap_or_default();
            request.system = Some(format!("{existing_system}\n\nYour previous output contained leaked tool protocol markup, not executable tool calls. Those markup calls were NOT executed. Do not output DSML, XML tool-call tags, or another promise to use tools. {action} Do not repeat the partial prose already shown. This is the only format-correction retry."));
            execution.emit("generation-chunk", GenerationChunk {
                conversation_id: event_id.into(), kind: "status".into(), delta: "Correcting tool-call format · 1/1".into(),
            });
            continue;
        }
        if stream_failure
            .as_deref()
            .is_some_and(malformed_provider_tool_call)
            && tool_budget.rounds > 0
            && !final_answer_only
            && !*stop.borrow()
        {
            stream_failure = None;
            finish_from_tool_results(&mut request);
            final_answer_only = true;
            continue;
        }
        if *stop.borrow() || stream_failure.is_some() {
            if temporary_failure && !*stop.borrow() {
                retry::continue_partial(&mut request, &content[round_content_start..]);
                if recover(execution, event_id, &mut stop, &mut recovery_attempts, retry_after).await {
                    recovered = true;
                    stream_failure = None;
                    continue;
                }
            }
            break;
        }
        recovery_attempts = 0;
        if final_answer_only && !calls.is_empty() {
            return Err(
                "The model tried to call another tool after tool use was disabled for recovery."
                    .into(),
            );
        }
        if calls.is_empty() {
            if markup_retry_used && (content[round_content_start..].trim().is_empty()
                || unfinished_tool_plan(&content[round_content_start..])) {
                stream_failure = Some("The model did not return a valid tool call or final answer after the format correction. The partial response was saved.".into());
                break;
            }
            if final_answer_only && content[round_content_start..].trim().is_empty() {
                stream_failure = Some("The model could not answer from the available tool results after tool use ended.".into());
                break;
            }
            if !final_answer_only
                && tool_budget.rounds > 0
                && !content[round_content_start..].trim().is_empty()
                && unfinished_tool_plan(&content[round_content_start..])
            {
                if plan_retry_used {
                    stream_failure = Some("The model described another tool action but did not call a tool, even after a retry.".into());
                    break;
                }
                plan_retry_used = true;
                request = request.append_message(ChatMessage::assistant(
                    content[round_content_start..].to_owned(),
                ));
                content.truncate(round_content_start);
                if let Some(value) = checkpoint.as_mut() {
                    value.save(&content, &reasoning, true)?
                }
                execution.emit(
                    "generation-chunk",
                    GenerationChunk {
                        conversation_id: event_id.into(),
                        kind: "content-reset".into(),
                        delta: content.clone(),
                    },
                );
                let existing_system = request.system.take().unwrap_or_default();
                request = request.with_system(format!("{existing_system}\n\nYour last response only described a next tool action. Do not describe it again: call the appropriate offered tool now. If that action is impossible, explain why instead of promising to do it."));
                continue;
            }
            if tool_access.is_some()
                && !final_answer_only
                && content[round_content_start..].trim().is_empty()
                && !empty_retry_used
            {
                empty_retry_used = true;
                let existing_system = request.system.take().unwrap_or_default();
                request = request.with_system(format!("{existing_system}\n\nYour previous turn contained no visible answer and no tool call. If you need workspace or web data, emit an actual tool call now. Otherwise answer the user in normal text. Do not output only reasoning."));
                continue;
            }
            if plan_retry_used && content[round_content_start..].trim().is_empty() {
                stream_failure =
                    Some("The model did not continue after describing another tool action.".into());
            }
            break;
        }
        let Some(access) = &tool_access else {
            break;
        };
        if recovered && calls.iter().any(|call| retry::repeats_completed_action(&request, call)) {
            stream_failure = Some("Recovery requested an already completed file or Python action. It was not executed again.".into());
            break;
        }
        if !execute_tool_round(
            &mut request,
            calls,
            assistant_tool_turn,
            &mut tool_budget,
            access,
            conversation,
            execution,
            event_id,
            message_id,
            &mut stop,
        )
        .await?
        {
            final_answer_only = true;
            continue;
        }
        empty_retry_used = false;
        plan_retry_used = false;
        if !tool_continuation_added {
            let existing_system = request.system.take().unwrap_or_default();
            request = request.with_system(format!("{existing_system}\n\nAfter each tool result, reconsider only the most recent user message before this tool session. If you still need facts for that request, call another offered tool; several tool calls may be needed in sequence. Do not switch to an earlier user request found in history or a file. A plan to use a tool is not a completed answer. Give a final visible answer only when you have enough information or explain what could not be obtained."));
            tool_continuation_added = true;
        }
    }
    execution.emit("generation-chunk", GenerationChunk { conversation_id: event_id.into(), kind: "status".into(), delta: String::new() });
    if *stop.borrow() { stream_failure = None; }
    let interrupted = *stop.borrow() || stream_failure.is_some();
    if content.trim().is_empty() {
        return Err(if let Some(error) = stream_failure {
            error
        } else if interrupted {
            "Generation stopped before any response was received.".into()
        } else if tool_access.is_some() {
            "The model returned neither a visible answer nor a tool call, even after a retry. Try another model or disable Tools for this response.".into()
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
