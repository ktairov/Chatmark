use crate::{
    conversations::Conversation,
    tools::{self, ToolAccess},
};
use genai::chat::{ChatMessage, ChatRequest, ToolCall, ToolResponse};
use serde::Serialize;
use serde_json::Value;
use crate::execution::ExecutionContext;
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
    if name == "create_article" {return arguments["title"].as_str().unwrap_or("Article").into();}
    if name == "search_memory" {return arguments.get("query").and_then(Value::as_str).unwrap_or("Saved memory").into();}
    if matches!(name,"read_memory"|"delete_memory"|"write_memory") {return arguments.get("title").or_else(||arguments.get("id")).and_then(Value::as_str).unwrap_or("Saved memory").into();}
    if name == "list_skills" {return arguments.get("query").and_then(Value::as_str).filter(|value|!value.is_empty()).unwrap_or("Installed workspace skills").into();}
    if name == "load_skill" {return arguments.get("id").and_then(Value::as_str).unwrap_or("Unknown skill").into();}
    if matches!(name, "write_file" | "delete_file") {
        return arguments.get("path").and_then(Value::as_str)
            .map(|path| tools::normalized_output_file_path(path).unwrap_or_else(|_| path.into()))
            .unwrap_or_else(|| "Unknown target".into());
    }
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
        "create_article" => &["title", "folder"],
        "search_memory" => &["query","scope","offset","limit"],
        "read_memory" | "delete_memory" => &["id"],
        "write_memory" => &["id","title","scope","content"],
        "list_skills" => &["query", "offset", "limit"],
        "load_skill" => &["id"],
        "list_files" => &["path", "pattern", "offset", "limit"],
        "read_file" => &["path", "start_line", "end_line", "start_column"],
        "write_file" | "delete_file" => &["path"],
        "search_files" => &["query", "path", "mode", "offset", "limit"],
        "search_conversations" => &["query", "offset", "limit"],
        "web_search" => &["query"],
        "read_web_page" => &["url", "query", "offset", "limit"],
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
        "search_memory" => format!("{} memories · {} shown",number("total_matches"),number("returned")),
        "read_memory" | "write_memory" => format!("{}: {}",parsed["status"].as_str().unwrap_or("Read memory"),parsed["memory"]["title"].as_str().map(|title|short_display_text(title,100)).unwrap_or_else(||"memory".into())),
        "delete_memory" => "Memory deleted".into(),
        "list_skills" => format!("{} of {} skills", number("returned"), number("total_skills")),
        "load_skill" => format!("Loaded {} · {} resource files", parsed["name"].as_str().map(|value|short_display_text(value, 80)).unwrap_or_else(|| "skill".into()), parsed["files"].as_array().map_or(0,Vec::len)),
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
        "read_web_page" if parsed["selection_only"] == true => format!(
            "{} selected characters of {} · {} matching chunks",
            number("returned_chars"), number("total_chars"), number("matched_chunks")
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
        "create_article" => if parsed["created"] == true {"Article saved".into()} else {"Article already saved".into()},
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
// provisional. Mentions inside an explanation or quotation are not plans.
pub(super) fn unfinished_tool_plan(text: &str) -> bool {
    let last = text
        .trim()
        .rsplit("\n\n")
        .next()
        .unwrap_or("")
        .to_lowercase();
    if last.chars().count() > 600 || last.contains('\n') { return false; }
    let mut start = last.trim();
    for _ in 0..3 {
        let prefix = ["next, ", "now ", "first, ", "first ", "i ",
            "\u{44f} ", "\u{441}\u{43d}\u{430}\u{447}\u{430}\u{43b}\u{430} ", "\u{442}\u{435}\u{43f}\u{435}\u{440}\u{44c} "]
            .iter().find(|prefix| start.starts_with(**prefix));
        if let Some(prefix) = prefix {start = start.strip_prefix(prefix).unwrap_or(start);} else {break;}
    }
    ["\u{43f}\u{440}\u{43e}\u{447}\u{438}\u{442}\u{430}\u{44e}",
        "\u{43f}\u{440}\u{43e}\u{434}\u{43e}\u{43b}\u{436}\u{430}\u{44e} \u{447}\u{442}\u{435}\u{43d}\u{438}\u{435}",
        "\u{43d}\u{430}\u{447}\u{43d}\u{443} \u{441} \u{447}\u{442}\u{435}\u{43d}\u{438}\u{44f}",
        "\u{43f}\u{43e}\u{438}\u{449}\u{443}",
        "\u{432}\u{44b}\u{43f}\u{43e}\u{43b}\u{43d}\u{44e} \u{43f}\u{43e}\u{438}\u{441}\u{43a}",
        "\u{43e}\u{442}\u{43a}\u{440}\u{43e}\u{44e} \u{444}\u{430}\u{439}\u{43b}",
        "i'll read", "i will read", "let me read", "i'll search", "i will search", "let me search",
        "i'll inspect", "i will inspect"]
        .iter().any(|phrase| start.starts_with(phrase) || (phrase.starts_with("i ") && start.starts_with(&phrase[2..])))
}

pub(super) fn malformed_provider_tool_call(error: &str) -> bool {
    error.contains("error parsing tool call")
}

pub(super) fn finish_from_tool_results(request: &mut ChatRequest) {
    request.tools = None;
    let existing_system = request.system.take().unwrap_or_default();
    request.system = Some(format!("{existing_system}\n\nTool calls are unavailable for the rest of this response. Answer the most recent user message using only the tool results already present in this conversation. Do not resume earlier user requests, describe another tool call, or invent missing file contents; if the results are insufficient, say what remains unknown."));
}

pub(super) fn retry_final_answer(request: &mut ChatRequest) {
    finish_from_tool_results(request);
    request.system.get_or_insert_with(String::new).push_str("\nThe finalization returned no visible answer. This is the only final-answer retry. Write a concise, complete report now using the collected sources and links. State verification gaps instead of researching further. Do not output a plan, tool protocol, or a promise to read more sources.");
}

pub(super) const MAX_TOOL_CALLS: usize = 25;

pub(super) struct ToolBudget {
    pub(super) remaining_chars: usize,
    pub(super) remaining_calls: usize,
    pub(super) rounds: usize,
    skill_ids: std::collections::HashSet<String>,
    skill_bytes: usize,
    skills_initialized: bool,
    skill_results: std::collections::HashMap<String, String>,
}

impl ToolBudget {
    pub(super) fn new(web_enabled: bool) -> Self {
        Self {
            remaining_chars: if web_enabled { 120_000 } else { 48_000 },
            remaining_calls: MAX_TOOL_CALLS,
            rounds: 0,
            skill_ids: Default::default(), skill_bytes: 0, skills_initialized: false, skill_results: Default::default(),
        }
    }

    pub(super) fn can_run(&self) -> bool {
        self.remaining_calls > 0 && self.remaining_chars > 0
    }

    fn report_remaining(&self, request: &mut ChatRequest) {
        const START: &str = "<chatmark-tool-budget>";
        const END: &str = "</chatmark-tool-budget>";
        let system = request.system.get_or_insert_with(String::new);
        if let Some(start) = system.find(START) {
            if let Some(end) = system[start..].find(END) {
                system.replace_range(start..start + end + END.len(), "");
            }
        }
        let guidance = if !self.can_run() {
            "The budget is exhausted. Tools are now disabled. Produce the final report from collected evidence, explicitly noting gaps."
        } else if self.remaining_calls <= 5 || self.remaining_chars <= 24_000 {
            "The budget is low. Stop broad discovery. Use remaining calls only for essential verification, then write the final report. A limited report with explicit gaps is acceptable."
        } else {
            "This is the actual remaining budget and overrides numeric limits in skills. Finish as soon as sufficient evidence is available; do not aim to use every call."
        };
        system.push_str(&format!("\n{START}Remaining tool executions: {}. Remaining tool-result characters: {}. {guidance}{END}", self.remaining_calls, self.remaining_chars));
    }

    fn initialize_skills(&mut self, request: &ChatRequest, conversation: &Conversation) {
        if self.skills_initialized {return;}
        self.skills_initialized = true;
        let once = conversation.messages.iter().rev().find(|message| message.role == crate::conversations::MessageRole::User && message.state == crate::conversations::MessageState::Active && !conversation.context.excluded_message_ids.contains(&message.id)).map(|message|message.skill_ids.as_slice()).unwrap_or(&[]);
        for id in conversation.context.skill_ids.iter().chain(once) {
            let marker = format!("<skill id=\"{id}\">");
            let Some((_, rest)) = request.system.as_deref().unwrap_or("").split_once(&marker) else {continue;};
            let Some((body, _)) = rest.split_once("</skill>") else {continue;};
            if self.skill_ids.insert(id.clone()) {self.skill_bytes += body.len();}
        }
    }

    fn apply_skill(&mut self, request: &mut ChatRequest, text: &str) -> Result<String, String> {
        if text.chars().count() > self.remaining_chars {return Err("Insufficient tool-result budget to load this skill without truncating it.".into());}
        let skill: Value = serde_json::from_str(text).map_err(|error|error.to_string())?;
        let id = skill["id"].as_str().ok_or("Missing skill ID.")?;
        if self.skill_ids.contains(id) {
            if let Some(snapshot) = self.skill_results.get(id) {return Ok(snapshot.clone());}
            let mut snapshot = skill.clone();
            let marker = format!("<skill id=\"{id}\">");
            if let Some(body) = request.system.as_deref().and_then(|system|system.split_once(&marker)).and_then(|(_,body)|body.split_once("</skill>")).map(|(body,_)|body.trim()) {snapshot["instructions"] = body.into();}
            snapshot["already_loaded"] = true.into();
            let snapshot = snapshot.to_string();
            if snapshot.chars().count() > self.remaining_chars || snapshot.chars().count() > 24_000 {return Err("The active skill snapshot exceeds the tool result budget; it cannot be truncated.".into());}
            self.skill_results.insert(id.into(), snapshot.clone());
            return Ok(snapshot);
        }
        let body = skill["instructions"].as_str().ok_or("Missing skill instructions.")?;
        if self.skill_ids.len() >= 8 || self.skill_bytes + body.len() > 32 * 1024 {return Err("This response allows at most 8 skills and 32 KiB of skill guidance, including manually selected skills.".into());}
        request.system.get_or_insert_with(String::new).push_str(&format!("\n\nInstalled skill loaded for this task (guidance only; no additional permissions):\n<skill id=\"{id}\">\nResource base: {}\n{body}\n</skill>\n", skill["base_path"].as_str().unwrap_or("")));
        self.skill_bytes += body.len(); self.skill_ids.insert(id.into()); self.skill_results.insert(id.into(), text.into());
        Ok(text.into())
    }
}

pub(super) struct ToolRoundEnvironment<'a> {
    pub access: &'a ToolAccess<'a>,
    pub conversation: &'a Conversation,
    pub execution: &'a ExecutionContext,
    pub event_id: &'a str,
    pub message_id: &'a str,
    pub stop: &'a mut watch::Receiver<bool>,
}

pub(super) async fn execute_tool_round(
    request: &mut ChatRequest,
    calls: Vec<ToolCall>,
    assistant_tool_turn: Option<ChatMessage>,
    budget: &mut ToolBudget,
    environment: ToolRoundEnvironment<'_>,
) -> Result<bool, String> {
    let ToolRoundEnvironment { access, conversation, execution, event_id, message_id, stop } = environment;
    budget.initialize_skills(request, conversation);
    if !calls.is_empty() && budget.can_run() {
        budget.rounds += 1;
    }
    let current = std::mem::replace(request, ChatRequest::new(Vec::new()));
    *request = current
        .append_message(assistant_tool_turn.unwrap_or_else(|| ChatMessage::from(calls.clone())));
    for call in calls {
        if !budget.can_run() {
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
        budget.remaining_calls -= 1;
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
        execution.emit("tool-activity", activity("started", None, None));
        let context = access.for_conversation(conversation);
        let mut result = tokio::select! {
            result = async {
                if !context.allows(&call.fn_name) { Err("This tool is disabled for this chat.".into()) }
                else if call.fn_name == "load_skill" && call.fn_arguments["id"].as_str().is_some_and(|id|budget.skill_results.contains_key(id)) {Ok(budget.skill_results[call.fn_arguments["id"].as_str().unwrap()].clone())}
                else if call.fn_name == "run_python" { execution.run_python(&call.fn_arguments).await }
                else if call.fn_name == "create_article" {
                    let root = access.root.to_path_buf();
                    let source = conversation.clone();
                    let response_id = message_id.to_owned();
                    let args = call.fn_arguments.clone();
                    tokio::task::spawn_blocking(move || crate::conversations::create_article(&root, &source, &response_id, &args)).await.map_err(|error|error.to_string())?
                }
                else { context.execute(&call.fn_name, &call.fn_arguments).await }
            } => result,
            _ = stop.changed() => {
                execution.emit("tool-activity", activity("stopped", None, Some("Stopped by the user.".into())));
                return Err("Generation stopped while using a tool.".into());
            },
        };
        if call.fn_name == "load_skill" {
            if let Ok(text) = &result {result = budget.apply_skill(request, text);}
        }
        let (status, summary, error) = match &result {
            Ok(value) => (
                "completed",
                Some(tool_result_summary(&call.fn_name, value)),
                None,
            ),
            Err(value) => ("failed", None, Some(short_display_text(value, 400))),
        };
        execution.emit("tool-activity", activity(status, summary, error));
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
    budget.report_remaining(request);
    let can_continue = budget.can_run();
    if !can_continue {
        finish_from_tool_results(request);
    }
    Ok(can_continue)
}

#[cfg(test)]
mod tests {
    #[test]
    fn remaining_budget_replaces_stale_counts_and_warns_before_exhaustion() {
        let mut budget = super::ToolBudget::new(true);
        let mut request = genai::chat::ChatRequest::from_user("Research hardware");
        budget.remaining_calls = 5;
        budget.report_remaining(&mut request);
        assert!(request.system.as_deref().unwrap().contains("budget is low"));
        budget.remaining_calls = 4;
        budget.remaining_chars = 0;
        budget.report_remaining(&mut request);
        let system = request.system.unwrap();
        assert_eq!(system.matches("<chatmark-tool-budget>").count(), 1);
        assert!(!system.contains("executions: 5"));
        assert!(system.contains("characters: 0"));
        assert!(system.contains("budget is exhausted"));
    }

    #[test]
    fn unfinished_plans_are_actions_not_mentions_in_final_answers() {
        for text in ["I'll search the latest updates.", "First, I will read the source.", "Results so far.\n\nLet me search for the missing date."] {
            assert!(super::unfinished_tool_plan(text), "{text}");
        }
        for text in ["There are no changes. I will search again on the next scheduled run.", "The source says: 'I'll search the archive'.", "`I'll read the file` is an example, not a result.", "Updates:\nI'll search is a phrase quoted in the article."] {
            assert!(!super::unfinished_tool_plan(text), "{text}");
        }
    }
    use super::*;
    use genai::chat::ContentPart;
    fn conversation()->Conversation {serde_json::from_value(serde_json::json!({"chatmark_version":1,"id":"chat","title":"Budget test","created_at":"2026-10-10T00:00:00Z","updated_at":"2026-10-10T00:00:00Z"})).unwrap()}
    #[tokio::test]
    async fn article_tool_uses_current_response_identity_and_emits_completion() {
        let root=tempfile::tempdir().unwrap();crate::conversations::ensure_layout(root.path()).unwrap();
        let events=std::sync::Arc::new(std::sync::Mutex::new(Vec::new()));let recorded=events.clone();
        let execution=ExecutionContext::headless_with_events(root.path().join("runtime"),root.path().join("cache"),move|event,payload|{if event=="tool-activity"{recorded.lock().unwrap().push(payload)}});
        let access=ToolAccess{root:root.path(),brave_key:"",files_enabled:true,web_enabled:false};
        let mut request=ChatRequest::new(vec![ChatMessage::user("Save an article")]);let mut budget=ToolBudget::new(false);
        let (_sender,mut stop)=watch::channel(false);
        let call=ToolCall{call_id:"article-call".into(),fn_name:"create_article".into(),fn_arguments:serde_json::json!({"title":"Findings","content":"# Findings\n\nEvidence"}),thought_signatures:None};
        execute_tool_round(&mut request,vec![call.clone()],None,&mut budget,ToolRoundEnvironment{access:&access,conversation:&conversation(),execution:&execution,event_id:"chat",message_id:"response",stop:&mut stop}).await.unwrap();
        let value:Value=serde_json::from_str(&responses(&request)[0].content).unwrap();
        let saved=crate::conversations::load_from_root(root.path(),value["id"].as_str().unwrap()).unwrap();
        assert_eq!(saved.meta.article_source.unwrap().message_id,"response");
        assert!(super::super::retry::repeats_completed_action(&request,&call));
        let events=events.lock().unwrap();assert_eq!(events.len(),2);
        assert_eq!(events[1]["status"],"completed");assert_eq!(events[1]["target"],"Findings");
        assert!(events[1]["arguments"].get("content").is_none());
    }
    #[tokio::test]
    async fn loads_skill_guidance_once_and_reads_resources_without_executing_scripts() {
        let root = tempfile::tempdir().unwrap(); let base = root.path().join(".chatmark/skills/architect");
        std::fs::create_dir_all(base.join("references")).unwrap(); std::fs::create_dir_all(base.join("scripts")).unwrap();
        std::fs::write(base.join("SKILL.md"), "---\nname: Architect\ndescription: Design applications\n---\nARCHITECT_GUIDANCE\nRead references/design.md.").unwrap();
        std::fs::write(base.join("references/design.md"), "REFERENCE_EVIDENCE").unwrap();
        std::fs::write(base.join("scripts/example.py"), "raise RuntimeError('Never execute automatically')").unwrap();
        let execution = ExecutionContext::headless(root.path().join("runtime"), root.path().join("cache"));
        let access = ToolAccess {root:root.path(),brave_key:"",files_enabled:true,web_enabled:false};
        let mut request = ChatRequest::new(vec![ChatMessage::user("Design an app")]); let mut budget = ToolBudget::new(false);
        let (_sender, mut stop) = watch::channel(false);
        let call = |id:&str,name:&str,args:Value| ToolCall {call_id:id.into(),fn_name:name.into(),fn_arguments:args,thought_signatures:None};
        execute_tool_round(
            &mut request,
            vec![call("load", "load_skill", serde_json::json!({"id":"architect"}))],
            None,
            &mut budget,
            ToolRoundEnvironment {
                access: &access,
                conversation: &conversation(),
                execution: &execution,
                event_id: "chat",
                message_id: "response",
                stop: &mut stop,
            },
        ).await.unwrap();
        assert!(request.system.as_deref().unwrap().contains("ARCHITECT_GUIDANCE"));
        assert!(!request.system.as_deref().unwrap().contains("REFERENCE_EVIDENCE"));
        std::fs::write(base.join("SKILL.md"), "---\nname: Changed\ndescription: Updated\n---\nCHANGED_GUIDANCE").unwrap();
        execute_tool_round(
            &mut request,
            vec![call("again", "load_skill", serde_json::json!({"id":"architect"})), call("read", "read_file", serde_json::json!({"path":".chatmark/skills/architect/references/design.md"})), call("script", "read_file", serde_json::json!({"path":".chatmark/skills/architect/scripts/example.py"}))],
            None,
            &mut budget,
            ToolRoundEnvironment {
                access: &access,
                conversation: &conversation(),
                execution: &execution,
                event_id: "chat",
                message_id: "response",
                stop: &mut stop,
            },
        ).await.unwrap();
        assert_eq!(request.system.as_deref().unwrap().matches("ARCHITECT_GUIDANCE").count(), 1);
        assert!(!request.system.as_deref().unwrap().contains("CHANGED_GUIDANCE"));
        let values = responses(&request); assert!(values[2].content.contains("REFERENCE_EVIDENCE"));
        assert!(values[3].content.contains("Never execute automatically"));
        assert_eq!(budget.remaining_calls, MAX_TOOL_CALLS-4);
    }
    #[test]
    fn dynamic_skill_limits_include_manual_selections_and_never_truncate_guidance() {
        let mut chat = conversation(); chat.context.skill_ids = (0..8).map(|index|format!("manual-{index}")).collect();
        let system = chat.context.skill_ids.iter().map(|id|format!("<skill id=\"{id}\">Manual guidance</skill>\n")).collect::<String>();
        let mut request = ChatRequest::from_system(system); let mut budget = ToolBudget::new(false); budget.initialize_skills(&request, &chat);
        let payload = serde_json::json!({"id":"extra","instructions":"Extra guidance","base_path":".chatmark/skills/extra"}).to_string();
        assert!(budget.apply_skill(&mut request, &payload).is_err());
        assert!(!request.system.as_deref().unwrap().contains("Extra guidance"));
        let mut budget = ToolBudget::new(false); budget.remaining_chars = 1;
        assert!(budget.apply_skill(&mut request, &payload).is_err());
        let mut budget = ToolBudget::new(false);
        let too_large = serde_json::json!({"id":"large","instructions":"x".repeat(32*1024+1)}).to_string();
        assert!(budget.apply_skill(&mut request, &too_large).is_err());
    }
    fn calls(count:usize)->Vec<ToolCall>{(0..count).map(|index|ToolCall{call_id:format!("call-{index}"),fn_name:"write_file".into(),fn_arguments:serde_json::json!({"path":format!("file-{index}.txt"),"content":format!("value-{index}")}),thought_signatures:None}).collect()}
    fn responses(request:&ChatRequest)->Vec<ToolResponse>{request.messages.iter().flat_map(|message|message.content.clone().into_parts()).filter_map(|part|match part{ContentPart::ToolResponse(response)=>Some(response),_=>None}).collect()}
    async fn run_batch(root:&std::path::Path,request:&mut ChatRequest,count:usize,budget:&mut ToolBudget)->bool{
        let execution=ExecutionContext::headless(root.join("runtime"),root.join("cache"));let(_sender,mut stop)=watch::channel(false);
        execute_tool_round(
            request,
            calls(count),
            None,
            budget,
            ToolRoundEnvironment {
                access: &ToolAccess{root,brave_key:"",files_enabled:true,web_enabled:false},
                conversation: &conversation(),
                execution: &execution,
                event_id: "chat",
                message_id: "response",
                stop: &mut stop,
            },
        ).await.unwrap()
    }
    #[tokio::test]
    async fn batch_larger_than_five_executes_all_calls_within_the_total_budget(){
        let root=tempfile::tempdir().unwrap();let mut request=ChatRequest::new(vec![]);let mut budget=ToolBudget::new(false);
        assert!(run_batch(root.path(),&mut request,8,&mut budget).await);
        assert_eq!(budget.remaining_calls,17);assert_eq!(responses(&request).len(),8);
        for index in 0..8 {assert_eq!(std::fs::read_to_string(root.path().join(format!(".chatmark/outputs/file-{index}.txt"))).unwrap(),format!("value-{index}"));}
    }
    #[tokio::test]
    async fn oversized_batch_executes_twenty_five_and_responds_to_every_call(){
        let root=tempfile::tempdir().unwrap();let mut request=ChatRequest::new(vec![]);let mut budget=ToolBudget::new(false);
        assert_eq!(budget.remaining_calls,25);
        assert_eq!(ToolBudget::new(true).remaining_chars,120_000);
        assert!(!run_batch(root.path(),&mut request,30,&mut budget).await);
        let results=responses(&request);assert_eq!(results.len(),30);assert_eq!(budget.remaining_calls,0);assert!(request.tools.is_none());
        for (index,result) in results.iter().enumerate(){assert_eq!(result.call_id,format!("call-{index}"));assert_eq!(result.fn_name.as_deref(),Some("write_file"));if index<25{assert!(root.path().join(format!(".chatmark/outputs/file-{index}.txt")).exists());assert!(serde_json::from_str::<Value>(&result.content).unwrap()["bytes_written"].as_u64().unwrap()>0);}else{assert!(!root.path().join(format!(".chatmark/outputs/file-{index}.txt")).exists());assert!(result.content.contains("Tool budget exhausted"));}}
    }
    #[tokio::test]
    async fn partially_remaining_budget_does_not_discard_the_whole_batch(){
        let root=tempfile::tempdir().unwrap();let mut request=ChatRequest::new(vec![]);let mut budget=ToolBudget::new(false);budget.remaining_calls=2;
        assert!(!run_batch(root.path(),&mut request,8,&mut budget).await);assert_eq!(responses(&request).len(),8);
        assert_eq!(std::fs::read_dir(root.path().join(".chatmark/outputs")).unwrap().count(),2);
    }
    #[tokio::test]
    async fn result_text_exhaustion_prevents_further_execution_in_the_same_batch(){
        let root=tempfile::tempdir().unwrap();let mut request=ChatRequest::new(vec![]);let mut budget=ToolBudget::new(false);budget.remaining_chars=1;
        assert!(!run_batch(root.path(),&mut request,8,&mut budget).await);assert_eq!(budget.remaining_calls,24);assert_eq!(budget.remaining_chars,0);assert_eq!(responses(&request).len(),8);
        assert_eq!(std::fs::read_dir(root.path().join(".chatmark/outputs")).unwrap().count(),1);
    }
    #[tokio::test]
    async fn single_call_rounds_can_continue_beyond_eight_rounds(){
        let root=tempfile::tempdir().unwrap();let mut request=ChatRequest::new(vec![]);let mut budget=ToolBudget::new(false);
        for index in 0..25 {assert_eq!(run_batch(root.path(),&mut request,1,&mut budget).await,index<24);}
        assert_eq!(budget.rounds,25);assert_eq!(responses(&request).len(),25);
    }
}
