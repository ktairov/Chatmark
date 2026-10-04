use chrono::Utc;
use regex::Regex;
use serde::{Deserialize, Serialize};
use std::{
    collections::HashSet,
    fs,
    io::Write,
    path::{Path, PathBuf},
};
use tauri::State;
use tempfile::NamedTempFile;
use uuid::Uuid;

use crate::crypto::UnlockedChats;
use crate::state::WorkspaceState;

const FORMAT_VERSION: u32 = 1;
const MESSAGE_START: &str = "<!-- chatmark:message ";
const MESSAGE_END: &str = "<!-- /chatmark:message -->";
const SYSTEM_START: &str = "<!-- chatmark:system -->";
const SYSTEM_END: &str = "<!-- /chatmark:system -->";

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
pub(crate) enum MessageRole {
    System,
    User,
    Assistant,
    Tool,
    Summary,
    Note,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
pub(crate) enum MessageState {
    Active,
    Deleted,
    Compacted,
    Excluded,
}

fn active_state() -> MessageState {
    MessageState::Active
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub(crate) struct Attachment {
    pub id: String,
    pub name: String,
    pub kind: String,
    pub path: String,
    #[serde(default)]
    pub copied: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub(crate) struct Message {
    pub id: String,
    pub role: MessageRole,
    pub content: String,
    #[serde(default)]
    pub reasoning: String,
    pub created_at: String,
    #[serde(default)]
    pub author: Option<String>,
    #[serde(default)]
    pub provider: Option<String>,
    #[serde(default)]
    pub model: Option<String>,
    #[serde(default)]
    pub thinking_mode: Option<String>,
    #[serde(default)]
    pub attachments: Vec<Attachment>,
    #[serde(default = "active_state")]
    pub state: MessageState,
    #[serde(default)]
    pub error: Option<String>,
    #[serde(default)]
    pub interrupted: bool,
    #[serde(default)]
    pub input_tokens: Option<u64>,
    #[serde(default)]
    pub output_tokens: Option<u64>,
    #[serde(default)]
    pub tokens_per_second: Option<f64>,
    #[serde(default)]
    pub cost: Option<f64>,
    #[serde(default)]
    pub source_message_ids: Vec<String>,
    #[serde(default)]
    pub compact_prompt: Option<String>,
    #[serde(default)]
    pub summary_edits: Vec<SummaryEdit>,
    #[serde(default)]
    pub inconsistent: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub(crate) struct SummaryEdit {
    pub content: String,
    pub edited_at: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub(crate) struct ContextSettings {
    #[serde(default = "default_true")]
    pub include_system_prompt: bool,
    #[serde(default = "default_true")]
    pub include_summaries: bool,
    #[serde(default)]
    pub excluded_message_ids: Vec<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub(crate) struct CryptoMetadata {
    pub kdf: String,
    pub cipher: String,
    pub salt: String,
    pub wrap_nonce: String,
    pub wrapped_content_key: String,
}

fn default_true() -> bool {
    true
}

impl Default for ContextSettings {
    fn default() -> Self {
        Self {
            include_system_prompt: true,
            include_summaries: true,
            excluded_message_ids: vec![],
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub(crate) struct ConversationMeta {
    pub chatmark_version: u32,
    pub id: String,
    pub title: String,
    pub created_at: String,
    pub updated_at: String,
    #[serde(default)]
    pub archived: bool,
    #[serde(default)]
    pub encrypted: bool,
    #[serde(default)]
    pub parent_conversation_id: Option<String>,
    #[serde(default)]
    pub forked_from_message_id: Option<String>,
    #[serde(default)]
    pub default_provider: Option<String>,
    #[serde(default)]
    pub default_model: Option<String>,
    #[serde(default = "default_thinking")]
    pub thinking_mode: String,
    #[serde(default)]
    pub tags: Vec<String>,
    #[serde(default)]
    pub pinned: bool,
    #[serde(default)]
    pub folder: String,
    #[serde(default)]
    pub attachment_count: usize,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub crypto: Option<CryptoMetadata>,
}

fn default_thinking() -> String {
    "auto".into()
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub(crate) struct Conversation {
    #[serde(flatten)]
    pub meta: ConversationMeta,
    #[serde(default)]
    pub system_prompt: String,
    #[serde(default)]
    pub messages: Vec<Message>,
    #[serde(default)]
    pub context: ContextSettings,
}

#[derive(Debug, Deserialize)]
pub(crate) struct NewConversation {
    pub title: Option<String>,
    pub parent_conversation_id: Option<String>,
    pub forked_from_message_id: Option<String>,
    pub default_provider: Option<String>,
    pub default_model: Option<String>,
    pub system_prompt: Option<String>,
    #[serde(default)]
    pub folder: String,
    #[serde(default)]
    pub tags: Vec<String>,
}

#[derive(Debug, Clone, Serialize)]
pub(crate) struct FolderEntry {
    pub path: String,
    pub name: String,
}

#[derive(Debug, Deserialize)]
pub(crate) struct NewMessage {
    pub role: MessageRole,
    pub content: String,
    pub author: Option<String>,
    pub provider: Option<String>,
    pub model: Option<String>,
    pub thinking_mode: Option<String>,
    #[serde(default)]
    pub attachments: Vec<Attachment>,
    #[serde(default)]
    pub interrupted: bool,
    #[serde(default)]
    pub error: Option<String>,
}

fn now() -> String {
    Utc::now().to_rfc3339()
}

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

pub(crate) fn ensure_layout(root: &Path) -> Result<(), String> {
    for path in [
        archive_dir(root),
        assets_dir(root),
    ] {
        fs::create_dir_all(path).map_err(|e| e.to_string())?;
    }
    Ok(())
}

pub(crate) fn archive_dir(root: &Path) -> PathBuf { root.join(".chatmark/archive") }

pub(crate) fn assets_dir(root: &Path) -> PathBuf { root.join(".chatmark/assets") }

fn is_workspace_service(name: &str) -> bool { name.starts_with('.') }

fn user_folder_roots(root: &Path) -> Result<Vec<PathBuf>, String> {
    let mut folders = Vec::new();
    for entry in fs::read_dir(root).map_err(|e| e.to_string())? {
        let entry = entry.map_err(|e| e.to_string())?;
        let name = entry.file_name();
        if !is_workspace_service(&name.to_string_lossy())
            && entry.file_type().map_err(|e| e.to_string())?.is_dir() {
            folders.push(entry.path());
        }
    }
    Ok(folders)
}

pub(crate) fn copied_asset_path(root: &Path, id: &str, stored: &str) -> Result<PathBuf, String> {
    let relative = Path::new(stored);
    let suffix = relative.strip_prefix(Path::new(".chatmark/assets").join(id))
        .map_err(|_| "Invalid copied attachment path.".to_string())?;
    if suffix.as_os_str().is_empty() || !suffix.components().all(|part| matches!(part, std::path::Component::Normal(_))) {
        return Err("Invalid copied attachment path.".into());
    }
    Ok(assets_dir(root).join(id).join(suffix))
}

fn require_layout(root: &Path) -> Result<(), String> {
    if root.is_dir() && archive_dir(root).is_dir() {
        Ok(())
    } else {
        Err("Workspace folder is unavailable or incomplete. Choose another workspace or locate this one again.".into())
    }
}

fn slug(title: &str) -> String {
    let mut value = String::new();
    let mut separator = false;
    for ch in title.to_lowercase().chars() {
        if ch.is_alphanumeric() {
            value.push(ch);
            separator = false;
        } else if !separator && !value.is_empty() {
            value.push('_');
            separator = true;
        }
    }
    value.trim_matches('_').chars().take(12).collect::<String>().trim_end_matches('_').into()
}

fn filename_id(id: &str) -> String {
    Uuid::parse_str(id).map(|uuid| uuid.simple().to_string()).unwrap_or_else(|_| {
        // Preserve uniqueness for imported legacy IDs that are not UUIDs.
        id.as_bytes().iter().map(|byte| format!("{byte:02x}")).collect()
    })
}

fn validate_folder_path(folder: &str) -> Result<PathBuf, String> {
    let mut result = PathBuf::new();
    for component in Path::new(folder).components() {
        match component {
            std::path::Component::Normal(value) => result.push(value),
            _ => return Err("Folder path must be relative to the workspace.".into()),
        }
    }
    if result.components().next().is_some_and(|part| match part {
        std::path::Component::Normal(name) => is_workspace_service(&name.to_string_lossy()),
        _ => true,
    }) {
        return Err("Conversation folder uses a reserved workspace name.".into());
    }
    Ok(result)
}

fn validate_folder_name(name: &str) -> Result<&str, String> {
    let name = name.trim();
    if name.is_empty()
        || !matches!(
            Path::new(name).components().collect::<Vec<_>>().as_slice(),
            [std::path::Component::Normal(_)]
        )
    {
        return Err("Enter a folder name without slashes.".into());
    }
    Ok(name)
}

fn filename_for_meta(meta: &ConversationMeta, suffix_length: usize) -> String {
    let title = slug(&meta.title);
    let kind = if meta.parent_conversation_id.is_some() { "br" } else { "or" };
    let id = filename_id(&meta.id);
    let suffix = &id[id.len().saturating_sub(suffix_length)..];
    format!("{}-{kind}{suffix}.md", if title.is_empty() { "untitled" } else { &title })
}

fn conversation_path_for_meta(root: &Path, meta: &ConversationMeta) -> PathBuf {
    let directory = if meta.archived { archive_dir(root) } else { root.to_path_buf() };
    let folder = if meta.archived {
        PathBuf::new()
    } else {
        validate_folder_path(&meta.folder).unwrap_or_default()
    };
    directory.join(folder).join(filename_for_meta(meta, 5))
}

fn available_conversation_path(
    directory: &Path,
    meta: &ConversationMeta,
    current: Option<&Path>,
    reserved: &HashSet<PathBuf>,
) -> Result<PathBuf, String> {
    let id_length = filename_id(&meta.id).len();
    for suffix_length in 5..=id_length.max(5) {
        let candidate = directory.join(filename_for_meta(meta, suffix_length));
        if current == Some(candidate.as_path()) || (!candidate.exists() && !reserved.contains(&candidate)) {
            return Ok(candidate);
        }
    }
    Err(format!("No unique filename is available for conversation {}.", meta.id))
}

fn destination_for_meta(root: &Path, meta: &ConversationMeta, current: Option<&Path>) -> Result<PathBuf, String> {
    let canonical = conversation_path_for_meta(root, meta);
    let directory = canonical.parent().ok_or("Conversation directory is unavailable.")?;
    available_conversation_path(directory, meta, current, &HashSet::new())
}

#[cfg(test)]
fn conversation_path(root: &Path, conversation: &Conversation) -> PathBuf {
    conversation_path_for_meta(root, &conversation.meta)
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
        output.push_str("\n## System\n\n");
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
        output.push_str(" -->\n## ");
        output.push_str(role_heading(&message.role));
        output.push_str("\n\n");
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

pub(crate) fn require_editable(meta: &ConversationMeta) -> Result<(), String> {
    if meta.archived { Err("Restore the conversation before editing it.".into()) }
    else { Ok(()) }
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
            block
                .strip_prefix("\n## System\n\n")
                .unwrap_or(block)
                .trim()
                .to_string()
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
        let heading = format!("## {}", role_heading(&stored.role));
        let content = block
            .strip_prefix(&heading)
            .unwrap_or(block)
            .trim()
            .to_string();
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

fn parse(markdown: &str) -> Result<Conversation, String> {
    let meta = parse_meta(markdown)?;
    if meta.encrypted {
        return Err("This conversation is encrypted and must be unlocked first.".into());
    }
    let (_, body) = split_frontmatter(markdown)?;
    parse_body(meta, body)
}

pub(crate) fn atomic_write(path: &Path, contents: &str) -> Result<(), String> {
    atomic_write_bytes(path, contents.as_bytes())
}

pub(crate) fn atomic_write_bytes(path: &Path, contents: &[u8]) -> Result<(), String> {
    let parent = path.parent().ok_or("Conversation path has no parent.")?;
    fs::create_dir_all(parent).map_err(|e| e.to_string())?;
    let mut temporary = NamedTempFile::new_in(parent).map_err(|e| e.to_string())?;
    temporary.write_all(contents).map_err(|e| e.to_string())?;
    temporary.flush().map_err(|e| e.to_string())?;
    temporary.persist(path).map_err(|e| e.error.to_string())?;
    Ok(())
}

fn collect_markdown_files(directory: &Path, result: &mut Vec<PathBuf>) -> Result<(), String> {
    if !directory.exists() {
        return Ok(());
    }
    for entry in fs::read_dir(directory).map_err(|e| e.to_string())? {
        let path = entry.map_err(|e| e.to_string())?.path();
        if path.is_dir() {
            collect_markdown_files(&path, result)?;
        } else if path.extension().and_then(|value| value.to_str()) == Some("md") {
            result.push(path);
        }
    }
    Ok(())
}

fn folder_for_path(root: &Path, path: &Path) -> String {
    let parent = match path.parent() { Some(parent) => parent, None => return String::new() };
    parent.strip_prefix(root).map(|relative| relative.to_string_lossy().replace('\\', "/")).unwrap_or_default()
}

fn files(root: &Path) -> Result<Vec<PathBuf>, String> {
    let mut result = vec![];
    for entry in fs::read_dir(root).map_err(|e| e.to_string())? {
        let entry = entry.map_err(|e| e.to_string())?;
        if entry.file_type().map_err(|e| e.to_string())?.is_file()
            && entry.path().extension().and_then(|value| value.to_str()) == Some("md") {
            result.push(entry.path());
        }
    }
    for folder in user_folder_roots(root)? { collect_markdown_files(&folder, &mut result)?; }
    let archive = archive_dir(root);
    if archive.exists() {
        for entry in fs::read_dir(archive).map_err(|error| error.to_string())? {
            let path = entry.map_err(|error| error.to_string())?.path();
            if path.extension().and_then(|value| value.to_str()) == Some("md") {
                result.push(path);
            }
        }
    }
    Ok(result)
}

pub(crate) fn rename_legacy_conversation_files(root: &Path) -> Result<(), String> {
    let legacy = Regex::new(r"^(?:\d{4}-\d{2}-\d{2}--.+--[0-9a-fA-F]{8}|.+-(?:or|br)[0-9a-fA-F]{32})\.md$")
        .map_err(|error| error.to_string())?;
    let canonical_root = root.canonicalize().map_err(|error| error.to_string())?;
    let mut moves = Vec::new();
    let mut destinations = HashSet::new();
    let mut paths = files(root)?;
    paths.sort();
    for path in paths {
        let Some(name) = path.file_name().and_then(|name| name.to_str()) else { continue };
        if !legacy.is_match(name) { continue; }
        if !path.canonicalize().map_err(|error| error.to_string())?.starts_with(&canonical_root) {
            return Err(format!("Conversation path leaves the workspace: {}", path.display()));
        }
        let markdown = fs::read_to_string(&path).map_err(|error| error.to_string())?;
        let Ok(meta) = parse_meta(&markdown) else { continue };
        if meta.id.is_empty() { continue; }
        let destination = available_conversation_path(
            path.parent().ok_or("Conversation directory is unavailable.")?,
            &meta,
            Some(&path),
            &destinations,
        )?;
        if path == destination { continue; }
        destinations.insert(destination.clone());
        moves.push((path, destination));
    }
    let mut completed = Vec::new();
    for (old, new) in moves {
        if let Err(error) = fs::rename(&old, &new) {
            let mut rollback_failed = false;
            for (previous, current) in completed.into_iter().rev() {
                if fs::rename(current, previous).is_err() { rollback_failed = true; }
            }
            return Err(format!("Could not rename {}: {error}{}", old.display(), if rollback_failed { "; some previous renames could not be rolled back" } else { "" }));
        }
        completed.push((old, new));
    }
    Ok(())
}

fn read_file(path: &Path) -> Result<Conversation, String> {
    parse(&fs::read_to_string(path).map_err(|e| e.to_string())?)
}

pub(crate) fn raw_for_id(
    root: &Path,
    id: &str,
) -> Result<(PathBuf, ConversationMeta, String), String> {
    for path in files(root)? {
        let markdown = fs::read_to_string(&path).map_err(|e| e.to_string())?;
        if let Ok(mut meta) = parse_meta(&markdown) {
            if meta.id == id {
                if !meta.archived {
                    meta.folder = folder_for_path(root, &path);
                }
                let (_, body) = split_frontmatter(&markdown)?;
                return Ok((path, meta, body.to_string()));
            }
        }
    }
    Err("Conversation not found.".into())
}

fn write_raw(path: &Path, meta: &ConversationMeta, body: &str) -> Result<(), String> {
    let mut output = render_frontmatter(meta)?;
    output.push_str(body.trim_start_matches('\n'));
    atomic_write(path, &output)
}

fn has_tag(meta: &ConversationMeta, tag: &str) -> bool {
    meta.tags
        .iter()
        .any(|value| value.to_lowercase() == tag.to_lowercase())
}

fn find(root: &Path, id: &str) -> Result<(PathBuf, Conversation), String> {
    for path in files(root)? {
        if let Ok(mut conversation) = read_file(&path) {
            if conversation.meta.id == id {
                if !conversation.meta.archived {
                    conversation.meta.folder = folder_for_path(root, &path);
                }
                return Ok((path, conversation));
            }
        }
    }
    Err("Conversation not found.".into())
}

pub(crate) fn load_from_root(root: &Path, id: &str) -> Result<Conversation, String> {
    find(root, id).map(|(_, conversation)| conversation)
}

pub(crate) fn append_to_root(
    root: &Path,
    id: &str,
    input: NewMessage,
) -> Result<Conversation, String> {
    if input.content.trim().is_empty() && input.attachments.is_empty() {
        return Err("Message cannot be empty.".into());
    }
    let (path, mut conversation) = find(root, id)?;
    require_editable(&conversation.meta)?;
    conversation.messages.push(Message {
        id: Uuid::new_v4().to_string(),
        role: input.role,
        content: input.content,
        reasoning: String::new(),
        created_at: now(),
        author: input.author,
        provider: input.provider,
        model: input.model,
        thinking_mode: input.thinking_mode,
        attachments: input.attachments,
        state: MessageState::Active,
        error: input.error,
        interrupted: input.interrupted,
        input_tokens: None,
        output_tokens: None,
        tokens_per_second: None,
        cost: None,
        source_message_ids: vec![],
        compact_prompt: None,
        summary_edits: vec![],
        inconsistent: false,
    });
    conversation.meta.attachment_count = conversation
        .messages
        .iter()
        .map(|message| message.attachments.len())
        .sum();
    conversation.meta.updated_at = now();
    write_existing(root, &path, &conversation)?;
    Ok(conversation)
}

fn write_existing(root: &Path, old_path: &Path, conversation: &Conversation) -> Result<(), String> {
    let new_path = destination_for_meta(root, &conversation.meta, Some(old_path))?;
    atomic_write(&new_path, &render(conversation)?)?;
    if new_path != old_path && old_path.exists() {
        fs::remove_file(old_path).map_err(|e| e.to_string())?;
    }
    Ok(())
}

pub(crate) fn save_loaded(
    root: &Path,
    conversation: &Conversation,
    unlocks: &UnlockedChats,
) -> Result<(), String> {
    let (path, stored, _) = raw_for_id(root, &conversation.meta.id)?;
    require_editable(&stored)?;
    if conversation.meta.encrypted {
        crate::crypto::save_unlocked(root, conversation, unlocks)
    } else {
        write_existing(root, &path, conversation)
    }
}

#[tauri::command]
pub(crate) fn list_conversations(
    state: State<WorkspaceState>,
) -> Result<Vec<ConversationMeta>, String> {
    let root = state.root()?;
    require_layout(&root)?;
    let mut result: Vec<_> = files(&root)?
        .into_iter()
        .filter_map(|path| {
            fs::read_to_string(&path)
                .ok()
                .and_then(|markdown| parse_meta(&markdown).ok())
                .map(|mut meta| {
                    if !meta.archived {
                        meta.folder = folder_for_path(&root, &path);
                    }
                    meta
                })
        })
        .collect();
    result.sort_by(|a, b| b.updated_at.cmp(&a.updated_at));
    Ok(result)
}

fn collect_folders(
    base: &Path,
    directory: &Path,
    result: &mut Vec<FolderEntry>,
) -> Result<(), String> {
    if !directory.exists() {
        return Ok(());
    }
    for entry in fs::read_dir(directory).map_err(|error| error.to_string())? {
        let path = entry.map_err(|error| error.to_string())?.path();
        if !path.is_dir() {
            continue;
        }
        let relative = path
            .strip_prefix(base)
            .map_err(|error| error.to_string())?
            .to_string_lossy()
            .replace('\\', "/");
        let name = path
            .file_name()
            .and_then(|value| value.to_str())
            .unwrap_or_default()
            .to_string();
        result.push(FolderEntry {
            path: relative,
            name,
        });
        collect_folders(base, &path, result)?;
    }
    Ok(())
}

#[tauri::command]
pub(crate) fn list_conversation_folders(
    state: State<WorkspaceState>,
) -> Result<Vec<FolderEntry>, String> {
    let root = state.root()?;
    require_layout(&root)?;
    let mut result = vec![];
    for folder in user_folder_roots(&root)? {
        let name = folder.file_name().and_then(|name| name.to_str()).unwrap_or_default();
        result.push(FolderEntry { path: name.into(), name: name.into() });
        collect_folders(&root, &folder, &mut result)?;
    }
    result.sort_by(|left, right| left.path.cmp(&right.path));
    Ok(result)
}

#[tauri::command]
pub(crate) fn create_conversation_folder(
    parent: String,
    name: String,
    state: State<WorkspaceState>,
) -> Result<FolderEntry, String> {
    let root = state.root()?;
    require_layout(&root)?;
    let parent = validate_folder_path(&parent)?;
    let name = validate_folder_name(&name)?;
    let relative = parent.join(name);
    validate_folder_path(&relative.to_string_lossy())?;
    let path = root.join(&relative);
    fs::create_dir(&path).map_err(|error| {
        if error.kind() == std::io::ErrorKind::AlreadyExists {
            "A folder with this name already exists.".into()
        } else {
            error.to_string()
        }
    })?;
    let relative = relative.to_string_lossy().replace('\\', "/");
    Ok(FolderEntry {
        path: relative,
        name: name.into(),
    })
}

fn remap_folder(folder: &str, from: &str, to: &str) -> Option<String> {
    if folder == from {
        Some(to.into())
    } else {
        folder.strip_prefix(&format!("{from}/")).map(|suffix| {
            if to.is_empty() {
                suffix.into()
            } else {
                format!("{to}/{suffix}")
            }
        })
    }
}

fn relocate_conversation_folder(
    root: &Path,
    relative: &Path,
    destination_relative: &Path,
) -> Result<FolderEntry, String> {
    if relative.as_os_str().is_empty() {
        return Err("The workspace root cannot be moved.".into());
    }
    validate_folder_path(&destination_relative.to_string_lossy())?;
    let source = root.join(relative);
    if !source.is_dir() {
        return Err("Folder not found.".into());
    }
    let name = destination_relative
        .file_name()
        .and_then(|value| value.to_str())
        .ok_or("Invalid folder name.")?;
    let destination = root.join(destination_relative);
    if destination == source {
        return Ok(FolderEntry {
            path: relative.to_string_lossy().replace('\\', "/"),
            name: name.into(),
        });
    }
    if destination.starts_with(&source) {
        return Err("A folder cannot be moved into itself or its child.".into());
    }
    if !destination.parent().is_some_and(Path::is_dir) {
        return Err("Destination folder does not exist.".into());
    }
    if destination.exists() {
        return Err("A folder with this name already exists.".into());
    }
    fs::rename(&source, &destination).map_err(|error| error.to_string())?;
    let from = relative.to_string_lossy().replace('\\', "/");
    let to = destination_relative.to_string_lossy().replace('\\', "/");
    for file in files(root)? {
        let markdown = fs::read_to_string(&file).map_err(|error| error.to_string())?;
        let Ok(mut meta) = parse_meta(&markdown) else {
            continue;
        };
        let (_, body) = split_frontmatter(&markdown)?;
        let next_folder = if meta.archived {
            remap_folder(&meta.folder, &from, &to)
        } else {
            Some(folder_for_path(root, &file))
        };
        if let Some(next_folder) = next_folder {
            if meta.folder != next_folder {
                meta.folder = next_folder;
                meta.updated_at = now();
                write_raw(&file, &meta, body)?;
            }
        }
    }
    Ok(FolderEntry {
        path: to,
        name: name.into(),
    })
}

#[tauri::command]
pub(crate) fn rename_conversation_folder(
    path: String,
    name: String,
    state: State<WorkspaceState>,
) -> Result<FolderEntry, String> {
    let root = state.root()?;
    let relative = validate_folder_path(&path)?;
    let name = validate_folder_name(&name)?;
    let parent = relative.parent().unwrap_or_else(|| Path::new(""));
    let destination = parent.join(name);
    relocate_conversation_folder(&root, &relative, &destination)
}

#[tauri::command]
pub(crate) fn move_conversation_folder(
    path: String,
    parent: String,
    state: State<WorkspaceState>,
) -> Result<FolderEntry, String> {
    let root = state.root()?;
    let relative = validate_folder_path(&path)?;
    let parent = validate_folder_path(&parent)?;
    let name = relative
        .file_name()
        .ok_or("The workspace root cannot be moved.")?;
    relocate_conversation_folder(&root, &relative, &parent.join(name))
}

#[tauri::command]
pub(crate) fn delete_conversation_folder(
    path: String,
    state: State<WorkspaceState>,
) -> Result<Vec<String>, String> {
    let root = state.root()?;
    let relative = validate_folder_path(&path)?;
    if relative.as_os_str().is_empty() {
        return Err("The workspace root cannot be deleted.".into());
    }
    let source = root.join(&relative);
    if !source.is_dir() {
        return Err("Folder not found.".into());
    }
    let mut folder_files = vec![];
    collect_markdown_files(&source, &mut folder_files)?;
    let removed_ids: Vec<String> = folder_files
        .iter()
        .filter_map(|file| fs::read_to_string(file).ok())
        .filter_map(|markdown| parse_meta(&markdown).ok().map(|meta| meta.id))
        .collect();
    trash::delete(&source).map_err(|error| error.to_string())?;
    for id in &removed_ids {
        let assets = assets_dir(&root).join(id);
        if assets.exists() {
            trash::delete(assets).map_err(|error| error.to_string())?;
        }
    }
    let deleted = relative.to_string_lossy().replace('\\', "/");
    let archive = archive_dir(&root);
    if archive.exists() {
        for entry in fs::read_dir(archive).map_err(|error| error.to_string())? {
            let file = entry.map_err(|error| error.to_string())?.path();
            if file.extension().and_then(|value| value.to_str()) != Some("md") {
                continue;
            }
            let markdown = fs::read_to_string(&file).map_err(|error| error.to_string())?;
            let Ok(mut meta) = parse_meta(&markdown) else {
                continue;
            };
            if remap_folder(&meta.folder, &deleted, "").is_some() {
                let (_, body) = split_frontmatter(&markdown)?;
                meta.folder.clear();
                meta.updated_at = now();
                write_raw(&file, &meta, body)?;
            }
        }
    }
    Ok(removed_ids)
}

#[tauri::command]
pub(crate) fn rename_conversation(
    id: String,
    title: String,
    state: State<WorkspaceState>,
) -> Result<ConversationMeta, String> {
    let root = state.root()?;
    let title = title.trim();
    if title.is_empty() {
        return Err("Conversation title cannot be empty.".into());
    }
    let (path, mut meta, body) = raw_for_id(&root, &id)?;
    require_editable(&meta)?;
    meta.title = title.into();
    meta.updated_at = now();
    let destination = destination_for_meta(&root, &meta, Some(&path))?;
    write_raw(&destination, &meta, &body)?;
    if destination != path && path.exists() {
        fs::remove_file(path).map_err(|error| error.to_string())?;
    }
    Ok(meta)
}

#[tauri::command]
pub(crate) fn set_conversation_pinned(
    id: String,
    pinned: bool,
    state: State<WorkspaceState>,
) -> Result<ConversationMeta, String> {
    let root = state.root()?;
    let (path, mut meta, body) = raw_for_id(&root, &id)?;
    require_editable(&meta)?;
    meta.pinned = pinned;
    meta.updated_at = now();
    write_raw(&path, &meta, &body)?;
    Ok(meta)
}

#[tauri::command]
pub(crate) fn move_conversation_to_folder(
    id: String,
    folder: String,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Conversation, String> {
    let root = state.root()?;
    let folder = validate_folder_path(&folder)?
        .to_string_lossy()
        .replace('\\', "/");
    if !root.join(&folder).is_dir() && !folder.is_empty() {
        return Err("Destination folder does not exist.".into());
    }
    let (old_path, meta, _) = raw_for_id(&root, &id)?;
    require_editable(&meta)?;
    let mut conversation = if meta.encrypted {
        crate::crypto::load_unlocked(&root, &id, &unlocks)?
    } else {
        find(&root, &id)?.1
    };
    conversation.meta.folder = folder;
    conversation.meta.updated_at = now();
    let destination = destination_for_meta(&root, &conversation.meta, Some(&old_path))?;
    if conversation.meta.encrypted {
        crate::crypto::save_unlocked(&root, &conversation, &unlocks)?;
        if destination != old_path {
            if let Some(parent) = destination.parent() {
                fs::create_dir_all(parent).map_err(|error| error.to_string())?;
            }
            fs::rename(&old_path, &destination).map_err(|error| error.to_string())?;
        }
    } else {
        write_existing(&root, &old_path, &conversation)?;
    }
    Ok(conversation)
}

#[tauri::command]
pub(crate) fn search_conversations(
    query: String,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Vec<ConversationMeta>, String> {
    let root = state.root()?;
    let needle = query.trim().to_lowercase();
    if needle.is_empty() {
        return list_conversations(state);
    }
    let exact_tag = needle.strip_prefix("tag:").map(str::trim);
    if exact_tag == Some("") {
        return Ok(vec![]);
    }
    let mut result = vec![];
    for path in files(&root)? {
        let markdown = match fs::read_to_string(&path) {
            Ok(value) => value,
            Err(_) => continue,
        };
        let meta = match parse_meta(&markdown) {
            Ok(value) => value,
            Err(_) => continue,
        };
        if let Some(tag) = exact_tag {
            if has_tag(&meta, tag) {
                result.push(meta);
            }
            continue;
        }
        let metadata_match = format!("{} {}", meta.title, meta.tags.join(" "))
            .to_lowercase()
            .contains(&needle);
        let content_match = if meta.encrypted {
            crate::crypto::load_unlocked(&root, &meta.id, &unlocks)
                .ok()
                .map(|conversation| {
                    conversation.system_prompt.to_lowercase().contains(&needle)
                        || conversation
                            .messages
                            .iter()
                            .any(|message| message.content.to_lowercase().contains(&needle))
                })
                .unwrap_or(false)
        } else {
            markdown.to_lowercase().contains(&needle)
        };
        if metadata_match || content_match {
            result.push(meta)
        }
    }
    result.sort_by(|a, b| b.updated_at.cmp(&a.updated_at));
    Ok(result)
}

fn delete_tag_from_root(root: &Path, tag: &str) -> Result<Vec<ConversationMeta>, String> {
    let tag = tag.trim();
    if tag.is_empty() {
        return Err("Tag cannot be empty.".into());
    }
    let key = tag.to_lowercase();
    let mut changed = Vec::new();
    for path in files(root)? {
        let markdown = fs::read_to_string(&path).map_err(|error| error.to_string())?;
        let Ok(mut meta) = parse_meta(&markdown) else {
            continue;
        };
        let previous = meta.tags.len();
        meta.tags.retain(|value| value.to_lowercase() != key);
        if meta.tags.len() == previous {
            continue;
        }
        let (_, body) = split_frontmatter(&markdown)?;
        meta.updated_at = now();
        write_raw(&path, &meta, body)?;
        changed.push(meta);
    }
    Ok(changed)
}

#[tauri::command]
pub(crate) fn delete_conversation_tag(
    tag: String,
    state: State<WorkspaceState>,
) -> Result<Vec<ConversationMeta>, String> {
    delete_tag_from_root(&state.root()?, &tag)
}

#[tauri::command]
pub(crate) fn load_conversation(
    id: String,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Conversation, String> {
    let root = state.root()?;
    let (_, meta, _) = raw_for_id(&root, &id)?;
    if meta.encrypted {
        crate::crypto::load_unlocked(&root, &id, &unlocks)
    } else {
        find(&root, &id).map(|(_, conversation)| conversation)
    }
}

#[tauri::command]
pub(crate) fn create_conversation(
    input: NewConversation,
    state: State<WorkspaceState>,
) -> Result<Conversation, String> {
    let root = state.root()?;
    require_layout(&root)?;
    let timestamp = now();
    let conversation = Conversation {
        meta: ConversationMeta {
            chatmark_version: FORMAT_VERSION,
            id: Uuid::new_v4().to_string(),
            title: input
                .title
                .filter(|v| !v.trim().is_empty())
                .unwrap_or_else(|| "New conversation".into()),
            created_at: timestamp.clone(),
            updated_at: timestamp,
            archived: false,
            encrypted: false,
            parent_conversation_id: input.parent_conversation_id,
            forked_from_message_id: input.forked_from_message_id,
            default_provider: input.default_provider,
            default_model: input.default_model,
            thinking_mode: "auto".into(),
            tags: input.tags,
            pinned: false,
            folder: validate_folder_path(&input.folder)?
                .to_string_lossy()
                .replace('\\', "/"),
            attachment_count: 0,
            crypto: None,
        },
        system_prompt: input.system_prompt.unwrap_or_default(),
        messages: vec![],
        context: ContextSettings::default(),
    };
    let path = destination_for_meta(&root, &conversation.meta, None)?;
    atomic_write(&path, &render(&conversation)?)?;
    Ok(conversation)
}

#[tauri::command]
pub(crate) fn save_conversation(
    mut conversation: Conversation,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Conversation, String> {
    let root = state.root()?;
    let (path, stored, _) = raw_for_id(&root, &conversation.meta.id)?;
    require_editable(&stored)?;
    conversation.meta.archived = stored.archived;
    conversation.meta.created_at = stored.created_at;
    conversation.meta.updated_at = now();
    conversation.meta.attachment_count = conversation
        .messages
        .iter()
        .map(|message| message.attachments.len())
        .sum();
    let mut ids = HashSet::new();
    if conversation
        .messages
        .iter()
        .any(|message| message.id.is_empty() || !ids.insert(message.id.clone()))
    {
        return Err("Every message must have a unique stable ID.".into());
    }
    if conversation.meta.encrypted {
        crate::crypto::save_unlocked(&root, &conversation, &unlocks)?
    } else {
        write_existing(&root, &path, &conversation)?;
    }
    Ok(conversation)
}

#[tauri::command]
pub(crate) fn append_message(
    id: String,
    input: NewMessage,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Conversation, String> {
    let root = state.root()?;
    append_with_unlock(&root, &id, input, &unlocks)
}

pub(crate) fn append_with_unlock(
    root: &Path,
    id: &str,
    input: NewMessage,
    unlocks: &UnlockedChats,
) -> Result<Conversation, String> {
    let (_, meta, _) = raw_for_id(root, id)?;
    require_editable(&meta)?;
    if !meta.encrypted {
        return append_to_root(root, id, input);
    }
    if input.content.trim().is_empty() && input.attachments.is_empty() {
        return Err("Message cannot be empty.".into());
    }
    let mut conversation = crate::crypto::load_unlocked(root, id, unlocks)?;
    conversation.messages.push(Message {
        id: Uuid::new_v4().to_string(),
        role: input.role,
        content: input.content,
        reasoning: String::new(),
        created_at: now(),
        author: input.author,
        provider: input.provider,
        model: input.model,
        thinking_mode: input.thinking_mode,
        attachments: input.attachments,
        state: MessageState::Active,
        error: input.error,
        interrupted: input.interrupted,
        input_tokens: None,
        output_tokens: None,
        tokens_per_second: None,
        cost: None,
        source_message_ids: vec![],
        compact_prompt: None,
        summary_edits: vec![],
        inconsistent: false,
    });
    conversation.meta.attachment_count = conversation
        .messages
        .iter()
        .map(|message| message.attachments.len())
        .sum();
    conversation.meta.updated_at = now();
    crate::crypto::save_unlocked(root, &conversation, unlocks)?;
    Ok(conversation)
}

#[tauri::command]
pub(crate) fn set_conversation_archived(
    id: String,
    archived: bool,
    state: State<WorkspaceState>,
) -> Result<(), String> {
    let root = state.root()?;
    set_archive_status_in_root(&root, &id, archived)
}

fn set_archive_status_in_root(root: &Path, id: &str, archived: bool) -> Result<(), String> {
    let (path, mut meta, body) = raw_for_id(root, id)?;
    apply_archive_status(&mut meta, archived);
    let destination = destination_for_meta(root, &meta, Some(&path))?;
    write_raw(&destination, &meta, &body)?;
    if destination != path && path.exists() {
        fs::remove_file(path).map_err(|error| error.to_string())?;
    }
    Ok(())
}

fn apply_archive_status(meta: &mut ConversationMeta, archived: bool) {
    meta.archived = archived;
    meta.pinned = false;
    meta.updated_at = now();
}

#[tauri::command]
pub(crate) fn delete_conversation(id: String, state: State<WorkspaceState>) -> Result<(), String> {
    let root = state.root()?;
    let (path, _, _) = raw_for_id(&root, &id)?;
    trash::delete(path).map_err(|e| e.to_string())?;
    let assets = assets_dir(&root).join(id);
    if assets.exists() {
        trash::delete(assets).map_err(|e| e.to_string())?
    }
    Ok(())
}

fn branch_title(content: &str, message_number: usize) -> String {
    let normalized = content.split_whitespace().collect::<Vec<_>>().join(" ");
    if normalized.is_empty() {
        format!("Branch at message {message_number}")
    } else if normalized.chars().count() <= 48 {
        normalized
    } else {
        let prefix: String = normalized.chars().take(47).collect();
        let end = prefix
            .rfind(' ')
            .filter(|position| prefix[..*position].chars().count() >= 24);
        format!("{}…", prefix[..end.unwrap_or(prefix.len())].trim_end())
    }
}

#[tauri::command]
pub(crate) fn fork_conversation(
    id: String,
    message_id: String,
    password: Option<String>,
    encrypted: Option<bool>,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Conversation, String> {
    let root = state.root()?;
    let (_, meta, _) = raw_for_id(&root, &id)?;
    require_editable(&meta)?;
    let parent = if meta.encrypted {
        crate::crypto::load_unlocked(&root, &id, &unlocks)?
    } else {
        find(&root, &id)?.1
    };
    let end = parent
        .messages
        .iter()
        .position(|message| message.id == message_id)
        .ok_or("Fork message not found.")?;
    let timestamp = now();
    let branch_encrypted = meta.encrypted && encrypted.unwrap_or(true);
    let mut fork = parent.clone();
    fork.meta.id = Uuid::new_v4().to_string();
    fork.meta.title = branch_title(&parent.messages[end].content, end + 1);
    fork.meta.created_at = timestamp.clone();
    fork.meta.updated_at = timestamp;
    fork.meta.archived = false;
    let parent_id = parent.meta.id.clone();
    fork.meta.parent_conversation_id = Some(parent_id.clone());
    fork.meta.forked_from_message_id = Some(message_id);
    fork.meta.encrypted = false;
    fork.meta.crypto = None;
    fork.messages.truncate(end + 1);
    let path = destination_for_meta(&root, &fork.meta, None)?;
    if branch_encrypted {
        let password = password
            .filter(|value| !value.is_empty())
            .ok_or("Encrypted branches require their own password.")?;
        let mut encrypted_fork = crate::crypto::encrypt_new(&path, fork, &password, &unlocks)?;
        crate::attachments::copy_assets_for_fork(
            &root,
            &parent_id,
            &mut encrypted_fork,
            true,
            true,
            &unlocks,
        )?;
        crate::crypto::save_unlocked(&root, &encrypted_fork, &unlocks)?;
        Ok(encrypted_fork)
    } else {
        crate::attachments::copy_assets_for_fork(
            &root,
            &parent_id,
            &mut fork,
            meta.encrypted,
            false,
            &unlocks,
        )?;
        atomic_write(&path, &render(&fork)?)?;
        Ok(fork)
    }
}

#[tauri::command]
pub(crate) fn compact_messages(
    id: String,
    message_ids: Vec<String>,
    summary: String,
    prompt: String,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Conversation, String> {
    apply_compact(&state.root()?, &id, message_ids, summary, prompt, None, None, String::new(), None, None, &unlocks)
}

pub(crate) fn compact_positions(conversation: &Conversation, message_ids: &[String]) -> Result<Vec<usize>, String> {
    if message_ids.is_empty() {
        return Err("Select a continuous message range first.".into());
    }
    let positions: Vec<usize> = message_ids
        .iter()
        .map(|id| conversation.messages.iter().position(|message| &message.id == id).ok_or_else(|| "Compact message not found.".to_string()))
        .collect::<Result<_, _>>()?;
    let visible_positions: Vec<_> = conversation
        .messages
        .iter()
        .enumerate()
        .filter(|(_, message)| message.state == MessageState::Active && !conversation.context.excluded_message_ids.contains(&message.id))
        .map(|(position, _)| position)
        .collect();
    let visible_start = visible_positions.iter().position(|position| *position == positions[0]);
    if visible_start
        .and_then(|start| visible_positions.get(start..start + positions.len()))
        != Some(positions.as_slice())
    {
        return Err("Compact requires one continuous message range.".into());
    }
    Ok(positions)
}

pub(crate) fn apply_compact(
    root: &Path,
    id: &str,
    message_ids: Vec<String>,
    summary: String,
    prompt: String,
    provider_id: Option<String>,
    model: Option<String>,
    reasoning: String,
    generated_tokens: Option<u64>,
    tokens_per_second: Option<f64>,
    unlocks: &UnlockedChats,
) -> Result<Conversation, String> {
    if message_ids.is_empty() || summary.trim().is_empty() {
        return Err("Choose a non-empty message range and summary.".into());
    }
    let (path, meta, _) = raw_for_id(root, id)?;
    require_editable(&meta)?;
    let mut conversation = if meta.encrypted {
        crate::crypto::load_unlocked(root, id, unlocks)?
    } else {
        find(root, id)?.1
    };
    let positions = compact_positions(&conversation, &message_ids)?;
    let start = positions[0];
    for position in &positions {
        if conversation.messages[*position].state != MessageState::Active {
            return Err("Only active messages can be compacted.".into());
        }
        conversation.messages[*position].state = MessageState::Compacted;
    }
    let input_tokens = message_ids
        .iter()
        .filter_map(|id| {
            conversation
                .messages
                .iter()
                .find(|message| &message.id == id)
        })
        .map(|message| message.content.chars().count() as u64)
        .sum::<u64>()
        .div_ceil(4);
    let output_tokens = generated_tokens.unwrap_or_else(|| (summary.chars().count() as u64).div_ceil(4));
    let compact = Message {
        id: Uuid::new_v4().to_string(),
        role: MessageRole::Summary,
        content: summary,
        reasoning,
        created_at: now(),
        author: None,
        provider: provider_id.or_else(|| conversation.meta.default_provider.clone()),
        model: model.or_else(|| conversation.meta.default_model.clone()),
        thinking_mode: Some(conversation.meta.thinking_mode.clone()),
        attachments: vec![],
        state: MessageState::Active,
        error: None,
        interrupted: false,
        input_tokens: Some(input_tokens),
        output_tokens: Some(output_tokens),
        tokens_per_second,
        cost: None,
        source_message_ids: message_ids,
        compact_prompt: Some(prompt),
        summary_edits: vec![],
        inconsistent: false,
    };
    conversation.messages.insert(start, compact);
    conversation.meta.updated_at = now();
    if conversation.meta.encrypted {
        crate::crypto::save_unlocked(root, &conversation, unlocks)?
    } else {
        write_existing(root, &path, &conversation)?
    }
    Ok(conversation)
}

#[tauri::command]
pub(crate) fn restore_compact(
    id: String,
    summary_id: String,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Conversation, String> {
    let root = state.root()?;
    let (path, meta, _) = raw_for_id(&root, &id)?;
    require_editable(&meta)?;
    let mut conversation = if meta.encrypted {
        crate::crypto::load_unlocked(&root, &id, &unlocks)?
    } else {
        find(&root, &id)?.1
    };
    let summary = conversation
        .messages
        .iter()
        .find(|message| message.id == summary_id && message.role == MessageRole::Summary)
        .cloned()
        .ok_or("Summary message not found.")?;
    let sources: HashSet<_> = summary.source_message_ids.into_iter().collect();
    for message in &mut conversation.messages {
        if sources.contains(&message.id) && message.state == MessageState::Compacted {
            message.state = MessageState::Active
        }
    }
    conversation
        .messages
        .retain(|message| message.id != summary_id);
    conversation.meta.updated_at = now();
    if conversation.meta.encrypted {
        crate::crypto::save_unlocked(&root, &conversation, &unlocks)?
    } else {
        write_existing(&root, &path, &conversation)?
    }
    Ok(conversation)
}

#[tauri::command]
pub(crate) fn import_conversation(
    source: String,
    state: State<WorkspaceState>,
) -> Result<ConversationMeta, String> {
    let root = state.root()?;
    require_layout(&root)?;
    let markdown = fs::read_to_string(&source).map_err(|e| e.to_string())?;
    let meta = parse_meta(&markdown)?;
    if meta.id.trim().is_empty() || meta.id == "." || meta.id == ".." || meta.id.contains(['/', '\\']) {
        return Err("Imported conversation has an invalid ID.".into());
    }
    if files(&root)?
        .iter()
        .filter_map(|path| fs::read_to_string(path).ok())
        .filter_map(|value| parse_meta(&value).ok())
        .any(|existing| existing.id == meta.id)
    {
        return Err("A conversation with this ID already exists in the workspace.".into());
    }
    let source_path = Path::new(&source);
    let target = destination_for_meta(&root, &ConversationMeta { folder: String::new(), ..meta.clone() }, None)?;
    atomic_write(&target, &markdown)?;
    if let Some(assets) = import_asset_directory(source_path, &meta.id) {
        copy_asset_directory(&assets, &assets_dir(&root).join(&meta.id), None)?
    }
    Ok(meta)
}

fn import_asset_directory(source: &Path, id: &str) -> Option<PathBuf> {
    let directory = source.parent()?;
    let packaged = directory.join("assets").join(id);
    if packaged.is_dir() { return Some(packaged); }
    for ancestor in directory.ancestors() {
        let candidate = ancestor.join(".chatmark/assets").join(id);
        if candidate.is_dir() { return Some(candidate); }
    }
    None
}

fn copy_asset_directory(
    source: &Path,
    destination: &Path,
    decrypt: Option<(&str, &UnlockedChats)>,
) -> Result<(), String> {
    fs::create_dir_all(destination).map_err(|e| e.to_string())?;
    for entry in fs::read_dir(source).map_err(|e| e.to_string())? {
        let path = entry.map_err(|e| e.to_string())?.path();
        if !path.is_file() {
            continue;
        }
        let name = path.file_name().ok_or("Attachment has no filename.")?;
        let bytes = fs::read(&path).map_err(|e| e.to_string())?;
        let bytes = if let Some((id, unlocks)) = decrypt {
            crate::crypto::decrypt_asset(id, &bytes, unlocks)?
        } else {
            bytes
        };
        atomic_write_bytes(&destination.join(name), &bytes)?
    }
    Ok(())
}

fn unique_file(directory: &Path, name: &str) -> PathBuf {
    let initial = directory.join(name);
    if !initial.exists() {
        return initial;
    }
    let path = Path::new(name);
    let stem = path
        .file_stem()
        .and_then(|v| v.to_str())
        .unwrap_or("conversation");
    let extension = path.extension().and_then(|v| v.to_str()).unwrap_or("md");
    for index in 2..10000 {
        let candidate_stem = stem.rfind("-or").or_else(|| stem.rfind("-br"))
            .map(|split| format!("{}_copy_{}{}", &stem[..split], index, &stem[split..]))
            .unwrap_or_else(|| format!("{stem}_{index}"));
        let candidate = directory.join(format!("{candidate_stem}.{extension}"));
        if !candidate.exists() {
            return candidate;
        }
    }
    directory.join(format!("{}_{}", Uuid::new_v4().simple(), name))
}

#[tauri::command]
pub(crate) fn export_conversation(
    id: String,
    directory: String,
    decrypted: bool,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<String, String> {
    let root = state.root()?;
    let (source, meta, _) = raw_for_id(&root, &id)?;
    let destination_root = PathBuf::from(directory);
    if !destination_root.is_dir() {
        return Err("Choose an existing export folder.".into());
    }
    let filename = source
        .file_name()
        .and_then(|value| value.to_str())
        .unwrap_or("chatmark-export.md");
    let destination = unique_file(&destination_root, filename);
    if meta.encrypted && decrypted {
        let mut conversation = crate::crypto::load_unlocked(&root, &id, &unlocks)?;
        conversation.meta.encrypted = false;
        conversation.meta.crypto = None;
        atomic_write(&destination, &render(&conversation)?)?
    } else {
        fs::copy(source, &destination).map_err(|e| e.to_string())?;
    }
    let assets = assets_dir(&root).join(&id);
    if assets.is_dir() {
        let export_assets = destination_root.join("assets").join(&id);
        copy_asset_directory(
            &assets,
            &export_assets,
            if meta.encrypted && decrypted {
                Some((&id, &unlocks))
            } else {
                None
            },
        )?
    }
    Ok(destination.to_string_lossy().into_owned())
}

#[cfg(test)]
mod tests {
    use super::*;
    use tauri::Manager;

    #[test]
    fn workspace_actions_persist_folders_branches_archive_encryption_and_assets() {
        let directory = tempfile::tempdir().unwrap();
        let root = directory.path().join("workspace");
        ensure_layout(&root).unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(root.clone()));
        app.manage(UnlockedChats::default());

        create_conversation_folder("".into(), "Projects".into(), app.state()).unwrap();
        let parent = create_conversation(NewConversation {
            title: Some("Parent".into()), parent_conversation_id: None,
            forked_from_message_id: None, default_provider: None, default_model: None,
            system_prompt: None, folder: "Projects".into(), tags: vec!["research".into()],
        }, app.state()).unwrap();
        let source = directory.path().join("reference.txt");
        fs::write(&source, b"attachment payload").unwrap();
        let attachment = crate::attachments::attach_file(
            parent.meta.id.clone(), source.to_string_lossy().into_owned(), true,
            app.state(), app.state(),
        ).unwrap();
        let parent = append_message(parent.meta.id.clone(), NewMessage {
            role: MessageRole::User, content: "Branch from here".into(), author: None,
            provider: None, model: None, thinking_mode: None,
            attachments: vec![attachment], interrupted: false, error: None,
        }, app.state(), app.state()).unwrap();
        let branch = fork_conversation(
            parent.meta.id.clone(), parent.messages[0].id.clone(), None, None,
            app.state(), app.state(),
        ).unwrap();
        assert_eq!(branch.meta.parent_conversation_id.as_deref(), Some(parent.meta.id.as_str()));
        assert_eq!(branch.meta.folder, "Projects");
        let branch_asset = root.join(&branch.messages[0].attachments[0].path);
        assert_eq!(fs::read(branch_asset).unwrap(), b"attachment payload");
        let (_, branch_on_disk) = find(&root, &branch.meta.id).unwrap();
        assert_eq!(branch_on_disk.meta.forked_from_message_id, Some(parent.messages[0].id.clone()));

        set_conversation_archived(parent.meta.id.clone(), true, app.state()).unwrap();
        let (archived_path, archived_meta, _) = raw_for_id(&root, &parent.meta.id).unwrap();
        assert!(archived_path.starts_with(archive_dir(&root)));
        assert!(archived_meta.archived);
        assert!(raw_for_id(&root, &branch.meta.id).unwrap().0.starts_with(root.join("Projects")));

        let secret = create_conversation(NewConversation {
            title: Some("Private".into()), parent_conversation_id: None,
            forked_from_message_id: None, default_provider: None, default_model: None,
            system_prompt: None, folder: "Projects".into(), tags: vec![],
        }, app.state()).unwrap();
        append_message(secret.meta.id.clone(), NewMessage {
            role: MessageRole::User, content: "private text".into(), author: None,
            provider: None, model: None, thinking_mode: None, attachments: vec![],
            interrupted: false, error: None,
        }, app.state(), app.state()).unwrap();
        crate::crypto::encrypt_conversation(
            secret.meta.id.clone(), "test password".into(), app.state(), app.state(),
        ).unwrap();
        let (path, meta, _) = raw_for_id(&root, &secret.meta.id).unwrap();
        assert!(meta.encrypted);
        assert!(!fs::read_to_string(path).unwrap().contains("private text"));
        assert_eq!(load_conversation(secret.meta.id, app.state(), app.state()).unwrap().messages[0].content, "private text");
    }

    #[test]
    fn exported_conversation_with_attachment_imports_into_another_workspace() {
        let directory = tempfile::tempdir().unwrap();
        let source_root = directory.path().join("source");
        let target_root = directory.path().join("target");
        let export_root = directory.path().join("export");
        ensure_layout(&source_root).unwrap();
        ensure_layout(&target_root).unwrap();
        fs::create_dir(&export_root).unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(source_root));
        app.manage(UnlockedChats::default());
        let chat = create_conversation(NewConversation {
            title: Some("With attachment".into()), parent_conversation_id: None,
            forked_from_message_id: None, default_provider: None, default_model: None,
            system_prompt: None, folder: "".into(), tags: vec![],
        }, app.state()).unwrap();
        let source = directory.path().join("diagram.txt");
        fs::write(&source, b"portable attachment").unwrap();
        let attachment = crate::attachments::attach_file(
            chat.meta.id.clone(), source.to_string_lossy().into_owned(), true,
            app.state(), app.state(),
        ).unwrap();
        append_message(chat.meta.id.clone(), NewMessage {
            role: MessageRole::User, content: "See attachment".into(), author: None,
            provider: None, model: None, thinking_mode: None,
            attachments: vec![attachment], interrupted: false, error: None,
        }, app.state(), app.state()).unwrap();
        let exported = export_conversation(
            chat.meta.id.clone(), export_root.to_string_lossy().into_owned(), false,
            app.state(), app.state(),
        ).unwrap();
        assert!(export_root.join("assets").join(&chat.meta.id).join("diagram.txt").exists());

        app.state::<WorkspaceState>().set_root(target_root.clone()).unwrap();
        import_conversation(exported, app.state()).unwrap();
        let imported = load_conversation(chat.meta.id, app.state(), app.state()).unwrap();
        assert_eq!(imported.messages[0].content, "See attachment");
        assert_eq!(fs::read(copied_asset_path(&target_root, &imported.meta.id, &imported.messages[0].attachments[0].path).unwrap()).unwrap(), b"portable attachment");
    }

    #[test]
    fn import_from_new_workspace_finds_hidden_assets() {
        let directory = tempfile::tempdir().unwrap();
        let source_root = directory.path().join("source");
        let target_root = directory.path().join("target");
        ensure_layout(&source_root).unwrap();
        ensure_layout(&target_root).unwrap();
        fs::create_dir_all(source_root.join("Projects/Research")).unwrap();
        let mut chat = sample();
        chat.meta.folder = "Projects/Research".into();
        chat.messages[0].attachments = vec![Attachment {
            id: "asset-1".into(), name: "note.txt".into(), kind: "file".into(),
            path: ".chatmark/assets/chat-1/note.txt".into(), copied: true,
        }];
        let source = conversation_path(&source_root, &chat);
        atomic_write(&source, &render(&chat).unwrap()).unwrap();
        fs::create_dir_all(assets_dir(&source_root).join("chat-1")).unwrap();
        fs::write(assets_dir(&source_root).join("chat-1/note.txt"), b"hidden asset").unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(target_root.clone()));
        import_conversation(source.to_string_lossy().into_owned(), app.state()).unwrap();
        assert_eq!(fs::read(assets_dir(&target_root).join("chat-1/note.txt")).unwrap(), b"hidden asset");
    }

    #[test]
    fn import_rejects_id_that_could_escape_assets_folder() {
        let directory = tempfile::tempdir().unwrap();
        let root = directory.path().join("workspace");
        ensure_layout(&root).unwrap();
        let source = directory.path().join("malicious.md");
        let mut chat = sample();
        chat.meta.id = "../../outside".into();
        atomic_write(&source, &render(&chat).unwrap()).unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(root.clone()));
        assert!(import_conversation(source.to_string_lossy().into_owned(), app.state()).is_err());
        assert!(files(&root).unwrap().is_empty());
    }

    #[test]
    fn archive_and_restore_clear_pinned_state() {
        let mut meta = sample().meta;
        assert!(meta.pinned);
        apply_archive_status(&mut meta, true);
        assert!(meta.archived);
        assert!(!meta.pinned);
        meta.pinned = true; // Legacy archived metadata can still contain a pin.
        apply_archive_status(&mut meta, false);
        assert!(!meta.archived);
        assert!(!meta.pinned);
    }

    #[test]
    fn archived_conversation_rejects_new_messages() {
        let temp = tempfile::tempdir().unwrap();
        ensure_layout(temp.path()).unwrap();
        let mut conversation = sample();
        conversation.meta.archived = true;
        atomic_write(
            &conversation_path(temp.path(), &conversation),
            &render(&conversation).unwrap(),
        )
        .unwrap();
        let result = append_to_root(
            temp.path(),
            &conversation.meta.id,
            NewMessage {
                role: MessageRole::User,
                content: "Should not be saved".into(),
                author: None,
                provider: None,
                model: None,
                thinking_mode: None,
                attachments: vec![],
                interrupted: false,
                error: None,
            },
        );
        assert!(result.unwrap_err().contains("Restore the conversation"));
        assert_eq!(
            load_from_root(temp.path(), &conversation.meta.id).unwrap(),
            conversation
        );
    }

    #[test]
    fn archived_conversation_rejects_mutations_but_allows_tag_cleanup_and_restore() {
        let directory = tempfile::tempdir().unwrap();
        ensure_layout(directory.path()).unwrap();
        let mut chat = sample();
        chat.meta.archived = true;
        let path = conversation_path(directory.path(), &chat);
        atomic_write(&path, &render(&chat).unwrap()).unwrap();
        let original = fs::read(&path).unwrap();
        let source = directory.path().join("source.txt");
        fs::write(&source, b"data").unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(directory.path().to_path_buf()));
        app.manage(UnlockedChats::default());

        assert!(set_conversation_pinned(chat.meta.id.clone(), false, app.state()).is_err());
        assert!(fork_conversation(chat.meta.id.clone(), chat.messages[0].id.clone(), None, None, app.state(), app.state()).is_err());
        assert!(crate::attachments::attach_file(chat.meta.id.clone(), source.to_string_lossy().into_owned(), true, app.state(), app.state()).is_err());
        assert!(crate::crypto::encrypt_conversation(chat.meta.id.clone(), "password".into(), app.state(), app.state()).is_err());
        assert!(save_conversation(chat.clone(), app.state(), app.state()).is_err());
        assert!(compact_messages(chat.meta.id.clone(), vec![chat.messages[0].id.clone()], "Summary".into(), "Prompt".into(), app.state(), app.state()).is_err());
        assert_eq!(fs::read(&path).unwrap(), original);

        let changed = delete_conversation_tag("work".into(), app.state()).unwrap();
        assert_eq!(changed.len(), 1);
        assert!(raw_for_id(directory.path(), &chat.meta.id).unwrap().1.tags.is_empty());
        set_conversation_archived(chat.meta.id.clone(), false, app.state()).unwrap();
        assert!(!raw_for_id(directory.path(), &chat.meta.id).unwrap().1.archived);
    }

    #[test]
    fn archived_encrypted_chat_cannot_change_password_or_remove_encryption() {
        let directory = tempfile::tempdir().unwrap();
        ensure_layout(directory.path()).unwrap();
        let mut chat = sample();
        chat.meta.id = "protected".into();
        let path = conversation_path(directory.path(), &chat);
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(directory.path().to_path_buf()));
        app.manage(UnlockedChats::default());
        crate::crypto::encrypt_new(&path, chat.clone(), "old password", &app.state::<UnlockedChats>()).unwrap();
        set_conversation_archived(chat.meta.id.clone(), true, app.state()).unwrap();
        let (archived_path, _, _) = raw_for_id(directory.path(), &chat.meta.id).unwrap();
        let original = fs::read(&archived_path).unwrap();
        assert!(crate::crypto::change_conversation_password(chat.meta.id.clone(), "new password".into(), app.state(), app.state()).is_err());
        assert!(crate::crypto::remove_conversation_encryption(chat.meta.id.clone(), app.state(), app.state()).is_err());
        assert_eq!(fs::read(archived_path).unwrap(), original);
    }

    #[test]
    fn encrypted_conversation_can_be_restored_without_unlocking() {
        let temp = tempfile::tempdir().unwrap();
        ensure_layout(temp.path()).unwrap();
        let mut meta = sample().meta;
        meta.encrypted = true;
        let original_body = "```chatmark-encrypted\nopaque-ciphertext\n```\n";
        write_raw(
            &conversation_path_for_meta(temp.path(), &meta),
            &meta,
            original_body,
        )
        .unwrap();

        set_archive_status_in_root(temp.path(), &meta.id, true).unwrap();
        let (archived_path, archived_meta, archived_body) =
            raw_for_id(temp.path(), &meta.id).unwrap();
        assert!(archived_path.starts_with(archive_dir(temp.path())));
        assert!(archived_meta.archived);
        assert_eq!(archived_body.trim_start_matches('\n'), original_body);

        set_archive_status_in_root(temp.path(), &meta.id, false).unwrap();
        let (restored_path, restored_meta, restored_body) =
            raw_for_id(temp.path(), &meta.id).unwrap();
        assert!(restored_path.starts_with(temp.path()));
        assert!(!restored_path.starts_with(archive_dir(temp.path())));
        assert!(!restored_meta.archived);
        assert_eq!(restored_body.trim_start_matches('\n'), original_body);
    }

    #[test]
    fn tag_matching_is_exact_and_case_insensitive() {
        let mut meta = sample().meta;
        meta.tags = vec!["Project Work".into()];
        assert!(has_tag(&meta, "project work"));
        assert!(!has_tag(&meta, "work"));
        assert!(!has_tag(&meta, "project"));
    }

    #[test]
    fn deleting_tag_preserves_open_and_encrypted_bodies() {
        let temp = tempfile::tempdir().unwrap();
        ensure_layout(temp.path()).unwrap();
        let mut open = sample();
        open.meta.tags = vec!["Work".into(), "other".into()];
        let open_path = conversation_path(temp.path(), &open);
        atomic_write(&open_path, &render(&open).unwrap()).unwrap();
        let mut encrypted_meta = open.meta.clone();
        encrypted_meta.id = "encrypted-chat".into();
        encrypted_meta.encrypted = true;
        encrypted_meta.archived = true;
        encrypted_meta.tags = vec!["work".into()];
        let encrypted_path = archive_dir(temp.path()).join("encrypted-chat.md");
        write_raw(
            &encrypted_path,
            &encrypted_meta,
            "```chatmark-encrypted\nsecret-body\n```\n",
        )
        .unwrap();
        let before_open_body = split_frontmatter(&fs::read_to_string(&open_path).unwrap())
            .unwrap()
            .1
            .to_owned();
        let before_encrypted_body =
            split_frontmatter(&fs::read_to_string(&encrypted_path).unwrap())
                .unwrap()
                .1
                .to_owned();
        let changed = delete_tag_from_root(temp.path(), "WORK").unwrap();
        assert_eq!(changed.len(), 2);
        assert_eq!(
            parse_meta(&fs::read_to_string(&open_path).unwrap())
                .unwrap()
                .tags,
            vec!["other"]
        );
        assert!(parse_meta(&fs::read_to_string(&encrypted_path).unwrap())
            .unwrap()
            .tags
            .is_empty());
        assert_eq!(
            split_frontmatter(&fs::read_to_string(&open_path).unwrap())
                .unwrap()
                .1,
            before_open_body
        );
        assert_eq!(
            split_frontmatter(&fs::read_to_string(&encrypted_path).unwrap())
                .unwrap()
                .1,
            before_encrypted_body
        );
    }

    fn sample() -> Conversation {
        Conversation {
            meta: ConversationMeta {
                chatmark_version: 1,
                id: "chat-1".into(),
                title: "Project idea".into(),
                created_at: "2026-09-30T12:00:00Z".into(),
                updated_at: "2026-09-30T12:01:00Z".into(),
                archived: false,
                encrypted: false,
                parent_conversation_id: None,
                forked_from_message_id: None,
                default_provider: Some("ollama".into()),
                default_model: Some("local".into()),
                thinking_mode: "low".into(),
                tags: vec!["work".into()],
                pinned: true,
                folder: String::new(),
                attachment_count: 0,
                crypto: None,
            },
            system_prompt: "Be concise.".into(),
            messages: vec![Message {
                id: "msg-1".into(),
                role: MessageRole::User,
                content: "Hello **Markdown**.".into(),
                reasoning: String::new(),
                created_at: "2026-09-30T12:01:00Z".into(),
                author: None,
                provider: None,
                model: None,
                thinking_mode: None,
                attachments: vec![],
                state: MessageState::Active,
                error: None,
                interrupted: false,
                input_tokens: None,
                output_tokens: None,
                tokens_per_second: None,
                cost: None,
                source_message_ids: vec![],
                compact_prompt: None,
                summary_edits: vec![],
                inconsistent: false,
            }],
            context: ContextSettings::default(),
        }
    }

    #[test]
    fn filenames_use_underscores_and_mark_originals_or_branches() {
        let root = tempfile::tempdir().unwrap();
        let mut conversation = sample();
        conversation.meta.id = "123e4567-e89b-12d3-a456-426614174000".into();
        conversation.meta.title = "Объясни архитектуру VLIW!".into();
        let original = conversation_path(root.path(), &conversation);
        assert_eq!(original.file_name().unwrap(), "объясни_архи-or74000.md");
        conversation.meta.parent_conversation_id = Some("parent-id".into());
        conversation.meta.title = "Четвёртое сообщение".into();
        let branch = conversation_path(root.path(), &conversation);
        assert_eq!(branch.file_name().unwrap(), "четвёртое_со-br74000.md");
    }

    #[test]
    fn old_filenames_are_renamed_without_changing_contents_or_folders() {
        let root = tempfile::tempdir().unwrap();
        ensure_layout(root.path()).unwrap();
        fs::create_dir(root.path().join("Projects")).unwrap();
        let mut original = sample();
        original.meta.id = "123e4567-e89b-12d3-a456-426614174000".into();
        original.meta.folder = "Projects".into();
        let old_original = root.path().join("Projects/2026-09-30--project-idea--123e4567.md");
        let original_bytes = render(&original).unwrap();
        fs::write(&old_original, &original_bytes).unwrap();

        let mut branch = original.clone();
        branch.meta.id = "123e4567-e89b-12d3-a456-426614174001".into();
        branch.meta.title = "Fourth message".into();
        branch.meta.parent_conversation_id = Some(original.meta.id.clone());
        branch.meta.archived = true;
        branch.meta.encrypted = true;
        let old_branch = archive_dir(root.path()).join("2026-09-30--fourth-message--123e4567.md");
        let branch_bytes = format!("{}opaque encrypted body\n", render_frontmatter(&branch.meta).unwrap());
        fs::write(&old_branch, &branch_bytes).unwrap();

        let mut current = original.clone();
        current.meta.id = "123e4567-e89b-12d3-a456-426614174002".into();
        current.meta.folder.clear();
        let full_id_name = root.path().join("project_idea-or123e4567e89b12d3a456426614174002.md");
        let current_bytes = render(&current).unwrap();
        fs::write(&full_id_name, &current_bytes).unwrap();

        rename_legacy_conversation_files(root.path()).unwrap();
        let new_original = conversation_path(root.path(), &original);
        let new_branch = conversation_path(root.path(), &branch);
        let new_current = conversation_path(root.path(), &current);
        assert!(!old_original.exists());
        assert!(!old_branch.exists());
        assert!(!full_id_name.exists());
        assert_eq!(fs::read_to_string(&new_original).unwrap(), original_bytes);
        assert_eq!(fs::read_to_string(&new_branch).unwrap(), branch_bytes);
        assert_eq!(fs::read_to_string(&new_current).unwrap(), current_bytes);
        assert_eq!(raw_for_id(root.path(), &original.meta.id).unwrap().0, new_original);
        assert_eq!(raw_for_id(root.path(), &branch.meta.id).unwrap().0, new_branch);
        rename_legacy_conversation_files(root.path()).unwrap();
    }

    #[test]
    fn old_filename_rename_extends_id_instead_of_overwriting_a_target() {
        let root = tempfile::tempdir().unwrap();
        ensure_layout(root.path()).unwrap();
        let mut conversation = sample();
        conversation.meta.id = "123e4567-e89b-12d3-a456-426614174000".into();
        let old = root.path().join("2026-09-30--project-idea--123e4567.md");
        fs::write(&old, render(&conversation).unwrap()).unwrap();
        let target = conversation_path(root.path(), &conversation);
        fs::write(&target, "existing data").unwrap();
        rename_legacy_conversation_files(root.path()).unwrap();
        assert!(!old.exists());
        assert_eq!(fs::read_to_string(target).unwrap(), "existing data");
        assert!(root.path().join(filename_for_meta(&conversation.meta, 6)).exists());
    }

    #[test]
    fn two_conversations_with_same_short_suffix_keep_distinct_files() {
        let root = tempfile::tempdir().unwrap();
        ensure_layout(root.path()).unwrap();
        let mut first = sample();
        first.meta.id = "123e4567-e89b-12d3-a456-426614174000".into();
        let mut second = first.clone();
        second.meta.id = "923e4567-e89b-12d3-a456-426614174000".into();
        let first_path = destination_for_meta(root.path(), &first.meta, None).unwrap();
        atomic_write(&first_path, &render(&first).unwrap()).unwrap();
        let second_path = destination_for_meta(root.path(), &second.meta, None).unwrap();
        assert_ne!(first_path, second_path);
        assert_eq!(second_path.file_name().unwrap(), filename_for_meta(&second.meta, 6).as_str());
        atomic_write(&second_path, &render(&second).unwrap()).unwrap();
        assert_eq!(raw_for_id(root.path(), &first.meta.id).unwrap().0, first_path);
        assert_eq!(raw_for_id(root.path(), &second.meta.id).unwrap().0, second_path);
    }

    #[test]
    fn repeated_export_keeps_branch_marker_at_the_end() {
        let directory = tempfile::tempdir().unwrap();
        let name = "fourth_message-br123e4567e89b12d3a456426614174000.md";
        fs::write(directory.path().join(name), "first export").unwrap();
        assert_eq!(unique_file(directory.path(), name).file_name().unwrap(),
            "fourth_message_copy_2-br123e4567e89b12d3a456426614174000.md");
    }

    #[test]
    fn branch_title_comes_from_the_selected_message() {
        assert_eq!(branch_title("четыре", 4), "четыре");
        assert_eq!(
            branch_title("  First line\n  second line  ", 2),
            "First line second line"
        );
        assert_eq!(branch_title("   ", 5), "Branch at message 5");
        assert_eq!(branch_title(&"я".repeat(80), 1).chars().count(), 48);
        assert!(branch_title(
            "This is a somewhat longer message whose ending should be shortened",
            1
        )
        .ends_with('…'));
    }

    #[test]
    fn markdown_round_trip_is_readable_and_stable() {
        let markdown = render(&sample()).unwrap();
        assert!(markdown.contains("## User\n\nHello **Markdown**."));
        assert!(markdown.contains("<!-- chatmark:message"));
        assert_eq!(parse(&markdown).unwrap(), sample());
    }

    #[test]
    fn layout_contains_portable_workspace_folders() {
        let temp = tempfile::tempdir().unwrap();
        ensure_layout(temp.path()).unwrap();
        for folder in [".chatmark/archive", ".chatmark/assets"] {
            assert!(temp.path().join(folder).is_dir());
        }
        assert!(!temp.path().join("chats").exists());
        assert!(!temp.path().join("archive").exists());
        assert!(!temp.path().join("assets").exists());
    }

    #[test]
    fn root_conversations_and_folders_are_separate_from_service_data() {
        let temp = tempfile::tempdir().unwrap();
        let root = temp.path().to_path_buf();
        ensure_layout(&root).unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(root.clone()));

        let unfiled = create_conversation(NewConversation {
            title: Some("Unfiled".into()), parent_conversation_id: None,
            forked_from_message_id: None, default_provider: None, default_model: None,
            system_prompt: None, folder: "".into(), tags: vec![],
        }, app.state()).unwrap();
        let folder = create_conversation_folder("".into(), "Projects".into(), app.state()).unwrap();
        assert_eq!(folder.path, "Projects");
        let nested = create_conversation_folder("Projects".into(), "Research".into(), app.state()).unwrap();
        assert_eq!(nested.path, "Projects/Research");
        let folders = list_conversation_folders(app.state()).unwrap();
        assert_eq!(folders.iter().map(|folder| folder.path.as_str()).collect::<Vec<_>>(), vec!["Projects", "Projects/Research"]);
        assert_eq!(raw_for_id(&root, &unfiled.meta.id).unwrap().0.parent(), Some(root.as_path()));
        assert!(create_conversation_folder("".into(), ".chatmark".into(), app.state()).is_err());
        assert_eq!(create_conversation_folder("".into(), "chats".into(), app.state()).unwrap().path, "chats");
    }

    #[test]
    fn copied_asset_paths_require_current_layout_and_reject_escaping_paths() {
        let root = Path::new("/workspace");
        let target = assets_dir(root).join("chat/file.png");
        assert_eq!(copied_asset_path(root, "chat", ".chatmark/assets/chat/file.png").unwrap(), target);
        assert!(copied_asset_path(root, "chat", "assets/chat/file.png").is_err());
        assert!(copied_asset_path(root, "chat", ".chatmark/assets/chat/../other/file.png").is_err());
        assert!(copied_asset_path(root, "chat", "assets/other/file.png").is_err());
    }

    #[test]
    fn active_folders_do_not_create_archive_folders() {
        let temp = tempfile::tempdir().unwrap();
        let mut conversation = sample();
        conversation.meta.folder = "projects/research".into();
        assert!(conversation_path(temp.path(), &conversation)
            .starts_with(temp.path().join("projects/research")));
        conversation.meta.archived = true;
        let archived = conversation_path(temp.path(), &conversation);
        let archive = archive_dir(temp.path());
        assert_eq!(archived.parent(), Some(archive.as_path()));
        assert_eq!(conversation.meta.folder, "projects/research");
    }

    #[test]
    fn folder_rename_remaps_itself_and_descendants_only() {
        assert_eq!(
            remap_folder("projects", "projects", "work"),
            Some("work".into())
        );
        assert_eq!(
            remap_folder("projects/research", "projects", "work"),
            Some("work/research".into())
        );
        assert_eq!(remap_folder("personal", "projects", "work"), None);
    }

    #[test]
    fn moving_folder_remaps_nested_and_archived_conversations() {
        let temp = tempfile::tempdir().unwrap();
        ensure_layout(temp.path()).unwrap();
        fs::create_dir_all(temp.path().join("projects/notes")).unwrap();
        fs::create_dir(temp.path().join("work")).unwrap();
        let mut active = sample();
        active.meta.folder = "projects/notes".into();
        let active_path = conversation_path(temp.path(), &active);
        atomic_write(&active_path, &render(&active).unwrap()).unwrap();
        let mut archived = sample();
        archived.meta.id = "archived".into();
        archived.meta.archived = true;
        archived.meta.folder = "projects/notes".into();
        let archived_path = conversation_path(temp.path(), &archived);
        atomic_write(&archived_path, &render(&archived).unwrap()).unwrap();

        assert!(relocate_conversation_folder(
            temp.path(),
            Path::new("projects"),
            Path::new("projects/notes/projects"),
        )
        .is_err());
        fs::create_dir(temp.path().join("work/projects")).unwrap();
        assert!(relocate_conversation_folder(
            temp.path(),
            Path::new("projects"),
            Path::new("work/projects"),
        )
        .is_err());
        fs::remove_dir(temp.path().join("work/projects")).unwrap();
        let moved = relocate_conversation_folder(
            temp.path(),
            Path::new("projects"),
            Path::new("work/projects"),
        )
        .unwrap();
        assert_eq!(moved.path, "work/projects");
        assert!(temp.path().join("work/projects/notes").is_dir());
        assert!(!temp.path().join("projects").exists());
        let (_, active_meta, _) = raw_for_id(temp.path(), &active.meta.id).unwrap();
        assert_eq!(active_meta.folder, "work/projects/notes");
        let (_, archived_meta, _) = raw_for_id(temp.path(), "archived").unwrap();
        assert_eq!(archived_meta.folder, "work/projects/notes");
    }

    #[test]
    fn compact_is_reversible_in_the_markdown_model() {
        let temp = tempfile::tempdir().unwrap();
        ensure_layout(temp.path()).unwrap();
        let mut conversation = sample();
        conversation.messages.push(Message {
            id: "msg-2".into(),
            role: MessageRole::Assistant,
            content: "World".into(),
            reasoning: String::new(),
            created_at: now(),
            author: None,
            provider: None,
            model: None,
            thinking_mode: None,
            attachments: vec![],
            state: MessageState::Active,
            error: None,
            interrupted: false,
            input_tokens: None,
            output_tokens: None,
            tokens_per_second: None,
            cost: None,
            source_message_ids: vec![],
            compact_prompt: None,
            summary_edits: vec![],
            inconsistent: false,
        });
        let path = conversation_path(temp.path(), &conversation);
        atomic_write(&path, &render(&conversation).unwrap()).unwrap();
        let compacted = apply_compact(
            temp.path(),
            "chat-1",
            vec!["msg-1".into(), "msg-2".into()],
            "Greeting exchanged.".into(),
            "Summarize".into(),
            Some("summary-provider".into()),
            Some("summary-model".into()),
            "Reasoning while summarizing.".into(),
            Some(22),
            Some(7.5),
            &UnlockedChats::default(),
        )
        .unwrap();
        let summary = compacted.messages.iter().find(|message| message.role == MessageRole::Summary).unwrap();
        assert_eq!(summary.reasoning, "Reasoning while summarizing.");
        assert_eq!(summary.output_tokens, Some(22));
        assert_eq!(summary.tokens_per_second, Some(7.5));
        assert_eq!(summary.provider.as_deref(), Some("summary-provider"));
        assert_eq!(summary.model.as_deref(), Some("summary-model"));
        assert_eq!(
            compacted
                .messages
                .iter()
                .filter(|message| message.role == MessageRole::Summary)
                .count(),
            1
        );
        assert_eq!(
            compacted
                .messages
                .iter()
                .filter(|message| message.state == MessageState::Compacted)
                .count(),
            2
        );
        let markdown = fs::read_to_string(path).unwrap();
        assert!(markdown.contains("Greeting exchanged."));
        assert!(markdown.contains("Hello **Markdown**."));
    }

    #[test]
    fn compact_accepts_a_continuous_visible_range_with_hidden_messages_between() {
        let temp = tempfile::tempdir().unwrap();
        ensure_layout(temp.path()).unwrap();
        let mut conversation = sample();
        let mut deleted = conversation.messages[0].clone();
        deleted.id = "deleted-between".into();
        deleted.state = MessageState::Deleted;
        let mut excluded = conversation.messages[0].clone();
        excluded.id = "context-excluded-between".into();
        conversation.context.excluded_message_ids.push(excluded.id.clone());
        let mut second = conversation.messages[0].clone();
        second.id = "msg-2".into();
        second.role = MessageRole::Assistant;
        let mut third = second.clone();
        third.id = "msg-3".into();
        conversation.messages.extend([deleted, excluded, second, third]);
        let path = conversation_path(temp.path(), &conversation);
        atomic_write(&path, &render(&conversation).unwrap()).unwrap();

        let unlocks = UnlockedChats::default();
        let noncontinuous = apply_compact(temp.path(), "chat-1", vec!["msg-1".into(), "msg-3".into()], "Invalid".into(), "Prompt".into(), None, None, String::new(), None, None, &unlocks);
        assert!(noncontinuous.unwrap_err().contains("continuous message range"));

        let compacted = apply_compact(temp.path(), "chat-1", vec!["msg-1".into(), "msg-2".into()], "Valid summary".into(), "Prompt".into(), None, None, String::new(), None, None, &unlocks).unwrap();
        let summary = compacted.messages.iter().find(|message| message.role == MessageRole::Summary).unwrap();
        assert_eq!(summary.source_message_ids, vec!["msg-1", "msg-2"]);
        assert_eq!(compacted.messages.iter().filter(|message| message.state == MessageState::Compacted).count(), 2);
        assert_eq!(compacted.messages.iter().find(|message| message.id == "deleted-between").unwrap().state, MessageState::Deleted);
        assert_eq!(compacted.messages.iter().find(|message| message.id == "context-excluded-between").unwrap().state, MessageState::Active);
    }
}
