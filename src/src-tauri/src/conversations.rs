use chrono::Utc;
use serde::{Deserialize, Serialize};
#[cfg(test)]
use serde_json::{json, Value};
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
use crate::conversation_format::FORMAT_VERSION;
#[cfg(test)]
use crate::conversation_format::parse;
pub(crate) use crate::conversation_format::{parse_body, parse_meta, render, render_body, render_frontmatter, split_frontmatter};
use crate::state::WorkspaceState;

mod path_index;
mod folders;
mod search;
mod articles;
pub(crate) use articles::{create_article, export_article};

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub(crate) struct ArticleSource {
    pub conversation_id: String,
    pub message_id: String,
}
pub(crate) use folders::{create_conversation_folder, delete_conversation_folder, list_conversation_folders, move_conversation_folder, rename_conversation_folder};
pub(crate) use search::{search_conversations, search_for_tool, tool_search_metadata};
#[cfg(test)]
use folders::{relocate_conversation_folder, remap_folder};
#[cfg(test)]
mod path_lookup_tests;
#[cfg(all(test, unix))]
mod folder_symlink_tests;
use path_index::{PathIndex, PATHS};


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
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub task_id: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub run_id: Option<String>,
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
    #[serde(default)]
    pub skill_ids: Vec<String>,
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
    #[serde(default)]
    pub skill_ids: Vec<String>,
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
            skill_ids: vec![],
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub(crate) struct ConversationMeta {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub article_source: Option<ArticleSource>,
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
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub tasks: Vec<crate::tasks::ScheduledTask>,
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
    #[serde(default)]
    pub task_runs: Vec<crate::tasks::StoredTaskRun>,
}

pub(crate) fn model_context_messages(conversation: &Conversation) -> impl Iterator<Item = &Message> {
    conversation.messages.iter().filter(|message| {
        message.state == MessageState::Active
            && !conversation.context.excluded_message_ids.contains(&message.id)
            && message.role != MessageRole::Note
            && (conversation.context.include_summaries || message.role != MessageRole::Summary)
    })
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
    #[serde(default)]
    pub skill_ids: Vec<String>,
}

fn now() -> String {
    Utc::now().to_rfc3339()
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
    for entry in fs::read_dir(root).map_err(|error| format!("Cannot scan workspace {}: {error}", root.display()))? {
        let Some((entry, file_type)) = scan_entry(entry, root)? else {continue;};
        let name = entry.file_name();
        if !is_workspace_service(&name.to_string_lossy())
            && file_type.is_dir() {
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

// Check existing ancestors as well as the final directory. Missing components
// remain valid for operations that create a new destination directory.
fn checked_directory(root: &Path, relative: &Path) -> Result<PathBuf, String> {
    let mut path = root.to_path_buf();
    for component in relative.components() {
        if !matches!(component, std::path::Component::Normal(_)) {
            return Err("Folder path must be relative to the workspace.".into());
        }
        path.push(component);
        match fs::symlink_metadata(&path) {
            Ok(metadata) if metadata.file_type().is_symlink() => {
                return Err("Conversation folders cannot contain symbolic links.".into());
            }
            Ok(metadata) if !metadata.is_dir() => {
                return Err("Conversation folder path contains a non-directory entry.".into());
            }
            Ok(_) => {}
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => {}
            Err(error) => return Err(format!("Cannot inspect conversation folder {}: {error}", path.display())),
        }
    }
    Ok(path)
}

fn filename_for_meta(meta: &ConversationMeta, suffix_length: usize) -> String {
    let title = slug(&meta.title);
    let kind = if meta.parent_conversation_id.is_some() { "br" } else { "or" };
    let id = filename_id(&meta.id);
    let suffix = &id[id.len().saturating_sub(suffix_length)..];
    format!("{}-{kind}{suffix}.md", if title.is_empty() { "untitled" } else { &title })
}

fn conversation_path_for_meta(root: &Path, meta: &ConversationMeta) -> Result<PathBuf, String> {
    let folder = if meta.archived {
        PathBuf::from(".chatmark/archive")
    } else {
        validate_folder_path(&meta.folder)?
    };
    Ok(checked_directory(root, &folder)?.join(filename_for_meta(meta, 5)))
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
    let canonical = conversation_path_for_meta(root, meta)?;
    let directory = canonical.parent().ok_or("Conversation directory is unavailable.")?;
    available_conversation_path(directory, meta, current, &HashSet::new())
}

#[cfg(test)]
fn conversation_path(root: &Path, conversation: &Conversation) -> PathBuf {
    conversation_path_for_meta(root, &conversation.meta).unwrap()
}


pub(crate) fn require_editable(meta: &ConversationMeta) -> Result<(), String> {
    if meta.archived { Err("Restore the conversation before editing it.".into()) }
    else { Ok(()) }
}

fn require_matching_encryption(stored: &ConversationMeta, incoming: &ConversationMeta) -> Result<(), String> {
    if stored.encrypted != incoming.encrypted || stored.crypto != incoming.crypto {
        return Err("Conversation encryption changed. Reload it before saving.".into());
    }
    Ok(())
}


pub(crate) fn atomic_write(path: &Path, contents: &str) -> Result<(), String> {
    atomic_write_bytes(path, contents.as_bytes())
}

pub(crate) fn atomic_write_bytes(path: &Path, contents: &[u8]) -> Result<(), String> {
    let parent = path.parent().ok_or("Conversation path has no parent.")?;
    fs::create_dir_all(parent).map_err(|error| format!("Cannot create destination folder {}: {error}", parent.display()))?;
    let mut temporary = NamedTempFile::new_in(parent).map_err(|error| format!("Cannot create temporary file for {}: {error}", path.display()))?;
    temporary.write_all(contents).map_err(|error| format!("Cannot write temporary file for {}: {error}", path.display()))?;
    temporary.flush().map_err(|error| format!("Cannot flush temporary file for {}: {error}", path.display()))?;
    temporary.persist(path).map_err(|error| format!("Cannot replace file {}: {}", path.display(), error.error))?;
    Ok(())
}

// A directory snapshot may include a temporary file already renamed by another writer.
// Use DirEntry's cached type instead of stat'ing every path, and ignore only disappearance.
fn scan_entry(entry: std::io::Result<fs::DirEntry>, directory: &Path) -> Result<Option<(fs::DirEntry, fs::FileType)>, String> {
    let entry = match entry {
        Ok(entry) => entry,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Ok(None),
        Err(error) => return Err(format!("Cannot scan directory {}: {error}", directory.display())),
    };
    let file_type = match entry.file_type() {
        Ok(file_type) => file_type,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Ok(None),
        Err(error) => return Err(format!("Cannot inspect workspace entry {}: {error}", entry.path().display())),
    };
    Ok(Some((entry, file_type)))
}

fn collect_markdown_files(directory: &Path, result: &mut Vec<PathBuf>) -> Result<(), String> {
    let entries = match fs::read_dir(directory) {
        Ok(entries) => entries,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Ok(()),
        Err(error) => return Err(format!("Cannot scan directory {}: {error}", directory.display())),
    };
    for entry in entries {
        let Some((entry, file_type)) = scan_entry(entry, directory)? else {continue;};
        let path = entry.path();
        if file_type.is_symlink() {continue;}
        if file_type.is_dir() {
            collect_markdown_files(&path, result)?;
        } else if file_type.is_file() && path.extension().and_then(|value| value.to_str()) == Some("md") {
            result.push(path);
        }
    }
    Ok(())
}

fn folder_for_path(root: &Path, path: &Path) -> String {
    let parent = match path.parent() { Some(parent) => parent, None => return String::new() };
    parent.strip_prefix(root).map(|relative| relative.to_string_lossy().replace('\\', "/")).unwrap_or_default()
}

pub(crate) fn files(root: &Path) -> Result<Vec<PathBuf>, String> {
    let mut result = vec![];
    for entry in fs::read_dir(root).map_err(|error| format!("Cannot scan workspace {}: {error}", root.display()))? {
        let Some((entry, file_type)) = scan_entry(entry, root)? else {continue;};
        if file_type.is_file()
            && entry.path().extension().and_then(|value| value.to_str()) == Some("md") {
            result.push(entry.path());
        }
    }
    for folder in user_folder_roots(root)? { collect_markdown_files(&folder, &mut result)?; }
    let archive = checked_directory(root, Path::new(".chatmark/archive"))?;
    if archive.exists() {
        for entry in fs::read_dir(&archive).map_err(|error| format!("Cannot scan archive {}: {error}", archive.display()))? {
            let Some((entry, file_type)) = scan_entry(entry, &archive)? else {continue;};
            let path = entry.path();
            if file_type.is_file() && path.extension().and_then(|value| value.to_str()) == Some("md") {
                result.push(path);
            }
        }
    }
    Ok(result)
}

pub(crate) fn raw_for_id(
    root: &Path,
    id: &str,
) -> Result<(PathBuf, ConversationMeta, String), String> {
    raw_for_id_using(root, id, &PATHS, files)
}

pub(crate) fn cached_path_is_regular(root: &Path, path: &Path) -> Result<bool, String> {
    let Ok(relative) = path.strip_prefix(root) else { return Ok(false); };
    let mut candidate = root.to_path_buf();
    let mut components = relative.components().peekable();
    while let Some(component) = components.next() {
        if !matches!(component, std::path::Component::Normal(_)) { return Ok(false); }
        candidate.push(component);
        let metadata = match fs::symlink_metadata(&candidate) {
            Ok(metadata) => metadata,
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Ok(false),
            Err(error) => return Err(format!("Cannot inspect cached conversation path {}: {error}", candidate.display())),
        };
        if metadata.file_type().is_symlink() { return Ok(false); }
        if components.peek().is_some() {
            if !metadata.is_dir() { return Ok(false); }
        } else { return Ok(metadata.is_file()); }
    }
    Ok(false)
}

fn raw_for_id_using(root: &Path, id: &str, index: &PathIndex, scan: impl FnOnce(&Path) -> Result<Vec<PathBuf>, String>) -> Result<(PathBuf, ConversationMeta, String), String> {
    if let Some(path) = index.get(root, id) {
        if cached_path_is_regular(root, &path)? {
            match fs::read_to_string(&path) {
                Ok(markdown) => {
                    if let Ok(mut meta) = parse_meta(&markdown) {
                        if meta.id == id {
                            if !meta.archived { meta.folder = folder_for_path(root, &path); }
                            let (_, body) = split_frontmatter(&markdown)?;
                            return Ok((path, meta, body.into()));
                        }
                    }
                }
                Err(error) if error.kind() == std::io::ErrorKind::NotFound => {},
                Err(error) => return Err(format!("Cannot read conversation {}: {error}", path.display())),
            }
        }
        index.forget_path(root, &path);
    }
    for path in scan(root)? {
        let markdown = match fs::read_to_string(&path) {
            Ok(markdown) => markdown,
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => continue,
            Err(error) => return Err(format!("Cannot read conversation {}: {error}", path.display())),
        };
        if let Ok(mut meta) = parse_meta(&markdown) {
            index.remember(root, &meta.id, &path);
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

#[tauri::command]
pub(crate) fn resolve_conversation_path(state:State<WorkspaceState>,workspace_root:String,path:String)->Result<ConversationMeta,String> {
    let root=state.shared_root()?;
    if root.to_string_lossy()!=workspace_root {return Err("The workspace changed. Open the link again in its original workspace.".into());}
    resolve_path_in_root(&root,&path)
}

fn resolve_path_in_root(root:&Path,path:&str)->Result<ConversationMeta,String> {
    if path.len()>4096 || path.contains('\\') || path.contains('\0') || path.contains('?') || !path.ends_with(".md") {return Err("Use a workspace-relative conversation Markdown path.".into());}
    let relative=Path::new(&path);
    if relative.components().any(|component|!matches!(component,std::path::Component::Normal(_))) {return Err("Conversation paths must stay inside the workspace.".into());}
    let candidate=root.join(relative);
    if !files(root)?.iter().any(|file|file==&candidate) {return Err("This path is not an available conversation in the current workspace.".into());}
    if !candidate.canonicalize().map_err(|error|error.to_string())?.starts_with(root.canonicalize().map_err(|error|error.to_string())?) {return Err("Conversation paths must stay inside the workspace.".into());}
    let mut meta=tool_search_metadata(&candidate)?.ok_or("This Markdown file is not a Chatmark conversation.")?;
    if !meta.archived {meta.folder=folder_for_path(root,&candidate);}
    Ok(meta)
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
    let (path, meta, body) = raw_for_id(root, id)?;
    if meta.encrypted { return Err("This conversation is encrypted and must be unlocked first.".into()); }
    let conversation = parse_body(meta, &body).map_err(|error| format!("Cannot read conversation {}: {error}", path.display()))?;
    Ok((path, conversation))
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
        task_id: None, run_id: None,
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
        skill_ids: input.skill_ids,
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
    PATHS.remember(root, &conversation.meta.id, &new_path);
    Ok(())
}

pub(crate) fn save_loaded(
    root: &Path,
    conversation: &Conversation,
    unlocks: &UnlockedChats,
) -> Result<(), String> {
    let (path, stored, _) = raw_for_id(root, &conversation.meta.id)?;
    require_editable(&stored)?;
    require_matching_encryption(&stored, &conversation.meta)?;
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
    let root = state.read_root()?;
    require_layout(&root)?;
    let mut result: Vec<_> = files(&root)?
        .into_iter()
        .filter_map(|path| {
            fs::read_to_string(&path)
                .ok()
                .and_then(|markdown| parse_meta(&markdown).ok())
                .map(|mut meta| {
                    PATHS.remember(&root, &meta.id, &path);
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

#[tauri::command]
pub(crate) fn rename_conversation(
    id: String,
    title: String,
    state: State<WorkspaceState>,
) -> Result<ConversationMeta, String> {
    let root = state.root_for_conversation(&id)?;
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
    PATHS.remember(&root, &meta.id, &destination);
    Ok(meta)
}

#[tauri::command]
pub(crate) fn set_conversation_pinned(
    id: String,
    pinned: bool,
    state: State<WorkspaceState>,
) -> Result<ConversationMeta, String> {
    let root = state.root_for_conversation(&id)?;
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
    let root = state.root_for_conversation(&id)?;
    let folder = validate_folder_path(&folder)?
        .to_string_lossy()
        .replace('\\', "/");
    if !checked_directory(&root, Path::new(&folder))?.is_dir() && !folder.is_empty() {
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
            PATHS.remember(&root, &conversation.meta.id, &destination);
        }
    } else {
        write_existing(&root, &old_path, &conversation)?;
    }
    Ok(conversation)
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
    let root = state.read_root()?;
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
    let root = state.shared_root()?;
    require_layout(&root)?;
    let timestamp = now();
    let conversation = Conversation {
        meta: ConversationMeta {
            article_source: None,
            tasks: vec![],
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
        task_runs: vec![],
    };
    let path = destination_for_meta(&root, &conversation.meta, None)?;
    atomic_write(&path, &render(&conversation)?)?;
    PATHS.remember(&root, &conversation.meta.id, &path);
    Ok(conversation)
}

#[tauri::command]
pub(crate) fn save_conversation(
    mut conversation: Conversation,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Conversation, String> {
    let root = state.root_for_conversation(&conversation.meta.id)?;
    let (path, stored, _) = raw_for_id(&root, &conversation.meta.id)?;
    require_editable(&stored)?;
    require_matching_encryption(&stored, &conversation.meta)?;
    if conversation.meta.updated_at != stored.updated_at {
        return Err("This conversation changed on disk. Reload it before saving your edits.".into());
    }
    conversation.meta.archived = stored.archived;
    conversation.meta.tasks = stored.tasks.clone();
    let persisted = if stored.encrypted {crate::crypto::load_unlocked(&root,&stored.id,&unlocks)?} else {load_from_root(&root,&stored.id)?};
    conversation.task_runs = persisted.task_runs.clone();
    conversation.meta.created_at = stored.created_at;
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
    if conversation == persisted { return Ok(persisted); }
    conversation.meta.updated_at = now();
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
    let root = state.root_for_conversation(&id)?;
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
        task_id: None, run_id: None,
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
        skill_ids: input.skill_ids,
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
    let root = state.root_for_conversation(&id)?;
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
    PATHS.remember(root, &meta.id, &destination);
    Ok(())
}

fn apply_archive_status(meta: &mut ConversationMeta, archived: bool) {
    if archived { for task in &mut meta.tasks {task.enabled=false;} }
    meta.archived = archived;
    meta.pinned = false;
    meta.updated_at = now();
}

#[tauri::command]
pub(crate) fn delete_conversation(id: String, state: State<WorkspaceState>) -> Result<(), String> {
    let root = state.root_for_conversation(&id)?;
    let (path, _, _) = raw_for_id(&root, &id)?;
    trash::delete(&path).map_err(|e| e.to_string())?;
    PATHS.forget_path(&root, &path);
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
    let root = state.root_for_conversation(&id)?;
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
    fork.meta.article_source = None;
    fork.meta.tasks.clear();
    fork.task_runs.clear();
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
        PATHS.remember(&root, &encrypted_fork.meta.id, &path);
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
        PATHS.remember(&root, &fork.meta.id, &path);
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
    apply_compact(
        &state.root_for_conversation(&id)?,
        &id,
        message_ids,
        CompactSummary {
            summary,
            prompt,
            ..Default::default()
        },
        &unlocks,
    )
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

#[derive(Default)]
pub(crate) struct CompactSummary {
    pub summary: String,
    pub prompt: String,
    pub provider_id: Option<String>,
    pub model: Option<String>,
    pub reasoning: String,
    pub generated_tokens: Option<u64>,
    pub tokens_per_second: Option<f64>,
    pub cost: Option<f64>,
}

pub(crate) fn apply_compact(
    root: &Path,
    id: &str,
    message_ids: Vec<String>,
    output: CompactSummary,
    unlocks: &UnlockedChats,
) -> Result<Conversation, String> {
    let CompactSummary { summary, prompt, provider_id, model, reasoning, generated_tokens, tokens_per_second, cost } = output;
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
        task_id: None, run_id: None,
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
        cost,
        source_message_ids: message_ids,
        compact_prompt: Some(prompt),
        summary_edits: vec![],
        inconsistent: false,
        skill_ids: vec![],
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
    let root = state.root_for_conversation(&id)?;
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
    let mut meta = parse_meta(&markdown)?;
    if meta.encrypted && !meta.tasks.is_empty() {return Err("Encrypted conversations cannot contain scheduled task definitions.".into());}
    let existing_task_ids: HashSet<String> = files(&root)?.iter().filter_map(|file|fs::read_to_string(file).ok()).filter_map(|text|parse_meta(&text).ok()).flat_map(|meta|meta.tasks.into_iter().map(|task|task.id)).collect();
    let mut imported_task_ids=HashSet::new();
    for task in &mut meta.tasks {
        Uuid::parse_str(&task.id).map_err(|_|"Invalid imported task ID.")?;
        if existing_task_ids.contains(&task.id)||!imported_task_ids.insert(task.id.clone()) {return Err("A task with this ID already exists.".into());}
        task.enabled=false;
        task.conversation_id=meta.id.clone();
    }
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
    let (_,body)=split_frontmatter(&markdown)?;
    atomic_write(&target, &format!("{}{}",render_frontmatter(&meta)?,body))?;
    PATHS.remember(&root, &meta.id, &target);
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
    let root = state.root_for_conversation(&id)?;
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
    #[test]
    fn concurrent_atomic_writes_do_not_interrupt_workspace_scans() {
        let directory = tempfile::tempdir().unwrap();
        ensure_layout(directory.path()).unwrap();
        let folder = directory.path().join("News");fs::create_dir_all(&folder).unwrap();
        let barrier = std::sync::Arc::new(std::sync::Barrier::new(4));
        let mut writers = vec![];
        for index in 0..3 {
            let path = folder.join(format!("conversation-{index}.md"));
            let barrier = barrier.clone();
            writers.push(std::thread::spawn(move || {
                barrier.wait();
                for _ in 0..1000 {atomic_write(&path, "A saved conversation snapshot.").unwrap();}
            }));
        }
        barrier.wait();
        let scanned = (0..1500).try_for_each(|_| files(directory.path()).map(|_| ()));
        for writer in writers {writer.join().unwrap();}
        assert!(scanned.is_ok(), "Concurrent scans must ignore vanished temporary entries: {scanned:?}");
    }

    #[test]
    fn scan_errors_ignore_disappearance_but_preserve_other_error_details() {
        let path = Path::new("/workspace/News");
        assert!(scan_entry(Err(std::io::Error::from(std::io::ErrorKind::NotFound)), path).unwrap().is_none());
        let error = scan_entry(Err(std::io::Error::from(std::io::ErrorKind::PermissionDenied)), path).unwrap_err();
        assert!(error.contains("Cannot scan directory /workspace/News"));
        let directory = tempfile::tempdir().unwrap();
        assert!(tool_search_metadata(&directory.path().join("gone.md")).unwrap().is_none());
        let file = directory.path().join("not-a-directory");fs::write(&file, "Existing file").unwrap();
        let error = atomic_write(&file.join("conversation.md"), "New content").unwrap_err();
        assert!(error.contains("Cannot create destination folder"));assert!(error.contains("not-a-directory"));
    }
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
            attachments: vec![attachment], interrupted: false, error: None, skill_ids: vec![],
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
            interrupted: false, error: None, skill_ids: vec![],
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
            attachments: vec![attachment], interrupted: false, error: None, skill_ids: vec![],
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
                skill_ids: vec![],
            },
        );
        assert!(result.unwrap_err().contains("Restore the conversation"));
        assert_eq!(
            load_from_root(temp.path(), &conversation.meta.id).unwrap(),
            conversation
        );
    }

    #[test]
    fn unchanged_saves_preserve_file_bytes_modification_time_and_updated_date() {
        for encrypted in [false, true] {
            let directory = tempfile::tempdir().unwrap();
            ensure_layout(directory.path()).unwrap();
            let chat = sample();
            let path = conversation_path(directory.path(), &chat);
            atomic_write(&path, &render(&chat).unwrap()).unwrap();
            let app = tauri::test::mock_app();
            app.manage(WorkspaceState::new(directory.path().to_path_buf()));
            app.manage(UnlockedChats::default());
            if encrypted { crate::crypto::encrypt_new(&path, chat.clone(), "secret", &app.state::<UnlockedChats>()).unwrap(); }
            let snapshot = load_conversation(chat.meta.id.clone(), app.state(), app.state()).unwrap();
            let bytes = fs::read(&path).unwrap();
            let old_time = std::time::UNIX_EPOCH + std::time::Duration::from_secs(1_600_000_000);
            fs::OpenOptions::new().write(true).open(&path).unwrap().set_times(fs::FileTimes::new().set_modified(old_time)).unwrap();
            let modified = fs::metadata(&path).unwrap().modified().unwrap();
            // Server-owned metadata must not turn an otherwise unchanged save into a write.
            let mut derived = snapshot.clone();
            derived.meta.created_at = "2000-01-01T00:00:00Z".into();
            derived.meta.attachment_count = 999;
            for input in [snapshot.clone(), derived] {
                let saved = save_conversation(input, app.state(), app.state()).unwrap();
                assert_eq!(saved, snapshot);
                assert_eq!(fs::read(&path).unwrap(), bytes);
                assert_eq!(fs::metadata(&path).unwrap().modified().unwrap(), modified);
            }
            let mut changed = snapshot.clone();
            changed.meta.title.push_str(" edited");
            let saved = save_conversation(changed, app.state(), app.state()).unwrap();
            assert_ne!(saved.meta.updated_at, snapshot.meta.updated_at);
            assert!(saved.meta.title.ends_with(" edited"));
            assert_ne!(fs::read(&path).unwrap(), bytes);
            assert!(save_conversation(snapshot, app.state(), app.state()).unwrap_err().contains("changed on disk"));
        }
    }

    #[test]
    fn stale_plaintext_snapshot_cannot_replace_an_encrypted_conversation() {
        let directory = tempfile::tempdir().unwrap();
        ensure_layout(directory.path()).unwrap();
        let snapshot = sample();
        let path = conversation_path(directory.path(), &snapshot);
        atomic_write(&path, &render(&snapshot).unwrap()).unwrap();
        let app = tauri::test::mock_app();
        app.manage(WorkspaceState::new(directory.path().to_path_buf()));
        app.manage(UnlockedChats::default());
        let encrypted = crate::crypto::encrypt_new(&path, snapshot.clone(), "secret", &app.state::<UnlockedChats>()).unwrap();
        let original = fs::read(&path).unwrap();

        assert!(save_conversation(snapshot.clone(), app.state(), app.state()).unwrap_err().contains("encryption changed"));
        assert!(save_loaded(directory.path(), &snapshot, &app.state::<UnlockedChats>()).unwrap_err().contains("encryption changed"));
        let mut broken_metadata = encrypted.clone();
        broken_metadata.meta.crypto = None;
        assert!(save_conversation(broken_metadata, app.state(), app.state()).unwrap_err().contains("encryption changed"));
        assert_eq!(fs::read(&path).unwrap(), original);

        let mut updated = encrypted;
        updated.messages[0].content = "A safe encrypted edit".into();
        save_conversation(updated, app.state(), app.state()).unwrap();
        assert!(!fs::read_to_string(&path).unwrap().contains("A safe encrypted edit"));
        assert_eq!(crate::crypto::load_unlocked(directory.path(), &snapshot.meta.id, &app.state::<UnlockedChats>()).unwrap().messages[0].content, "A safe encrypted edit");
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
            &conversation_path_for_meta(temp.path(), &meta).unwrap(),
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
                article_source: None,
                tasks: vec![],
                chatmark_version: FORMAT_VERSION,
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
                task_id: None, run_id: None,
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
                skill_ids: vec![],
            }],
            context: ContextSettings::default(),
            task_runs: vec![],
        }
    }

    #[test]
    fn conversation_links_resolve_known_files_without_reading_encrypted_bodies() {
        let root=tempfile::tempdir().unwrap();ensure_layout(root.path()).unwrap();fs::create_dir(root.path().join("History")).unwrap();
        let conversation=sample();fs::write(root.path().join("History/royal_titles.md"),render(&conversation).unwrap()).unwrap();
        let resolved=resolve_path_in_root(root.path(),"History/royal_titles.md").unwrap();assert_eq!(resolved.id,conversation.meta.id);assert_eq!(resolved.folder,"History");
        let mut encrypted=conversation.meta.clone();encrypted.encrypted=true;encrypted.title="Locked source".into();
        let mut bytes=render_frontmatter(&encrypted).unwrap().into_bytes();bytes.extend_from_slice(&[0xff,0xfe]);fs::write(root.path().join("locked.md"),bytes).unwrap();
        assert!(resolve_path_in_root(root.path(),"locked.md").unwrap().encrypted);
        for path in ["../secret.md","/etc/secret.md","History/../royal_titles.md","History\\royal_titles.md","missing.md",".chatmark/chatmark.md"] {assert!(resolve_path_in_root(root.path(),path).is_err(),"{path}");}
        fs::write(root.path().join("plain.md"),"An ordinary Markdown article").unwrap();assert!(resolve_path_in_root(root.path(),"plain.md").is_err());
    }

    #[test]
    fn tool_search_finds_conversation_fields_and_paths_without_exposing_encrypted_metadata() {
        let root = tempfile::tempdir().unwrap();
        fs::create_dir_all(root.path().join("Investment")).unwrap();
        fs::create_dir_all(root.path().join(".chatmark/archive")).unwrap();

        let mut by_title = sample();
        by_title.meta.id = "title-chat".into();
        by_title.meta.title = "Warren Buffett notes".into();
        by_title.meta.tags = vec!["investing".into()];
        fs::write(root.path().join("Investment/title.md"), render(&by_title).unwrap()).unwrap();

        let mut by_tag = sample();
        by_tag.meta.id = "tag-chat".into();
        by_tag.meta.title = "Portfolio notes".into();
        by_tag.meta.tags = vec!["Buffett".into()];
        fs::write(root.path().join("tag.md"), render(&by_tag).unwrap()).unwrap();

        let mut by_message = sample();
        by_message.meta.id = "message-chat".into();
        by_message.meta.title = "Investment discussion".into();
        by_message.meta.archived = true;
        by_message.messages[0].content = format!("{}Buffett emphasizes a margin of safety.", "preface ".repeat(50));
        fs::write(root.path().join(".chatmark/archive/message.md"), render(&by_message).unwrap()).unwrap();

        let mut encrypted = sample();
        encrypted.meta.id = "encrypted-chat".into();
        encrypted.meta.title = "Buffett private chat".into();
        encrypted.meta.encrypted = true;
        encrypted.meta.tags = vec!["secret tag".into()];
        let mut encrypted_file = render_frontmatter(&encrypted.meta).unwrap().into_bytes();
        encrypted_file.extend_from_slice(&[0xff, 0xfe]);
        fs::write(root.path().join("encrypted.md"), encrypted_file).unwrap();

        let mut encrypted_tag = encrypted.clone();
        encrypted_tag.meta.id = "encrypted-tag-chat".into();
        encrypted_tag.meta.title = "Unrelated title".into();
        encrypted_tag.meta.tags = vec!["Buffett private tag".into()];
        fs::write(root.path().join("encrypted-tag.md"), format!("{}ciphertext", render_frontmatter(&encrypted_tag.meta).unwrap())).unwrap();

        let mut deleted_message = sample();
        deleted_message.meta.id = "deleted-message-chat".into();
        deleted_message.meta.title = "Old conversation".into();
        deleted_message.messages[0].content = "Buffett was mentioned in a deleted message".into();
        deleted_message.messages[0].state = MessageState::Deleted;
        fs::write(root.path().join("deleted-message.md"), render(&deleted_message).unwrap()).unwrap();
        fs::write(root.path().join("unrelated.md"), [0xff, 0xfe]).unwrap();

        let first: Value = serde_json::from_str(&search_for_tool(root.path(), "Buffett", 0, 2).unwrap()).unwrap();
        assert_eq!(first["total_conversations"], 4);
        assert_eq!(first["returned"], 2);
        assert_eq!(first["next_offset"], 2);
        assert_eq!(first["results"][0]["path"], "Investment/title.md");
        let encrypted_result = first["results"].as_array().unwrap().iter().find(|result| result["encrypted"] == true).unwrap();
        assert_eq!(encrypted_result["title"], "Buffett private chat");
        assert!(encrypted_result.get("matched_tags").is_none());
        assert!(encrypted_result.get("message_matches").is_none());

        let second: Value = serde_json::from_str(&search_for_tool(root.path(), "Buffett", 2, 2).unwrap()).unwrap();
        assert_eq!(second["results"][0]["matched_tags"][0], "Buffett");
        assert_eq!(second["results"][1]["path"], ".chatmark/archive/message.md");
        assert_eq!(second["results"][1]["message_matches"][0]["message_id"], "msg-1");
        assert!(second["results"][1]["message_matches"][0]["snippet"].as_str().unwrap().contains("Buffett"));
        assert!(second["next_offset"].is_null());
        assert_eq!(serde_json::from_str::<Value>(&search_for_tool(root.path(), "Buffett private tag", 0, 10).unwrap()).unwrap()["total_conversations"], 0);
        assert_eq!(serde_json::from_str::<Value>(&search_for_tool(root.path(), "secret tag", 0, 10).unwrap()).unwrap()["total_conversations"], 0);
    }

    #[test]
    fn filenames_use_underscores_and_mark_originals_or_branches() {
        let root = tempfile::tempdir().unwrap();
        let mut conversation = sample();
        conversation.meta.id = "123e4567-e89b-12d3-a456-426614174000".into();
        conversation.meta.title = "Explain VLIW architecture!".into();
        let original = conversation_path(root.path(), &conversation);
        assert_eq!(original.file_name().unwrap(), "explain_vliw-or74000.md");
        conversation.meta.parent_conversation_id = Some("parent-id".into());
        conversation.meta.title = "Fourth message".into();
        let branch = conversation_path(root.path(), &conversation);
        assert_eq!(branch.file_name().unwrap(), "fourth_messa-br74000.md");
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
        assert_eq!(branch_title("four", 4), "four");
        assert_eq!(
            branch_title("  First line\n  second line  ", 2),
            "First line second line"
        );
        assert_eq!(branch_title("   ", 5), "Branch at message 5");
        assert_eq!(branch_title(&"a".repeat(80), 1).chars().count(), 48);
        assert!(branch_title(
            "This is a somewhat longer message whose ending should be shortened",
            1
        )
        .ends_with('…'));
    }

    #[test]
    fn markdown_round_trip_is_readable_and_stable() {
        let markdown = render(&sample()).unwrap();
        assert!(markdown.contains("\"role\":\"user\""));
        assert!(markdown.contains("-->\nHello **Markdown**."));
        assert!(!markdown.contains("## User"));
        assert!(markdown.contains("<!-- chatmark:message"));
        assert_eq!(parse(&markdown).unwrap(), sample());
    }

    #[test]
    fn markdown_preserves_a_real_role_heading_in_message_content() {
        let mut conversation = sample();
        conversation.messages[0].content = "## User\n\nThis is my heading.".into();
        let markdown = render(&conversation).unwrap();
        assert_eq!(parse(&markdown).unwrap(), conversation);
    }

    #[test]
    fn quoted_conversation_markers_inside_a_message_remain_plain_content() {
        let mut conversation = sample();
        conversation.messages[0].content = concat!(
            "Here is part of another conversation:\n\n",
            "```md\n",
            "<!-- chatmark:message {\"id\":\"quoted\"} -->\n",
            "Quoted message\n",
            "<!-- /chatmark:message -->\n",
            "```\n\n",
            "    <!-- chatmark:message {\"id\":\"indented\"} -->\n",
            "    <!-- /chatmark:message -->"
        ).into();
        let second = conversation.messages[0].clone();
        conversation.messages.push(Message { id:"second-message".into(), content:"This remains a separate message.".into(), ..second });
        let markdown = render(&conversation).unwrap();
        assert_eq!(parse(&markdown).unwrap(), conversation);
        let root = tempfile::tempdir().unwrap();
        ensure_layout(root.path()).unwrap();
        fs::write(root.path().join("quoted.md"), markdown).unwrap();
        assert_eq!(load_from_root(root.path(), &conversation.meta.id).unwrap(), conversation);
    }

    #[test]
    fn unfinished_code_fence_does_not_hide_the_message_boundary() {
        let mut conversation = sample();
        conversation.messages[0].content = "The answer is still streaming:\n\n```md\npartial code".into();
        let markdown = render(&conversation).unwrap();
        assert_eq!(parse(&markdown).unwrap(), conversation);
    }

    #[test]
    fn legacy_nested_or_unfinished_fences_cannot_merge_following_messages() {
        let hint=regex::Regex::new(r#",\"content_bytes\":\d+"#).unwrap();
        for content in [
            "```rust\nlet text = r#\"\n```rust\nfn main() {}\n```\n\"#;\n}\n```\n\nAfter the example.",
            "An interrupted answer:\n```md\nunfinished code",
        ] {
            let mut chat=sample();chat.messages[0].content=content.into();
            let template=chat.messages[0].clone();
            chat.messages.push(Message {id:"5e9586aa-4ae3-4c79-a6fb-9fd544084e81".into(),role:MessageRole::User,content:"A follow-up question.".into(),..template.clone()});
            chat.messages.push(Message {id:"9510c733-b408-4319-8b9c-3eb449b0fd27".into(),content:"The next answer stays separate.".into(),..template});
            let markdown=render(&chat).unwrap();
            let legacy=hint.replace_all(&markdown,"");
            assert_eq!(parse(&legacy).unwrap(),chat);
        }
    }

    #[test]
    fn framed_messages_preserve_quoted_complete_frames_and_external_text_edits() {
        let mut chat=sample();chat.system_prompt.clear();
        chat.messages[0].content=concat!(
            "```md\n",
            "<!-- chatmark:message {\"id\":\"quoted-one\",\"role\":\"user\",\"created_at\":\"2026-11-18T09:00:00Z\"} -->\n",
            "Quoted λ text\n<!-- /chatmark:message -->\n\n",
            "<!-- chatmark:message {\"id\":\"quoted-two\",\"role\":\"assistant\",\"created_at\":\"2026-11-18T09:00:01Z\"} -->\n",
            "Quoted reply\n<!-- /chatmark:message -->\n```\n",
            "<!-- chatmark:system -->\nQuoted system prompt\n<!-- /chatmark:system -->"
        ).into();
        let template=chat.messages[0].clone();
        chat.messages.push(Message {id:"real-follow-up".into(),content:"Editable body.".into(),..template});
        let markdown=render(&chat).unwrap();assert_eq!(parse(&markdown).unwrap(),chat);
        let legacy=regex::Regex::new(r#",\"content_bytes\":\d+"#).unwrap().replace_all(&markdown,"");
        assert_eq!(parse(&legacy).unwrap(),chat);
        let edited=markdown.replace("Editable body.","An externally edited, longer body.");
        chat.messages[1].content="An externally edited, longer body.".into();
        assert_eq!(parse(&edited).unwrap(),chat);
    }

    #[test]
    fn markdown_rejects_other_format_versions() {
        let markdown = render(&sample()).unwrap().replace("chatmark_version: 1", "chatmark_version: 2");
        assert!(parse(&markdown).unwrap_err().contains("Unsupported Chatmark format version 2"));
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
            task_id: None, run_id: None,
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
            skill_ids: vec![],
        });
        let path = conversation_path(temp.path(), &conversation);
        atomic_write(&path, &render(&conversation).unwrap()).unwrap();
        let compacted = apply_compact(
            temp.path(),
            "chat-1",
            vec!["msg-1".into(), "msg-2".into()],
            CompactSummary {
                summary: "Greeting exchanged.".into(),
                prompt: "Summarize".into(),
                provider_id: Some("summary-provider".into()),
                model: Some("summary-model".into()),
                reasoning: "Reasoning while summarizing.".into(),
                generated_tokens: Some(22),
                tokens_per_second: Some(7.5),
                cost: Some(0.003),
            },
            &UnlockedChats::default(),
        )
        .unwrap();
        let summary = compacted.messages.iter().find(|message| message.role == MessageRole::Summary).unwrap();
        assert_eq!(summary.reasoning, "Reasoning while summarizing.");
        assert_eq!(summary.output_tokens, Some(22));
        assert_eq!(summary.tokens_per_second, Some(7.5));
        assert_eq!(summary.cost, Some(0.003));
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
        let noncontinuous = apply_compact(
            temp.path(),
            "chat-1",
            vec!["msg-1".into(), "msg-3".into()],
            CompactSummary {
                summary: "Invalid".into(),
                prompt: "Prompt".into(),
                ..Default::default()
            },
            &unlocks,
        );
        assert!(noncontinuous.unwrap_err().contains("continuous message range"));

        let compacted = apply_compact(
            temp.path(),
            "chat-1",
            vec!["msg-1".into(), "msg-2".into()],
            CompactSummary {
                summary: "Valid summary".into(),
                prompt: "Prompt".into(),
                ..Default::default()
            },
            &unlocks,
        ).unwrap();
        let summary = compacted.messages.iter().find(|message| message.role == MessageRole::Summary).unwrap();
        assert_eq!(summary.source_message_ids, vec!["msg-1", "msg-2"]);
        assert_eq!(compacted.messages.iter().filter(|message| message.state == MessageState::Compacted).count(), 2);
        assert_eq!(compacted.messages.iter().find(|message| message.id == "deleted-between").unwrap().state, MessageState::Deleted);
        assert_eq!(compacted.messages.iter().find(|message| message.id == "context-excluded-between").unwrap().state, MessageState::Active);
    }
}
