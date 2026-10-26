use std::{fs, io::BufRead, path::Path};
use serde_json::{json, Value};
use tauri::State;
use crate::{crypto::UnlockedChats, state::WorkspaceState};
use super::{
    files, has_tag, list_conversations, parse_body, parse_meta, split_frontmatter,
    ConversationMeta, MessageState,
};

#[tauri::command]
pub(crate) fn search_conversations(
    query: String,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Vec<ConversationMeta>, String> {
    let root = state.read_root()?;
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

fn tool_search_snippet(content: &str, needle: &str) -> Option<String> {
    let folded = content.to_lowercase();
    let match_byte = folded.find(needle)?;
    let match_character = folded[..match_byte].chars().count();
    let start = match_character.saturating_sub(40);
    let mut snippet = content.chars().skip(start).take(240).collect::<String>();
    snippet = snippet.split_whitespace().collect::<Vec<_>>().join(" ");
    if start > 0 { snippet.insert(0, '…'); }
    if content.chars().count() > start + 240 { snippet.push('…'); }
    Some(snippet)
}

pub(crate) fn tool_search_metadata(path: &Path) -> Result<Option<ConversationMeta>, String> {
    let file = match fs::File::open(path) {
        Ok(file) => file,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Ok(None),
        Err(error) => return Err(format!("Cannot read conversation metadata {}: {error}", path.display())),
    };
    let mut reader = std::io::BufReader::new(std::io::Read::take(file,4_000_001));
    let mut frontmatter = String::new();
    for line_number in 0.. {
        let mut line = String::new();
        let read = match reader.read_line(&mut line) { Ok(read) => read, Err(_) => return Ok(None) };
        if read == 0 { break; }
        frontmatter.push_str(&line);
        if frontmatter.len() > 4_000_000 { break; }
        if line_number > 0 && line.trim_end() == "---" {
            return Ok(parse_meta(&frontmatter).ok());
        }
    }
    Ok(None)
}

pub(crate) fn search_for_tool(root: &Path, query: &str, offset: usize, limit: usize) -> Result<String, String> {
    let query = query.trim();
    if query.is_empty() || query.chars().count() > 200 {
        return Err("Search query must contain 1–200 characters.".into());
    }
    let canonical_root = root.canonicalize().map_err(|error| error.to_string())?;
    let needle = query.to_lowercase();
    let mut results: Vec<(u8, String, Value)> = Vec::new();
    let mut scanned_conversations = 0;
    let mut skipped_malformed_bodies = 0;
    let mut scanned_bytes = 0_u64;
    for path in files(root)? {
        if path.symlink_metadata().map_err(|error| error.to_string())?.file_type().is_symlink() { continue; }
        let canonical = path.canonicalize().map_err(|error| error.to_string())?;
        if !canonical.starts_with(&canonical_root) { continue; }
        let Some(meta) = tool_search_metadata(&path)? else { continue; };
        scanned_conversations += 1;
        let title_match = meta.title.to_lowercase().contains(&needle);
        let matched_tags: Vec<_> = if meta.encrypted { Vec::new() } else { meta.tags.iter().filter(|tag| tag.to_lowercase().contains(&needle)).cloned().collect() };
        let mut message_match_count = 0;
        let mut message_matches = Vec::new();
        if !meta.encrypted {
            let size = fs::metadata(&path).map_err(|error| error.to_string())?.len();
            scanned_bytes += size;
            if scanned_bytes > 100_000_000 { return Err("Conversation search exceeds 100 MB of readable chats. Reduce the workspace and retry.".into()); }
            let markdown = fs::read_to_string(&path).map_err(|error| error.to_string())?;
            if let Ok((_, body)) = split_frontmatter(&markdown) {
                if let Ok(conversation) = parse_body(meta.clone(), body) {
                    for message in conversation.messages.iter().filter(|message| message.state == MessageState::Active) {
                        if let Some(snippet) = tool_search_snippet(&message.content, &needle) {
                            message_match_count += 1;
                            if message_matches.len() < 3 {
                                message_matches.push(json!({"message_id":message.id,"link":format!("chatmark://conversation/{}#{}",meta.id,message.id),"role":message.role,"snippet":snippet}));
                            }
                        }
                    }
                } else { skipped_malformed_bodies += 1; }
            } else { skipped_malformed_bodies += 1; }
        }
        if !title_match && matched_tags.is_empty() && message_match_count == 0 { continue; }
        let relative = path.strip_prefix(root).map_err(|error| error.to_string())?.to_string_lossy().replace('\\', "/");
        let mut matched_fields = Vec::new();
        if title_match { matched_fields.push("title"); }
        if !matched_tags.is_empty() { matched_fields.push("tags"); }
        if message_match_count > 0 { matched_fields.push("messages"); }
        let rank = if title_match { 0 } else if !matched_tags.is_empty() { 1 } else { 2 };
        let value = if meta.encrypted {
            json!({"id":meta.id,"link":format!("chatmark://conversation/{}",meta.id),"path":relative,"title":meta.title,"encrypted":true,"archived":meta.archived,"matched_fields":["title"]})
        } else {
            json!({"id":meta.id,"link":format!("chatmark://conversation/{}",meta.id),"path":relative,"title":meta.title,"encrypted":false,"archived":meta.archived,"matched_fields":matched_fields,"matched_tags":matched_tags,"message_match_count":message_match_count,"message_matches":message_matches})
        };
        results.push((rank, relative, value));
    }
    results.sort_by(|left, right| left.0.cmp(&right.0).then_with(|| left.1.cmp(&right.1)));
    let total_conversations = results.len();
    let mut page: Vec<_> = results.into_iter().skip(offset).take(limit).map(|(_, _, value)| value).collect();
    loop {
        let next_offset = (offset + page.len() < total_conversations).then_some(offset + page.len());
        let result = json!({"query":query,"offset":offset,"returned":page.len(),"total_conversations":total_conversations,"next_offset":next_offset,"scanned_conversations":scanned_conversations,"skipped_malformed_bodies":skipped_malformed_bodies,"complete":skipped_malformed_bodies==0,"results":page}).to_string();
        if result.chars().count() <= 24_000 { return Ok(result); }
        if page.pop().is_none() { return Err("Conversation search metadata exceeds the output limit.".into()); }
    }
}
