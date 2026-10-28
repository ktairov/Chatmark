#[cfg(all(test, feature = "live-tests"))]
#[path = "live_tests/web.rs"]
mod live_tests;

use chrono::{DateTime, Local};
#[cfg(test)]
use chrono::Utc;
use genai::chat::Tool;
use htmd::{element_handler::Handlers, Element, HtmlToMarkdown};
use regex::{Regex, RegexBuilder};
use reqwest::{redirect::Policy, Client, Url};
use scraper::{Html, Selector};
use serde_json::{json, Value};
use std::{
    fs,
    io::{Read, Write},
    net::{IpAddr, SocketAddr},
    path::{Component, Path, PathBuf},
    time::Duration,
};

use crate::conversations::{Conversation, Message, MessageState};
mod web_retrieval;
mod web_encoding;
mod web_pdf;
pub(crate) mod bm25;
mod file_retrieval;

const MAX_FILE_BYTES: u64 = 1_000_000;
const MAX_RESULT_CHARS: usize = 24_000;
const MAX_WEB_RESULT_CHARS: usize = 48_000;
const MAX_SEARCH_RESPONSE_BYTES: usize = 1_000_000;
const MAX_PAGE_BYTES: usize = 10_000_000;
const MAX_WEB_PAGE_CHARS: usize = 32_000;
const MAX_READ_LINES: usize = 100;
const MAX_READ_CHARS: usize = 12_000;
const MAX_SEARCH_FILES: usize = 10_000;
const MAX_SEARCH_BYTES: u64 = 64_000_000;
const MAX_LIST_ENTRIES: usize = 50_000;
const OUTPUTS_PREFIX: &str = "outputs";
const DEFAULT_WORKSPACE_CONTEXT: &str = include_str!("../prompts/chatmark.md");

pub(crate) struct ToolAccess<'a> {
    pub root: &'a Path,
    pub brave_key: &'a str,
    pub files_enabled: bool,
    pub web_enabled: bool,
}

pub(crate) struct ToolOperationContext<'a, 'b> {
    access: &'a ToolAccess<'b>,
    conversation: &'a Conversation,
}

enum ToolKind { Shared, Files, Web, WebSearch }

fn tool_kind(name: &str) -> Option<ToolKind> {
    match name {
        "get_current_datetime" => Some(ToolKind::Shared),
        "create_article" | "search_memory" | "read_memory" | "write_memory" | "delete_memory" | "run_python" | "list_skills" | "load_skill" | "list_files" | "read_file" | "search_files" | "search_conversations" | "write_file" | "delete_file" => Some(ToolKind::Files),
        "read_web_page" => Some(ToolKind::Web),
        "web_search" => Some(ToolKind::WebSearch),
        _ => None,
    }
}

pub(crate) fn known_tool_name(name: &str) -> bool { tool_kind(name).is_some() }

impl ToolAccess<'_> {
    pub(crate) fn for_conversation<'a>(&'a self, conversation: &'a Conversation) -> ToolOperationContext<'a, 'a> {
        ToolOperationContext { access: self, conversation }
    }

    pub(crate) fn allows(&self, name: &str) -> bool {
        match tool_kind(name) {
            Some(ToolKind::Shared) => self.files_enabled || self.web_enabled,
            Some(ToolKind::Files) => self.files_enabled,
            Some(ToolKind::Web) => self.web_enabled,
            Some(ToolKind::WebSearch) => self.web_enabled && !self.brave_key.is_empty(),
            None => false,
        }
    }

    pub(crate) fn definitions(&self) -> Vec<Tool> {
        definitions(self.files_enabled, self.web_enabled, !self.brave_key.is_empty())
            .into_iter().filter(|tool| self.allows(tool.name.as_str())).collect()
    }
}

impl ToolOperationContext<'_, '_> {
    pub(crate) fn allows(&self, name: &str) -> bool { self.access.allows(name) }

    pub(crate) async fn execute(&self, name: &str, args: &Value) -> Result<String, String> {
        if !self.allows(name) { return Err("This tool is disabled for this chat.".into()); }
        execute(name, args, self.access.root, self.access.brave_key, Some(self.conversation)).await
    }
}

pub(crate) fn workspace_context(root: &Path) -> Result<String, String> {
    let path = root.join(".chatmark/chatmark.md");
    fs::create_dir_all(path.parent().ok_or("Invalid workspace context path.")?)
        .map_err(|error| format!("Cannot create the Chatmark workspace folder: {error}"))?;
    match fs::OpenOptions::new().write(true).create_new(true).open(&path) {
        Ok(mut file) => file.write_all(DEFAULT_WORKSPACE_CONTEXT.as_bytes())
            .map_err(|error| format!("Cannot create the workspace context file: {error}"))?,
        Err(error) if error.kind() == std::io::ErrorKind::AlreadyExists => {},
        Err(error) => return Err(format!("Cannot create the workspace context file: {error}")),
    }
    fs::read_to_string(&path)
        .map_err(|error| format!("Cannot read the workspace context file: {error}"))
}

pub(crate) fn definitions(files_enabled: bool, web_enabled: bool, include_web_search: bool) -> Vec<Tool> {
    let mut tools = Vec::new();
    if files_enabled || web_enabled {
        tools.push(Tool::new("get_current_datetime").with_description("Refresh the computer clock when exact time or a changed date matters. Returns local_date, local_time, local_datetime, timezone (or null), utc_offset, and utc_datetime. Basic date/time context is already supplied with each request; do not call unnecessarily.").with_schema(json!({"type":"object","properties":{},"additionalProperties":false})));
    }
    if files_enabled {
        tools.push(Tool::new("create_article").with_description("Only when the user requests a saved article from the current conversation: provide the complete Markdown article, preserving substantive details, examples, tables and sources unless a short summary was requested. Remove repetition and conversational filler; do not invent facts. Saves a new unencrypted Chatmark document in the workspace, visible in the sidebar and linked with Open/Export Markdown actions, including from an unlocked encrypted source conversation. folder is workspace-relative; omit or use null for the current conversation's folder, or an empty string for the workspace root. Creates missing folders. Never overwrites an earlier article. Source conversation and response are recorded automatically. Returns id, title, path and internal url; use that url in your reply. No extra model request is performed by this tool.").with_schema(json!({"type":"object","properties":{"title":{"type":"string","maxLength":200},"content":{"type":"string","description":"Complete Markdown article, not instructions or a plan"},"folder":{"type":["string","null"],"description":"Destination folder relative to workspace; defaults to source folder"}},"required":["title","content"],"additionalProperties":false})));
        tools.extend(crate::memory::tools::definitions());
        tools.push(Tool::new("list_skills").with_description("Discover installed workspace skills by ID, name and description, without loading their instructions. Use a skill only when relevant to the current user task. Filter with query and paginate with next_offset; unavailable entries have an error. Follow with load_skill using an available exact ID. Skills do not enable tools or grant file/code permissions.").with_schema(json!({"type":"object","properties":{"query":{"type":"string","maxLength":200},"offset":{"type":"integer","minimum":0},"limit":{"type":"integer","minimum":1,"maximum":50}},"additionalProperties":false})));
        tools.push(Tool::new("load_skill").with_description("Load an installed skill's instructions and bounded file manifest by exact ID from list_skills. Apply it only to this task. Returns base_path, instructions and resource paths; additional files are not loaded automatically. Read referenced files using read_file and explore references/assets/scripts using list_files. Scripts are source text, never automatically executed; existing Python limitations and user authorization still apply. The current response permits at most 8 skills and 32 KiB of skill guidance including manual selections.").with_schema(json!({"type":"object","properties":{"id":{"type":"string","description":"Exact installed skill folder ID, not its human-readable name"}},"required":["id"],"additionalProperties":false})));
        tools.push(Tool::new("run_python").with_description("Calculate or transform data already obtained using bundled Python 3.14 standard-library modules. Pass input data in code and print results; inspect stdout, stderr, and exit_code. No workspace/host files, network, pip/third-party packages, or persistent state between calls. Limits: 8,000 UTF-8 code bytes, 10 seconds, 256 MiB guest memory, and 12,000 bytes per output stream. Use dedicated file/web tools for input and write_file for requested saved output.").with_schema(json!({"type":"object","properties":{"code":{"type":"string","description":"Python source code; print values to return them"}},"required":["code"],"additionalProperties":false})));
        tools.push(Tool::new("list_files").with_description("Discover workspace paths or filter filenames, not content. Recursively returns file/folder entries, size_bytes, created_at and modified_at in local time with UTC offset; unavailable dates are -. Results are sorted by path, not size: compare file sizes across relevant pages for largest-file questions. Case-insensitive glob pattern: * and ? stay in a path segment; ** crosses folders. Root scans omit hidden/internal data and outputs; explicitly set path outputs for generated files or .chatmark/assets/<conversation-id> for authorized copied attachments. Continue offset using next_offset. Up to 200 entries per call.").with_schema(json!({"type":"object","properties":{"path":{"type":"string","description":"Relative folder path; use outputs or an authorized .chatmark/assets/<conversation-id> folder"},"pattern":{"type":"string","description":"Optional glob for names or workspace-relative paths, e.g. *.md or **/*buffett*.md"},"offset":{"type":"integer","minimum":0,"description":"0-based result offset; use returned next_offset for another page"},"limit":{"type":"integer","minimum":1,"maximum":200}},"additionalProperties":false})));
        tools.push(Tool::new("read_file").with_description("Read relevant numbered ranges of a UTF-8 file or PDF, using an exact returned workspace-relative path. Defaults to 100 lines; a call permits at most 100 lines and 12,000 text characters, from text files at most 1 MB or PDFs at most 10 MB. PDFs use extracted text with Page headings, format=pdf and page_count; line numbers refer to extracted text, not PDF pages. OCR and password-protected PDFs are unsupported. Use search_files first to locate a passage, then read nearby lines. Continue with start_line=next_line and start_column=next_column; a long line can span responses. outputs/ and authorized copied attachments are readable; encrypted bodies and unrelated internal data are not.").with_schema(json!({"type":"object","properties":{"path":{"type":"string","description":"Exact workspace-relative path returned by listing/search, including outputs/ for generated files"},"start_line":{"type":"integer","minimum":1,"description":"1-based first line; use next_line to continue"},"end_line":{"type":"integer","minimum":1,"description":"Inclusive last line, at most start_line + 99; defaults to start_line + 99"},"start_column":{"type":"integer","minimum":1,"description":"1-based character column within the first line; use next_column with next_line to continue"}},"required":["path"],"additionalProperties":false})));
        tools.push(Tool::new("search_files").with_description("Search workspace text and PDF content with BM25 keyword ranking by default; terms need not be adjacent or ordered. This is lexical OR search, not semantic search, translation or stemming. Use mode=literal for an exact case-insensitive phrase. query allows up to 200 UTF-8 bytes and 64 distinct words. Narrow path for large workspaces; use outputs for generated files. Returns ranked path/line/column/snippet matches, readable start_line/end_line/start_column ranges, score, total_matches (chunks in BM25, lines in literal mode), total_matched_files, complete and skipped-file counts. Read relevant ranges with read_file. PDF ranges refer to extracted text. Page with next_offset, up to 40 results. Internal assets are not searched.").with_schema(json!({"type":"object","properties":{"query":{"type":"string"},"path":{"type":"string","description":"Optional relative folder or file to search"},"mode":{"type":"string","enum":["bm25","literal"],"description":"BM25 term ranking by default; literal for an exact case-insensitive phrase"},"offset":{"type":"integer","minimum":0,"description":"0-based result offset; use returned next_offset for another page"},"limit":{"type":"integer","minimum":1,"maximum":40}},"required":["query"],"additionalProperties":false})));
        tools.push(Tool::new("search_conversations").with_description("First choice for finding Chatmark chats about a topic/person or by title/tag. Literal case-insensitive matching (up to 200 query characters), not semantic search: try alternate names or language when needed. Returns ranked chats with exact Markdown paths, matched_fields, up to three matching message snippets per chat, total_conversations, skipped_malformed_bodies, and next_offset. Match snippets may suffice; read relevant bodies only if needed. Encrypted chats search only the public title; archived body reads require an explicit reference from the current chat. Up to 20 chats per call.").with_schema(json!({"type":"object","properties":{"query":{"type":"string"},"offset":{"type":"integer","minimum":0,"description":"0-based result offset; use returned next_offset for another page"},"limit":{"type":"integer","minimum":1,"maximum":20}},"required":["query"],"additionalProperties":false})));
        tools.push(Tool::new("write_file").with_description("Only for an explicitly requested output: create or completely replace one UTF-8 file under outputs/ (at most 1 MB). Paths without outputs/ are relative to it; nested folders are created. Not append or patch: provide the complete desired content, and read an existing file first when its content must be preserved. Cannot modify conversations or other internal data. Returns normalized outputs/... path and byte count; use that path for later reads.").with_schema(json!({"type":"object","properties":{"path":{"type":"string","description":"Relative output file path, with an optional outputs/ prefix, e.g. research/article.md"},"content":{"type":"string","description":"Complete UTF-8 file content; replaces any existing file"}},"required":["path","content"],"additionalProperties":false})));
        tools.push(Tool::new("delete_file").with_description("Only for an explicitly authorized deletion: permanently delete one existing file under outputs/. Paths without outputs/ are relative to it. This is not Trash/Undo; it cannot delete folders, conversations, or other workspace/internal files. Use an exact known output path. Returns the normalized outputs/... path.").with_schema(json!({"type":"object","properties":{"path":{"type":"string","description":"Relative output file path, with an optional outputs/ prefix"}},"required":["path"],"additionalProperties":false})));
    }
    if web_enabled {
        tools.push(Tool::new("read_web_page").with_description("Read a public HTTP(S) HTML, text or PDF URL. HTML becomes Markdown with absolute links; PDF yields extracted text with Page headings, format=pdf and page_count. PDF layout, images and scans are not preserved; OCR and password-protected PDFs are unsupported. Supply query with focused search words in the document's language: short documents are returned whole; long documents use local BM25 ranking to return relevant excerpts with nearby context, source character ranges, and selection_only=true. This is lexical search, not embeddings: try alternate terms if matched_chunks is zero; excerpts are not exhaustive evidence. Fetches up to 10 MB with no persistent cache. Without query, use next_offset for sequential reading (up to 32,000 characters per call). PDF offsets refer to extracted text, not page numbers. query and nonzero offset cannot be combined. No JavaScript, authentication or private-network access.").with_schema(json!({"type":"object","properties":{"url":{"type":"string"},"query":{"type":"string","maxLength":600,"description":"Focused search words for the information needed, preferably in the document's language; optional"},"offset":{"type":"integer","minimum":0,"description":"Character offset for sequential reads without query; defaults to 0"},"limit":{"type":"integer","minimum":1,"maximum":32000,"description":"Maximum extracted text/Markdown characters to return; defaults to 32000"}},"required":["url"],"additionalProperties":false})));
    }
    if web_enabled && include_web_search {
        tools.push(Tool::new("web_search").with_description("Discover public sources using Brave Search. Use a focused query and refine it with discovered terms or alternate names when coverage is incomplete; query accepts Brave operators such as site:domain and quoted phrases. Returns up to five titles, URLs, and snippets, not verified full pages or exhaustive coverage. Read promising URLs with read_web_page. query is at most 600 characters/75 words; no date, domain, freshness, or pagination arguments are supported. Requires a saved Brave API key.").with_schema(json!({"type":"object","properties":{"query":{"type":"string"}},"required":["query"],"additionalProperties":false})));
    }
    tools
}

fn argument<'a>(args: &'a Value, name: &str) -> Result<&'a str, String> {
    args.get(name)
        .and_then(Value::as_str)
        .ok_or_else(|| format!("Missing or invalid {name}."))
}

fn usize_argument(args: &Value, name: &str, default: usize, minimum: usize, maximum: usize) -> Result<usize, String> {
    let value = match args.get(name) {
        None => default,
        Some(value) => value.as_u64().and_then(|number| usize::try_from(number).ok())
            .ok_or_else(|| format!("{name} must be an integer from {minimum} to {maximum}."))?,
    };
    if !(minimum..=maximum).contains(&value) {
        return Err(format!("{name} must be an integer from {minimum} to {maximum}."));
    }
    Ok(value)
}

fn bounded(value: &str) -> String {
    let mut output: String = value.chars().take(MAX_RESULT_CHARS).collect();
    if value.chars().count() > MAX_RESULT_CHARS {
        output.push_str("\n[Truncated]");
    }
    output
}

fn file_timestamp(value: std::io::Result<std::time::SystemTime>) -> String {
    value.map(|time| DateTime::<Local>::from(time).format("%Y-%m-%d %H:%M:%S %:z").to_string()).unwrap_or_else(|_| "-".into())
}

fn current_datetime() -> String {
    serde_json::to_string(&crate::runtime_context::CurrentDateTime::now()).expect("Clock data is JSON serializable")
}

fn outputs_root(root: &Path, create: bool) -> Result<PathBuf, String> {
    let canonical_root = root.canonicalize().map_err(|error| error.to_string())?;
    let mut current = canonical_root.clone();
    for name in [".chatmark", OUTPUTS_PREFIX] {
        current.push(name);
        match fs::symlink_metadata(&current) {
            Ok(metadata) if metadata.is_dir() && !metadata.file_type().is_symlink() => {},
            Ok(_) => return Err("The outputs folder must not be a symlink or file.".into()),
            Err(error) if error.kind() == std::io::ErrorKind::NotFound && create => {
                fs::create_dir(&current).map_err(|error| error.to_string())?;
            },
            Err(error) => return Err(error.to_string()),
        }
    }
    let canonical = current.canonicalize().map_err(|error| error.to_string())?;
    if !canonical.starts_with(&canonical_root) { return Err("Output path escapes the workspace.".into()); }
    Ok(canonical)
}

fn outputs_missing(root: &Path) -> Result<bool, String> {
    match fs::symlink_metadata(root.join(".chatmark").join(OUTPUTS_PREFIX)) {
        Ok(_) => Ok(false),
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => Ok(true),
        Err(error) => Err(error.to_string()),
    }
}

fn output_path(root: &Path, relative: &str, create_parents: bool) -> Result<PathBuf, String> {
    if relative.len() > 512 { return Err("Output path is too long.".into()); }
    let mut components = Path::new(relative).components();
    if components.next() != Some(Component::Normal(std::ffi::OsStr::new(OUTPUTS_PREFIX))) {
        return Err("Use a path inside outputs/.".into());
    }
    let parts: Vec<_> = components.collect();
    if parts.len() > 8 || parts.iter().any(|part| !matches!(part, Component::Normal(name) if !name.to_string_lossy().starts_with('.'))) {
        return Err("Use a non-hidden relative path inside outputs/.".into());
    }
    let output_root = outputs_root(root, create_parents)?;
    let mut current = output_root.clone();
    for (index, part) in parts.iter().enumerate() {
        let Component::Normal(name) = part else { unreachable!() };
        current.push(name);
        let is_last = index + 1 == parts.len();
        match fs::symlink_metadata(&current) {
            Ok(metadata) if metadata.file_type().is_symlink() => return Err("Symlinks are not available to output tools.".into()),
            Ok(metadata) if !is_last && !metadata.is_dir() => return Err("An output path component is not a folder.".into()),
            Ok(_) => {},
            Err(error) if error.kind() == std::io::ErrorKind::NotFound && create_parents => {
                if !is_last { fs::create_dir(&current).map_err(|error| error.to_string())?; }
            },
            Err(error) => return Err(error.to_string()),
        }
        if current.exists() && !current.canonicalize().map_err(|error| error.to_string())?.starts_with(&output_root) {
            return Err("Output path escapes the outputs folder.".into());
        }
    }
    Ok(current)
}

pub(crate) fn normalized_output_file_path(relative: &str) -> Result<String, String> {
    let path = Path::new(relative);
    if relative.is_empty() || path.components().any(|part| !matches!(part, Component::Normal(name) if !name.to_string_lossy().starts_with('.'))) {
        return Err("Use a non-hidden relative file path inside outputs/.".into());
    }
    let path = if path.starts_with(OUTPUTS_PREFIX) { path.to_owned() } else { Path::new(OUTPUTS_PREFIX).join(path) };
    Ok(path.to_string_lossy().into_owned())
}

fn visible_path(root: &Path, path: &Path) -> Result<String, String> {
    let output = root.join(".chatmark").join(OUTPUTS_PREFIX);
    if let Ok(relative) = path.strip_prefix(&output) {
        return Ok(Path::new(OUTPUTS_PREFIX).join(relative).to_string_lossy().into_owned());
    }
    path.strip_prefix(root).map(|relative| relative.to_string_lossy().into_owned()).map_err(|error| error.to_string())
}

fn safe_path(root: &Path, relative: &str) -> Result<PathBuf, String> {
    if relative == OUTPUTS_PREFIX || relative.starts_with("outputs/") {
        return output_path(root, relative, false);
    }
    let path = Path::new(relative);
    if path
        .components()
        .any(|part| !matches!(part, Component::Normal(_)))
        && !relative.is_empty()
    {
        return Err("Use a relative path inside the workspace.".into());
    }
    if path.components().any(|part| match part {
        Component::Normal(name) => name.to_string_lossy().starts_with('.'),
        _ => false,
    }) {
        return Err("Hidden and internal workspace files are not available to tools.".into());
    }
    let canonical_root = root.canonicalize().map_err(|error| error.to_string())?;
    let canonical = root
        .join(path)
        .canonicalize()
        .map_err(|error| error.to_string())?;
    if !canonical.starts_with(&canonical_root) {
        return Err("Path escapes the workspace.".into());
    }
    if canonical
        .strip_prefix(&canonical_root)
        .map_err(|error| error.to_string())?
        .components()
        .any(|part| match part {
            Component::Normal(name) => name.to_string_lossy().starts_with('.'),
            _ => false,
        })
    {
        return Err("Hidden and internal workspace files are not available to tools.".into());
    }
    Ok(canonical)
}

fn write_file(root: &Path, path: &str, content: &str) -> Result<String, String> {
    if content.len() > MAX_FILE_BYTES as usize { return Err("Output file exceeds the 1 MB limit.".into()); }
    let path = normalized_output_file_path(path)?;
    let target = output_path(root, &path, true)?;
    if target == outputs_root(root, false)? || target.is_dir() { return Err("Provide an output file path, not a folder.".into()); }
    let overwritten = target.exists();
    crate::conversations::atomic_write(&target, content)?;
    Ok(json!({"path":path,"bytes_written":content.len(),"overwritten":overwritten}).to_string())
}

fn delete_file(root: &Path, path: &str) -> Result<String, String> {
    let path = normalized_output_file_path(path)?;
    let target = output_path(root, &path, false)?;
    if !fs::symlink_metadata(&target).map_err(|error| error.to_string())?.is_file() {
        return Err("Only output files can be deleted.".into());
    }
    fs::remove_file(&target).map_err(|error| error.to_string())?;
    Ok(json!({"path":path,"deleted":true}).to_string())
}

fn glob_pattern(pattern: Option<&str>) -> Result<Option<(Regex, bool)>, String> {
    let Some(pattern) = pattern.filter(|pattern| !pattern.is_empty()) else { return Ok(None); };
    if pattern.chars().count() > 200 || pattern.starts_with('/') {
        return Err("Pattern must be a relative glob of at most 200 characters.".into());
    }
    let full_path = pattern.contains('/');
    let mut expression = String::from("^");
    let mut chars = pattern.chars().peekable();
    while let Some(character) = chars.next() {
        match character {
            '*' if chars.peek() == Some(&'*') => {
                chars.next();
                if chars.peek() == Some(&'/') {
                    chars.next();
                    expression.push_str("(?:.*/)?");
                } else {
                    expression.push_str(".*");
                }
            },
            '*' => expression.push_str("[^/]*"),
            '?' => expression.push_str("[^/]"),
            _ => expression.push_str(&regex::escape(&character.to_string())),
        }
    }
    expression.push('$');
    let compiled = RegexBuilder::new(&expression).case_insensitive(true).build().map_err(|error| format!("Invalid file pattern: {error}"))?;
    Ok(Some((compiled, full_path)))
}

fn list_files_scoped(root: &Path, conversation: Option<&Conversation>, path: &str, pattern: Option<&str>, offset: usize, limit: usize) -> Result<String, String> {
    let matcher = glob_pattern(pattern)?;
    let attachment_folder = path.starts_with(".chatmark/assets/") && Path::new(path).components().count() == 3;
    if path == OUTPUTS_PREFIX && outputs_missing(root)? {
        return Ok(json!({"path":path,"pattern":pattern,"offset":offset,"returned":0,"total_matches":0,"next_offset":null,"entries":[]}).to_string());
    }
    let directory = if path.starts_with(".chatmark/skills/") {crate::skills::resource_path(root, path)?} else if path.starts_with(".chatmark/assets/") {
        internal_read_path(root, conversation.ok_or("This folder is not linked to a conversation.")?, path, attachment_folder)?
    } else { safe_path(root, path)? };
    if attachment_folder && !directory.exists() {
        return Ok(json!({"path":path,"pattern":pattern,"offset":offset,"returned":0,"total_matches":0,"next_offset":null,"entries":[],"message":"This conversation has no copied attachments folder."}).to_string());
    }
    if !directory.is_dir() {
        return Err("Path is not a folder.".into());
    }
    let canonical_root = root.canonicalize().map_err(|error| error.to_string())?;
    let mut entries = Vec::new();
    let mut pending = vec![directory];
    while let Some(directory) = pending.pop() {
        for entry in fs::read_dir(directory).map_err(|error| error.to_string())? {
            let entry = entry.map_err(|error| error.to_string())?;
            if entry.file_name().to_string_lossy().starts_with('.') { continue; }
            let path = entry.path();
            let metadata = fs::symlink_metadata(&path).map_err(|error| error.to_string())?;
            if metadata.file_type().is_symlink() { continue; }
            let label = visible_path(&canonical_root, &path)?;
            let name = entry.file_name();
            let candidate = if matcher.as_ref().is_some_and(|(_, full_path)| *full_path) { label.as_str() } else { name.to_str().unwrap_or_default() };
            let matches = matcher.as_ref().is_none_or(|(pattern, _)| pattern.is_match(candidate));
            if metadata.is_dir() {
                if matches { entries.push((label.clone(), json!({"type":"folder","path":format!("{label}/"),"size_bytes":null,"created_at":file_timestamp(metadata.created()),"modified_at":file_timestamp(metadata.modified())}))); }
                pending.push(path);
            } else if metadata.is_file() && matches {
                entries.push((label.clone(), json!({"type":"file","path":label,"size_bytes":metadata.len(),"created_at":file_timestamp(metadata.created()),"modified_at":file_timestamp(metadata.modified())})));
            }
            if entries.len() > MAX_LIST_ENTRIES { return Err(format!("Listing exceeds {MAX_LIST_ENTRIES} matching entries. Narrow path or pattern and retry.")); }
        }
    }
    entries.sort_by(|(left, _), (right, _)| left.cmp(right));
    let total_matches = entries.len();
    let mut page: Vec<_> = entries.into_iter().skip(offset).take(limit).map(|(_, value)| value).collect();
    loop {
        let next_offset = (offset + page.len() < total_matches).then_some(offset + page.len());
        let result = json!({"path":path,"pattern":pattern,"offset":offset,"returned":page.len(),"total_matches":total_matches,"next_offset":next_offset,"entries":page}).to_string();
        if result.chars().count() <= MAX_RESULT_CHARS { return Ok(result); }
        if page.pop().is_none() { return Err("Listing metadata exceeds the output limit.".into()); }
    }
}

#[cfg(test)]
fn list_files(root: &Path, path: &str, pattern: Option<&str>, offset: usize, limit: usize) -> Result<String, String> {
    list_files_scoped(root, None, path, pattern, offset, limit)
}

fn visible_messages(conversation: &Conversation) -> impl Iterator<Item = &Message> {
    conversation.messages.iter().filter(|message| {
        message.state == MessageState::Active
            && !conversation.context.excluded_message_ids.contains(&message.id)
    })
}

fn internal_read_path(root: &Path, conversation: &Conversation, relative: &str, allow_missing: bool) -> Result<PathBuf, String> {
    if relative.starts_with(".chatmark/skills/") {return crate::skills::resource_path(root, relative);}
    let path = Path::new(relative);
    if !path.components().all(|part| matches!(part, Component::Normal(_))) {
        return Err("Use a relative path inside the workspace.".into());
    }
    let assets = Path::new(".chatmark/assets");
    let archive = Path::new(".chatmark/archive");
    let allowed = if let Ok(asset_suffix) = path.strip_prefix(assets) {
        let Some(Component::Normal(owner)) = asset_suffix.components().next() else {
            return Err("Attachment path is incomplete.".into());
        };
        let owner = owner.to_string_lossy();
        let in_current = owner == conversation.meta.id && !conversation.meta.encrypted;
        let linked_chat = visible_messages(conversation).flat_map(|message| &message.attachments)
            .filter(|attachment| attachment.kind == "conversation" && attachment.path == owner)
            .any(|reference| crate::conversations::raw_for_id(root, &reference.path)
                .is_ok_and(|(_, meta, _)| !meta.encrypted));
        let in_message_reference = if in_current || linked_chat { false } else {
            visible_messages(conversation).flat_map(|message| &message.attachments)
                .filter(|attachment| attachment.kind == "message")
                .any(|reference| {
                    let Some((id, message_id)) = reference.path.split_once('/') else { return false; };
                    if id != owner { return false; }
                    let Ok(source) = crate::conversations::load_from_root(root, id) else { return false; };
                    if source.meta.encrypted { return false; }
                    let found = visible_messages(&source)
                        .filter(|message| message.id == message_id)
                        .flat_map(|message| &message.attachments)
                        .any(|attachment| attachment.copied && attachment.path == relative);
                    found
                })
        };
        let folder = Path::new(".chatmark/assets").join(owner.as_ref());
        (in_current || linked_chat || in_message_reference)
            && (path == folder || crate::conversations::copied_asset_path(root, &owner, relative).is_ok())
    } else if path.starts_with(archive) {
        visible_messages(conversation).flat_map(|message| &message.attachments)
            .filter(|attachment| attachment.kind == "conversation")
            .any(|reference| {
                let Ok((source_path, meta, _)) = crate::conversations::raw_for_id(root, &reference.path) else { return false; };
                !meta.encrypted && source_path == root.join(path)
            })
    } else { false };
    if !allowed { return Err("Only the current conversation's assets and explicitly linked conversations are available inside .chatmark.".into()); }

    let canonical_root = root.canonicalize().map_err(|error| error.to_string())?;
    let mut target = canonical_root.clone();
    for part in path.components() {
        target.push(part.as_os_str());
        let metadata = match fs::symlink_metadata(&target) {
            Ok(metadata) => metadata,
            Err(error) if allow_missing && error.kind() == std::io::ErrorKind::NotFound => return Ok(canonical_root.join(path)),
            Err(error) => return Err(error.to_string()),
        };
        if metadata.file_type().is_symlink() {
            return Err("Symbolic links are not available to file tools.".into());
        }
    }
    let canonical = target.canonicalize().map_err(|error| error.to_string())?;
    if !canonical.starts_with(&canonical_root) { return Err("Path escapes the workspace.".into()); }
    Ok(canonical)
}

fn readable_file_text(file: &Path) -> Result<(String, Option<usize>), String> {
    let mut source = fs::File::open(file).map_err(|error| error.to_string())?;
    let mut bytes = Vec::new();
    Read::by_ref(&mut source).take(5).read_to_end(&mut bytes).map_err(|error| error.to_string())?;
    let pdf = bytes.starts_with(b"%PDF-") || file.extension().and_then(|extension| extension.to_str()).is_some_and(|extension| extension.eq_ignore_ascii_case("pdf"));
    let maximum = if pdf { MAX_PAGE_BYTES as u64 } else { MAX_FILE_BYTES };
    if source.metadata().map_err(|error| error.to_string())?.len() > maximum {
        return Err(if pdf { "PDF exceeds the 10 MB limit." } else { "File exceeds the 1 MB limit." }.into());
    }
    source.take(maximum + 1 - bytes.len() as u64).read_to_end(&mut bytes).map_err(|error| error.to_string())?;
    if bytes.len() as u64 > maximum { return Err("File exceeds its size limit.".into()); }
    if pdf {
        let pdf = web_pdf::extract(&bytes)?;
        Ok((pdf.markdown, Some(pdf.pages)))
    } else {
        Ok((String::from_utf8(bytes).map_err(|_| "Only UTF-8 text files and PDFs can be read.".to_string())?, None))
    }
}

fn read_file_scoped(root: &Path, conversation: Option<&Conversation>, path: &str, start_line: usize, end_line: Option<usize>, start_column: usize) -> Result<String, String> {
    let end_line = end_line.unwrap_or_else(|| start_line.saturating_add(MAX_READ_LINES - 1));
    if end_line < start_line || end_line - start_line >= MAX_READ_LINES {
        return Err(format!("end_line must be between start_line and start_line + {}.", MAX_READ_LINES - 1));
    }
    let file = if path.starts_with(".chatmark/skills/") {crate::skills::resource_path(root, path)?} else if path.starts_with(".chatmark/") {
        internal_read_path(root, conversation.ok_or("This file is not attached to a conversation.")?, path, false)?
    } else { safe_path(root, path)? };
    if !file.is_file() {
        return Err("Path is not a file.".into());
    }
    let (text, pdf_pages) = readable_file_text(&file)?;
    if crate::conversations::parse_meta(&text).is_ok_and(|meta| meta.encrypted) {
        return Err("Encrypted conversations cannot be read by file tools. Search their public title with search_conversations.".into());
    }
    let source_lines: Vec<_> = text.lines().collect();
    let total_lines = source_lines.len();
    let mut lines = Vec::new();
    let mut remaining = MAX_READ_CHARS;
    let mut next_line = None;
    let mut next_column = None;
    for line_number in start_line..=end_line.min(total_lines) {
        let line = source_lines[line_number - 1];
        let column = if line_number == start_line { start_column } else { 1 };
        let character_count = line.chars().count();
        if column > character_count + 1 {
            return Err(format!("start_column exceeds the length of line {line_number}."));
        }
        if remaining == 0 {
            next_line = Some(line_number);
            next_column = Some(column);
            break;
        }
        let available = character_count + 1 - column;
        let taken = available.min(remaining);
        let content: String = line.chars().skip(column - 1).take(taken).collect();
        lines.push(json!({"line":line_number,"start_column":column,"text":content}));
        remaining -= taken;
        if taken < available {
            next_line = Some(line_number);
            next_column = Some(column + taken);
            break;
        }
    }
    if next_line.is_none() && end_line.min(total_lines) < total_lines {
        next_line = Some(end_line + 1);
        next_column = Some(1);
    }
    loop {
        let last_returned_line = lines.last().and_then(|line| line["line"].as_u64());
        let mut result = json!({"path":path,"total_lines":total_lines,"start_line":start_line,"requested_end_line":end_line,"last_returned_line":last_returned_line,"lines":lines,"next_line":next_line,"next_column":next_column});
        if let Some(pages) = pdf_pages {
            result["format"] = "pdf".into(); result["page_count"] = pages.into();
            result["extraction_note"] = "Line numbers refer to extracted text with Page headings, not PDF pages. Original layout and image-only content are not extracted.".into();
        }
        let result = result.to_string();
        if result.chars().count() <= MAX_RESULT_CHARS { return Ok(result); }
        let Some(last) = lines.last_mut() else { return Err("File result metadata exceeds the output limit.".into()); };
        let line_number = last["line"].as_u64().unwrap() as usize;
        let column = last["start_column"].as_u64().unwrap() as usize;
        let content = last["text"].as_str().unwrap();
        let characters = content.chars().count();
        if characters > 1 {
            let keep = characters / 2;
            last["text"] = json!(content.chars().take(keep).collect::<String>());
            next_line = Some(line_number);
            next_column = Some(column + keep);
        } else {
            lines.pop();
            next_line = Some(line_number);
            next_column = Some(column);
        }
    }
}

#[cfg(test)]
fn read_file(root: &Path, path: &str, start_line: usize, end_line: Option<usize>, start_column: usize) -> Result<String, String> {
    read_file_scoped(root, None, path, start_line, end_line, start_column)
}

#[cfg(test)]
fn search_files(root: &Path, query: &str, scope: &str, offset: usize, limit: usize) -> Result<String, String> {
    search_files_mode(root, query, scope, offset, limit, "literal")
}

fn search_files_mode(root: &Path, query: &str, scope: &str, offset: usize, limit: usize, mode: &str) -> Result<String, String> {
    if !matches!(mode, "bm25" | "literal") { return Err("Search mode must be bm25 or literal.".into()); }
    let ranked = mode == "bm25";
    let query = query.trim();
    if query.is_empty() || query.len() > 200 {
        return Err("Search query must contain 1–200 characters.".into());
    }
    let terms: std::collections::HashSet<_> = bm25::words(query).collect();
    if ranked && (terms.is_empty() || terms.len() > 64) { return Err("BM25 query must contain 1–64 distinct search words.".into()); }
    if scope == OUTPUTS_PREFIX && outputs_missing(root)? {
        return Ok(json!({"query":query,"path":scope,"mode":mode,"retrieval":mode,"offset":offset,"returned":0,"total_matches":0,"total_matched_files":0,"next_offset":null,"searched_files":0,"skipped_large_files":0,"skipped_non_utf8_files":0,"skipped_encrypted_files":0,"skipped_pdf_files":0,"complete":true,"matches":[]}).to_string());
    }
    let scope_path = safe_path(root, scope)?;
    let mut stack = if scope_path.is_dir() { vec![scope_path] } else if scope_path.is_file() { vec![] } else { return Err("Search path must be a file or folder.".into()) };
    let mut files = if stack.is_empty() { vec![safe_path(root, scope)?] } else { Vec::new() };
    let needle = query.to_lowercase();
    let canonical_root = root.canonicalize().map_err(|error| error.to_string())?;
    while let Some(directory) = stack.pop() {
        for entry in fs::read_dir(directory).map_err(|error| error.to_string())? {
            let entry = entry.map_err(|error| error.to_string())?;
            if entry.file_name().to_string_lossy().starts_with('.') { continue; }
            let kind = entry.file_type().map_err(|error| error.to_string())?;
            if kind.is_symlink() { continue; }
            let path = entry.path().canonicalize().map_err(|error| error.to_string())?;
            if !path.starts_with(&canonical_root) {
                continue;
            }
            if kind.is_dir() {
                stack.push(path);
            } else if kind.is_file() {
                files.push(path);
                if files.len() > MAX_SEARCH_FILES {
                    return Err(format!("Search exceeds {MAX_SEARCH_FILES} files. Narrow the path and retry."));
                }
            }
        }
    }
    files.sort();
    let mut total_bytes = 0;
    let mut total_matches = 0;
    let mut searched_files = 0;
    let mut skipped_large_files = 0;
    let mut skipped_non_utf8_files = 0;
    let mut skipped_encrypted_files = 0;
    let mut skipped_pdf_files = 0;
    let mut extracted_bytes = 0;
    let mut matches = Vec::new();
    let mut candidates = Vec::new();
    let mut matched_files = std::collections::HashSet::new();
    for path in files {
            let size = fs::metadata(&path).map_err(|error| error.to_string())?.len();
            if size > MAX_PAGE_BYTES as u64 { skipped_large_files += 1; continue; }
            if size > MAX_FILE_BYTES && !path.extension().and_then(|value|value.to_str()).is_some_and(|value|value.eq_ignore_ascii_case("pdf")) {
                let mut prefix = vec![];
                fs::File::open(&path).map_err(|error|error.to_string())?.take(5).read_to_end(&mut prefix).map_err(|error|error.to_string())?;
                if !prefix.starts_with(b"%PDF-") { skipped_large_files += 1; continue; }
            }
            total_bytes += size;
            if total_bytes > MAX_SEARCH_BYTES {
                return Err(format!("Search exceeds {} MB of readable files. Narrow the path and retry.", MAX_SEARCH_BYTES / 1_000_000));
            }
            let (content, pdf_pages) = match readable_file_text(&path) {
                Ok(value) => value,
                Err(error) if error.contains("limit") => {skipped_large_files += 1; continue;},
                Err(_) if path.extension().and_then(|value|value.to_str()).is_some_and(|value|value.eq_ignore_ascii_case("pdf")) => {skipped_pdf_files += 1; continue;},
                Err(_) => {skipped_non_utf8_files += 1; continue;},
            };
            extracted_bytes += content.len() as u64;
            if extracted_bytes > MAX_SEARCH_BYTES { return Err("Search exceeds 64 MB of extracted text. Narrow the path and retry.".into()); }
            if crate::conversations::parse_meta(&content).is_ok_and(|meta| meta.encrypted) {
                skipped_encrypted_files += 1;
                continue;
            }
            searched_files += 1;
            let relative = visible_path(&canonical_root, &path)?;
            if ranked {
                file_retrieval::append(&mut candidates, &relative, &content, pdf_pages);
                continue;
            }
            for (index, line) in content.lines().enumerate() {
                let folded = line.to_lowercase();
                if let Some(match_byte) = folded.find(&needle) {
                    matched_files.insert(relative.clone());
                    if total_matches >= offset && matches.len() < limit {
                        let match_character = folded[..match_byte].chars().count();
                        let snippet_start = match_character.saturating_sub(20);
                        let mut snippet: String = line.chars().skip(snippet_start).take(240).collect();
                        if snippet_start > 0 { snippet.insert(0, '…'); }
                        if line.chars().count() > snippet_start + 240 { snippet.push('…'); }
                        matches.push(json!({"path":relative,"line":index + 1,"snippet":snippet}));
                    }
                    total_matches += 1;
                }
            }
    }
    let total_matched_files = if ranked {
        let (count, files, found) = file_retrieval::ranked(&candidates, &terms, offset, limit);
        total_matches = count; matches = found; files
    } else { matched_files.len() };
    loop {
        let next_offset = (offset + matches.len() < total_matches).then_some(offset + matches.len());
        let result = json!({"query":query,"path":scope,"mode":mode,"retrieval":mode,"offset":offset,"returned":matches.len(),"total_matches":total_matches,"total_matched_files":total_matched_files,"next_offset":next_offset,"searched_files":searched_files,"skipped_large_files":skipped_large_files,"skipped_non_utf8_files":skipped_non_utf8_files,"skipped_encrypted_files":skipped_encrypted_files,"skipped_pdf_files":skipped_pdf_files,"complete":skipped_large_files==0&&skipped_non_utf8_files==0&&skipped_encrypted_files==0&&skipped_pdf_files==0,"matches":matches}).to_string();
        if result.chars().count() <= MAX_RESULT_CHARS { return Ok(result); }
        if matches.pop().is_none() { return Err("Search result metadata exceeds the output limit.".into()); }
    }
}

async fn web_search(query: &str, key: &str) -> Result<String, String> {
    if key.is_empty() {
        return Err("Add a Brave Search API key in Settings → Tools first.".into());
    }
    if query.trim().is_empty()
        || query.chars().count() > 600
        || query.split_whitespace().count() > 75
    {
        return Err("Search query must contain at most 600 characters and 75 words.".into());
    }
    let mut url = Url::parse("https://api.search.brave.com/res/v1/web/search")
        .map_err(|error| error.to_string())?;
    url.query_pairs_mut()
        .append_pair("q", query)
        .append_pair("count", "5");
    let response = Client::builder()
        .timeout(Duration::from_secs(15))
        .build()
        .map_err(|error| error.to_string())?
        .get(url)
        .header("X-Subscription-Token", key)
        .send()
        .await
        .map_err(|error| error.to_string())?;
    if !response.status().is_success() {
        return Err(format!("Brave Search returned HTTP {}.", response.status()));
    }
    if response
        .content_length()
        .is_some_and(|length| length > MAX_SEARCH_RESPONSE_BYTES as u64)
    {
        return Err("Brave Search response exceeds 1 MB.".into());
    }
    let mut bytes = Vec::new();
    use futures_util::StreamExt;
    let mut stream = response.bytes_stream();
    while let Some(chunk) = stream.next().await {
        let chunk = chunk.map_err(|error| error.to_string())?;
        if bytes.len() + chunk.len() > MAX_SEARCH_RESPONSE_BYTES {
            return Err("Brave Search response exceeds 1 MB.".into());
        }
        bytes.extend_from_slice(&chunk);
    }
    let body: Value = serde_json::from_slice(&bytes).map_err(|error| error.to_string())?;
    let results = body
        .pointer("/web/results")
        .and_then(Value::as_array)
        .ok_or("Brave Search returned no web results.")?;
    let output = results
        .iter()
        .take(5)
        .map(|item| {
            let title = item
                .get("title")
                .and_then(Value::as_str)
                .unwrap_or("Untitled");
            let url = item.get("url").and_then(Value::as_str).unwrap_or("");
            let summary = item
                .get("description")
                .and_then(Value::as_str)
                .unwrap_or("");
            format!("{}\n{}\n{}", bounded(title), url, bounded(summary))
        })
        .collect::<Vec<_>>()
        .join("\n\n");
    Ok(bounded(&output))
}

fn public_ip(ip: IpAddr) -> bool {
    match ip {
        IpAddr::V4(ip) => {
            !(ip.is_private()
                || ip.is_loopback()
                || ip.is_link_local()
                || ip.is_broadcast()
                || ip.is_unspecified()
                || ip.is_multicast()
                || ip.is_documentation()
                || ip.octets()[0] == 0
                || ip.octets()[0] >= 240
                || ip.octets()[0] == 100 && (64..=127).contains(&ip.octets()[1])
                || ip.octets()[0] == 198 && (18..=19).contains(&ip.octets()[1]))
        }
        IpAddr::V6(ip) => ip.to_ipv4_mapped().map_or_else(
            || {
                !(ip.is_loopback()
                    || ip.is_unspecified()
                    || ip.is_multicast()
                    || ip.is_unique_local()
                    || ip.is_unicast_link_local()
                    || ip.segments()[0] == 0x2001 && ip.segments()[1] == 0xdb8)
            },
            |mapped| public_ip(IpAddr::V4(mapped)),
        ),
    }
}

fn web_page_result(url: &Url, markdown: &str, offset: usize, limit: usize) -> Result<String, String> {
    let characters: Vec<char> = markdown.chars().collect();
    let total_chars = characters.len();
    if offset > total_chars { return Err("offset exceeds the length of the web page.".into()); }
    let mut end = offset.saturating_add(limit).min(total_chars);
    loop {
        let content: String = characters[offset..end].iter().collect();
        let next_offset = (end < total_chars).then_some(end);
        let result = json!({"url":url.as_str(),"offset":offset,"total_chars":total_chars,"returned_chars":content.chars().count(),"selection_only":false,"next_offset":next_offset,"content":content}).to_string();
        if result.chars().count() <= MAX_WEB_RESULT_CHARS { return Ok(result); }
        if end == offset { return Err("Web page metadata exceeds the output limit.".into()); }
        end = end.saturating_sub(1024).max(offset);
    }
}

fn page_content_result(url: &Url, markdown: &str, query: Option<&str>, offset: usize, limit: usize) -> Result<String, String> {
    let query = query.map(str::trim).filter(|query| !query.is_empty());
    if let Some(query) = query {
        if offset != 0 {return Err("Use query or a nonzero offset, not both.".into());}
        if query.chars().count() > 600 {return Err("Page query exceeds 600 characters.".into());}
        if markdown.chars().count() > limit {return web_retrieval::result(url, markdown, query, limit);}
    }
    web_page_result(url, markdown, offset, limit)
}

fn check_page_size(bytes: usize) -> Result<(), String> {
    if bytes > MAX_PAGE_BYTES {Err("Web page exceeds 10 MB.".into())} else {Ok(())}
}

fn process_web_page(bytes: Vec<u8>, content_type: &str, url: &Url, query: Option<&str>, offset: usize, limit: usize) -> Result<String, String> {
    check_page_size(bytes.len())?;
    let media_type = content_type.split(';').next().unwrap_or("").trim();
    if media_type.eq_ignore_ascii_case("application/pdf") || bytes.starts_with(b"%PDF-") {
        let pdf = web_pdf::extract(&bytes)?;
        let mut budget = limit;
        loop {
            let mut result: Value = serde_json::from_str(&page_content_result(url, &pdf.markdown, query, offset, budget)?).map_err(|error| error.to_string())?;
            result["format"] = "pdf".into();
            result["page_count"] = pdf.pages.into();
            result["extraction_note"] = "Extracted text with page headings; original layout is not preserved. Image-only content requires OCR and is not extracted.".into();
            let result = result.to_string();
            if result.chars().count() <= MAX_WEB_RESULT_CHARS { return Ok(result); }
            if budget <= 1 { return Err("PDF metadata exceeds the output limit.".into()); }
            budget = budget.saturating_sub(1024).max(1);
        }
    }
    if !media_type.eq_ignore_ascii_case("text/html") && !media_type.eq_ignore_ascii_case("text/plain") {
        return Err("Only HTML, plain text and PDF documents are supported.".into());
    }
    let plain_text = content_type.split(';').next().unwrap_or("").trim().eq_ignore_ascii_case("text/plain");
    let text = web_encoding::decode(&bytes, content_type, plain_text)?;
    let markdown = if plain_text {text} else {html_to_markdown(&text, url)?};
    page_content_result(url, &markdown, query, offset, limit)
}

async fn read_web_page(address: &str, offset: usize, limit: usize, query: Option<&str>) -> Result<String, String> {
    let mut url = Url::parse(address).map_err(|_| "Invalid URL.".to_string())?;
    for _ in 0..=3 {
        if !matches!(url.scheme(), "http" | "https")
            || !url.username().is_empty()
            || url.password().is_some()
        {
            return Err("Only public HTTP(S) URLs are allowed.".into());
        }
        let host = url.host_str().ok_or("URL has no host.")?.to_string();
        let port = url.port_or_known_default().ok_or("URL has no port.")?;
        let addresses = tokio::net::lookup_host((host.as_str(), port))
            .await
            .map_err(|_| "Cannot resolve web host.".to_string())?
            .collect::<Vec<SocketAddr>>();
        if addresses.is_empty() || addresses.iter().any(|address| !public_ip(address.ip())) {
            return Err("Private or local network addresses are blocked.".into());
        }
        let client = Client::builder()
            .no_proxy()
            .user_agent("Chatmark/0.1")
            .redirect(Policy::none())
            .timeout(Duration::from_secs(30))
            .resolve(&host, addresses[0])
            .build()
            .map_err(|error| error.to_string())?;
        let response = client
            .get(url.clone())
            .send()
            .await
            .map_err(|error| error.to_string())?;
        if response.status().is_redirection() {
            let next = response
                .headers()
                .get(reqwest::header::LOCATION)
                .ok_or("Redirect has no location.")?
                .to_str()
                .map_err(|_| "Invalid redirect location.")?;
            url = url.join(next).map_err(|_| "Invalid redirect URL.")?;
            continue;
        }
        if !response.status().is_success() {
            return Err(format!("Web page returned HTTP {}.", response.status()));
        }
        let mime = response
            .headers()
            .get(reqwest::header::CONTENT_TYPE)
            .and_then(|value| value.to_str().ok())
            .unwrap_or("")
            .to_string();
        let media_type = mime.split(';').next().unwrap_or("").trim();
        if !["text/html", "text/plain", "application/pdf", "application/octet-stream", ""].iter().any(|supported| media_type.eq_ignore_ascii_case(supported)) {
            return Err("Only HTML, plain text and PDF documents are supported.".into());
        }
        if response
            .content_length()
            .is_some_and(|length| length > MAX_PAGE_BYTES as u64)
        {
            return Err("Web page exceeds 10 MB.".into());
        }
        let mut stream = response.bytes_stream();
        let mut bytes = Vec::new();
        use futures_util::StreamExt;
        while let Some(chunk) = stream.next().await {
            let chunk = chunk.map_err(|error| error.to_string())?;
            check_page_size(bytes.len().saturating_add(chunk.len()))?;
            bytes.extend_from_slice(&chunk);
        }
        let query = query.map(str::to_owned);
        // Large HTML parsing and ranking should not block an asynchronous runtime worker.
        return tokio::task::spawn_blocking(move || process_web_page(bytes, &mime, &url, query.as_deref(), offset, limit))
            .await.map_err(|error| format!("Web page processing failed: {error}"))?;
    }
    Err("Too many redirects.".into())
}

fn html_to_markdown(html: &str, page_url: &Url) -> Result<String, String> {
    let document = Html::parse_document(html);
    let base_selector = Selector::parse("base[href]").map_err(|error| error.to_string())?;
    let base_url = document.select(&base_selector).next()
        .and_then(|element| element.value().attr("href"))
        .and_then(|href| page_url.join(href).ok())
        .filter(|url| matches!(url.scheme(), "http" | "https"))
        .unwrap_or_else(|| page_url.clone());
    let article_selector = Selector::parse("article").map_err(|error| error.to_string())?;
    let main_selector = Selector::parse("main").map_err(|error| error.to_string())?;
    let body_selector = Selector::parse("body").map_err(|error| error.to_string())?;
    let article = document.select(&article_selector)
        .filter(|element| element.text().any(|text| !text.trim().is_empty()))
        .max_by_key(|element| element.text().map(str::len).sum::<usize>());
    let main = document.select(&main_selector)
        .filter(|element| element.text().any(|text| !text.trim().is_empty()))
        .max_by_key(|element| element.text().map(str::len).sum::<usize>());
    let body = document.select(&body_selector)
        .find(|element| element.text().any(|text| !text.trim().is_empty()));
    let content = if article.as_ref().is_some_and(|article| main.as_ref().is_none_or(|main| {
        article.text().map(str::len).sum::<usize>() >= main.text().map(str::len).sum::<usize>() / 2
    })) { article } else { main.or(article).or(body) }.ok_or("Page has no readable body.")?;
    let converter = HtmlToMarkdown::builder()
        .skip_tags(vec!["script", "style", "noscript", "nav", "header", "footer", "aside", "form"])
        .add_handler(vec!["a"], move |handlers: &dyn Handlers, element: Element| {
            let content = handlers.walk_children(element.node).content;
            let Some(href) = element.attrs.iter().find(|attr| attr.name.local.as_ref() == "href") else { return Some(content.into()); };
            let Ok(target) = base_url.join(href.value.as_ref()) else { return Some(content.into()); };
            if !matches!(target.scheme(), "http" | "https") { return Some(content.into()); }
            let label = if content.trim().is_empty() { target.as_str() } else { content.trim() };
            Some(format!("[{label}](<{}>)", target.as_str()).into())
        })
        .build();
    converter.convert(&content.html()).map_err(|error| format!("Cannot convert web page to Markdown: {error}"))
}

pub(crate) async fn execute(
    name: &str,
    args: &Value,
    root: &Path,
    brave_key: &str,
    conversation: Option<&Conversation>,
) -> Result<String, String> {
    match name {
        "search_memory" | "read_memory" | "write_memory" | "delete_memory" => {
            let conversation = conversation.ok_or("Memory tools require a current conversation.")?.clone();
            let root = root.to_path_buf(); let args = args.clone(); let name = name.to_owned();
            tokio::task::spawn_blocking(move || crate::memory::tools::execute(&root,&conversation,&name,&args)).await.map_err(|error|error.to_string())?
        },
        "get_current_datetime" => Ok(current_datetime()),
        "list_files" => {
            let offset = usize_argument(args, "offset", 0, 0, 1_000_000)?;
            let limit = usize_argument(args, "limit", 200, 1, 200)?;
            let pattern = args.get("pattern").map(|value| value.as_str().ok_or("pattern must be a string.")).transpose()?;
            list_files_scoped(root, conversation, args.get("path").and_then(Value::as_str).unwrap_or(""), pattern, offset, limit)
        },
        "read_file" => {
            let start_line = usize_argument(args, "start_line", 1, 1, 1_000_000)?;
            let end_line = args.get("end_line").map(|_| usize_argument(args, "end_line", start_line, 1, 1_000_000)).transpose()?;
            let start_column = usize_argument(args, "start_column", 1, 1, MAX_PAGE_BYTES)?;
            let root = root.to_path_buf(); let conversation = conversation.cloned(); let path = argument(args, "path")?.to_owned();
            tokio::task::spawn_blocking(move || read_file_scoped(&root, conversation.as_ref(), &path, start_line, end_line, start_column))
                .await.map_err(|error| format!("File processing failed: {error}"))?
        },
        "list_skills" => {
            let offset = usize_argument(args, "offset", 0, 0, 1_000_000)?;
            let limit = usize_argument(args, "limit", 20, 1, 50)?;
            let query = args.get("query").map(|value|value.as_str().ok_or("query must be a string.")).transpose()?.unwrap_or("").to_owned();
            let root = root.to_path_buf();
            tokio::task::spawn_blocking(move || crate::skills::catalog_for_tool(&root, &query, offset, limit)).await.map_err(|error|error.to_string())?
        },
        "load_skill" => {
            let root = root.to_path_buf(); let id = argument(args, "id")?.to_owned();
            tokio::task::spawn_blocking(move || crate::skills::load_for_tool(&root, &id)).await.map_err(|error|error.to_string())?
        },
        "search_files" => {
            let offset = usize_argument(args, "offset", 0, 0, 1_000_000)?;
            let limit = usize_argument(args, "limit", 20, 1, 40)?;
            let mode = args.get("mode").map(|value|value.as_str().ok_or("mode must be a string.")).transpose()?.unwrap_or("bm25").to_owned();
            let root = root.to_path_buf(); let query = argument(args, "query")?.to_owned(); let scope = args.get("path").and_then(Value::as_str).unwrap_or("").to_owned();
            tokio::task::spawn_blocking(move || search_files_mode(&root, &query, &scope, offset, limit, &mode))
                .await.map_err(|error|format!("File search failed: {error}"))?
        },
        "search_conversations" => {
            let offset = usize_argument(args, "offset", 0, 0, 1_000_000)?;
            let limit = usize_argument(args, "limit", 10, 1, 20)?;
            crate::conversations::search_for_tool(root, argument(args, "query")?, offset, limit)
        },
        "write_file" => write_file(root, argument(args, "path")?, argument(args, "content")?),
        "delete_file" => delete_file(root, argument(args, "path")?),
        "web_search" => web_search(argument(args, "query")?, brave_key).await,
        "read_web_page" => {
            let offset = usize_argument(args, "offset", 0, 0, MAX_PAGE_BYTES)?;
            let limit = usize_argument(args, "limit", MAX_WEB_PAGE_CHARS, 1, MAX_WEB_PAGE_CHARS)?;
            let query = match args.get("query") {
                Some(Value::String(query)) => Some(query.as_str()),
                Some(_) => return Err("query must be a string.".into()),
                None => None,
            };
            if query.is_some_and(|query| query.chars().count() > 600 || offset != 0 && !query.trim().is_empty()) {return Err("Use a query of at most 600 characters without a nonzero offset.".into());}
            read_web_page(argument(args, "url")?, offset, limit, query).await
        },
        _ => Err("Unknown tool.".into()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn workspace_context_preserves_edits_and_recreates_missing_file() {
        let root = tempfile::tempdir().unwrap();
        let path = root.path().join(".chatmark/chatmark.md");
        assert_eq!(workspace_context(root.path()).unwrap(), DEFAULT_WORKSPACE_CONTEXT);
        assert_eq!(fs::read_to_string(&path).unwrap(), DEFAULT_WORKSPACE_CONTEXT);
        fs::write(&path, "Custom workspace guidance").unwrap();
        assert_eq!(workspace_context(root.path()).unwrap(), "Custom workspace guidance");
        fs::remove_file(&path).unwrap();
        assert_eq!(workspace_context(root.path()).unwrap(), DEFAULT_WORKSPACE_CONTEXT);
    }
    #[test]
    fn current_datetime_is_offered_with_either_tool_toggle() {
        assert!(definitions(false, false, false).is_empty());
        assert_eq!(definitions(true, false, true).len(), 15);
        assert_eq!(definitions(false, true, false).len(), 2);
        assert_eq!(definitions(false, true, true).len(), 3);
        assert_eq!(definitions(true, true, true).len(), 17);
        assert!(definitions(true, false, false).iter().any(|tool| tool.name.as_str() == "run_python"));
        assert!(!definitions(false, true, true).iter().any(|tool| tool.name.as_str() == "run_python"));
        for name in ["list_skills", "load_skill", "search_memory", "read_memory", "write_memory", "delete_memory"] {
            assert!(definitions(true, false, false).iter().any(|tool| tool.name.as_str() == name));
            assert!(!definitions(false, true, true).iter().any(|tool| tool.name.as_str() == name));
        }
        assert!(!definitions(false, true, false).iter().any(|tool| tool.name.as_str() == "web_search"));
        assert!(definitions(false, true, true).iter().any(|tool| tool.name.as_str() == "web_search"));
        for (files, web) in [(true, false), (false, true), (true, true)] {
            assert_eq!(definitions(files, web, false).iter().filter(|tool| tool.name.as_str() == "get_current_datetime").count(), 1);
        }
        let root = Path::new(".");
        for (files_enabled, web_enabled, brave_key) in [
            (false, false, ""), (true, false, ""), (false, true, ""),
            (false, true, "key"), (true, true, "key"),
        ] {
            let access = ToolAccess { root, brave_key, files_enabled, web_enabled };
            let offered = access.definitions();
            for name in ["get_current_datetime", "run_python", "list_files", "read_file", "search_files", "search_conversations", "write_file", "delete_file", "read_web_page", "web_search"] {
                assert_eq!(offered.iter().any(|tool| tool.name.as_str() == name), access.allows(name), "{name}");
            }
            assert!(!access.allows("unknown_tool"));
        }
    }
    #[tokio::test]
    async fn current_datetime_uses_the_computers_clock_and_local_offset() {
        let before = Utc::now();
        let result: Value = serde_json::from_str(&execute("get_current_datetime", &json!({}), Path::new("."), "", None).await.unwrap()).unwrap();
        let after = Utc::now();
        let local = DateTime::parse_from_rfc3339(result["local_datetime"].as_str().unwrap()).unwrap();
        let utc = DateTime::parse_from_rfc3339(result["utc_datetime"].as_str().unwrap()).unwrap();
        assert!(utc >= before && utc <= after);
        assert_eq!(local.timestamp(), utc.timestamp());
        assert_eq!(result["local_date"], local.format("%Y-%m-%d").to_string());
        assert_eq!(result["local_time"], local.format("%H:%M:%S").to_string());
        assert_eq!(result["utc_offset"], local.format("%:z").to_string());
    }
    #[test]
    fn file_tools_stay_in_workspace() {
        let root = tempfile::tempdir().unwrap();
        fs::write(root.path().join("note.md"), "one\ntwo").unwrap();
        fs::create_dir(root.path().join("Folder")).unwrap();
        fs::write(root.path().join("Folder/nested.md"), "nested").unwrap();
        fs::create_dir(root.path().join(".chatmark")).unwrap();
        assert!(list_files(root.path(), "", None, 0, 200).unwrap().contains("note.md"));
        assert!(list_files(root.path(), "", None, 0, 200).unwrap().contains("Folder/nested.md"));
        assert!(list_files(root.path(), "Folder", None, 0, 200).unwrap().contains("Folder/nested.md"));
        assert!(!list_files(root.path(), "", None, 0, 200).unwrap().contains(".chatmark"));
        let read: Value = serde_json::from_str(&read_file(root.path(), "note.md", 1, None, 1).unwrap()).unwrap();
        assert_eq!(read["lines"][0]["text"], "one");
        assert_eq!(read["lines"][1]["text"], "two");
        assert!(read_file(root.path(), "../note.md", 1, None, 1).is_err());
        assert!(read_file(root.path(), ".chatmark/secret", 1, None, 1).is_err());
        let search: Value = serde_json::from_str(&search_files(root.path(), "two", "", 0, 20).unwrap()).unwrap();
        assert_eq!(search["matches"][0]["path"], "note.md");
        assert_eq!(search["matches"][0]["line"], 2);
    }
    #[tokio::test]
    async fn discovers_loads_and_lists_installed_skill_resources_without_opening_other_internal_files() {
        let root = tempfile::tempdir().unwrap(); let base = root.path().join(".chatmark/skills/architect");
        fs::create_dir_all(base.join("references")).unwrap();
        fs::write(base.join("SKILL.md"), "---\nname: Web Architect\ndescription: Design web apps\n---\nRead references/design.md.").unwrap();
        fs::write(base.join("references/design.md"), "Architecture reference").unwrap();
        let catalog: Value = serde_json::from_str(&execute("list_skills", &json!({}), root.path(), "", None).await.unwrap()).unwrap();
        assert_eq!(catalog["skills"][0]["id"], "architect"); assert_eq!(catalog["skills"][0]["name"], "Web Architect");
        let loaded: Value = serde_json::from_str(&execute("load_skill", &json!({"id":"architect"}), root.path(), "", None).await.unwrap()).unwrap();
        assert!(loaded["instructions"].as_str().unwrap().contains("references/design.md"));
        let listing = list_files(root.path(), ".chatmark/skills/architect", None, 0, 20).unwrap();
        assert!(listing.contains(".chatmark/skills/architect/references/design.md"));
        assert!(read_file(root.path(), ".chatmark/skills/architect/references/design.md", 1, None, 1).unwrap().contains("Architecture reference"));
        assert!(read_file(root.path(), ".chatmark/skills/config.json", 1, None, 1).is_err());
        assert!(write_file(root.path(), ".chatmark/skills/architect/SKILL.md", "Overwrite").is_err());
        let search: Value = serde_json::from_str(&search_files(root.path(), "Architecture reference", "", 0, 20).unwrap()).unwrap();
        assert_eq!(search["total_matches"], 0);
    }
    #[test]
    fn absent_attachment_folders_are_empty_only_for_authorized_conversations() {
        let root = tempfile::tempdir().unwrap();
        let chat: Conversation = serde_json::from_value(json!({"chatmark_version":1,"id":"current","title":"Current","created_at":"2026-10-28T00:00:00Z","updated_at":"2026-10-28T00:00:00Z"})).unwrap();
        let result: Value = serde_json::from_str(&list_files_scoped(root.path(), Some(&chat), ".chatmark/assets/current", None, 0, 20).unwrap()).unwrap();
        assert_eq!(result["entries"], json!([]));
        assert_eq!(result["total_matches"], 0);
        assert!(result["message"].as_str().unwrap().contains("no copied attachments"));
        assert!(list_files_scoped(root.path(), Some(&chat), ".chatmark/assets/other", None, 0, 20).is_err());
        assert!(list_files_scoped(root.path(), Some(&chat), ".chatmark/assets/current/missing", None, 0, 20).is_err());
        assert!(list_files_scoped(root.path(), Some(&chat), ".chatmark/assets/current/../other", None, 0, 20).is_err());
    }

    #[test]
    fn read_file_can_open_the_current_chats_copied_files_folder_only() {
        let root = tempfile::tempdir().unwrap();
        let assets = root.path().join(".chatmark/assets/current");
        fs::create_dir_all(&assets).unwrap();
        fs::write(assets.join("requirements.md"), "Project requirements").unwrap();
        fs::write(assets.join("private.md"), "Private file").unwrap();
        fs::create_dir_all(root.path().join(".chatmark/assets/other")).unwrap();
        fs::write(root.path().join(".chatmark/assets/other/private.md"), "Other chat").unwrap();
        fs::write(root.path().join(".chatmark/chatmark.md"), "Internal guidance").unwrap();
        let chat: Conversation = serde_json::from_value(json!({
            "chatmark_version":1,"id":"current","title":"Current chat",
            "created_at":"2026-10-01T09:00:00Z","updated_at":"2026-10-01T09:00:00Z",
            "messages":[{"id":"request","role":"user","content":"Read this file","created_at":"2026-10-01T09:00:00Z",
                "attachments":[{"id":"file","name":"requirements.md","kind":"file","path":".chatmark/assets/current/requirements.md","copied":true}]}]
        })).unwrap();
        let path = ".chatmark/assets/current/requirements.md";
        let result: Value = serde_json::from_str(&read_file_scoped(root.path(), Some(&chat), path, 1, None, 1).unwrap()).unwrap();
        assert_eq!(result["lines"][0]["text"], "Project requirements");
        let listing = list_files_scoped(root.path(), Some(&chat), ".chatmark/assets/current", None, 0, 20).unwrap();
        assert!(listing.contains("private.md"));
        assert!(read_file_scoped(root.path(), Some(&chat), ".chatmark/assets/current/private.md", 1, None, 1).unwrap().contains("Private file"));
        assert!(read_file_scoped(root.path(), Some(&chat), ".chatmark/assets/other/private.md", 1, None, 1).is_err());
        assert!(list_files_scoped(root.path(), Some(&chat), ".chatmark/assets/other", None, 0, 20).is_err());
        assert!(read_file_scoped(root.path(), Some(&chat), ".chatmark/chatmark.md", 1, None, 1).is_err());
        assert!(read_file_scoped(root.path(), Some(&chat), ".chatmark/assets/current/../other/private.md", 1, None, 1).is_err());
        assert!(read_file_scoped(root.path(), None, path, 1, None, 1).is_err());
        let mut deleted_message_chat = chat;
        deleted_message_chat.messages[0].state = MessageState::Deleted;
        assert!(read_file_scoped(root.path(), Some(&deleted_message_chat), path, 1, None, 1)
            .unwrap().contains("Project requirements"));
    }
    #[test]
    fn reads_pdf_attachments_with_existing_access_controls_and_line_pagination() {
        let root = tempfile::tempdir().unwrap();
        fs::create_dir_all(root.path().join(".chatmark/assets/current")).unwrap();
        fs::create_dir_all(root.path().join(".chatmark/assets/other")).unwrap();
        let path = ".chatmark/assets/current/report.pdf";
        let bytes = web_pdf::fixture(&["First page evidence", "Second page evidence"]);
        fs::write(root.path().join(path), &bytes).unwrap();
        fs::write(root.path().join(".chatmark/assets/other/report.pdf"), &bytes).unwrap();
        let chat: Conversation = serde_json::from_value(json!({"chatmark_version":1,"id":"current","title":"PDF attachment","created_at":"2026-10-12T09:00:00Z","updated_at":"2026-10-12T09:00:00Z"})).unwrap();
        let first: Value = serde_json::from_str(&read_file_scoped(root.path(), Some(&chat), path, 1, Some(3), 1).unwrap()).unwrap();
        assert_eq!(first["format"], "pdf"); assert_eq!(first["page_count"], 2);
        assert_eq!(first["lines"][0]["text"], "## Page 1");
        let next = first["next_line"].as_u64().unwrap() as usize;
        assert!(read_file_scoped(root.path(), Some(&chat), path, next, None, 1).unwrap().contains("Second page evidence"));
        assert!(read_file_scoped(root.path(), None, path, 1, None, 1).is_err());
        assert!(read_file_scoped(root.path(), Some(&chat), ".chatmark/assets/other/report.pdf", 1, None, 1).is_err());
        let mut encrypted = chat.clone(); encrypted.meta.encrypted = true;
        assert!(read_file_scoped(root.path(), Some(&encrypted), path, 1, None, 1).is_err());
        fs::write(root.path().join("report.data"), &bytes).unwrap();
        assert!(read_file(root.path(), "report.data", 1, None, 1).unwrap().contains("Second page evidence"));
    }
    #[test]
    fn local_pdf_reads_allow_larger_sources_and_keep_text_limits() {
        let root = tempfile::tempdir().unwrap();
        let mut document = lopdf::Document::load_mem(&web_pdf::fixture(&["Evidence beyond the text file size limit"])).unwrap();
        document.add_object(lopdf::Object::string_literal(vec![b'x'; MAX_FILE_BYTES as usize + 100]));
        let mut bytes = vec![]; document.save_to(&mut bytes).unwrap();
        fs::write(root.path().join("large.PDF"), bytes).unwrap();
        assert!(read_file(root.path(), "large.PDF", 1, None, 1).unwrap().contains("Evidence"));
        fs::write(root.path().join("large.txt"), vec![b'a'; MAX_FILE_BYTES as usize + 1]).unwrap();
        assert!(read_file(root.path(), "large.txt", 1, None, 1).is_err());
        fs::write(root.path().join("broken.pdf"), b"not a PDF").unwrap();
        assert!(read_file(root.path(), "broken.pdf", 1, None, 1).is_err());
        fs::write(root.path().join("scan.pdf"), web_pdf::fixture(&[""])).unwrap();
        assert!(read_file(root.path(), "scan.pdf", 1, None, 1).unwrap_err().contains("OCR"));
    }
    #[test]
    fn linked_chat_allows_its_copied_files_and_archived_conversation_only() {
        let root = tempfile::tempdir().unwrap();
        let archive = root.path().join(".chatmark/archive");
        let assets = root.path().join(".chatmark/assets/source");
        fs::create_dir_all(&archive).unwrap();
        fs::create_dir_all(&assets).unwrap();
        fs::write(assets.join("design.md"), "Linked design").unwrap();
        let source: Conversation = serde_json::from_value(json!({
            "chatmark_version":1,"id":"source","title":"Source chat","archived":true,
            "created_at":"2026-10-01T09:00:00Z","updated_at":"2026-10-01T09:00:00Z",
            "messages":[{"id":"source-message","role":"user","content":"See design","created_at":"2026-10-01T09:00:00Z",
                "attachments":[{"id":"design","name":"design.md","kind":"file","path":".chatmark/assets/source/design.md","copied":true}]}]
        })).unwrap();
        fs::write(archive.join("source.md"), crate::conversation_format::render(&source).unwrap()).unwrap();
        let current: Conversation = serde_json::from_value(json!({
            "chatmark_version":1,"id":"current","title":"Current chat",
            "created_at":"2026-10-01T09:00:00Z","updated_at":"2026-10-01T09:00:00Z",
            "messages":[{"id":"request","role":"user","content":"Review this chat","created_at":"2026-10-01T09:00:00Z",
                "attachments":[{"id":"link","name":"Source chat","kind":"conversation","path":"source","copied":false}]}]
        })).unwrap();
        let attachment = read_file_scoped(root.path(), Some(&current), ".chatmark/assets/source/design.md", 1, None, 1).unwrap();
        assert!(attachment.contains("Linked design"));
        assert!(list_files_scoped(root.path(), Some(&current), ".chatmark/assets/source", None, 0, 20).unwrap().contains("design.md"));
        let conversation = read_file_scoped(root.path(), Some(&current), ".chatmark/archive/source.md", 1, None, 1).unwrap();
        assert!(conversation.contains("Source chat"));
        let mut unlinked = current;
        unlinked.messages[0].attachments.clear();
        assert!(read_file_scoped(root.path(), Some(&unlinked), ".chatmark/assets/source/design.md", 1, None, 1).is_err());
        assert!(read_file_scoped(root.path(), Some(&unlinked), ".chatmark/archive/source.md", 1, None, 1).is_err());
    }
    #[cfg(unix)]
    #[test]
    fn attached_symlink_cannot_be_read_through_internal_path() {
        let root = tempfile::tempdir().unwrap();
        let outside = tempfile::tempdir().unwrap();
        fs::write(outside.path().join("private.md"), "Outside workspace").unwrap();
        let assets = root.path().join(".chatmark/assets/current");
        fs::create_dir_all(&assets).unwrap();
        std::os::unix::fs::symlink(outside.path().join("private.md"), assets.join("linked.md")).unwrap();
        let chat: Conversation = serde_json::from_value(json!({
            "chatmark_version":1,"id":"current","title":"Current chat",
            "created_at":"2026-10-01T09:00:00Z","updated_at":"2026-10-01T09:00:00Z",
            "messages":[{"id":"request","role":"user","content":"Read this file","created_at":"2026-10-01T09:00:00Z",
                "attachments":[{"id":"file","name":"linked.md","kind":"file","path":".chatmark/assets/current/linked.md","copied":true}]}]
        })).unwrap();
        assert!(read_file_scoped(root.path(), Some(&chat), ".chatmark/assets/current/linked.md", 1, None, 1).is_err());
    }
    #[test]
    fn output_tools_create_nested_files_overwrite_and_delete_only_inside_outputs() {
        let root = tempfile::tempdir().unwrap();
        fs::write(root.path().join("conversation.md"), "conversation").unwrap();
        let empty_listing: Value = serde_json::from_str(&list_files(root.path(), "outputs", None, 0, 20).unwrap()).unwrap();
        assert_eq!(empty_listing["total_matches"], 0);
        let empty_search: Value = serde_json::from_str(&search_files(root.path(), "missing", "outputs", 0, 20).unwrap()).unwrap();
        assert_eq!(empty_search["total_matches"], 0);
        assert!(!root.path().join(".chatmark/outputs").exists());
        let first: Value = serde_json::from_str(&write_file(root.path(), "outputs/research/article.md", "First draft").unwrap()).unwrap();
        assert_eq!(first["overwritten"], false);
        assert_eq!(first["bytes_written"], 11);
        assert_eq!(fs::read_to_string(root.path().join(".chatmark/outputs/research/article.md")).unwrap(), "First draft");
        let second: Value = serde_json::from_str(&write_file(root.path(), "outputs/research/article.md", "Revised article").unwrap()).unwrap();
        assert_eq!(second["overwritten"], true);
        let listing: Value = serde_json::from_str(&list_files(root.path(), "outputs", Some("*.md"), 0, 20).unwrap()).unwrap();
        assert_eq!(listing["total_matches"], 1);
        assert_eq!(listing["entries"][0]["path"], "outputs/research/article.md");
        let found: Value = serde_json::from_str(&search_files(root.path(), "Revised", "outputs", 0, 20).unwrap()).unwrap();
        assert_eq!(found["matches"][0]["path"], "outputs/research/article.md");
        let read: Value = serde_json::from_str(&read_file(root.path(), "outputs/research/article.md", 1, None, 1).unwrap()).unwrap();
        assert_eq!(read["lines"][0]["text"], "Revised article");
        let relative: Value = serde_json::from_str(&write_file(root.path(), "value-investor/SKILL.md", "Skill instructions").unwrap()).unwrap();
        assert_eq!(relative["path"], "outputs/value-investor/SKILL.md");
        assert_eq!(fs::read_to_string(root.path().join(".chatmark/outputs/value-investor/SKILL.md")).unwrap(), "Skill instructions");
        write_file(root.path(), "conversation.md", "Generated output").unwrap();
        assert_eq!(fs::read_to_string(root.path().join("conversation.md")).unwrap(), "conversation");
        assert!(write_file(root.path(), "outputs/../conversation.md", "changed").is_err());
        assert!(write_file(root.path(), ".chatmark/chatmark.md", "changed").is_err());
        assert!(write_file(root.path(), "outputs/.hidden.md", "changed").is_err());
        assert_eq!(serde_json::from_str::<Value>(&delete_file(root.path(), "conversation.md").unwrap()).unwrap()["path"], "outputs/conversation.md");
        assert_eq!(fs::read_to_string(root.path().join("conversation.md")).unwrap(), "conversation");
        assert!(write_file(root.path(), "../conversation.md", "changed").is_err());
        assert!(write_file(root.path(), "/tmp/conversation.md", "changed").is_err());
        assert!(write_file(root.path(), "", "changed").is_err());
        assert!(delete_file(root.path(), "outputs/research").is_err());
        assert_eq!(fs::read_to_string(root.path().join("conversation.md")).unwrap(), "conversation");
        let deleted: Value = serde_json::from_str(&delete_file(root.path(), "outputs/research/article.md").unwrap()).unwrap();
        assert_eq!(deleted["deleted"], true);
        assert!(!root.path().join(".chatmark/outputs/research/article.md").exists());
    }
    #[cfg(unix)]
    #[test]
    fn output_tools_reject_symlinked_folders_and_files() {
        let root = tempfile::tempdir().unwrap();
        let outside = tempfile::tempdir().unwrap();
        write_file(root.path(), "outputs/safe.md", "safe").unwrap();
        fs::write(outside.path().join("outside.md"), "outside").unwrap();
        std::os::unix::fs::symlink(outside.path(), root.path().join(".chatmark/outputs/escape")).unwrap();
        std::os::unix::fs::symlink(outside.path().join("outside.md"), root.path().join(".chatmark/outputs/link.md")).unwrap();
        assert!(write_file(root.path(), "outputs/escape/new.md", "bad").is_err());
        assert!(write_file(root.path(), "outputs/link.md", "bad").is_err());
        assert!(delete_file(root.path(), "outputs/link.md").is_err());
        assert!(read_file(root.path(), "outputs/link.md", 1, None, 1).is_err());
        assert_eq!(fs::read_to_string(outside.path().join("outside.md")).unwrap(), "outside");
    }
    #[test]
    fn search_files_pages_all_matching_lines_after_the_old_limits() {
        let root = tempfile::tempdir().unwrap();
        fs::create_dir(root.path().join("Folder")).unwrap();
        for index in 0..210 {
            fs::write(root.path().join("Folder").join(format!("note-{index:03}.md")), "needle\nneedle\n").unwrap();
        }
        let first: Value = serde_json::from_str(&search_files(root.path(), "needle", "Folder", 0, 40).unwrap()).unwrap();
        assert_eq!(first["total_matches"], 420);
        assert_eq!(first["returned"], 40);
        assert_eq!(first["next_offset"], 40);
        assert_eq!(first["matches"][0]["path"], "Folder/note-000.md");
        assert_eq!(first["matches"][0]["line"], 1);
        let last: Value = serde_json::from_str(&search_files(root.path(), "needle", "Folder", 419, 40).unwrap()).unwrap();
        assert_eq!(last["total_matches"], 420);
        assert_eq!(last["returned"], 1);
        assert!(last["next_offset"].is_null());
        assert_eq!(last["matches"][0]["path"], "Folder/note-209.md");
        assert_eq!(last["matches"][0]["line"], 2);
        let file: Value = serde_json::from_str(&search_files(root.path(), "needle", "Folder/note-005.md", 0, 20).unwrap()).unwrap();
        assert_eq!(file["total_matches"], 2);
    }
    #[test]
    fn read_file_resumes_line_ranges_and_oversized_lines() {
        let root = tempfile::tempdir().unwrap();
        fs::write(root.path().join("long.md"), format!("first\n{}\nlast\n", "x".repeat(MAX_READ_CHARS + 5))).unwrap();
        let first: Value = serde_json::from_str(&read_file(root.path(), "long.md", 1, Some(2), 1).unwrap()).unwrap();
        assert_eq!(first["total_lines"], 3);
        assert_eq!(first["lines"][0]["text"], "first");
        assert_eq!(first["next_line"], 2);
        let column = first["next_column"].as_u64().unwrap() as usize;
        assert!(column > 1);
        let second: Value = serde_json::from_str(&read_file(root.path(), "long.md", 2, Some(3), column).unwrap()).unwrap();
        assert_eq!(second["lines"][0]["text"], "x".repeat(MAX_READ_CHARS + 5 - (column - 1)));
        assert_eq!(second["lines"][1]["text"], "last");
        assert!(second["next_line"].is_null());
        assert!(read_file(root.path(), "long.md", 1, Some(101), 1).is_err());
    }
    #[test]
    fn search_file_snippet_contains_a_late_match() {
        let root = tempfile::tempdir().unwrap();
        fs::write(root.path().join("late.md"), format!("{}needle near the end", "x".repeat(400))).unwrap();
        let result: Value = serde_json::from_str(&search_files(root.path(), "needle", "", 0, 20).unwrap()).unwrap();
        assert_eq!(result["total_matches"], 1);
        assert!(result["matches"][0]["snippet"].as_str().unwrap().contains("needle"));
    }
    #[test]
    fn raw_file_tools_do_not_expose_encrypted_conversation_metadata() {
        let root = tempfile::tempdir().unwrap();
        let markdown = "---\nchatmark_version: 1\nid: encrypted-chat\ntitle: Public title\ncreated_at: 2026-10-01T09:00:00Z\nupdated_at: 2026-10-01T09:00:00Z\nencrypted: true\ntags:\n  - private-keyword\n---\nciphertext";
        fs::write(root.path().join("encrypted.md"), markdown).unwrap();
        assert!(read_file(root.path(), "encrypted.md", 1, None, 1).is_err());
        let result: Value = serde_json::from_str(&search_files(root.path(), "private-keyword", "", 0, 20).unwrap()).unwrap();
        assert_eq!(result["total_matches"], 0);
        assert_eq!(result["skipped_encrypted_files"], 1);
        assert_eq!(result["complete"], false);
    }
    #[test]
    fn file_listing_keeps_path_order_and_exposes_size_and_timestamps() {
        let root = tempfile::tempdir().unwrap();
        fs::write(root.path().join("a-small.md"), "one").unwrap();
        fs::create_dir(root.path().join("middle-folder")).unwrap();
        fs::write(root.path().join("z-large.md"), "longer text").unwrap();
        let listing: Value = serde_json::from_str(&list_files(root.path(), "", None, 0, 200).unwrap()).unwrap();
        assert_eq!(listing["total_matches"], 3);
        assert!(listing["next_offset"].is_null());
        let entries = listing["entries"].as_array().unwrap();
        assert_eq!(entries[0]["path"], "a-small.md");
        assert_eq!(entries[0]["type"], "file");
        assert_eq!(entries[0]["size_bytes"], 3);
        assert_eq!(entries[1]["path"], "middle-folder/");
        assert_eq!(entries[1]["type"], "folder");
        assert_eq!(entries[2]["path"], "z-large.md");
        assert_eq!(entries[2]["size_bytes"], 11);
        for entry in entries {
            for field in ["created_at", "modified_at"] {
                let timestamp = entry[field].as_str().unwrap();
                assert!(timestamp == "-" || DateTime::parse_from_str(timestamp, "%Y-%m-%d %H:%M:%S %:z").is_ok());
            }
        }
    }
    #[test]
    fn file_listing_filters_paths_before_pagination() {
        let root = tempfile::tempdir().unwrap();
        fs::create_dir(root.path().join("Folder")).unwrap();
        fs::create_dir(root.path().join("Folder/Deep")).unwrap();
        fs::write(root.path().join("ROOT.MD"), "root").unwrap();
        fs::write(root.path().join("Folder/Deep/nested.md"), "nested").unwrap();
        fs::write(root.path().join("Folder/skip.txt"), "skip").unwrap();
        for index in 0..205 {
            fs::write(root.path().join("Folder").join(format!("note-{index:03}.md")), "note").unwrap();
        }
        let first: Value = serde_json::from_str(&list_files(root.path(), "", Some("*.md"), 0, 200).unwrap()).unwrap();
        assert_eq!(first["total_matches"], 207);
        assert!(first["returned"].as_u64().unwrap() <= 200);
        assert_eq!(first["next_offset"], first["returned"]);
        let last: Value = serde_json::from_str(&list_files(root.path(), "", Some("*.md"), 206, 200).unwrap()).unwrap();
        assert_eq!(last["total_matches"], 207);
        assert!(last["next_offset"].is_null());
        assert!(last["entries"].as_array().unwrap().iter().any(|entry| entry["path"] == "ROOT.MD"));
        let direct: Value = serde_json::from_str(&list_files(root.path(), "", Some("Folder/*.md"), 0, 200).unwrap()).unwrap();
        assert_eq!(direct["total_matches"], 205);
        let recursive: Value = serde_json::from_str(&list_files(root.path(), "", Some("Folder/**/*.md"), 0, 200).unwrap()).unwrap();
        assert_eq!(recursive["total_matches"], 206);
        let scoped: Value = serde_json::from_str(&list_files(root.path(), "Folder", Some("**/*.md"), 0, 200).unwrap()).unwrap();
        assert_eq!(scoped["total_matches"], 206);
        assert!(list_files(root.path(), "", Some("/*.md"), 0, 200).is_err());
    }
    #[cfg(unix)]
    #[test]
    fn symlinks_cannot_escape_file_tools() {
        let root = tempfile::tempdir().unwrap();
        let outside = tempfile::tempdir().unwrap();
        fs::create_dir(root.path().join(".chatmark")).unwrap();
        fs::write(root.path().join(".chatmark/secret.txt"), "internal").unwrap();
        fs::write(outside.path().join("secret.txt"), "private").unwrap();
        std::os::unix::fs::symlink(outside.path(), root.path().join("outside")).unwrap();
        std::os::unix::fs::symlink(root.path().join(".chatmark"), root.path().join("inside"))
            .unwrap();
        assert!(read_file(root.path(), "outside/secret.txt", 1, None, 1).is_err());
        assert!(read_file(root.path(), "inside/secret.txt", 1, None, 1).is_err());
        assert!(!list_files(root.path(), "", None, 0, 200).unwrap().contains("outside"));
        assert!(!list_files(root.path(), "", None, 0, 200).unwrap().contains("inside"));
        assert_eq!(serde_json::from_str::<Value>(&search_files(root.path(), "private", "", 0, 20).unwrap()).unwrap()["total_matches"], 0);
    }
    #[tokio::test]
    async fn file_search_defaults_to_bm25_and_keeps_explicit_literal_search() {
        let root = tempfile::tempdir().unwrap();
        fs::write(root.path().join("specific.md"), "LLM architecture uses long-term memory.\nRelevant evidence.").unwrap();
        for index in 0..10 { fs::write(root.path().join(format!("common-{index}.md")), "Operating system memory allocation.").unwrap(); }
        let result: Value = serde_json::from_str(&execute("search_files", &json!({"query":"memory llm"}), root.path(), "", None).await.unwrap()).unwrap();
        assert_eq!(result["mode"], "bm25"); assert_eq!(result["matches"][0]["path"], "specific.md");
        assert!(result["matches"][0]["score"].as_f64().unwrap() > 0.0);
        let literal: Value = serde_json::from_str(&search_files_mode(root.path(), "memory llm", "", 0, 20, "literal").unwrap()).unwrap();
        assert_eq!(literal["total_matches"], 0);
        let exact: Value = serde_json::from_str(&search_files_mode(root.path(), "LONG-TERM MEMORY", "", 0, 20, "literal").unwrap()).unwrap();
        assert_eq!(exact["total_matches"], 1);
        assert!(search_files_mode(root.path(), "memory", "", 0, 20, "unknown").is_err());
        assert!(search_files_mode(root.path(), "!!!", "", 0, 20, "bm25").is_err());
    }
    #[test]
    fn bm25_file_search_pages_stably_and_returns_readable_long_line_ranges() {
        let root = tempfile::tempdir().unwrap();
        let text = format!("{} rareword evidence", "background ".repeat(1600));
        fs::write(root.path().join("long.md"), &text).unwrap();
        for index in 0..4 {fs::write(root.path().join(format!("short-{index}.md")), "Rareword evidence").unwrap();}
        let first: Value = serde_json::from_str(&search_files_mode(root.path(), "RAREWORD", "", 0, 2, "bm25").unwrap()).unwrap();
        assert_eq!(first["total_matches"], 5); assert_eq!(first["total_matched_files"], 5);
        assert_eq!(first["next_offset"], 2);
        let second: Value = serde_json::from_str(&search_files_mode(root.path(), "rareword", "", 2, 2, "bm25").unwrap()).unwrap();
        assert_ne!(first["matches"][0]["path"], second["matches"][0]["path"]);
        let result: Value = serde_json::from_str(&search_files_mode(root.path(), "rareword", "long.md", 0, 20, "bm25").unwrap()).unwrap();
        let hit = &result["matches"][0];
        assert!(hit["start_column"].as_u64().unwrap() > 1);
        let read = read_file(root.path(), hit["path"].as_str().unwrap(), hit["start_line"].as_u64().unwrap() as usize, Some(hit["end_line"].as_u64().unwrap() as usize), hit["start_column"].as_u64().unwrap() as usize).unwrap();
        assert!(read.contains("rareword evidence"));
        assert!(first.to_string().chars().count() <= MAX_RESULT_CHARS);
    }
    #[test]
    fn bm25_file_search_handles_pdf_and_unicode_without_exposing_internal_or_encrypted_text() {
        let root = tempfile::tempdir().unwrap();
        fs::write(root.path().join("report.pdf"), web_pdf::fixture(&["Robotics memory evidence"])).unwrap();
        fs::write(root.path().join("unicode.md"), "\u{41f}\u{410}\u{41c}\u{42f}\u{422}\u{42c} agents").unwrap();
        fs::write(root.path().join("encrypted.md"), "---\nchatmark_version: 1\nid: secret\ntitle: Protected\ncreated_at: '2026-10-12T09:00:00Z'\nupdated_at: '2026-10-12T09:00:00Z'\nencrypted: true\n---\nRobotics secret evidence").unwrap();
        fs::create_dir_all(root.path().join(".chatmark/assets/current")).unwrap();
        fs::write(root.path().join(".chatmark/assets/current/private.md"), "Robotics secret attachment").unwrap();
        let result: Value = serde_json::from_str(&search_files_mode(root.path(), "robotics", "", 0, 20, "bm25").unwrap()).unwrap();
        assert_eq!(result["total_matched_files"], 1); assert_eq!(result["matches"][0]["format"], "pdf");
        assert_eq!(result["skipped_encrypted_files"], 1); assert_eq!(result["complete"], false);
        let unicode: Value = serde_json::from_str(&search_files_mode(root.path(), "\u{43f}\u{430}\u{43c}\u{44f}\u{442}\u{44c} agents", "unicode.md", 0, 20, "bm25").unwrap()).unwrap();
        assert_eq!(unicode["total_matches"], 1);
        assert!(search_files_mode(root.path(), "secret", ".chatmark/assets/current", 0, 20, "bm25").is_err());
    }
    #[test]
    fn pdf_web_documents_support_metadata_offsets_and_binary_headers() {
        let url = Url::parse("https://example.com/report").unwrap();
        let bytes = web_pdf::fixture(&["First report", "Second report"]);
        for mime in ["application/pdf", "application/octet-stream", ""] {
            let raw = process_web_page(bytes.clone(), mime, &url, None, 0, 25).unwrap();
            let first: Value = serde_json::from_str(&raw).unwrap();
            assert_eq!(first["format"], "pdf"); assert_eq!(first["page_count"], 2);
            assert!(first["content"].as_str().unwrap().starts_with("## Page 1"));
            assert!(first["next_offset"].is_number());
            let offset = first["next_offset"].as_u64().unwrap() as usize;
            let next: Value = serde_json::from_str(&process_web_page(bytes.clone(), mime, &url, None, offset, 32000).unwrap()).unwrap();
            assert_eq!(next["offset"], offset); assert!(next["next_offset"].is_null());
            assert!(next["content"].as_str().unwrap().contains("Second report"));
            assert!(raw.chars().count() <= MAX_WEB_RESULT_CHARS);
        }
        assert!(process_web_page(b"not a PDF".to_vec(), "application/octet-stream", &url, None, 0, 100).is_err());
        assert!(process_web_page(b"broken PDF".to_vec(), "application/pdf", &url, None, 0, 100).is_err());
    }
    #[test]
    fn pdf_web_documents_use_bm25_for_relevant_pages_and_preserve_output_limits() {
        let url = Url::parse("https://example.com/report.pdf").unwrap();
        let filler = "General financial background. ".repeat(150);
        let target = format!("Rare robotics evidence. {}", "Important measurement. ".repeat(150));
        let bytes = web_pdf::fixture(&[&filler, &target]);
        let raw = process_web_page(bytes.clone(), "application/pdf", &url, Some("robotics"), 0, 800).unwrap();
        let result: Value = serde_json::from_str(&raw).unwrap();
        assert_eq!(result["retrieval"], "bm25"); assert_eq!(result["selection_only"], true);
        assert_eq!(result["page_count"], 2);
        assert!(result["content"].as_str().unwrap().contains("robotics"));
        assert!(result["returned_chars"].as_u64().unwrap() <= 800);
        assert!(raw.chars().count() <= MAX_WEB_RESULT_CHARS);
        assert!(process_web_page(bytes, "application/pdf", &url, Some("robotics"), 1, 800).is_err());
        assert!(process_web_page(vec![0; MAX_PAGE_BYTES + 1], "application/pdf", &url, None, 0, 100).is_err());
    }
    #[test]
    fn windows_1252_html_is_decoded_before_markdown_conversion() {
        let url = Url::parse("https://example.com/letters/index.html").unwrap();
        let html = b"<html><head><meta http-equiv=Content-Type content=\"text/html; charset=windows-1252\"></head><body><main><h1>Shareholder Letters</h1><p>Shareholders\x92 letters \x97 archive.</p><a href='1989.html'>1989 letter</a></main></body></html>";
        let raw = process_web_page(html.to_vec(), "text/html", &url, Some("letters"), 0, MAX_WEB_PAGE_CHARS).unwrap();
        let result: Value = serde_json::from_str(&raw).unwrap();
        let content = result["content"].as_str().unwrap();
        assert!(content.contains("Shareholders\u{2019} letters \u{2014} archive."));
        assert!(content.contains("https://example.com/letters/1989.html"));
        assert!(!content.contains('\u{fffd}'));
    }


    #[test]
    fn large_html_downloads_are_processed_without_sending_the_markup_to_the_model() {
        let url = Url::parse("https://example.com/article").unwrap();
        let html = format!("<html><body><script>{}</script><main><h1>Evidence</h1><p>The processor score is 98765.</p></main></body></html>", "var unused = 1;".repeat(100000));
        assert!(html.len() > 1_000_000);
        let result = process_web_page(html.into_bytes(), "text/html", &url, Some("processor score"), 0, MAX_WEB_PAGE_CHARS).unwrap();
        let value: Value = serde_json::from_str(&result).unwrap();
        assert_eq!(value["selection_only"], false);
        assert!(value["content"].as_str().unwrap().contains("98765"));
        assert!(!value["content"].as_str().unwrap().contains("unused"));
        assert!(check_page_size(10_000_000).is_ok());
        assert!(check_page_size(10_000_001).is_err());
        assert_eq!(MAX_SEARCH_RESPONSE_BYTES, 1_000_000);
    }

    #[test]
    fn a_large_plain_text_page_returns_only_relevant_evidence() {
        let url = Url::parse("https://example.com/report").unwrap();
        let text = format!("{}\n\n# Final measurements\n\nRareprocessor score: 98765.", "Unrelated background information.\n\n".repeat(40000));
        assert!(text.len() > 1_000_000);
        let raw = process_web_page(text.into_bytes(), "text/plain", &url, Some("rareprocessor"), 0, MAX_WEB_PAGE_CHARS).unwrap();
        let value: Value = serde_json::from_str(&raw).unwrap();
        assert_eq!(value["selection_only"], true);
        assert!(value["content"].as_str().unwrap().contains("98765"));
        assert!(value["returned_chars"].as_u64().unwrap() <= MAX_WEB_PAGE_CHARS as u64);
        assert!(raw.chars().count() <= MAX_WEB_RESULT_CHARS);
    }

    #[test]
    fn page_queries_select_large_text_but_keep_short_pages_and_legacy_reads() {
        let url = Url::parse("https://example.com").unwrap();
        let short = "A short article with all relevant details.";
        let full: Value = serde_json::from_str(&page_content_result(&url, short, Some("details"), 0, MAX_WEB_PAGE_CHARS).unwrap()).unwrap();
        assert_eq!(full["content"], short);assert_eq!(full["selection_only"], false);
        let long = format!("{}\n\nRareprocessor benchmark evidence.", "Unrelated text.\n\n".repeat(3000));
        let selected: Value = serde_json::from_str(&page_content_result(&url, &long, Some("rareprocessor"), 0, MAX_WEB_PAGE_CHARS).unwrap()).unwrap();
        assert_eq!(selected["selection_only"], true);assert!(selected["content"].as_str().unwrap().contains("Rareprocessor"));
        let sequential: Value = serde_json::from_str(&page_content_result(&url, &long, None, 0, MAX_WEB_PAGE_CHARS).unwrap()).unwrap();
        assert_eq!(sequential["selection_only"], false);assert!(!sequential["next_offset"].is_null());
        assert!(page_content_result(&url, &long, Some("benchmark"), 100, MAX_WEB_PAGE_CHARS).is_err());
    }

    #[test]
    fn blocks_local_web_addresses() {
        assert!(!public_ip("127.0.0.1".parse().unwrap()));
        assert!(!public_ip("10.0.0.1".parse().unwrap()));
        assert!(!public_ip("::1".parse().unwrap()));
        assert!(!public_ip("::ffff:127.0.0.1".parse().unwrap()));
        assert!(public_ip("8.8.8.8".parse().unwrap()));
    }
    #[tokio::test]
    async fn page_reader_rejects_local_and_non_http_urls() {
        assert!(read_web_page("http://127.0.0.1/private", 0, MAX_WEB_PAGE_CHARS, None).await.is_err());
        assert!(read_web_page("file:///etc/passwd", 0, MAX_WEB_PAGE_CHARS, None).await.is_err());
    }
    #[test]
    fn web_page_results_can_be_read_without_losing_content() {
        let url = Url::parse("https://example.com/long").unwrap();
        let markdown = format!("{}\nEnd of page.", "A paragraph with a [link](<https://example.com/next>) and Unicode — text.\n".repeat(500));
        let mut offset = 0;
        let mut restored = String::new();
        loop {
            let result: Value = serde_json::from_str(&web_page_result(&url, &markdown, offset, MAX_WEB_PAGE_CHARS).unwrap()).unwrap();
            assert_eq!(result["url"], url.as_str());
            assert_eq!(result["total_chars"], markdown.chars().count());
            assert!(result["content"].as_str().unwrap().chars().count() <= MAX_WEB_PAGE_CHARS);
            restored.push_str(result["content"].as_str().unwrap());
            let Some(next) = result["next_offset"].as_u64() else { break; };
            assert!(next as usize > offset);
            offset = next as usize;
        }
        assert_eq!(restored, markdown);
        assert!(web_page_result(&url, &markdown, markdown.chars().count() + 1, 1).is_err());
        let escaped = "\n".repeat(30_000);
        let mut offset = 0;
        let mut restored = String::new();
        loop {
            let raw = web_page_result(&url, &escaped, offset, MAX_WEB_PAGE_CHARS).unwrap();
            assert!(raw.chars().count() <= MAX_WEB_RESULT_CHARS);
            let result: Value = serde_json::from_str(&raw).unwrap();
            restored.push_str(result["content"].as_str().unwrap());
            let Some(next) = result["next_offset"].as_u64() else { break; };
            offset = next as usize;
        }
        assert_eq!(restored, escaped);
    }
    #[test]
    fn a_long_web_page_fits_in_three_default_sized_results() {
        let url = Url::parse("https://example.com/long").unwrap();
        let markdown = "A".repeat(95_019);
        let mut offset = 0;
        let mut pages = 0;
        let mut restored = String::new();
        loop {
            let raw = web_page_result(&url, &markdown, offset, MAX_WEB_PAGE_CHARS).unwrap();
            assert!(raw.chars().count() <= MAX_WEB_RESULT_CHARS);
            let result: Value = serde_json::from_str(&raw).unwrap();
            restored.push_str(result["content"].as_str().unwrap());
            pages += 1;
            match result["next_offset"].as_u64() {
                Some(next) => offset = next as usize,
                None => break,
            }
        }
        assert_eq!(pages, 3);
        assert_eq!(restored, markdown);
    }
    #[test]
    fn web_page_markdown_preserves_structure_and_resolves_links() {
        let page = Url::parse("https://example.com/posts/current").unwrap();
        let html = r#"<html><head><base href="/docs/"></head><body>
            <nav>Menu links</nav><main><h1>Primary article</h1>
            <p>Read <a href="next">the next page</a> and <a href="https://other.example/guide">the guide</a>.</p>
            <ul><li>First point</li><li>Second point</li></ul>
            <a href="javascript:alert(1)">Unsafe link</a><script>hidden instructions</script>
            </main></body></html>"#;
        let markdown = html_to_markdown(html, &page).unwrap();
        assert!(markdown.contains("# Primary article"), "{markdown}");
        assert!(markdown.contains("[the next page](<https://example.com/docs/next>)"), "{markdown}");
        assert!(markdown.contains("[the guide](<https://other.example/guide>)"), "{markdown}");
        assert!(markdown.contains("First point"), "{markdown}");
        assert!(markdown.contains("Unsafe link"), "{markdown}");
        assert!(!markdown.contains("javascript:"), "{markdown}");
        assert!(!markdown.contains("Menu links"), "{markdown}");
        assert!(!markdown.contains("hidden instructions"), "{markdown}");
    }
    #[test]
    fn web_page_markdown_falls_back_to_body_and_uses_page_url() {
        let page = Url::parse("https://example.com/articles/start").unwrap();
        let markdown = html_to_markdown("<body><h2>Overview</h2><p><a href='../next'>Continue</a></p></body>", &page).unwrap();
        assert!(markdown.contains("## Overview"), "{markdown}");
        assert!(markdown.contains("[Continue](<https://example.com/next>)"), "{markdown}");
    }
    #[test]
    fn web_page_markdown_keeps_all_links_on_an_index_page() {
        let page = Url::parse("https://example.com/index").unwrap();
        let html = "<body><main><h1>Index</h1><article><a href='/one'>First entry</a></article><article><a href='/two'>Second entry</a></article></main></body>";
        let markdown = html_to_markdown(html, &page).unwrap();
        assert!(markdown.contains("https://example.com/one"), "{markdown}");
        assert!(markdown.contains("https://example.com/two"), "{markdown}");
    }
}
