use super::checkpoint::StreamDraft;
use super::retry;
use super::tool_markup::{leaked_tool_markup, finish_after_markup, MarkupRecovery, RecoveryAction};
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
    chat::{ChatMessage, ChatRequest, ChatStreamEvent, ContentPart, MessageContent, StopReason, ToolCall},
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
mod tests;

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
    pub(super) cost: Option<f64>,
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
    mut draft: Option<StreamDraft<'_>>,
) -> Result<CompletionResult, String> {
    if matches!(connection.kind, crate::settings::ProviderKind::Chatgpt) {
        return super::chatgpt::stream_completion(connection, conversation, request, model, environment, draft).await;
    }
    let StreamEnvironment {
        execution,
        event_id,
        message_id,
        mut stop,
        tools: tool_access,
    } = environment;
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
    let report_costs = matches!(connection.kind, crate::settings::ProviderKind::Openrouter);
    let accounting = super::cost::StreamAccounting::default();
    options = accounting.track(options);
    let mut content = String::new();
    let mut reasoning = String::new();
    let mut stream_failure = None;
    let mut last_stop_reason = None;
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
    let mut final_answer_retry_used = false;
    let mut recovery_attempts = 0;
    let mut recovered = false;
    let mut markup_recovery = MarkupRecovery::default();
    let mut finalization_backup = None;
    // Allow single-call rounds, a plan retry for each, recovery, and the final answer.
    for _ in 0..((MAX_TOOL_CALLS * 2 + 4) * (retry::MAX_RETRIES + 1)) {
        if *stop.borrow() { break; }
        last_stop_reason = None;
        let round_content_start = content.len();
        accounting.begin_request();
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
                    stream_failure=Some(format!("The model tried to call {}, but Tools are off. Enable Tools and retry.",chunk.tool_call.fn_name));
                    break;
                }
                Ok(ChatStreamEvent::End(end)) => {
                    completed = true;
                    last_stop_reason = end.captured_stop_reason;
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
                if let Some(value) = draft.as_mut() {
                    value.update(&content, &reasoning, true)?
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
            if let Some(value) = draft.as_mut() {
                value.update(&content, &reasoning, true)?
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
                    stream_failure=Some(format!("The model tried to call {}, but Tools are off. Enable Tools and retry.",call.fn_name));
                    break;
                };
                if call.fn_name == "web_search" && access.brave_key.is_empty() {
                    stream_failure=Some("Web search requires a Brave Search API key in Tools settings.".into());
                    break;
                }
                assistant_tool_turn = Some(ChatMessage::from(vec![call.clone()]));
                calls.push(call);
            } else {
                content.push_str(&pending_tool_text);
                if let Some(value) = draft.as_mut() {
                    value.update(&content, &reasoning, true)?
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
        if completed && stream_failure.is_none() && !*stop.borrow() {
            if let Some(reason) = last_stop_reason.as_ref() {
                match reason {
                    StopReason::MaxTokens(_) if calls.is_empty() && tool_budget.rounds > 0
                        && content[round_content_start..].trim().is_empty()
                        && !final_answer_retry_used && !markup_recovery.attempted() => {
                        finish_from_tool_results(&mut request);
                        final_answer_only = true;
                    }
                    StopReason::MaxTokens(_) => {
                        stream_failure = Some("Provider reached its output token limit; the response is incomplete.".into());
                    }
                    StopReason::ContentFilter(_) => {
                        stream_failure = Some("Provider stopped the response because of its content filter.".into());
                    }
                    StopReason::Other(value) if matches!(value.as_str(), "failed" | "error" | "cancelled" | "ERROR") => {
                        stream_failure = Some("Provider did not complete the response.".into());
                    }
                    _ => {}
                }
            }
        }
        if let Some(start) = leaked_tool_markup(&content[round_content_start..]) {
            // Keep useful partial prose but remove non-executed protocol from
            // the live preview and draft. A retry or explicit failure is
            // mandatory: stripping markup alone must never count as success.
            content.truncate(round_content_start + start);
            if let Some(value) = draft.as_mut() {
                value.update(&content, &reasoning, true)?;
            }
            execution.emit("generation-chunk", GenerationChunk {
                conversation_id: event_id.into(), kind: "content-reset".into(), delta: content.clone(),
            });
            if *stop.borrow() || stream_failure.is_some() { break; }
            let attempt = match if final_answer_retry_used { RecoveryAction::Fail } else { markup_recovery.next(tool_budget.rounds, final_answer_only) } {
                RecoveryAction::Correct(attempt) => attempt,
                RecoveryAction::Finish => {
                    finish_after_markup(&mut request);
                    final_answer_only = true;
                    recovered = true;
                    finalization_backup = Some(content.clone());
                    content.clear();
                    if let Some(value) = draft.as_mut() { value.update(&content, &reasoning, true)?; }
                    execution.emit("generation-chunk", GenerationChunk { conversation_id:event_id.into(), kind:"content-reset".into(), delta:String::new() });
                    execution.emit("generation-chunk", GenerationChunk { conversation_id:event_id.into(), kind:"status".into(), delta:"Finishing answer from collected results".into() });
                    continue;
                }
                RecoveryAction::Fail => {
                    stream_failure = Some(if tool_budget.rounds > 0 {
                        "The model still returned tool-call markup instead of a final answer after formatting recovery. Earlier tool results and the partial response were saved; leaked tool calls were not executed."
                    } else {
                        "The model returned tool-call markup instead of a valid tool call or final answer after one correction. The partial response was saved; the requested tool calls were not executed."
                    }.into());
                    break;
                }
            };
            recovered = true;
            let action = if tool_access.is_some() && !final_answer_only {
                "Use the native structured tool-calling API with one of the offered tools if more evidence is needed. Otherwise provide the final answer from the results already available."
            } else {
                "Tools are unavailable for the rest of this response. Provide the final answer using only the results already available, and state any limitations."
            };
            let existing_system = request.system.take().unwrap_or_default();
            request.system = Some(format!("{existing_system}\n\nYour previous output contained leaked tool protocol markup, not executable tool calls. Those markup calls were NOT executed. Earlier completed tool results remain valid: never repeat a successful write or article creation. Do not output DSML, XML tool-call tags, or another promise to use tools. {action} Do not repeat the partial prose already shown. This is the only format-correction retry before another completed tool round."));
            execution.emit("generation-chunk", GenerationChunk {
                conversation_id: event_id.into(), kind: "status".into(), delta: format!("Correcting tool-call format · {attempt}/2"),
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
            stream_failure = Some(
                "The model tried to call another tool after tool use was disabled for recovery."
                    .into(),
            );
            break;
        }
        if calls.is_empty() {
            let unfinished_final = content[round_content_start..].trim().is_empty()
                || unfinished_tool_plan(&content[round_content_start..]);
            if final_answer_only && unfinished_final
                && !final_answer_retry_used && !markup_recovery.attempted() {
                final_answer_retry_used = true;
                super::tool_session::retry_final_answer(&mut request);
                content.truncate(round_content_start);
                if let Some(value) = draft.as_mut() { value.update(&content, &reasoning, true)?; }
                execution.emit("generation-chunk", GenerationChunk { conversation_id:event_id.into(), kind:"content-reset".into(), delta:content.clone() });
                execution.emit("generation-chunk", GenerationChunk {
                    conversation_id: event_id.into(), kind: "status".into(),
                    delta: "Writing final report from collected results · retry 1/1".into(),
                });
                continue;
            }
            if markup_recovery.attempted() && (content[round_content_start..].trim().is_empty()
                || unfinished_tool_plan(&content[round_content_start..])) {
                stream_failure = Some("The model did not return a valid tool call or final answer after the format correction. The partial response was saved.".into());
                break;
            }
            if final_answer_only && unfinished_final {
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
                if let Some(value) = draft.as_mut() {
                    value.update(&content, &reasoning, true)?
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
        let allowed = match execute_tool_round(
            &mut request,
            calls,
            assistant_tool_turn,
            &mut tool_budget,
            crate::providers::tool_session::ToolRoundEnvironment {
                access,
                conversation,
                execution,
                event_id,
                message_id,
                stop: &mut stop,
            },
        )
        .await {
            Ok(allowed) => allowed,
            Err(error) => {stream_failure=Some(error);break;}
        };
        if !allowed {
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
    if let (Some(error), Some(reason)) = (stream_failure.as_mut(), last_stop_reason.as_ref()) {
        error.push_str(&format!(" Provider finish reason: {}.", reason.raw().chars().take(80).collect::<String>()));
    }
    let interrupted = *stop.borrow() || stream_failure.is_some();
    if interrupted && content.trim().is_empty() {
        if let Some(partial) = finalization_backup {
            content = partial;
            execution.emit("generation-chunk", GenerationChunk {conversation_id:event_id.into(),kind:"content-reset".into(),delta:content.clone()});
        }
    }
    if content.trim().is_empty() && !interrupted {
        stream_failure=Some(if tool_access.is_some() {
            "The model returned neither a visible answer nor a tool call, even after a retry. Try another model or disable Tools for this response.".into()
        } else {"Provider returned an empty response.".into()});
    }
    let interrupted=interrupted || stream_failure.is_some();
    let (reported_input,reported_output)=accounting.reported_tokens();
    input_tokens=input_tokens.max(reported_input);
    output_tokens=output_tokens.max(reported_output);
    if let Some(value) = draft.as_mut() {
        value.update(&content, &reasoning, interrupted)?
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
        output_tokens: if interrupted {output_tokens} else {Some(measured_output_tokens)},
        tokens_per_second,
        cost: report_costs.then(||if interrupted {accounting.known_total()} else {accounting.total()}).flatten(),
    })
}
