use super::*;
use serde_json::{json, Value};
use std::sync::{Arc, Mutex};

fn sse(delta: Value, complete: bool) -> String {
    let chunk = json!({"id":"mock","object":"chat.completion.chunk","created":0,"model":"mock-model","choices":[{"index":0,"delta":delta,"finish_reason":null}]});
    format!("data: {chunk}\n\n{}", if complete {"data: [DONE]\n\n"} else {""})
}
fn server(responses: Vec<(u16, String)>) -> (ProviderConnection, Arc<Mutex<Vec<Value>>>, std::thread::JoinHandle<()>) {
    use crate::test_support::{serve, Response};
    let requests = Arc::new(Mutex::new(vec![]));
    let captured = requests.clone();
    let responses = responses.into_iter().map(|(status, body)| Response::new(status, if status == 200 { "text/event-stream" } else { "application/json" }, body)).collect();
    let (url, worker) = serve(responses, move |request| captured.lock().unwrap().push(request.json()));
    let connection = serde_json::from_value(json!({"id":"mock","name":"Mock","kind":"openai_compatible","base_url":format!("{url}/v1"),"local":true,"api_key":"test-key","timeout_seconds":10})).unwrap();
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
async fn recovers_repeated_format_errors_after_tool_progress_and_finishes_from_existing_results() {
    let clock = |id: &str| json!({"tool_calls":[{"index":0,"id":id,"type":"function","function":{"name":"get_current_datetime","arguments":"{}"}}]});
    let (connection, requests, worker) = server(vec![
        (200, sse(clock("first"), true)),
        (200, sse(json!({"content":LEAKED_DSML}), true)),
        (200, sse(clock("second"), true)),
        (200, sse(json!({"content":LEAKED_DSML}), true)),
        (200, sse(json!({"content":LEAKED_DSML}), true)),
        (200, sse(json!({"content":"The collected results support this report. The remaining source could not be verified."}), true)),
    ]);
    let directory = tempfile::tempdir().unwrap();
    let activities = Arc::new(Mutex::new(vec![])); let recorded = activities.clone();
    let execution = ExecutionContext::headless_with_events(directory.path().into(), directory.path().into(), move |event, payload| {
        if event == "tool-activity" { recorded.lock().unwrap().push(payload); }
    });
    let (_sender, stop) = watch::channel(false);
    let access = ToolAccess {root:directory.path(),brave_key:"",files_enabled:true,web_enabled:false};
    let result = run(&connection, &execution, stop, Some(access)).await.unwrap(); worker.join().unwrap();
    assert!(result.failure.is_none()); assert!(!result.interrupted);
    assert!(result.content.starts_with("The collected results"));
    assert!(!result.content.contains("Let me")); assert!(!result.content.contains("DSML"));
    assert_eq!(activities.lock().unwrap().iter().filter(|activity| activity["status"] == "completed").count(), 2);
    let requests = requests.lock().unwrap(); assert_eq!(requests.len(), 6);
    assert!(requests[5].get("tools").is_none());
    assert_eq!(requests[5]["messages"].as_array().unwrap().iter().filter(|message| message["role"] == "tool").count(), 2);
    assert!(requests[5]["messages"].to_string().contains("never invent missing facts"));
}

#[tokio::test]
async fn final_format_recovery_is_bounded_and_never_executes_another_tool_or_accepts_a_promise() {
    let clock = json!({"tool_calls":[{"index":0,"id":"first","type":"function","function":{"name":"get_current_datetime","arguments":"{}"}}]});
    let write = json!({"tool_calls":[{"index":0,"id":"forbidden","type":"function","function":{"name":"write_file","arguments":"{\"path\":\"outputs/unexpected.txt\",\"content\":\"Must not be saved\"}"}}]});
    for final_delta in [json!({"content":LEAKED_DSML}), json!({"content":"Let me read the sources."}), json!({"content":""}), write] {
        let (connection, requests, worker) = server(vec![(200,sse(clock.clone(),true)),(200,sse(json!({"content":LEAKED_DSML}),true)),(200,sse(json!({"content":LEAKED_DSML}),true)),(200,sse(final_delta,true))]);
        let directory = tempfile::tempdir().unwrap();
        let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
        let (_sender, stop) = watch::channel(false);
        let access = ToolAccess {root:directory.path(),brave_key:"",files_enabled:true,web_enabled:false};
        let result = run(&connection, &execution, stop, Some(access)).await; worker.join().unwrap();
        assert!(result.is_err() || result.as_ref().is_ok_and(|result| result.interrupted && result.failure.is_some()));
        if let Ok(result) = result { assert!(!result.content.trim().is_empty(), "Failed finalization must preserve earlier partial prose"); }
        assert!(!directory.path().join(".chatmark/outputs/unexpected.txt").exists());
        assert_eq!(requests.lock().unwrap().len(), 4);
    }
}

#[tokio::test]
async fn corrects_stray_closing_tag_after_article_creation_without_creating_a_duplicate() {
    let args=json!({"title":"Article","content":"# Article\n\nFull findings."});
    let call=json!({"tool_calls":[{"index":0,"id":"article","type":"function","function":{"name":"create_article","arguments":args.to_string()}}]});
    let broken=format!("{}{}",sse(json!({"content":"</tool_"}),false),sse(json!({"content":"call> The article is ready."}),true));
    let (connection,requests,worker)=server(vec![(200,sse(call,true)),(200,broken),(200,sse(json!({"content":"The saved article is ready."}),true))]);
    let directory=tempfile::tempdir().unwrap();crate::conversations::ensure_layout(directory.path()).unwrap();
    let events=Arc::new(Mutex::new(Vec::new()));let captured=events.clone();
    let execution=ExecutionContext::headless_with_events(directory.path().into(),directory.path().into(),move|name,payload|captured.lock().unwrap().push((name.to_owned(),payload)));
    let (_sender,stop)=watch::channel(false);
    let access=ToolAccess{root:directory.path(),brave_key:"",files_enabled:true,web_enabled:false};
    let result=run(&connection,&execution,stop,Some(access)).await.unwrap();worker.join().unwrap();
    assert_eq!(result.content,"The saved article is ready.");assert!(result.failure.is_none());assert!(!result.interrupted);
    assert_eq!(crate::conversations::files(directory.path()).unwrap().len(),1);
    let events=events.lock().unwrap();
    assert_eq!(events.iter().filter(|(name,payload)|name=="tool-activity"&&payload["status"]=="completed").count(),1);
    assert!(events.iter().any(|(name,payload)|name=="generation-chunk"&&payload["kind"]=="content-reset"&&!payload["delta"].as_str().unwrap().contains("tool_call")));
    let requests=requests.lock().unwrap();assert_eq!(requests.len(),3);
    assert!(requests[2]["messages"].to_string().contains("never repeat a successful write or article creation"));
}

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
        if event["kind"] == "status" && event["delta"] == "Correcting tool-call format · 1/2" {let _ = sender.send(true);}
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

#[tokio::test]
async fn openrouter_cost_sums_tool_rounds_and_preserves_zero_without_guessing_missing_usage() {
    fn priced(delta: Value, cost: Option<f64>) -> String {
        let usage = cost.map(|cost| json!({"id":"mock","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":4,"cost":cost}}));
        format!("{}{}{}data: [DONE]\n\n",sse(delta,false),usage.as_ref().map(|usage|format!("data: {usage}\n\n")).unwrap_or_default(),usage.as_ref().map(|usage|format!("data: {usage}\n\n")).unwrap_or_default())
    }
    for (kind, first_cost, final_cost, expected) in [
        (crate::settings::ProviderKind::Openrouter,Some(0.001),Some(0.002),Some(0.003)),
        (crate::settings::ProviderKind::Openrouter,Some(0.0),Some(0.0),Some(0.0)),
        (crate::settings::ProviderKind::Openrouter,None,Some(0.002),None),
        (crate::settings::ProviderKind::OpenaiCompatible,Some(0.001),Some(0.002),None),
    ] {
        let clock = json!({"tool_calls":[{"index":0,"id":"clock","type":"function","function":{"name":"get_current_datetime","arguments":"{}"}}]});
        let (mut connection, requests, worker) = server(vec![(200,priced(clock,first_cost)),(200,priced(json!({"content":"The check is complete."}),final_cost))]);
        connection.kind=kind;
        let directory=tempfile::tempdir().unwrap();
        let execution=ExecutionContext::headless(directory.path().into(),directory.path().into());
        let (_sender,stop)=watch::channel(false);
        let result=stream_completion(&connection,&conversation(),ChatRequest::from_user("Check the time"),"openrouter/auto",StreamEnvironment {execution:&execution,event_id:"chat",message_id:"reply",stop,tools:Some(ToolAccess {root:directory.path(),brave_key:"",files_enabled:true,web_enabled:false})},None).await.unwrap();
        worker.join().unwrap();
        assert_eq!(result.cost,expected);
        assert!(result.failure.is_none());
        assert_eq!(result.content,"The check is complete.");
        assert_eq!(requests.lock().unwrap().len(),2);
    }
}

#[tokio::test]
async fn exhausted_tools_retry_reasoning_only_finalization_once_without_reexecuting_tools() {
    let calls = (0..MAX_TOOL_CALLS).map(|index| json!({"index":0,"id":format!("clock-{index}"),"type":"function","function":{"name":"get_current_datetime","arguments":"{}"}})).collect::<Vec<_>>();
    for succeeds in [true, false] {
        let final_delta = if succeeds { json!({"content":"Verified report from the collected sources."}) }
            else { json!({"reasoning_content":"Still considering the sources."}) };
        let mut responses = calls.iter().map(|call|(200,sse(json!({"tool_calls":[call]}),true))).collect::<Vec<_>>();
        responses.push((200,sse(json!({"reasoning_content":"I have enough evidence but should read more."}),true)));
        responses.push((200,sse(final_delta,true)));
        let (connection, requests, worker) = server(responses);
        let directory = tempfile::tempdir().unwrap();
        let activities = Arc::new(Mutex::new(Vec::new())); let captured = activities.clone();
        let execution = ExecutionContext::headless_with_events(directory.path().into(), directory.path().into(), move |event,payload| {
            if event == "tool-activity" && payload["status"] == "completed" { captured.lock().unwrap().push(payload); }
        });
        let (_sender, stop) = watch::channel(false);
        let result = run(&connection, &execution, stop, Some(ToolAccess {root:directory.path(),brave_key:"",files_enabled:true,web_enabled:false})).await;
        worker.join().unwrap();
        if succeeds { let result=result.unwrap(); assert_eq!(result.content,"Verified report from the collected sources."); assert!(result.failure.is_none()); }
        else { assert!(result.unwrap().failure.unwrap().contains("could not answer")); }
        assert_eq!(activities.lock().unwrap().len(), MAX_TOOL_CALLS);
        let requests = requests.lock().unwrap();
        assert_eq!(requests.len(), MAX_TOOL_CALLS + 2);
        for request in &requests[MAX_TOOL_CALLS..] { assert!(request.get("tools").is_none()); }
        assert!(requests[20]["messages"].to_string().contains("Remaining tool executions: 5"));
        assert!(requests[MAX_TOOL_CALLS + 1]["messages"].to_string().contains("only final-answer retry"));
    }
}

fn stopped_sse(delta: Value, reason: &str) -> String {
    let chunk = json!({"id":"mock","object":"chat.completion.chunk","created":0,"model":"mock-model","choices":[{"index":0,"delta":delta,"finish_reason":reason}]});
    format!("data: {chunk}\n\ndata: [DONE]\n\n")
}

#[tokio::test]
async fn truncation_never_marks_a_partial_report_completed_and_preserves_the_provider_reason() {
    let (connection, _, worker) = server(vec![(200, stopped_sse(json!({"content":"A partial report"}), "length"))]);
    let directory = tempfile::tempdir().unwrap();
    let execution = ExecutionContext::headless(directory.path().into(), directory.path().into());
    let (_sender, stop) = watch::channel(false);
    let result = run(&connection, &execution, stop, None).await.unwrap(); worker.join().unwrap();
    assert_eq!(result.content, "A partial report");
    assert!(result.interrupted);
    assert!(result.failure.unwrap().contains("Provider finish reason: length"));
}

#[tokio::test]
async fn reasoning_token_limit_after_tools_gets_one_report_only_request() {
    for final_reason in ["stop", "length"] {
        let call = json!({"tool_calls":[{"index":0,"id":"clock","type":"function","function":{"name":"get_current_datetime","arguments":"{}"}}]});
        let (connection, requests, worker) = server(vec![
            (200,sse(call,true)),
            (200,stopped_sse(json!({"reasoning_content":"Considering the collected evidence"}),"length")),
            (200,stopped_sse(json!({"content":"Report from the collected evidence."}),final_reason)),
        ]);
        let directory = tempfile::tempdir().unwrap();
        let execution = ExecutionContext::headless(directory.path().into(),directory.path().into());
        let (_sender,stop) = watch::channel(false);
        let result = run(&connection,&execution,stop,Some(ToolAccess {root:directory.path(),brave_key:"",files_enabled:true,web_enabled:false})).await.unwrap();worker.join().unwrap();
        assert_eq!(result.failure.is_some(), final_reason=="length");
        let requests=requests.lock().unwrap();assert_eq!(requests.len(),3);
        assert!(requests[2].get("tools").is_none());
        assert_eq!(requests[2]["messages"].as_array().unwrap().iter().filter(|message|message["role"]=="tool").count(),1);
    }
}

#[tokio::test]
async fn scheduled_failure_saves_reported_usage_and_charges_without_a_visible_answer() {
    use crate::{conversations::{ensure_layout,load_from_root,render},tasks::ScheduledTask};
    for charge in [Some(0.002),Some(0.0),None] {
        let clock=json!({"tool_calls":[{"index":0,"id":"clock","type":"function","function":{"name":"get_current_datetime","arguments":"{}"}}]});
        let mut usage=json!({"prompt_tokens":10,"completion_tokens":4});
        if let Some(charge)=charge {usage["cost"]=charge.into();}
        let receipt=format!("data: {}\n\n",json!({"id":"mock","object":"chat.completion.chunk","choices":[],"usage":usage}));
        let first=format!("{}{}{}data: [DONE]\n\n",sse(clock,false),receipt,receipt);
        let (mut connection,requests,worker)=server(vec![(200,first),(400,json!({"error":{"message":"Cannot continue","type":"invalid_request_error"}}).to_string())]);
        connection.kind=crate::settings::ProviderKind::Openrouter;
        let directory=tempfile::tempdir().unwrap();let root=directory.path();ensure_layout(root).unwrap();
        let mut chat=conversation();
        let task:ScheduledTask=serde_json::from_value(json!({"id":"task","name":"Report","conversation_id":chat.meta.id,"prompt":"Check the time","provider_id":"mock","model":"openrouter/auto","include_last_result":false,"files_enabled":true,"enabled":true,"schedule":{"frequency":"daily","time":"09:00"}})).unwrap();
        chat.messages.push(serde_json::from_value(json!({"id":"task-task-run-user","role":"user","content":"Check the time","created_at":"2026-11-17T09:00:00Z"})).unwrap());
        std::fs::write(root.join("chat.md"),render(&chat).unwrap()).unwrap();
        let execution=ExecutionContext::headless(root.into(),root.into());let (_sender,stop)=watch::channel(false);
        let result=super::super::generate_scheduled_reply(root,chat,&task,"run",super::super::ScheduledReplyEnvironment {connection:&connection,brave_key:"",execution:&execution,stop}).await;
        worker.join().unwrap();assert!(result.is_err());assert_eq!(requests.lock().unwrap().len(),2);
        let saved=load_from_root(root,"chat").unwrap();let answer=saved.messages.last().unwrap();
        assert!(answer.content.is_empty());assert!(answer.interrupted);assert!(answer.error.is_some());
        assert_eq!(answer.cost,charge);assert_eq!(answer.input_tokens,Some(10));assert_eq!(answer.output_tokens,Some(4));
    }
}
