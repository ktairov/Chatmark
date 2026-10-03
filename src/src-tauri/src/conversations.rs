use chrono::{DateTime, Local, Utc};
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
    "off".into()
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

fn is_workspace_service(name: &str) -> bool { name == "chats" || name.starts_with('.') }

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
        .or_else(|_| relative.strip_prefix(Path::new("assets").join(id)))
        .map_err(|_| "Invalid copied attachment path.".to_string())?;
    if suffix.as_os_str().is_empty() || !suffix.components().all(|part| matches!(part, std::path::Component::Normal(_))) {
        return Err("Invalid copied attachment path.".into());
    }
    Ok(assets_dir(root).join(id).join(suffix))
}

fn merge_legacy_directory(source: &Path, destination: &Path) -> Result<(), String> {
    if !source.exists() { return Ok(()); }
    if !fs::symlink_metadata(source).map_err(|e| e.to_string())?.file_type().is_dir() {
        return Err(format!("Legacy workspace path is not a directory: {}", source.display()));
    }
    if fs::symlink_metadata(destination).is_err() {
        fs::rename(source, destination).map_err(|e| e.to_string())?;
        return Ok(());
    }
    if !fs::symlink_metadata(destination).map_err(|e| e.to_string())?.file_type().is_dir() {
        return Err(format!("Workspace migration destination is not a directory: {}", destination.display()));
    }
    for entry in fs::read_dir(source).map_err(|e| e.to_string())? {
        let entry = entry.map_err(|e| e.to_string())?;
        let path = entry.path();
        let target = destination.join(entry.file_name());
        if entry.file_type().map_err(|e| e.to_string())?.is_dir()
            && fs::symlink_metadata(&target).is_ok_and(|meta| meta.file_type().is_dir()) {
            merge_legacy_directory(&path, &target)?;
        } else if fs::symlink_metadata(&target).is_ok() {
            return Err(format!("Workspace migration found a conflicting path: {}", target.display()));
        } else {
            fs::rename(&path, &target).map_err(|e| e.to_string())?;
        }
    }
    fs::remove_dir(source).map_err(|e| e.to_string())
}

fn move_legacy_backups(source: &Path, destination: &Path) -> Result<(), String> {
    if !source.is_dir() { return Ok(()); }
    for entry in fs::read_dir(source).map_err(|e| e.to_string())? {
        let entry = entry.map_err(|e| e.to_string())?;
        let path = entry.path();
        if entry.file_type().map_err(|e| e.to_string())?.is_dir() {
            move_legacy_backups(&path, &destination.join(entry.file_name()))?;
        } else if path.extension().and_then(|value| value.to_str()) == Some("bak") {
            fs::create_dir_all(destination).map_err(|e| e.to_string())?;
            let target = unique_file(destination, &entry.file_name().to_string_lossy());
            fs::rename(&path, &target).map_err(|e| e.to_string())?;
        }
    }
    Ok(())
}

pub(crate) fn migrate_workspace_layout(root: &Path) -> Result<(), String> {
    if !root.is_dir() { return Err("Workspace folder is unavailable.".into()); }
    let service = root.join(".chatmark");
    if service.exists() && !fs::symlink_metadata(&service).map_err(|e| e.to_string())?.file_type().is_dir() {
        return Err("The .chatmark path must be a regular directory.".into());
    }
    fs::create_dir_all(&service).map_err(|e| e.to_string())?;
    let marker = service.join("layout-version");
    let phase = if marker.exists() { fs::read_to_string(&marker).map_err(|e| e.to_string())? } else { String::new() };
    if phase.trim().is_empty() {
        merge_legacy_directory(&root.join("archive"), &archive_dir(root))?;
        merge_legacy_directory(&root.join("assets"), &assets_dir(root))?;
        atomic_write_bytes(&marker, b"1\n")?;
    } else if !matches!(phase.trim(), "1" | "2") {
        return Err("Unsupported workspace layout version.".into());
    }
    ensure_layout(root)?;
    let backups = root.join(".chatmark/legacy-backups");
    if root.join("chats").is_dir() {
        let legacy_chats = root.join("chats");
        let entries = fs::read_dir(&legacy_chats)
            .map_err(|e| e.to_string())?
            .collect::<Result<Vec<_>, _>>()
            .map_err(|e| e.to_string())?;
        for entry in &entries {
            if !entry.file_name().to_string_lossy().starts_with('.') {
                let target = root.join(entry.file_name());
                if fs::symlink_metadata(&target).is_ok() {
                    return Err(format!("Workspace migration found a conflicting path: {}", target.display()));
                }
            }
        }
        move_legacy_backups(&root.join("chats"), &backups.join("chats"))?;
        for entry in fs::read_dir(&legacy_chats).map_err(|e| e.to_string())? {
            let entry = entry.map_err(|e| e.to_string())?;
            if entry.file_name().to_string_lossy().starts_with('.') {
                let legacy_files = root.join(".chatmark/legacy-workspace-files/chats");
                fs::create_dir_all(&legacy_files).map_err(|e| e.to_string())?;
                let target = unique_file(&legacy_files, &entry.file_name().to_string_lossy());
                fs::rename(entry.path(), target).map_err(|e| e.to_string())?;
                continue;
            }
            let target = root.join(entry.file_name());
            if fs::symlink_metadata(&target).is_ok() {
                return Err(format!("Workspace migration found a conflicting path: {}", target.display()));
            }
            fs::rename(entry.path(), target).map_err(|e| e.to_string())?;
        }
        fs::remove_dir(legacy_chats).map_err(|e| e.to_string())?;
    }
    for entry in fs::read_dir(root).map_err(|e| e.to_string())? {
        let entry = entry.map_err(|e| e.to_string())?;
        if entry.file_type().map_err(|e| e.to_string())?.is_file()
            && entry.path().extension().and_then(|value| value.to_str()) == Some("bak") {
            fs::create_dir_all(backups.join("root")).map_err(|e| e.to_string())?;
            let target = unique_file(&backups.join("root"), &entry.file_name().to_string_lossy());
            fs::rename(entry.path(), target).map_err(|e| e.to_string())?;
        }
    }
    for folder in user_folder_roots(root)? {
        let name = folder.file_name().ok_or("Conversation folder has no name.")?;
        move_legacy_backups(&folder, &backups.join(name))?;
    }
    move_legacy_backups(&archive_dir(root), &backups.join("archive"))?;
    atomic_write_bytes(&marker, b"2\n")?;
    Ok(())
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
    let mut dash = false;
    for ch in title.to_lowercase().chars() {
        if ch.is_alphanumeric() {
            value.push(ch);
            dash = false;
        } else if !dash && !value.is_empty() {
            value.push('-');
            dash = true;
        }
    }
    value.trim_matches('-').chars().take(48).collect::<String>()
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

fn conversation_path_for_meta(root: &Path, meta: &ConversationMeta) -> PathBuf {
    let date = DateTime::parse_from_rfc3339(&meta.created_at)
        .map(|date| date.with_timezone(&Local).format("%Y-%m-%d").to_string())
        .unwrap_or_else(|_| Local::now().format("%Y-%m-%d").to_string());
    let directory = if meta.archived { archive_dir(root) } else { root.to_path_buf() };
    let short_id: String = meta.id.chars().take(8).collect();
    let folder = if meta.archived {
        PathBuf::new()
    } else {
        validate_folder_path(&meta.folder).unwrap_or_default()
    };
    directory.join(folder).join(format!(
        "{}--{}--{}.md",
        date,
        if slug(&meta.title).is_empty() {
            "untitled".into()
        } else {
            slug(&meta.title)
        },
        short_id
    ))
}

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
    let new_path = conversation_path(root, conversation);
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
    let destination = conversation_path_for_meta(&root, &meta);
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
    let destination = conversation_path(&root, &conversation);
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
            thinking_mode: "off".into(),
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
    let path = conversation_path(&root, &conversation);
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
    let destination = conversation_path_for_meta(root, &meta);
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
    let path = conversation_path(&root, &fork);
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
    apply_compact(&state.root()?, &id, message_ids, summary, prompt, &unlocks)
}

pub(crate) fn apply_compact(
    root: &Path,
    id: &str,
    message_ids: Vec<String>,
    summary: String,
    prompt: String,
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
    let positions: Vec<usize> = message_ids
        .iter()
        .map(|id| {
            conversation
                .messages
                .iter()
                .position(|message| &message.id == id)
                .ok_or_else(|| "Compact message not found.".to_string())
        })
        .collect::<Result<_, _>>()?;
    if positions.windows(2).any(|pair| pair[1] != pair[0] + 1) {
        return Err("Compact requires one continuous message range.".into());
    }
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
    let output_tokens = (summary.chars().count() as u64).div_ceil(4);
    let compact = Message {
        id: Uuid::new_v4().to_string(),
        role: MessageRole::Summary,
        content: summary,
        reasoning: String::new(),
        created_at: now(),
        author: None,
        provider: conversation.meta.default_provider.clone(),
        model: conversation.meta.default_model.clone(),
        thinking_mode: Some(conversation.meta.thinking_mode.clone()),
        attachments: vec![],
        state: MessageState::Active,
        error: None,
        interrupted: false,
        input_tokens: Some(input_tokens),
        output_tokens: Some(output_tokens),
        tokens_per_second: None,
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
    let directory = if meta.archived { archive_dir(&root) } else { root.clone() };
    let source_path = Path::new(&source);
    let filename = source_path
        .file_name()
        .and_then(|value| value.to_str())
        .unwrap_or("imported-chatmark.md");
    let target = unique_file(&directory, filename);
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
        for candidate in [ancestor.join(".chatmark/assets").join(id), ancestor.join("assets").join(id)] {
            if candidate.is_dir() { return Some(candidate); }
        }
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
        let candidate = directory.join(format!("{stem}-{index}.{extension}"));
        if !candidate.exists() {
            return candidate;
        }
    }
    directory.join(format!("{}-{name}", Uuid::new_v4()))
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
    fn import_from_nested_chats_folder_finds_workspace_assets() {
        let directory = tempfile::tempdir().unwrap();
        let source_root = directory.path().join("source");
        let target_root = directory.path().join("target");
        ensure_layout(&source_root).unwrap();
        ensure_layout(&target_root).unwrap();
        fs::create_dir_all(source_root.join("chats/Projects/Research")).unwrap();
        let mut chat = sample();
        chat.meta.folder = "Projects/Research".into();
        chat.messages[0].attachments = vec![Attachment {
            id: "attachment-1".into(), name: "note.txt".into(), kind: "file".into(),
            path: "assets/chat-1/note.txt".into(), copied: true,
        }];
        let source = source_root.join("chats/Projects/Research/legacy.md");
        atomic_write(&source, &render(&chat).unwrap()).unwrap();
        fs::create_dir_all(source_root.join("assets/chat-1")).unwrap();
        fs::write(source_root.join("assets/chat-1/note.txt"), b"nested asset").unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(target_root.clone()));
        import_conversation(source.to_string_lossy().into_owned(), app.state()).unwrap();
        assert_eq!(fs::read(assets_dir(&target_root).join("chat-1/note.txt")).unwrap(), b"nested asset");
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
        migrate_workspace_layout(&root).unwrap();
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
        assert!(create_conversation_folder("".into(), "chats".into(), app.state()).is_err());
        assert!(!root.join("chats").exists());
    }

    #[test]
    fn legacy_workspace_migrates_without_rewriting_conversations_or_losing_backups() {
        let temp = tempfile::tempdir().unwrap();
        let root = temp.path();
        fs::create_dir_all(root.join("chats/Projects")).unwrap();
        fs::create_dir_all(root.join("archive")).unwrap();
        fs::create_dir_all(root.join("assets/chat-1")).unwrap();
        let mut chat = sample();
        chat.meta.folder = "Projects".into();
        chat.messages[0].attachments.push(Attachment {
            id: "asset-1".into(), name: "note.txt".into(), kind: "file".into(),
            path: "assets/chat-1/note.txt".into(), copied: true,
        });
        let chat_path = root.join("chats/Projects/legacy.md");
        let markdown = render(&chat).unwrap();
        atomic_write(&chat_path, &markdown).unwrap();
        let unfiled_path = root.join("chats/unfiled.md");
        let mut unfiled = sample();
        unfiled.meta.id = "unfiled".into();
        unfiled.meta.folder.clear();
        let unfiled_markdown = render(&unfiled).unwrap();
        atomic_write(&unfiled_path, &unfiled_markdown).unwrap();
        fs::write(chat_path.with_extension("md.bak"), b"old backup").unwrap();
        fs::write(root.join("assets/chat-1/note.txt"), b"attachment").unwrap();
        let archived = root.join("archive/encrypted.md");
        let mut encrypted_meta = sample().meta;
        encrypted_meta.id = "secret".into();
        encrypted_meta.archived = true;
        encrypted_meta.encrypted = true;
        write_raw(&archived, &encrypted_meta, "```chatmark-encrypted\nopaque-body\n```\n").unwrap();
        let archived_bytes = fs::read(&archived).unwrap();

        migrate_workspace_layout(root).unwrap();
        migrate_workspace_layout(root).unwrap();
        let migrated_chat_path = root.join("Projects/legacy.md");
        assert!(!root.join("chats").exists());
        assert!(!root.join("assets").exists());
        assert!(!root.join("archive").exists());
        assert_eq!(fs::read(&migrated_chat_path).unwrap(), markdown.as_bytes());
        assert_eq!(fs::read(root.join("unfiled.md")).unwrap(), unfiled_markdown.as_bytes());
        assert_eq!(fs::read(archive_dir(root).join("encrypted.md")).unwrap(), archived_bytes);
        assert!(raw_for_id(root, "secret").unwrap().1.encrypted);
        assert_eq!(fs::read(copied_asset_path(root, "chat-1", "assets/chat-1/note.txt").unwrap()).unwrap(), b"attachment");
        assert_eq!(fs::read(root.join(".chatmark/legacy-backups/chats/Projects").join(chat_path.file_name().unwrap()).with_extension("md.bak")).unwrap(), b"old backup");
        assert!(!chat_path.with_extension("md.bak").exists());
        assert_eq!(load_from_root(root, "chat-1").unwrap().messages[0].attachments[0].path, "assets/chat-1/note.txt");
        atomic_write(&migrated_chat_path, &markdown).unwrap();
        assert!(!migrated_chat_path.with_extension("md.bak").exists());
    }

    #[test]
    fn migration_refuses_to_overwrite_conflicting_files() {
        let temp = tempfile::tempdir().unwrap();
        let root = temp.path();
        fs::create_dir(root.join("chats")).unwrap();
        fs::create_dir(root.join("archive")).unwrap();
        fs::create_dir_all(archive_dir(root)).unwrap();
        fs::write(root.join("archive/chat.md"), b"legacy").unwrap();
        fs::write(archive_dir(root).join("chat.md"), b"new").unwrap();
        assert!(migrate_workspace_layout(root).is_err());
        assert_eq!(fs::read(root.join("archive/chat.md")).unwrap(), b"legacy");
        assert_eq!(fs::read(archive_dir(root).join("chat.md")).unwrap(), b"new");
    }

    #[test]
    fn migration_refuses_to_merge_a_legacy_folder_into_an_existing_root_folder() {
        let temp = tempfile::tempdir().unwrap();
        let root = temp.path();
        fs::create_dir_all(root.join("chats/Projects")).unwrap();
        fs::create_dir(root.join("Projects")).unwrap();
        fs::write(root.join("chats/Projects/old.md"), b"legacy conversation").unwrap();
        fs::write(root.join("Projects/new.md"), b"current conversation").unwrap();

        assert!(migrate_workspace_layout(root).is_err());
        assert_eq!(fs::read(root.join("chats/Projects/old.md")).unwrap(), b"legacy conversation");
        assert_eq!(fs::read(root.join("Projects/new.md")).unwrap(), b"current conversation");
    }

    #[test]
    fn partially_migrated_workspace_preserves_finder_metadata_and_finishes() {
        let temp = tempfile::tempdir().unwrap();
        let root = temp.path();
        fs::create_dir_all(root.join("chats/Some")).unwrap();
        fs::create_dir_all(archive_dir(root)).unwrap();
        fs::create_dir_all(assets_dir(root)).unwrap();
        fs::write(root.join(".chatmark/layout-version"), b"1\n").unwrap();
        fs::write(root.join(".DS_Store"), b"root metadata").unwrap();
        fs::write(root.join("chats/.DS_Store"), b"old metadata").unwrap();
        fs::write(root.join("already-moved.md"), b"moved conversation").unwrap();
        fs::write(root.join("chats/still-here.md"), b"remaining conversation").unwrap();
        fs::write(root.join("chats/Some/nested.md"), b"nested conversation").unwrap();

        migrate_workspace_layout(root).unwrap();
        migrate_workspace_layout(root).unwrap();
        assert!(!root.join("chats").exists());
        assert_eq!(fs::read(root.join(".DS_Store")).unwrap(), b"root metadata");
        assert_eq!(fs::read(root.join(".chatmark/legacy-workspace-files/chats/.DS_Store")).unwrap(), b"old metadata");
        assert_eq!(fs::read(root.join("already-moved.md")).unwrap(), b"moved conversation");
        assert_eq!(fs::read(root.join("still-here.md")).unwrap(), b"remaining conversation");
        assert_eq!(fs::read(root.join("Some/nested.md")).unwrap(), b"nested conversation");
        assert_eq!(fs::read_to_string(root.join(".chatmark/layout-version")).unwrap(), "2\n");
    }

    #[test]
    fn copied_asset_paths_accept_both_layouts_but_reject_escaping_paths() {
        let root = Path::new("/workspace");
        let target = assets_dir(root).join("chat/file.png");
        assert_eq!(copied_asset_path(root, "chat", "assets/chat/file.png").unwrap(), target);
        assert_eq!(copied_asset_path(root, "chat", ".chatmark/assets/chat/file.png").unwrap(), target);
        assert!(copied_asset_path(root, "chat", "assets/chat/../other/file.png").is_err());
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
            &UnlockedChats::default(),
        )
        .unwrap();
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
}
