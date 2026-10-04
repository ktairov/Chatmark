use regex::Regex;
use serde::{Deserialize, Serialize};
use crate::conversations::{Attachment, Conversation, ConversationMeta, Message, MessageRole, MessageState, SummaryEdit};

pub(crate) const FORMAT_VERSION: u32 = 2;
const MESSAGE_START: &str = "<!-- chatmark:message ";
const MESSAGE_END: &str = "<!-- /chatmark:message -->";
const SYSTEM_START: &str = "<!-- chatmark:system -->";
const SYSTEM_END: &str = "<!-- /chatmark:system -->";

fn role_heading(role: &MessageRole) -> &'static str {
    match role {
        MessageRole::System => "System",
        MessageRole::User => "User",
        MessageRole::Assistant => "Assistant",
        MessageRole::Tool => "Tool",
        MessageRole::Summary => "Summary",
        MessageRole::Note => "Note",
    }
}

#[derive(Serialize, Deserialize)]
struct StoredMessageMeta {
    id: String,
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
}

impl From<&Message> for StoredMessageMeta {
    fn from(value: &Message) -> Self {
        Self {
            id: value.id.clone(),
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
        }
    }
}

impl StoredMessageMeta {
    fn with_content(self, content: String) -> Message {
        Message {
            id: self.id,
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
    let mut meta = conversation.meta.clone();
    meta.chatmark_version = FORMAT_VERSION;
    let mut output = render_frontmatter(&meta)?;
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
    if !matches!(meta.chatmark_version, 1 | FORMAT_VERSION) {
        return Err(format!(
            "Unsupported Chatmark format version {}.",
            meta.chatmark_version
        ));
    }
    Ok(meta)
}

pub(crate) fn parse_body(meta: ConversationMeta, body: &str) -> Result<Conversation, String> {
    let system_prompt = body
        .find(SYSTEM_START)
        .and_then(|start| {
            body[start + SYSTEM_START.len()..]
                .find(SYSTEM_END)
                .map(|end| (start, end))
        })
        .map(|(start, end)| {
            let block = &body[start + SYSTEM_START.len()..start + SYSTEM_START.len() + end];
            if meta.chatmark_version == 1 {
                block.strip_prefix("\n## System\n\n").unwrap_or(block).trim().to_string()
            } else {
                block.trim().to_string()
            }
        })
        .unwrap_or_default();
    let context_re =
        Regex::new(r"<!-- chatmark:context (\{.*\}) -->").map_err(|e| e.to_string())?;
    let context = context_re
        .captures(body)
        .and_then(|capture| capture.get(1))
        .and_then(|json| serde_json::from_str(json.as_str()).ok())
        .unwrap_or_default();
    let mut messages = vec![];
    let mut remaining = body;
    while let Some(start) = remaining.find(MESSAGE_START) {
        remaining = &remaining[start + MESSAGE_START.len()..];
        let marker_end = remaining
            .find(" -->")
            .ok_or("Invalid Chatmark message marker.")?;
        let stored: StoredMessageMeta =
            serde_json::from_str(&remaining[..marker_end]).map_err(|e| e.to_string())?;
        remaining = &remaining[marker_end + 4..];
        let end = remaining
            .find(MESSAGE_END)
            .ok_or("Unclosed Chatmark message block.")?;
        let block = remaining[..end].trim();
        let content = if meta.chatmark_version == 1 {
            let heading = format!("## {}", role_heading(&stored.role));
            block.strip_prefix(&heading).unwrap_or(block).trim().to_string()
        } else {
            block.to_string()
        };
        messages.push(stored.with_content(content));
        remaining = &remaining[end + MESSAGE_END.len()..];
    }
    Ok(Conversation {
        meta,
        system_prompt,
        messages,
        context,
    })
}

pub(crate) fn parse(markdown: &str) -> Result<Conversation, String> {
    let meta = parse_meta(markdown)?;
    if meta.encrypted {
        return Err("This conversation is encrypted and must be unlocked first.".into());
    }
    let (_, body) = split_frontmatter(markdown)?;
    parse_body(meta, body)
}
