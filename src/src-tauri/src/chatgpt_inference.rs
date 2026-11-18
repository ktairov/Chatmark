//! ChatGPT plan transport is intentionally separate from API-key providers.
//! Only documented public endpoints and an allowlisted request body are used.
use futures_util::StreamExt;
use reqwest::{Client, Response};
use serde::Serialize;
use serde_json::{json, Value};
use std::time::Duration;
use tauri::AppHandle;
use tokio::sync::watch;

const API: &str = "https://api.openai.com/v1";
const MAX_EVENT: usize = 2 * 1024 * 1024;

#[derive(Debug)]
pub(crate) struct Failure {
    pub message: String,
    pub retryable: bool,
    pub after: Option<Duration>,
}
impl Failure {
    pub(crate) fn local(message: impl Into<String>) -> Self {
        Self {
            message: message.into(),
            retryable: false,
            after: None,
        }
    }
    fn network() -> Self {
        Self {
            message: "ChatGPT connection interrupted before response.completed.".into(),
            retryable: true,
            after: None,
        }
    }
}

#[derive(Default)]
pub(crate) struct Output {
    pub text: String,
    pub reasoning: String,
    pub completed: bool,
    pub input_tokens: Option<u64>,
    pub output_tokens: Option<u64>,
    pub failure: Option<Failure>,
    pub incomplete_reason: Option<String>,
    pub items: Vec<Value>,
    completed_items: std::collections::BTreeMap<u64, Value>,
    tool_progress: std::collections::BTreeMap<u64, ToolProgress>,
    progress_events: u64,
    visible_status: String,
}

#[derive(Default)]
struct ToolProgress {
    name: String,
    characters: usize,
    reported: usize,
}

fn client(timeout: Duration) -> Result<Client, String> {
    Client::builder()
        .redirect(reqwest::redirect::Policy::none())
        .timeout(timeout)
        .build()
        .map_err(|_| "Cannot initialize ChatGPT transport.".into())
}

fn diagnostic(value: &Value, status: Option<u16>, request_id: &str) -> Failure {
    let error = value
        .get("error")
        .or_else(|| {
            value
                .get("response")
                .and_then(|response| response.get("error"))
        })
        .unwrap_or(value);
    let code = error["code"].as_str().unwrap_or("request_failed");
    let param = error["param"].as_str().unwrap_or("");
    let message = error["message"]
        .as_str()
        .or_else(|| value["detail"].as_str())
        .unwrap_or("The request could not be completed.");
    let guidance = match code {
        "subscription_sharing_usage_limit_exceeded" => "Check ChatGPT Settings → Usage; an application-specific limit may apply. No reset time was reported.",
        "subscription_sharing_user_not_eligible" => "Plan usage is unavailable for this account, workspace or policy.",
        "subscription_sharing_unsupported_capability" => "This model or request capability is not supported by ChatGPT plan usage.",
        "subscription_sharing_route_not_supported" => "The ChatGPT plan route is not available for this request.",
        "chatpass_v2_scope_not_authorized" | "chatpass_v2_invalid_authorization_context" => "Check the selected account and its granted plan permission.",
        _ => "No API-key fallback was used.",
    };
    let retryable = matches!(
        code,
        "subscription_sharing_usage_unavailable" | "subscription_sharing_user_unavailable"
    ) || (code == "request_failed"
        && status.is_some_and(|status| matches!(status, 429 | 502 | 503 | 504)));
    Failure { message: format!("ChatGPT request failed (HTTP {}, code {code}, param {param}, request {request_id}): {} {guidance}", status.map(|status| status.to_string()).unwrap_or_else(|| "stream".into()), message.chars().take(800).collect::<String>()), retryable, after: None }
}

async fn http_failure(response: Response, token: &str) -> Failure {
    let status = response.status().as_u16();
    let request_id = response
        .headers()
        .get("x-request-id")
        .and_then(|value| value.to_str().ok())
        .unwrap_or("unavailable")
        .to_owned();
    let after = response
        .headers()
        .get("retry-after")
        .and_then(|value| value.to_str().ok())
        .and_then(|value| value.parse::<u64>().ok())
        .map(Duration::from_secs);
    let value = bounded_json(response)
        .await
        .unwrap_or_else(|_| json!({"detail":"Non-JSON or oversized error response."}));
    let mut failure = diagnostic(&value, Some(status), &request_id);
    failure.message = failure.message.replace(token, "[redacted]");
    failure.after = after;
    failure
}

async fn bounded_json(response: Response) -> Result<Value, String> {
    let mut stream = response.bytes_stream();
    let mut body = Vec::new();
    while let Some(chunk) = stream.next().await {
        let chunk = chunk.map_err(|_| "Cannot read ChatGPT response.")?;
        if body.len() + chunk.len() > MAX_EVENT {
            return Err("ChatGPT response is too large.".into());
        }
        body.extend_from_slice(&chunk);
    }
    serde_json::from_slice(&body).map_err(|_| "Invalid ChatGPT JSON response.".into())
}

pub(crate) async fn catalog(token: &str, timeout: Duration) -> Result<Value, String> {
    let response = client(timeout)?
        .get(format!("{API}/models"))
        .bearer_auth(token)
        .send()
        .await
        .map_err(|_| "Cannot reach the ChatGPT model catalog.")?;
    if !response.status().is_success() {
        return Err(http_failure(response, token).await.message);
    }
    bounded_json(response).await
}

impl Output {
    fn status(&mut self, text: String, emit: &mut impl FnMut(&str, &str) -> Result<(), String>) -> Result<(), Failure> {
        if self.visible_status != text {
            emit("status", &text).map_err(Failure::local)?;
            self.visible_status = text;
        }
        Ok(())
    }

    fn argument_progress(&mut self, index: u64, delta: &str, emit: &mut impl FnMut(&str, &str) -> Result<(), String>) -> Result<(), Failure> {
        if delta.is_empty() { return Ok(()); }
        self.progress_events += 1;
        let progress = self.tool_progress.entry(index).or_default();
        progress.characters += delta.chars().count();
        if progress.reported == 0 || progress.characters.saturating_sub(progress.reported) >= 1024 {
            progress.reported = progress.characters;
            let label = if progress.name == "create_article" {"Preparing article…"} else {"Preparing tool call…"};
            let status = format!("{label} · {} characters", progress.characters);
            self.status(status, emit)?;
        }
        Ok(())
    }

    fn event(
        &mut self,
        data: &str,
        emit: &mut impl FnMut(&str, &str) -> Result<(), String>,
    ) -> Result<(), Failure> {
        // [DONE] is not a success marker on the Responses route.
        if data == "[DONE]" {
            return Ok(());
        }
        let event: Value = serde_json::from_str(data)
            .map_err(|_| Failure::local("Invalid ChatGPT stream event."))?;
        if matches!(event["type"].as_str(),Some("response.completed"|"response.incomplete"|"response.failed")) {
            self.input_tokens=event["response"]["usage"]["input_tokens"].as_u64().or(self.input_tokens);
            self.output_tokens=event["response"]["usage"]["output_tokens"].as_u64().or(self.output_tokens);
        }
        match event["type"].as_str().unwrap_or("") {
            "response.output_item.added" => {
                self.progress_events += 1;
                if event["item"]["type"] == "function_call" {
                    let index = event["output_index"].as_u64().ok_or_else(||Failure::local("Missing ChatGPT output item index."))?;
                    let name = event["item"]["name"].as_str().unwrap_or("");
                    let name = name.strip_prefix("chatmark.").unwrap_or(name).to_owned();
                    let label = if name == "create_article" {"Preparing article…"} else {"Preparing tool call…"};
                    self.tool_progress.insert(index, ToolProgress {name,..Default::default()});
                    self.status(label.into(), emit)?;
                }
            }
            "response.function_call_arguments.delta" => {
                let index = event["output_index"].as_u64().ok_or_else(||Failure::local("Missing ChatGPT tool argument index."))?;
                self.argument_progress(index, event["delta"].as_str().unwrap_or(""), emit)?;
            }
            "response.function_call_arguments.done" => { self.progress_events += 1; }
            "response.output_text.delta"
            | "response.reasoning_summary_text.delta"
            | "response.reasoning_text.delta" => {
                let text = event["delta"].as_str().unwrap_or("");
                if !text.is_empty() {self.progress_events += 1;}
                self.status(String::new(), emit)?;
                let kind = if event["type"] == "response.output_text.delta" {
                    "content"
                } else {
                    "reasoning"
                };
                if kind == "content" {
                    self.text.push_str(text);
                } else {
                    self.reasoning.push_str(text);
                }
                emit(kind, text).map_err(Failure::local)?;
            }
            "response.output_item.done" => {
                self.progress_events += 1;
                let index = event["output_index"]
                    .as_u64()
                    .ok_or_else(|| Failure::local("Missing ChatGPT output item index."))?;
                self.completed_items.insert(index, event["item"].clone());
            }
            "response.failed" | "error" => return Err(diagnostic(&event, None, "unavailable")),
            "response.incomplete" => {
                self.incomplete_reason = event["response"]["incomplete_details"]["reason"].as_str().map(str::to_owned);
                return Err(Failure::local(format!(
                    "ChatGPT response incomplete: {}.",
                    event["response"]["incomplete_details"]["reason"]
                        .as_str()
                        .unwrap_or("unspecified")
                )))
            }
            "response.completed" => {
                if event["response"]["status"]
                    .as_str()
                    .is_some_and(|status| status != "completed")
                {
                    return Err(Failure::local(
                        "ChatGPT terminal response was not completed.",
                    ));
                }
                self.items = event["response"]["output"]
                    .as_array()
                    // Some terminal events omit items already delivered as done.
                    // An empty array must not erase finalized tool calls or reasoning.
                    .filter(|items| !items.is_empty())
                    .cloned()
                    .unwrap_or_else(|| self.completed_items.values().cloned().collect());
                self.completed = true;
                self.status(String::new(), emit)?;
                self.input_tokens = event["response"]["usage"]["input_tokens"].as_u64();
                self.output_tokens = event["response"]["usage"]["output_tokens"].as_u64();
            }
            _ => {}
        }
        Ok(())
    }
}

pub(crate) async fn run(
    token: &str,
    body: &Value,
    timeout: Duration,
    stop: &mut watch::Receiver<bool>,
    emit: impl FnMut(&str, &str) -> Result<(), String>,
) -> Output {
    run_at(API, token, body, timeout, stop, emit).await
}

#[cfg(test)]
pub(crate) async fn run_mock(
    api: &str,
    token: &str,
    body: &Value,
    timeout: Duration,
    stop: &mut watch::Receiver<bool>,
    emit: impl FnMut(&str, &str) -> Result<(), String>,
) -> Output {
    run_at(api, token, body, timeout, stop, emit).await
}

async fn run_at(
    api: &str,
    token: &str,
    body: &Value,
    timeout: Duration,
    stop: &mut watch::Receiver<bool>,
    mut emit: impl FnMut(&str, &str) -> Result<(), String>,
) -> Output {
    let mut output = Output::default();
    if *stop.borrow() {
        return output;
    }
    // The configured timeout limits inactivity, not the whole response: article
    // Markdown is generated inside function arguments and may take minutes.
    let http = match Client::builder()
        .redirect(reqwest::redirect::Policy::none())
        .connect_timeout(timeout.min(Duration::from_secs(30)))
        .read_timeout(timeout)
        .timeout(Duration::from_secs(30 * 60))
        .build() {
        Ok(client) => client,
        Err(_) => {
            output.failure = Some(Failure::local("Cannot initialize ChatGPT transport."));
            return output;
        }
    };
    let response = tokio::select! {
        result = http.post(format!("{api}/responses")).bearer_auth(token).json(body).send() => result,
        _ = stop.changed() => return output,
    };
    let response = match response {
        Ok(response) => response,
        Err(_) => {
            output.failure = Some(Failure::network());
            return output;
        }
    };
    if !response.status().is_success() {
        output.failure = Some(
            tokio::select! { failure = http_failure(response, token) => failure, _ = stop.changed() => return output },
        );
        return output;
    }
    let request_id = response
        .headers()
        .get("x-request-id")
        .and_then(|value| value.to_str().ok())
        .unwrap_or("unavailable")
        .to_owned();
    let mut stream = response.bytes_stream();
    let mut pending = Vec::new();
    let mut data = String::new();
    let mut progress_deadline = tokio::time::Instant::now() + timeout;
    'stream: loop {
        let chunk = tokio::select! {
            chunk = stream.next() => chunk,
            _ = stop.changed() => break,
            _ = tokio::time::sleep_until(progress_deadline) => {
                output.failure = Some(Failure {message:"ChatGPT stream stopped making progress before response.completed.".into(),retryable:true,after:None});
                break;
            }
        };
        let Some(chunk) = chunk else { break };
        let chunk = match chunk {
            Ok(chunk) => chunk,
            Err(_) => {
                output.failure = Some(Failure::network());
                break;
            }
        };
        pending.extend_from_slice(&chunk);
        while let Some(end) = pending.iter().position(|byte| *byte == b'\n') {
            let line: Vec<_> = pending.drain(..=end).collect();
            let line = match std::str::from_utf8(&line) {
                Ok(line) => line.trim_end_matches(['\n', '\r']),
                Err(_) => {
                    output.failure = Some(Failure::local("Invalid UTF-8 in ChatGPT stream."));
                    break 'stream;
                }
            };
            if let Some(value) = line.strip_prefix("data:") {
                if !data.is_empty() {
                    data.push('\n');
                }
                data.push_str(value.strip_prefix(' ').unwrap_or(value));
            } else if line.is_empty() && !data.is_empty() {
                let previous_progress = output.progress_events;
                if let Err(mut failure) = output.event(&data, &mut emit) {
                    failure.message = format!(
                        "{} Request ID: {request_id}",
                        failure.message.replace(token, "[redacted]")
                    );
                    output.failure = Some(failure);
                    break 'stream;
                }
                if output.progress_events != previous_progress {progress_deadline = tokio::time::Instant::now() + timeout;}
                data.clear();
                if *stop.borrow() {
                    break 'stream;
                }
                if output.completed {
                    break 'stream;
                }
            }
            if data.len() > MAX_EVENT {
                output.failure = Some(Failure::local("ChatGPT stream event is too large."));
                break 'stream;
            }
        }
        if pending.len() > MAX_EVENT {
            output.failure = Some(Failure::local("ChatGPT stream line is too large."));
            break;
        }
    }
    if !output.completed && output.failure.is_none() && !*stop.borrow() {
        output.failure = Some(Failure::network());
    }
    // A completed transport turn need not contain text. The generation driver
    // decides whether to execute calls, request one correction, or fail the answer.
    output
}

#[derive(Serialize)]
pub(crate) struct ConnectionTest {
    model: String,
    message: String,
}

#[tauri::command]
pub(crate) async fn chatgpt_test_connection(
    provider_id: String,
    model: String,
    app: AppHandle,
) -> Result<ConnectionTest, String> {
    let connection = crate::settings::provider(&app, &provider_id)?;
    if !matches!(connection.kind, crate::settings::ProviderKind::Chatgpt) {
        return Err("This connection is not a ChatGPT Plan provider.".into());
    }
    let models = crate::provider_catalog::chatgpt_models(&app, &connection).await?;
    if !models.iter().any(|candidate| candidate.id == model) {
        return Err("Choose a model from the current ChatGPT account catalog.".into());
    }
    let token = crate::chatgpt_auth::access_for_app(&app, &provider_id).await?;
    let (_sender, mut stop) = watch::channel(false);
    let output = run(&token, &json!({"model":model,"input":[{"role":"user","content":"Reply with exactly OK."}],"store":false,"stream":true}), Duration::from_secs(30), &mut stop, |_, _| Ok(())).await;
    if let Some(failure) = output.failure {
        return Err(failure.message);
    }
    if output.items.iter().any(|item| {
        item["type"]
            .as_str()
            .is_some_and(|kind| kind.ends_with("_call"))
    }) {
        return Err(
            "ChatGPT connection test returned a tool call instead of a text answer.".into(),
        );
    }
    if !output.completed {
        return Err("ChatGPT connection test did not complete.".into());
    }
    if output.text.trim().is_empty() {
        return Err("ChatGPT connection test completed without a text answer.".into());
    }
    Ok(ConnectionTest { model, message: "Connection verified: a text response completed successfully. This does not guarantee remaining usage for future requests.".into() })
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Write;

    fn event(value: Value) -> String {
        format!("data: {value}\n\n")
    }
    fn paced_stream(chunks: Vec<String>, pause: Duration) -> (String, std::thread::JoinHandle<()>) {
        let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        let url = format!("http://{}",listener.local_addr().unwrap());
        let worker = std::thread::spawn(move || {
            let mut socket = crate::test_support::accept(&listener);
            crate::test_support::read_request(&mut socket);
            let length: usize = chunks.iter().map(String::len).sum();
            write!(socket,"HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nContent-Length: {length}\r\nConnection: close\r\n\r\n").unwrap();
            for chunk in chunks {
                if socket.write_all(chunk.as_bytes()).is_err() {break;}
                std::thread::sleep(pause);
            }
        });
        (url,worker)
    }

    #[tokio::test]
    async fn active_article_arguments_outlive_timeout_and_report_progress_without_leaking_content() {
        let arguments = json!({"title":"Article","content":"Private source material. ".repeat(1000)}).to_string();
        let call = json!({"type":"function_call","id":"fc_article","call_id":"article","name":"create_article","arguments":arguments});
        let mut chunks = vec![event(json!({"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","name":"create_article","call_id":"article"}}))];
        for chunk in arguments.as_bytes().chunks(3000) {
            chunks.push(event(json!({"type":"response.function_call_arguments.delta","output_index":0,"delta":std::str::from_utf8(chunk).unwrap()})));
        }
        chunks.push(format!("{}{}",event(json!({"type":"response.output_item.done","output_index":0,"item":call})),done()));
        let (url,worker) = paced_stream(chunks,Duration::from_millis(100));
        let (_sender,mut stop) = watch::channel(false);
        let mut progress = Vec::new();
        let output = run_at(&url,"mock-secret",&json!({}),Duration::from_millis(500),&mut stop,|kind,text|{progress.push((kind.to_owned(),text.to_owned()));Ok(())}).await;
        worker.join().unwrap();
        assert!(output.completed,"{:?}",output.failure);assert!(output.failure.is_none());
        assert_eq!(output.items,vec![call]);assert!(output.text.is_empty());assert!(output.reasoning.is_empty());
        assert!(progress.iter().any(|(kind,text)|kind=="status"&&text.starts_with("Preparing article… · ")));
        assert!(progress.iter().all(|(kind,text)|kind=="status"&&!text.contains("Private source")));
        assert_eq!(progress.last(),Some(&("status".into(),String::new())));
    }

    #[tokio::test]
    async fn keepalive_comments_do_not_hide_a_stalled_response() {
        let (url,worker) = paced_stream(vec![": keepalive\n\n".into();20],Duration::from_millis(50));
        let (_sender,mut stop) = watch::channel(false);
        let output = run_at(&url,"mock-secret",&json!({}),Duration::from_millis(400),&mut stop,|_,_|Ok(())).await;
        worker.join().unwrap();
        assert!(!output.completed);assert!(output.items.is_empty());
        let failure = output.failure.unwrap();assert!(failure.retryable);assert!(failure.message.contains("progress"));
    }
    fn done() -> String {
        event(
            json!({"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":11,"output_tokens":3}}}),
        )
    }

    fn mock_response(status: u16, body: String) -> (String, std::thread::JoinHandle<()>) {
        use crate::test_support::{serve, Response};
        serve(vec![Response::new(status, "text/event-stream", body)
            .header("x-request-id", "req-mock")
            .header("Retry-After", "12")
            .allow_disconnect()], |_| {})
    }

    #[tokio::test]
    async fn eof_after_partial_output_is_recoverable_but_never_completed() {
        let (url, worker) = mock_response(
            200,
            event(json!({"type":"response.output_text.delta","delta":"Partial answer"})),
        );
        let (_sender, mut stop) = watch::channel(false);
        let output = run_at(
            &url,
            "mock-secret",
            &json!({}),
            Duration::from_secs(5),
            &mut stop,
            |_, _| Ok(()),
        )
        .await;
        worker.join().unwrap();
        assert_eq!(output.text, "Partial answer");
        assert!(!output.completed);
        assert!(output.failure.unwrap().retryable);
    }

    #[tokio::test]
    async fn http_usage_limit_does_not_retry_and_redacts_the_credential() {
        let (url,worker)=mock_response(429,json!({"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"Denied mock-secret"}}).to_string());
        let (_sender, mut stop) = watch::channel(false);
        let output = run_at(
            &url,
            "mock-secret",
            &json!({}),
            Duration::from_secs(5),
            &mut stop,
            |_, _| Ok(()),
        )
        .await;
        worker.join().unwrap();
        let error = output.failure.unwrap();
        assert!(!error.retryable);
        assert_eq!(error.after, Some(Duration::from_secs(12)));
        assert!(error.message.contains("req-mock"));
        assert!(!error.message.contains("mock-secret"));
    }

    #[tokio::test]
    async fn stop_after_a_text_delta_preserves_partial_output_without_claiming_completion() {
        let (url, worker) = mock_response(
            200,
            format!(
                "{}{}",
                event(json!({"type":"response.output_text.delta","delta":"Partial"})),
                done()
            ),
        );
        let (sender, mut stop) = watch::channel(false);
        let output = run_at(
            &url,
            "mock-secret",
            &json!({}),
            Duration::from_secs(5),
            &mut stop,
            |_, _| {
                sender.send(true).unwrap();
                Ok(())
            },
        )
        .await;
        worker.join().unwrap();
        assert_eq!(output.text, "Partial");
        assert!(!output.completed);
        assert!(output.failure.is_none());
    }

    #[tokio::test]
    async fn streams_split_utf8_and_waits_for_completed_with_usage() {
        let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        let url = format!("http://{}", listener.local_addr().unwrap());
        let body = json!({"model":"mock","input":[{"role":"user","content":"Hello"}],"store":false,"stream":true});
        let expected = body.clone();
        let worker = std::thread::spawn(move || {
            let mut socket = crate::test_support::accept(&listener);
            let request = crate::test_support::read_request(&mut socket);
            assert_eq!(request.header("authorization"), Some("Bearer mock-secret"));
            assert_eq!(request.json(), expected);
            let text = format!(
                "{}{}{}",
                event(json!({"type":"response.reasoning_summary_text.delta","delta":"Checking"})),
                event(json!({"type":"response.output_text.delta","delta":"Hello 🦀"})),
                done()
            );
            write!(socket,"HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",text.len()).unwrap();
            for byte in text.bytes() {
                socket.write_all(&[byte]).unwrap();
            }
        });
        let (_sender, mut stop) = watch::channel(false);
        let mut chunks = Vec::new();
        let output = run_at(
            &url,
            "mock-secret",
            &body,
            Duration::from_secs(5),
            &mut stop,
            |kind, text| {
                chunks.push((kind.to_owned(), text.to_owned()));
                Ok(())
            },
        )
        .await;
        worker.join().unwrap();
        assert!(output.completed);
        assert!(output.failure.is_none());
        assert_eq!(output.text, "Hello 🦀");
        assert_eq!(output.reasoning, "Checking");
        assert_eq!(output.input_tokens, Some(11));
        assert_eq!(output.output_tokens, Some(3));
        assert_eq!(chunks.len(), 2);
    }

    #[test]
    fn partial_text_is_not_success_when_usage_error_arrives_later() {
        let mut output = Output::default();
        let mut emit = |_: &str, _: &str| Ok(());
        output
            .event(
                &json!({"type":"response.output_text.delta","delta":"Partial"}).to_string(),
                &mut emit,
            )
            .unwrap();
        let failure=output.event(&json!({"type":"response.failed","response":{"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"Limit reached"}}}).to_string(),&mut emit).unwrap_err();
        assert!(!failure.retryable);
        assert!(failure.message.contains("Settings → Usage"));
        assert!(!output.completed);
        assert_eq!(output.text, "Partial");
    }

    #[test]
    fn rejects_incomplete_errors_and_false_terminal_success() {
        for event in [
            json!({"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"}}}),
            json!({"type":"error","error":{"code":"invalid_request_error","message":"Invalid request"}}),
            json!({"type":"response.completed","response":{"status":"incomplete"}}),
        ] {
            let mut output = Output::default();
            assert!(output
                .event(&event.to_string(), &mut |_, _| Ok(()))
                .is_err());
            assert!(!output.completed);
        }
        let mut output = Output::default();
        output.event("[DONE]", &mut |_, _| Ok(())).unwrap();
        assert!(!output.completed);
    }

    #[test]
    fn retains_only_finalized_output_items_and_accepts_tool_only_completion() {
        let mut output = Output::default();
        let mut emit = |_: &str, _: &str| Ok(());
        output.event(&json!({"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","encrypted_content":"partial"}}).to_string(),&mut emit).unwrap();
        let reasoning = json!({"type":"reasoning","encrypted_content":"complete","summary":[]});
        let call = json!({"type":"function_call","call_id":"clock","name":"get_current_datetime","arguments":"{}"});
        for (index, item) in [reasoning.clone(), call.clone()].into_iter().enumerate() {
            output
                .event(
                    &json!({"type":"response.output_item.done","output_index":index,"item":item})
                        .to_string(),
                    &mut emit,
                )
                .unwrap();
        }
        assert!(output.items.is_empty());
        assert!(!output.completed);
        output
            .event(done().strip_prefix("data: ").unwrap().trim(), &mut emit)
            .unwrap();
        assert!(output.completed);
        assert_eq!(output.items, vec![reasoning, call]);
    }

    #[test]
    fn empty_terminal_output_does_not_discard_finalized_calls_or_reasoning() {
        let reasoning = json!({"type":"reasoning","id":"rs_test","encrypted_content":"final-reasoning","summary":[]});
        let call = json!({"type":"function_call","id":"fc_test","call_id":"clock","name":"get_current_datetime","arguments":"{}"});
        for terminal in [
            json!([]),
            Value::Null,
            json!([reasoning.clone(), call.clone()]),
        ] {
            let mut output = Output::default();
            for (index, item) in [reasoning.clone(), call.clone()].into_iter().enumerate() {
                output.event(&json!({"type":"response.output_item.done","output_index":index,"item":item}).to_string(),&mut |_,_|Ok(())).unwrap();
            }
            output.event(&json!({"type":"response.completed","response":{"status":"completed","output":terminal}}).to_string(),&mut |_,_|Ok(())).unwrap();
            assert!(output.completed);
            assert_eq!(output.items, vec![reasoning.clone(), call.clone()]);
        }
    }

    #[test]
    fn distinguishes_admission_permission_usage_and_temporary_failures() {
        let restricted = diagnostic(&json!({"detail":"Region restricted"}), Some(403), "req-1");
        assert!(!restricted.retryable);
        assert!(restricted.message.contains("Region restricted"));
        assert!(restricted.message.contains("req-1"));
        for code in [
            "subscription_sharing_user_not_eligible",
            "subscription_sharing_usage_limit_exceeded",
            "subscription_sharing_unsupported_capability",
            "chatpass_v2_scope_not_authorized",
        ] {
            assert!(
                !diagnostic(
                    &json!({"error":{"code":code,"param":"tools"}}),
                    Some(429),
                    "req"
                )
                .retryable
            );
        }
        assert!(
            diagnostic(
                &json!({"error":{"code":"subscription_sharing_usage_unavailable"}}),
                None,
                "req"
            )
            .retryable
        );
    }

    #[tokio::test]
    async fn stop_before_request_never_contacts_the_server() {
        let (sender, mut stop) = watch::channel(false);
        sender.send(true).unwrap();
        let result = run_at(
            "http://127.0.0.1:1",
            "secret",
            &json!({}),
            Duration::from_secs(1),
            &mut stop,
            |_, _| panic!("No delta expected"),
        )
        .await;
        assert!(!result.completed);
        assert!(result.failure.is_none());
    }
}
