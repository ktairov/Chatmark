use super::{
    checkpoint::StreamCheckpoint,
    retry,
    stream::{CompletionResult, StreamEnvironment},
    tool_markup::leaked_tool_markup,
};
use crate::{chatgpt_inference, conversations::Conversation, settings::ProviderConnection};
use genai::chat::{ChatRequest, ChatRole, ContentPart};
use serde_json::{json, Value};
use std::time::{Duration, Instant};

// Build from an allowlist rather than forwarding API-key adapter parameters.
// In particular, system items, temperature, max_output_tokens and persistent
// response IDs are not accepted by the ChatGPT plan HTTP route.
fn request_body(request: &ChatRequest, model: &str, thinking: &str) -> Result<Value, String> {
    if model.trim().is_empty() {
        return Err("Choose a ChatGPT model first.".into());
    }
    if !matches!(thinking, "" | "auto") {
        return Err("ChatGPT Plan currently supports automatic Thinking only. Select Auto.".into());
    }
    if request
        .tools
        .as_ref()
        .is_some_and(|tools| !tools.is_empty())
    {
        return Err("ChatGPT Plan tool calling is not enabled yet. Turn Tools off.".into());
    }
    let mut input = Vec::new();
    for message in &request.messages {
        let role = match message.role {
            ChatRole::System => "developer",
            ChatRole::User => "user",
            ChatRole::Assistant => "assistant",
            ChatRole::Tool => return Err("ChatGPT Plan tool history is not supported yet.".into()),
        };
        let mut text = Vec::new();
        for part in message.content.clone().into_parts() {
            match part {
                ContentPart::Text(value) => text.push(value),
                ContentPart::ReasoningContent(_) | ContentPart::ThoughtSignature(_) => {},
                ContentPart::Binary(_) => return Err("ChatGPT Plan currently supports text chat only. Remove binary attachments or choose another provider.".into()),
                _ => return Err("ChatGPT Plan tool content is not supported yet. Choose another provider for this conversation.".into()),
            }
        }
        let text = text.join("\n");
        if !text.is_empty() {
            input.push(json!({"role":role,"content":text}));
        }
    }
    let mut body = json!({"model":model,"input":input,"store":false,"stream":true});
    if let Some(system) = &request.system {
        body["instructions"] = system.clone().into();
    }
    Ok(body)
}

pub(super) async fn stream_completion(
    connection: &ProviderConnection,
    conversation: &Conversation,
    mut request: ChatRequest,
    model: &str,
    environment: StreamEnvironment<'_>,
    mut checkpoint: Option<StreamCheckpoint<'_>>,
) -> Result<CompletionResult, String> {
    if environment.tools.is_some() {
        return Err("ChatGPT Plan currently supports text chat only. Turn Tools off in the composer, then retry. No request was sent.".into());
    }
    let StreamEnvironment {
        execution,
        event_id,
        mut stop,
        ..
    } = environment;
    let auth_folder = execution.chatgpt_auth_folder.as_deref().ok_or("ChatGPT Plan scheduled execution is not enabled yet. Use this connection in a desktop text chat.")?;
    let mut content = String::new();
    let mut reasoning = String::new();
    let mut attempts = 0;
    let mut markup_retry = false;
    let mut failure = None;
    let mut first_token = None;
    let mut input_tokens = None;
    let mut output_tokens = None;
    loop {
        if *stop.borrow() {
            break;
        }
        let body = request_body(&request, model, &conversation.meta.thinking_mode)?;
        let token = tokio::select! {
            result = crate::chatgpt_auth::access_token(auth_folder, &connection.id) => match result {
                Ok(token) => token,
                Err(error) => { failure=Some(error);break; }
            },
            _ = stop.changed() => break,
        };
        let round_start = content.len();
        let output = chatgpt_inference::run(
            &token,
            &body,
            Duration::from_secs(connection.timeout_seconds),
            &mut stop,
            |kind, text| {
                first_token.get_or_insert_with(Instant::now);
                if kind == "content" {
                    content.push_str(text);
                } else {
                    reasoning.push_str(text);
                }
                if let Some(checkpoint) = checkpoint.as_mut() {
                    checkpoint.save(&content, &reasoning, true)?;
                }
                execution.emit(
                    "generation-chunk",
                    json!({"conversation_id":event_id,"kind":kind,"delta":text}),
                );
                Ok(())
            },
        )
        .await;
        if *stop.borrow() {
            break;
        }
        if let Some(offset) = leaked_tool_markup(&content[round_start..]) {
            content.truncate(round_start + offset);
            if let Some(checkpoint) = checkpoint.as_mut() {
                checkpoint.save(&content, &reasoning, true)?;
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
            if markup_retry {
                failure = Some("ChatGPT returned tool protocol markup after one correction. The partial answer was saved.".into());
                break;
            }
            markup_retry = true;
            let system = request.system.take().unwrap_or_default();
            request.system = Some(format!("{system}\nYour previous response contained tool protocol instead of an answer. Tools are unavailable. This is the only format-correction retry: return a normal final text answer based on the supplied context, or explain what information is missing. Do not promise to fetch more information or output any tool markup."));
            content.truncate(round_start);
            if let Some(checkpoint) = checkpoint.as_mut() {
                checkpoint.save(&content, &reasoning, true)?;
            }
            execution.emit(
                "generation-chunk",
                json!({"conversation_id":event_id,"kind":"content-reset","delta":content}),
            );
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
        }
        if markup_retry && super::tool_session::unfinished_tool_plan(&content[round_start..]) {
            failure =
                Some("ChatGPT did not provide a final answer after the format correction.".into());
        }
        input_tokens = output.input_tokens;
        output_tokens = output.output_tokens;
        break;
    }
    execution.emit(
        "generation-chunk",
        json!({"conversation_id":event_id,"kind":"status","delta":""}),
    );
    let interrupted = *stop.borrow() || failure.is_some();
    if content.trim().is_empty() {
        return Err(failure.unwrap_or_else(|| {
            if *stop.borrow() {
                "Generation stopped before a response was received.".into()
            } else {
                "ChatGPT returned no text answer.".into()
            }
        }));
    }
    if let Some(checkpoint) = checkpoint.as_mut() {
        checkpoint.save(&content, &reasoning, interrupted)?;
    }
    // Usage for a recovered final request does not describe earlier partial text.
    let measured = if attempts == 0 { output_tokens } else { None }.unwrap_or_else(|| {
        ((content.chars().count() + reasoning.chars().count()) as u64).div_ceil(4)
    });
    let speed = first_token.and_then(|started| {
        let elapsed = started.elapsed().as_secs_f64();
        (elapsed > 0.0).then_some(measured as f64 / elapsed)
    });
    Ok(CompletionResult {
        content,
        reasoning,
        interrupted,
        failure,
        input_tokens,
        output_tokens: Some(measured),
        tokens_per_second: speed,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use genai::chat::ChatMessage;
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
    fn rejects_unsupported_options_instead_of_silently_dropping_context() {
        assert!(request_body(&ChatRequest::from_user("Hello"), "model", "high").is_err());
        assert!(request_body(&ChatRequest::from_user("Hello"), "", "auto").is_err());
        let request = ChatRequest::new(vec![ChatMessage::user(vec![
            ContentPart::from_binary_base64("image/png", "AA==", None),
        ])]);
        assert!(request_body(&request, "model", "auto")
            .unwrap_err()
            .contains("binary attachments"));
    }
}
