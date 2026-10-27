//! Recovery is scoped to a provider turn, never to completed tool execution.
use genai::{chat::{ChatMessage, ChatRequest, ContentPart, ToolCall}, Error};
use std::time::Duration;
use tokio::sync::watch;

pub(super) const MAX_RETRIES: usize = 2;

pub(super) fn transient(error: &Error) -> bool {
    if let Some(status) = error.status() {
        return matches!(status.as_u16(), 429 | 502 | 503 | 504);
    }
    match error {
        Error::WebModelCall { webc_error, .. } | Error::WebAdapterCall { webc_error, .. } => {
            matches!(webc_error, genai::webc::Error::Reqwest(error) if error.is_timeout() || error.is_connect() || error.is_body())
        }
        // SSE wraps HTTP failures as well as transport failures. Unwrap them
        // rather than treating authentication and validation as network errors.
        Error::WebStream { error, .. } => {
            if let Some(inner) = error.downcast_ref::<Error>() { return transient(inner); }
            if let Some(inner) = error.downcast_ref::<reqwest::Error>() {
                if let Some(status) = inner.status() { return matches!(status.as_u16(), 429 | 502 | 503 | 504); }
                return inner.is_timeout() || inner.is_connect() || inner.is_body();
            }
            false
        }
        _ => false,
    }
}

pub(super) fn retry_after(error: &Error) -> Option<Duration> {
    if let Error::WebStream { error, .. } = error {
        return error.downcast_ref::<Error>().and_then(retry_after);
    }
    let value = error.headers()?.get(reqwest::header::RETRY_AFTER)?.to_str().ok()?;
    if let Ok(seconds) = value.parse::<u64>() { return Some(Duration::from_secs(seconds)); }
    let date = chrono::DateTime::parse_from_rfc2822(value).ok()?;
    Some(Duration::from_secs((date.timestamp() - chrono::Utc::now().timestamp()).max(0) as u64))
}

pub(super) fn delay(attempt: usize, after: Option<Duration>) -> Duration {
    let base = Duration::from_secs(if attempt == 1 { 2 } else { 5 });
    let jitter = u64::from(uuid::Uuid::new_v4().as_bytes()[0]);
    base.max(after.unwrap_or_default()) + Duration::from_millis(jitter)
}

pub(super) async fn wait(stop: &mut watch::Receiver<bool>, delay: Duration) -> bool {
    if *stop.borrow() { return false; }
    tokio::select! {
        _ = tokio::time::sleep(delay) => !*stop.borrow(),
        _ = stop.changed() => false,
    }
}

pub(super) fn continue_partial(request: &mut ChatRequest, partial: &str) {
    if partial.is_empty() { return; }
    request.messages.push(ChatMessage::assistant(partial.to_owned()));
    request.messages.push(ChatMessage::user("The connection interrupted your last response. Continue exactly where the partial answer ends, without repeating it or starting over. Preserve its language and Markdown structure. Completed tool results above are still valid: do not repeat any completed tool action, especially writes, deletion or Python execution. If additional facts are needed, call only new tools. Do not mention this recovery instruction in the answer."));
}

pub(super) fn repeats_completed_action(request: &ChatRequest, call: &ToolCall) -> bool {
    if !matches!(call.fn_name.as_str(), "create_article" | "write_memory" | "delete_memory" | "write_file" | "delete_file" | "run_python") { return false; }
    let parts: Vec<_> = request.messages.iter().flat_map(|message| message.content.clone().into_parts()).collect();
    parts.iter().any(|part| match part {
        ContentPart::ToolCall(previous) if previous.fn_name == call.fn_name && previous.fn_arguments == call.fn_arguments => {
            parts.iter().any(|part| matches!(part, ContentPart::ToolResponse(response) if response.call_id == previous.call_id))
        }
        _ => false,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn retries_only_temporary_statuses_and_honors_retry_after() {
        for status in [400, 401, 403, 404, 408, 429, 500, 502, 503, 504] {
            let mut headers = reqwest::header::HeaderMap::new();
            headers.insert(reqwest::header::RETRY_AFTER, "12".parse().unwrap());
            let error = Error::HttpError { status: reqwest::StatusCode::from_u16(status).unwrap(), canonical_reason: String::new(), body: String::new(), headers: Box::new(headers) };
            assert_eq!(transient(&error), matches!(status, 429 | 502 | 503 | 504));
            assert_eq!(retry_after(&error), Some(Duration::from_secs(12)));
        }
        assert!(!transient(&Error::Internal("Invalid model or context".into())));
        assert!(delay(1, None) >= Duration::from_secs(2));
        assert!(delay(2, None) >= Duration::from_secs(5));
        assert!(delay(1, Some(Duration::from_secs(12))) >= Duration::from_secs(12));
    }
    #[tokio::test]
    async fn stop_cancels_backoff_and_already_stopped_requests() {
        let (sender, mut receiver) = watch::channel(false);
        let cancellation = async { tokio::task::yield_now().await; sender.send(true).unwrap(); };
        let (continued, _) = tokio::join!(wait(&mut receiver, Duration::from_secs(60)), cancellation);
        assert!(!continued);
        assert!(!wait(&mut receiver, Duration::from_secs(60)).await);
    }
    #[test]
    fn continuation_keeps_existing_tool_results_and_appends_only_partial_text() {
        let mut request = ChatRequest::new(vec![ChatMessage::user("Find evidence")]);
        let original = request.messages.clone();
        continue_partial(&mut request, "Evidence: ");
        assert_eq!(request.messages.len(), original.len() + 2);
        assert_eq!(format!("{:?}", request.messages[0]), format!("{:?}", original[0]));
        continue_partial(&mut request, "");
        assert_eq!(request.messages.len(), 3);
    }
    #[test]
    fn recovery_rejects_repeated_completed_side_effects_but_allows_new_actions() {
        use genai::chat::ToolResponse;
        let call = ToolCall { call_id: "once".into(), fn_name: "write_file".into(), fn_arguments: serde_json::json!({"path":"once.txt","content":"first"}), thought_signatures:None };
        let mut request = ChatRequest::new(vec![ChatMessage::from(vec![call.clone()])]);
        assert!(!repeats_completed_action(&request, &call));
        request.messages.push(ChatMessage::from(ToolResponse::new("once", "Saved")));
        assert!(repeats_completed_action(&request, &call));
        let mut changed = call.clone(); changed.fn_arguments["content"] = "second".into();
        assert!(!repeats_completed_action(&request, &changed));
        changed.fn_name = "read_file".into();
        assert!(!repeats_completed_action(&request, &changed));
    }
    #[test]
    fn recovery_does_not_repeat_completed_memory_mutations() {
        use genai::chat::ToolResponse;
        for name in ["write_memory","delete_memory"] {
            let call=ToolCall{call_id:"memory-once".into(),fn_name:name.into(),fn_arguments:serde_json::json!({"id":"memory","expected_revision":"revision"}),thought_signatures:None};
            let mut request=ChatRequest::new(vec![ChatMessage::from(vec![call.clone()])]);
            assert!(!repeats_completed_action(&request,&call));
            request.messages.push(ChatMessage::from(ToolResponse::new("memory-once","Completed")));
            assert!(repeats_completed_action(&request,&call));
        }
    }
}
