use crate::{
    conversations::Conversation,
    tools::{self, ToolAccess},
};
use genai::chat::{ChatMessage, ChatRequest, ToolCall, ToolResponse};
use serde::Serialize;
use serde_json::Value;
use tauri::{AppHandle, Emitter};
use tokio::sync::watch;

#[derive(Clone, Serialize)]
struct ToolActivity {
    conversation_id: String,
    workspace_root: String,
    message_id: String,
    call_id: String,
    name: String,
    target: String,
    status: String,
    arguments: Value,
    summary: Option<String>,
    error: Option<String>,
}

pub(super) fn tool_target(name: &str, arguments: &Value) -> String {
    if name == "get_current_datetime" {
        return "Computer clock".into();
    }
    if name == "run_python" {
        return "Isolated Python".into();
    }
    if name == "read_web_page" {
        return arguments
            .get("url")
            .and_then(Value::as_str)
            .map(display_web_url)
            .unwrap_or_else(|| "Unknown target".into());
    }
    if name == "list_files" {
        let path = arguments
            .get("path")
            .and_then(Value::as_str)
            .filter(|value| !value.is_empty())
            .unwrap_or("Workspace root");
        return match arguments
            .get("pattern")
            .and_then(Value::as_str)
            .filter(|value| !value.is_empty())
        {
            Some(pattern) => format!("{path} · {pattern}"),
            None => path.to_owned(),
        };
    }
    let field = match name {
        "read_file" | "write_file" | "delete_file" => "path",
        "search_files" | "search_conversations" | "web_search" => "query",
        _ => return String::new(),
    };
    arguments
        .get(field)
        .and_then(Value::as_str)
        .filter(|value| !value.is_empty())
        .unwrap_or("Unknown target")
        .to_owned()
}

pub(super) fn display_tool_arguments(name: &str, arguments: &Value) -> Value {
    let fields: &[&str] = match name {
        "list_files" => &["path", "pattern", "offset", "limit"],
        "read_file" => &["path", "start_line", "end_line", "start_column"],
        "write_file" | "delete_file" => &["path"],
        "search_files" => &["query", "path", "offset", "limit"],
        "search_conversations" => &["query", "offset", "limit"],
        "web_search" => &["query"],
        "read_web_page" => &["url", "offset", "limit"],
        "run_python" => &["code"],
        _ => &[],
    };
    let mut visible = serde_json::Map::new();
    for field in fields {
        let Some(value) = arguments.get(*field) else {
            continue;
        };
        let safe = match value {
            Value::String(value) => {
                let value = if *field == "url" {
                    display_web_url(value)
                } else {
                    value.clone()
                };
                Value::String(short_display_text(&value, 200))
            }
            Value::Number(_) | Value::Bool(_) => value.clone(),
            _ => continue,
        };
        visible.insert((*field).to_owned(), safe);
    }
    Value::Object(visible)
}

pub(super) fn short_display_text(value: &str, limit: usize) -> String {
    let single_line = value.split_whitespace().collect::<Vec<_>>().join(" ");
    let mut result: String = single_line.chars().take(limit).collect();
    if single_line.chars().count() > limit {
        result.push('…');
    }
    result
}

pub(super) fn display_web_url(value: &str) -> String {
    let Ok(mut url) = reqwest::Url::parse(value) else {
        return "Invalid URL".into();
    };
    let _ = url.set_username("");
    let _ = url.set_password(None);
    url.set_query(None);
    url.set_fragment(None);
    url.to_string()
}

pub(super) fn tool_result_summary(name: &str, result: &str) -> String {
    let parsed: Value = match serde_json::from_str(result) {
        Ok(parsed) => parsed,
        Err(_) => {
            return if name == "web_search" {
                let count = result
                    .split("\n\n")
                    .filter(|item| !item.trim().is_empty())
                    .count();
                format!("{count} web results")
            } else {
                "Completed".into()
            };
        }
    };
    let number = |field: &str| parsed.get(field).and_then(Value::as_u64).unwrap_or(0);
    match name {
        "get_current_datetime" => parsed
            .get("local_datetime")
            .and_then(Value::as_str)
            .map(|value| format!("Local time: {}", short_display_text(value, 60)))
            .unwrap_or_else(|| "Current time retrieved".into()),
        "list_files" => format!(
            "{} of {} matching entries{}",
            number("returned"),
            number("total_matches"),
            if parsed["next_offset"].is_null() {
                ""
            } else {
                " · more available"
            }
        ),
        "read_file" => format!(
            "{} lines returned · {} total{}",
            parsed["lines"].as_array().map_or(0, Vec::len),
            number("total_lines"),
            if parsed["next_line"].is_null() {
                ""
            } else {
                " · more available"
            }
        ),
        "search_files" => format!(
            "{} matches · {} shown{}",
            number("total_matches"),
            number("returned"),
            if parsed["next_offset"].is_null() {
                ""
            } else {
                " · more available"
            }
        ),
        "search_conversations" => format!(
            "{} conversations · {} shown{}",
            number("total_conversations"),
            number("returned"),
            if parsed["next_offset"].is_null() {
                ""
            } else {
                " · more available"
            }
        ),
        "read_web_page" => format!(
            "{} of {} characters{}",
            parsed["content"]
                .as_str()
                .map_or(0, |value| value.chars().count()),
            number("total_chars"),
            if parsed["next_offset"].is_null() {
                ""
            } else {
                " · more available"
            }
        ),
        "write_file" => format!(
            "{} bytes {}",
            number("bytes_written"),
            if parsed["overwritten"] == true {
                "overwritten"
            } else {
                "written"
            }
        ),
        "delete_file" => "File deleted".into(),
        "run_python" => format!("Python exited with code {}", number("exit_code")),
        _ => "Completed".into(),
    }
}

pub(super) const MAX_TEXT_TOOL_CALL_BYTES: usize = 1_050_000;

// Some models print a tool invocation as JSON instead of emitting a native tool call.
// Accept only an entire, exact invocation of a tool offered for this request.
pub(super) fn text_tool_call(text: &str, web_search_available: bool) -> Option<ToolCall> {
    let text = text.trim();
    if text.len() > MAX_TEXT_TOOL_CALL_BYTES {
        return None;
    }
    let text = text
        .strip_prefix("**Tool Call:**")
        .or_else(|| text.strip_prefix("Tool Call:"))
        .unwrap_or(text)
        .trim();
    let text = if let Some(fenced) = text.strip_prefix("```") {
        let (language, body) = fenced.split_once('\n')?;
        if !language.trim().is_empty() && !language.trim().eq_ignore_ascii_case("json") {
            return None;
        }
        body.strip_suffix("```")?.trim()
    } else {
        text
    };
    let value: Value = serde_json::from_str(text).ok()?;
    let object = value.as_object()?;
    if object.len() != 2 {
        return None;
    }
    let name = object.get("tool_name")?.as_str()?;
    let arguments = object.get("arguments")?;
    if !arguments.is_object() {
        return None;
    }
    let offered = tools::known_tool_name(name) && (name != "web_search" || web_search_available);
    offered.then(|| ToolCall {
        call_id: format!("call_{}", uuid::Uuid::new_v4().simple()),
        fn_name: name.to_owned(),
        fn_arguments: arguments.clone(),
        thought_signatures: None,
    })
}

pub(super) fn may_be_text_tool_call(text: &str) -> bool {
    let text = text.trim_start();
    if text.is_empty()
        || text.starts_with('{')
        || text.starts_with("```")
        || "```".starts_with(text)
    {
        return true;
    }
    ["**Tool Call:**", "Tool Call:"]
        .iter()
        .any(|prefix| prefix.starts_with(text) || text.starts_with(prefix))
}

// Small models sometimes narrate their next file operation and end the turn
// instead of emitting a tool call. Only treat an unfinished last paragraph as
// provisional, and only after a real tool result has already been returned.
pub(super) fn unfinished_tool_plan(text: &str) -> bool {
    let last = text
        .trim()
        .rsplit("\n\n")
        .next()
        .unwrap_or("")
        .to_lowercase();
    ["\u{43f}\u{440}\u{43e}\u{447}\u{438}\u{442}\u{430}\u{44e}",
        "\u{43f}\u{440}\u{43e}\u{434}\u{43e}\u{43b}\u{436}\u{430}\u{44e} \u{447}\u{442}\u{435}\u{43d}\u{438}\u{435}",
        "\u{43d}\u{430}\u{447}\u{43d}\u{443} \u{441} \u{447}\u{442}\u{435}\u{43d}\u{438}\u{44f}",
        "\u{43f}\u{43e}\u{438}\u{449}\u{443}",
        "\u{432}\u{44b}\u{43f}\u{43e}\u{43b}\u{43d}\u{44e} \u{43f}\u{43e}\u{438}\u{441}\u{43a}",
        "\u{43e}\u{442}\u{43a}\u{440}\u{43e}\u{44e} \u{444}\u{430}\u{439}\u{43b}",
        "i'll read", "i will read", "let me read", "i'll search", "i will search", "let me search",
        "i'll inspect", "i will inspect"]
        .iter().any(|phrase| last.contains(phrase))
}

pub(super) fn malformed_provider_tool_call(error: &str) -> bool {
    error.contains("error parsing tool call")
}

pub(super) fn finish_from_tool_results(request: &mut ChatRequest) {
    request.tools = None;
    let existing_system = request.system.take().unwrap_or_default();
    request.system = Some(format!("{existing_system}\n\nTool calls are unavailable for the rest of this response. Answer the most recent user message using only the tool results already present in this conversation. Do not resume earlier user requests, describe another tool call, or invent missing file contents; if the results are insufficient, say what remains unknown."));
}

pub(super) struct ToolBudget {
    pub(super) remaining_chars: usize,
    pub(super) remaining_calls: usize,
    pub(super) rounds: usize,
}

impl ToolBudget {
    pub(super) fn new(web_enabled: bool) -> Self {
        Self {
            remaining_chars: if web_enabled { 120_000 } else { 48_000 },
            remaining_calls: 12,
            rounds: 0,
        }
    }

    pub(super) fn can_run(&self, calls: usize) -> bool {
        self.rounds < 8 && calls <= self.remaining_calls && self.remaining_chars > 0
    }
}

pub(super) async fn execute_tool_round<R: tauri::Runtime>(
    request: &mut ChatRequest,
    calls: Vec<ToolCall>,
    assistant_tool_turn: Option<ChatMessage>,
    budget: &mut ToolBudget,
    access: &ToolAccess<'_>,
    conversation: &Conversation,
    app: &AppHandle<R>,
    event_id: &str,
    message_id: &str,
    stop: &mut watch::Receiver<bool>,
) -> Result<bool, String> {
    if calls.len() > 5 {
        return Err("Model requested too many tools at once.".into());
    }
    let can_run = budget.can_run(calls.len());
    if can_run {
        budget.rounds += 1;
        budget.remaining_calls -= calls.len();
    }
    let current = std::mem::replace(request, ChatRequest::new(Vec::new()));
    *request = current
        .append_message(assistant_tool_turn.unwrap_or_else(|| ChatMessage::from(calls.clone())));
    for call in calls {
        if !can_run {
            let current = std::mem::replace(request, ChatRequest::new(Vec::new()));
            *request = current.append_message(
                ToolResponse::new(
                    call.call_id,
                    "Tool budget exhausted. No more tool calls are available for this answer.",
                )
                .with_fn_name(call.fn_name),
            );
            continue;
        }
        let target = tool_target(&call.fn_name, &call.fn_arguments);
        let arguments = display_tool_arguments(&call.fn_name, &call.fn_arguments);
        let activity =
            |status: &str, summary: Option<String>, error: Option<String>| ToolActivity {
                conversation_id: event_id.into(),
                workspace_root: access.root.to_string_lossy().into_owned(),
                message_id: message_id.into(),
                call_id: call.call_id.clone(),
                name: call.fn_name.clone(),
                target: target.clone(),
                status: status.into(),
                arguments: arguments.clone(),
                summary,
                error,
            };
        let _ = app.emit("tool-activity", activity("started", None, None));
        let context = access.for_conversation(conversation);
        let result = tokio::select! {
            result = async {
                if !context.allows(&call.fn_name) { Err("This tool is disabled for this chat.".into()) }
                else if call.fn_name == "run_python" { crate::python_tool::execute(app, &call.fn_arguments).await }
                else { context.execute(&call.fn_name, &call.fn_arguments).await }
            } => result,
            _ = stop.changed() => {
                let _ = app.emit("tool-activity", activity("stopped", None, Some("Stopped by the user.".into())));
                return Err("Generation stopped while using a tool.".into());
            },
        };
        let (status, summary, error) = match &result {
            Ok(value) => (
                "completed",
                Some(tool_result_summary(&call.fn_name, value)),
                None,
            ),
            Err(value) => ("failed", None, Some(short_display_text(value, 400))),
        };
        let _ = app.emit("tool-activity", activity(status, summary, error));
        let value = match result {
            Ok(text) => text,
            Err(error) => serde_json::json!({"error":error}).to_string(),
        };
        let value = value
            .chars()
            .take(budget.remaining_chars)
            .collect::<String>();
        budget.remaining_chars -= value.chars().count();
        let current = std::mem::replace(request, ChatRequest::new(Vec::new()));
        *request = current
            .append_message(ToolResponse::new(call.call_id, value).with_fn_name(call.fn_name));
    }
    if !can_run {
        finish_from_tool_results(request);
    }
    Ok(can_run)
}
