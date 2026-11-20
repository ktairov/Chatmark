use regex::Regex;
use serde::{Deserialize, Serialize};
use crate::conversations::{Attachment, Conversation, ConversationMeta, Message, MessageRole, MessageState, SummaryEdit};

pub(crate) const FORMAT_VERSION: u32 = 1;
const MESSAGE_START: &str = "<!-- chatmark:message ";
const MESSAGE_END: &str = "<!-- /chatmark:message -->";
const SYSTEM_START: &str = "<!-- chatmark:system -->";
const SYSTEM_END: &str = "<!-- /chatmark:system -->";

#[derive(Serialize, Deserialize)]
struct StoredMessageMeta {
    id: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    content_bytes: Option<usize>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    task_id: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    run_id: Option<String>,
    role: MessageRole,
    created_at: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    author: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    provider: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    model: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    thinking_mode: Option<String>,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    reasoning: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    attachments: Vec<Attachment>,
    state: MessageState,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    error: Option<String>,
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    interrupted: bool,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    input_tokens: Option<u64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    output_tokens: Option<u64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    tokens_per_second: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    cost: Option<f64>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    source_message_ids: Vec<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    compact_prompt: Option<String>,
    #[serde(default)]
    summary_edits: Vec<SummaryEdit>,
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    inconsistent: bool,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    skill_ids: Vec<String>,
}

impl From<&Message> for StoredMessageMeta {
    fn from(value: &Message) -> Self {
        Self {
            id: value.id.clone(),
            content_bytes: Some(value.content.trim_end().len()),
            task_id: value.task_id.clone(), run_id: value.run_id.clone(),
            role: value.role.clone(),
            created_at: value.created_at.clone(),
            author: value.author.clone(),
            provider: value.provider.clone(),
            model: value.model.clone(),
            thinking_mode: value.thinking_mode.clone(),
            reasoning: value.reasoning.clone(),
            attachments: value.attachments.clone(),
            state: value.state.clone(),
            error: value.error.clone(),
            interrupted: value.interrupted,
            input_tokens: value.input_tokens,
            output_tokens: value.output_tokens,
            tokens_per_second: value.tokens_per_second,
            cost: value.cost,
            source_message_ids: value.source_message_ids.clone(),
            compact_prompt: value.compact_prompt.clone(),
            summary_edits: value.summary_edits.clone(),
            inconsistent: value.inconsistent,
            skill_ids: value.skill_ids.clone(),
        }
    }
}

impl StoredMessageMeta {
    fn with_content(self, content: String) -> Message {
        Message {
            id: self.id,
            task_id: self.task_id, run_id: self.run_id,
            role: self.role,
            content,
            reasoning: self.reasoning,
            created_at: self.created_at,
            author: self.author,
            provider: self.provider,
            model: self.model,
            thinking_mode: self.thinking_mode,
            attachments: self.attachments,
            state: self.state,
            error: self.error,
            interrupted: self.interrupted,
            input_tokens: self.input_tokens,
            output_tokens: self.output_tokens,
            tokens_per_second: self.tokens_per_second,
            cost: self.cost,
            source_message_ids: self.source_message_ids,
            compact_prompt: self.compact_prompt,
            summary_edits: self.summary_edits,
            inconsistent: self.inconsistent,
            skill_ids: self.skill_ids,
        }
    }
}

pub(crate) fn render_frontmatter(meta: &ConversationMeta) -> Result<String, String> {
    let mut output = String::from("---\n");
    output.push_str(&serde_yaml::to_string(meta).map_err(|e| e.to_string())?);
    output.push_str("---\n\n");
    Ok(output)
}

pub(crate) fn render_body(conversation: &Conversation) -> Result<String, String> {
    let mut output = String::new();
    for run in &conversation.task_runs {
        let json = serde_json::to_string(run).map_err(|e|e.to_string())?.replace('<',"\\u003c").replace('>',"\\u003e");
        output.push_str(&format!("<!-- chatmark:task-run {json} -->\n"));
    }
    if !conversation.system_prompt.is_empty() {
        output.push_str(SYSTEM_START);
        output.push('\n');
        output.push_str(conversation.system_prompt.trim_end());
        output.push_str("\n\n");
        output.push_str(SYSTEM_END);
        output.push_str("\n\n");
    }
    output.push_str(&format!(
        "<!-- chatmark:context {} -->\n\n",
        serde_json::to_string(&conversation.context).map_err(|e| e.to_string())?
    ));
    for message in &conversation.messages {
        let metadata =
            serde_json::to_string(&StoredMessageMeta::from(message)).map_err(|e| e.to_string())?;
        output.push_str(MESSAGE_START);
        output.push_str(&metadata);
        output.push_str(" -->\n");
        output.push_str(message.content.trim_end());
        output.push_str("\n\n");
        output.push_str(MESSAGE_END);
        output.push_str("\n\n");
    }
    Ok(output)
}

pub(crate) fn render(conversation: &Conversation) -> Result<String, String> {
    if conversation.meta.encrypted {
        return Err("Encrypted conversations require an unlocked content key.".into());
    }
    if conversation.meta.chatmark_version != FORMAT_VERSION {
        return Err(format!("Unsupported Chatmark format version {}.", conversation.meta.chatmark_version));
    }
    let mut output = render_frontmatter(&conversation.meta)?;
    output.push_str(&render_body(conversation)?);
    Ok(output)
}

pub(crate) fn split_frontmatter(markdown: &str) -> Result<(&str, &str), String> {
    let rest = markdown
        .strip_prefix("---\n")
        .ok_or("Conversation is missing YAML frontmatter.")?;
    let boundary = rest
        .find("\n---\n")
        .ok_or("Conversation frontmatter is not closed.")?;
    Ok((&rest[..boundary], &rest[boundary + 5..]))
}

pub(crate) fn parse_meta(markdown: &str) -> Result<ConversationMeta, String> {
    let (yaml, _) = split_frontmatter(markdown)?;
    let meta: ConversationMeta = serde_yaml::from_str(yaml).map_err(|e| e.to_string())?;
    if meta.chatmark_version != FORMAT_VERSION {
        return Err(format!(
            "Unsupported Chatmark format version {}.",
            meta.chatmark_version
        ));
    }
    Ok(meta)
}

fn marker_line<'a>(body: &'a str, marker: &str) -> Option<(usize, usize, &'a str)> {
    let mut offset = 0;
    for line in body.split_inclusive('\n') {
        let text = line.trim_end_matches(['\r', '\n']);
        if text.starts_with(marker) {
            return Some((offset, offset + line.len(), text));
        }
        offset += line.len();
    }
    None
}

fn fence_marker(line: &str) -> Option<(u8, usize, bool)> {
    let trimmed = line.trim_start_matches(' ');
    if line.len() - trimmed.len() > 3 { return None; }
    let bytes = trimmed.as_bytes();
    let marker = *bytes.first()?;
    if marker != b'`' && marker != b'~' { return None; }
    let width = bytes.iter().take_while(|&&byte| byte == marker).count();
    (width >= 3).then_some((marker, width, trimmed[width..].trim().is_empty()))
}

fn message_end_line(body: &str, content_bytes: Option<usize>) -> Option<(usize, usize)> {
    // This is a validated hint, not a restriction on external Markdown editing.
    // It also makes complete, quoted message frames unambiguous in new files.
    if let Some(length) = content_bytes {
        if let Some(tail) = body.get(length..) {
            if let Some(tail) = tail.strip_prefix("\n\n") {
                let line = tail.split_inclusive('\n').next().unwrap_or("");
                if line.trim_end_matches(['\r','\n']) == MESSAGE_END {
                    return Some((length, length + 2 + line.len()));
                }
            }
        }
    }
    let mut offset = 0;
    let mut fence: Option<(u8, usize)> = None;
    let mut last_end = None;
    for line in body.split_inclusive('\n') {
        let text = line.trim_end_matches(['\r', '\n']);
        if text == MESSAGE_END {
            let after_end=offset+line.len();
            last_end = Some((offset, after_end));
            // Legacy model output may have malformed/unclosed Markdown fences.
            // A real next frame must not be consumed by that Markdown state.
            let next=body[after_end..].trim_start_matches(['\r','\n']);
            let next_line=next.lines().next().unwrap_or("");
            let next_meta=next_line.strip_prefix(MESSAGE_START).and_then(|line|line.strip_suffix(" -->"))
                .and_then(|json|serde_json::from_str::<StoredMessageMeta>(json).ok());
            let next_frame=next_meta.is_some_and(|meta| meta.content_bytes.is_some()
                || uuid::Uuid::parse_str(&meta.id).is_ok()
                || (meta.id.starts_with("task-") && (meta.id.ends_with("-user") || meta.id.ends_with("-assistant"))));
            if next.is_empty() || next_frame {return Some((offset,after_end));}
        }
        if let Some((marker, width, bare)) = fence_marker(text) {
            match fence {
                Some((open_marker, open_width)) if marker == open_marker && width >= open_width && bare => fence = None,
                None => fence = Some((marker, width)),
                _ => {},
            }
        } else if fence.is_none() && text == MESSAGE_END {
            return Some((offset, offset + line.len()));
        }
        offset += line.len();
    }
    // An interrupted stream may leave a Markdown fence open. Its final marker
    // is still the last standalone closing line written by render_body.
    last_end
}

pub(crate) fn parse_body(meta: ConversationMeta, body: &str) -> Result<Conversation, String> {
    let prefix_end=[SYSTEM_START,"<!-- chatmark:context ",MESSAGE_START].iter().filter_map(|marker|body.find(marker)).min().unwrap_or(body.len());
    let task_runs=body[..prefix_end].lines().filter_map(|line|line.strip_prefix("<!-- chatmark:task-run ")).map(|value| {
        let json=value.strip_suffix(" -->").ok_or("Invalid task run marker.")?;
        serde_json::from_str(json).map_err(|e|e.to_string())
    }).collect::<Result<Vec<crate::tasks::StoredTaskRun>,String>>()?;
    let header_end=marker_line(body,MESSAGE_START).map(|(start,_,_)|start).unwrap_or(body.len());
    let header=&body[..header_end];
    let system_prompt = header
        .find(SYSTEM_START)
        .and_then(|start| {
            header[start + SYSTEM_START.len()..]
                .find(SYSTEM_END)
                .map(|end| (start, end))
        })
        .map(|(start, end)| header[start + SYSTEM_START.len()..start + SYSTEM_START.len() + end].trim().to_string())
        .unwrap_or_default();
    let context_re =
        Regex::new(r"<!-- chatmark:context (\{.*\}) -->").map_err(|e| e.to_string())?;
    let context = context_re
        .captures(header)
        .and_then(|capture| capture.get(1))
        .and_then(|json| serde_json::from_str(json.as_str()).ok())
        .unwrap_or_default();
    let mut messages = vec![];
    let mut remaining = body;
    while let Some((_, after_start, start_line)) = marker_line(remaining, MESSAGE_START) {
        let metadata = start_line.strip_prefix(MESSAGE_START)
            .and_then(|value| value.strip_suffix(" -->"))
            .ok_or("Invalid Chatmark message marker.")?;
        let stored: StoredMessageMeta = serde_json::from_str(metadata).map_err(|e| e.to_string())?;
        remaining = &remaining[after_start..];
        let (end, after_end) = message_end_line(remaining, stored.content_bytes)
            .ok_or("Unclosed Chatmark message block.")?;
        let block = remaining[..end].trim();
        messages.push(stored.with_content(block.to_string()));
        remaining = &remaining[after_end..];
    }
    Ok(Conversation {
        task_runs,
        meta,
        system_prompt,
        messages,
        context,
    })
}

#[cfg(test)]
pub(crate) fn parse(markdown: &str) -> Result<Conversation, String> {
    let meta = parse_meta(markdown)?;
    if meta.encrypted {
        return Err("This conversation is encrypted and must be unlocked first.".into());
    }
    let (_, body) = split_frontmatter(markdown)?;
    parse_body(meta, body)
}

#[cfg(test)]
mod native_migration_tests {
    use super::*;

    #[test]
    fn go_compact_and_branch_fixtures_preserve_source_graphs() {
        for fixture in [
            include_str!("../../internal/conversation/testdata/native-compacted.md"),
            include_str!("../../internal/conversation/testdata/native-branch.md"),
        ] {
            let chat = parse(fixture).unwrap();
            assert_eq!(chat.messages.len(), 3);
            assert_eq!(chat.messages[0].role, MessageRole::Summary);
            assert_eq!(chat.messages[0].source_message_ids.len(), 2);
            assert_eq!(chat.messages[1].state, MessageState::Compacted);
            assert_eq!(chat.messages[2].state, MessageState::Compacted);
            assert_eq!(chat.messages[1].content, "Question λ");
            assert_eq!(parse(&render(&chat).unwrap()).unwrap(), chat);
            if let Some(parent) = &chat.meta.parent_conversation_id {
                assert_ne!(parent, &chat.meta.id);
                assert_eq!(chat.meta.forked_from_message_id.as_deref(), Some(chat.messages[0].id.as_str()));
            }
        }
    }

    #[test]
    fn go_fixture_is_readable_by_rust() {
        let fixture = include_str!("../../internal/conversation/testdata/native-v1.md");
        let conversation = parse(fixture).unwrap();
        assert_eq!(conversation.meta.title, "Native migration λ");
        assert_eq!(conversation.messages.len(), 2);
        assert_eq!(conversation.messages[0].content, "Привет λ");
        assert_eq!(conversation.messages[1].reasoning, "Thinking λ");
        let rendered = render(&conversation).unwrap();
        assert_eq!(parse(&rendered).unwrap(), conversation);
        // The explicit export is used to refresh the Go reader's Rust fixture.
        if let Ok(path) = std::env::var("CHATMARK_NATIVE_FIXTURE_OUT") {
            std::fs::write(path, rendered).unwrap();
        }
    }
}
