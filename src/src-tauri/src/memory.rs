//! Portable, explicitly saved memory. Markdown is the source of truth, not a generated index.
use chrono::{SecondsFormat, Utc};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
pub(crate) mod commands;
pub(crate) mod tools;
use std::{
    collections::HashSet,
    fs,
    io::{Read, Write},
    path::{Path, PathBuf},
};
use uuid::Uuid;

const MAX_ENTRY_BYTES: u64 = 32 * 1024;
const MAX_ENTRIES: usize = 2000;

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum MemoryScope {
    Workspace,
    Conversation,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct MemorySource {
    pub conversation_id: String,
    pub message_id: Option<String>,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct MemoryMeta {
    pub id: String,
    pub title: String,
    pub tags: Vec<String>,
    pub scope: MemoryScope,
    pub conversation_id: Option<String>,
    pub source: Option<MemorySource>,
    pub created_at: String,
    pub updated_at: String,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub(crate) struct MemoryEntry {
    #[serde(flatten)]
    pub meta: MemoryMeta,
    pub content: String,
    pub revision: String,
}

#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct MemoryWrite {
    pub id: Option<String>,
    pub expected_revision: Option<String>,
    pub title: String,
    pub content: String,
    #[serde(default)]
    pub tags: Vec<String>,
    pub scope: MemoryScope,
}

#[derive(Clone, Copy)]
pub(crate) enum MemoryAccess<'a> {
    Settings,
    Conversation(&'a str),
}

pub(crate) fn directory(root: &Path) -> PathBuf {
    root.join(".chatmark/memory")
}

fn check_path(path: &Path, directory: bool) -> Result<(), String> {
    match fs::symlink_metadata(path) {
        Ok(meta) if meta.file_type().is_symlink() => {
            Err("Memory paths cannot be symbolic links.".into())
        }
        Ok(meta) if directory && !meta.is_dir() => {
            Err("Memory storage path is not a directory.".into())
        }
        Ok(meta) if !directory && !meta.is_file() => {
            Err("Memory entry is not a regular file.".into())
        }
        Ok(_) => Ok(()),
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => Ok(()),
        Err(error) => Err(error.to_string()),
    }
}

fn check_directory(root: &Path) -> Result<PathBuf, String> {
    check_path(&root.join(".chatmark"), true)?;
    let base = directory(root);
    check_path(&base, true)?;
    Ok(base)
}

fn valid_id(id: &str) -> Result<(), String> {
    if Uuid::parse_str(id).is_ok_and(|uuid| uuid.to_string() == id) {
        Ok(())
    } else {
        Err("Use an exact memory UUID, not a file path.".into())
    }
}

fn entry_path(root: &Path, id: &str) -> Result<PathBuf, String> {
    valid_id(id)?;
    let path = check_directory(root)?.join(format!("{id}.md"));
    check_path(&path, false)?;
    Ok(path)
}

fn visible(entry: &MemoryEntry, access: MemoryAccess<'_>) -> bool {
    match access {
        MemoryAccess::Settings => true,
        MemoryAccess::Conversation(id) => {
            entry.meta.scope == MemoryScope::Workspace
                || entry.meta.conversation_id.as_deref() == Some(id)
        }
    }
}

fn validate(entry: &MemoryEntry) -> Result<(), String> {
    valid_id(&entry.meta.id)?;
    if entry.meta.title.chars().any(char::is_control)
        || entry
            .meta
            .tags
            .iter()
            .any(|tag| tag.chars().any(char::is_control))
        || entry
            .content
            .chars()
            .any(|character| character.is_control() && !matches!(character, '\n' | '\r' | '\t'))
    {
        return Err("Memory must contain readable text, not control characters.".into());
    }
    if entry.meta.title.trim().is_empty() || entry.meta.title.chars().count() > 160 {
        return Err("Memory title must contain 1 to 160 characters.".into());
    }
    if entry.content.trim().is_empty() || entry.content.chars().count() > 4000 {
        return Err("Memory content must contain 1 to 4,000 characters.".into());
    }
    if entry.meta.tags.len() > 10
        || entry
            .meta
            .tags
            .iter()
            .any(|tag| tag.trim().is_empty() || tag.chars().count() > 40)
    {
        return Err("Use at most 10 tags of 1 to 40 characters.".into());
    }
    match entry.meta.scope {
        MemoryScope::Workspace if entry.meta.conversation_id.is_some() => {
            return Err("Workspace memory cannot have a conversation owner.".into())
        }
        MemoryScope::Conversation => valid_id(
            entry
                .meta
                .conversation_id
                .as_deref()
                .ok_or("Conversation memory needs an owner.")?,
        )?,
        _ => {}
    }
    if let Some(source) = &entry.meta.source {
        valid_id(&source.conversation_id)?;
        if source
            .message_id
            .as_ref()
            .is_some_and(|id| id.is_empty() || id.len() > 200)
        {
            return Err("Invalid source message ID.".into());
        }
    }
    for date in [&entry.meta.created_at, &entry.meta.updated_at] {
        if date.len() > 64 {
            return Err("Invalid memory timestamp.".into());
        }
        chrono::DateTime::parse_from_rfc3339(date).map_err(|_| "Invalid memory timestamp.")?;
    }
    Ok(())
}

fn render(entry: &MemoryEntry) -> Result<String, String> {
    validate(entry)?;
    let header = serde_yaml::to_string(&entry.meta).map_err(|error| error.to_string())?;
    let text = format!("---\n{header}---\n\n{}\n", entry.content);
    if text.len() as u64 > MAX_ENTRY_BYTES {
        return Err("Memory entry exceeds 32 KiB.".into());
    }
    Ok(text)
}

pub(crate) fn read(root: &Path, id: &str, access: MemoryAccess<'_>) -> Result<MemoryEntry, String> {
    let path = entry_path(root, id)?;
    let file = fs::File::open(path).map_err(|error| format!("Cannot read memory {id}: {error}"))?;
    let mut text = String::new();
    file.take(MAX_ENTRY_BYTES + 1)
        .read_to_string(&mut text)
        .map_err(|error| error.to_string())?;
    if text.len() as u64 > MAX_ENTRY_BYTES {
        return Err("Memory entry exceeds 32 KiB.".into());
    }
    let revision = format!("{:x}", Sha256::digest(text.as_bytes()));
    let text = text.replace("\r\n", "\n");
    let (header, content) = text
        .strip_prefix("---\n")
        .and_then(|text| text.split_once("\n---\n"))
        .ok_or("Invalid memory Markdown frontmatter.")?;
    let entry = MemoryEntry {
        meta: serde_yaml::from_str(header).map_err(|error| match access {
            MemoryAccess::Settings => format!("Invalid memory metadata: {error}"),
            MemoryAccess::Conversation(_) => {
                "Memory metadata is invalid. Inspect Memory settings.".into()
            }
        })?,
        content: content.trim().to_owned(),
        revision,
    };
    validate(&entry)?;
    if entry.meta.id != id {
        return Err("Memory ID does not match its filename.".into());
    }
    if !visible(&entry, access) {
        return Err("Memory is not available in this conversation.".into());
    }
    Ok(entry)
}

pub(crate) fn list(root: &Path, access: MemoryAccess<'_>) -> Result<Vec<MemoryEntry>, String> {
    let base = check_directory(root)?;
    if !base.exists() {
        return Ok(vec![]);
    }
    let mut entries = vec![];
    let mut scanned = 0;
    for file in fs::read_dir(base).map_err(|error| error.to_string())? {
        let file = file.map_err(|error| error.to_string())?;
        let path = file.path();
        if path.extension().and_then(|extension| extension.to_str()) != Some("md") {
            continue;
        }
        scanned += 1;
        if scanned > MAX_ENTRIES {
            return Err(
                "Memory storage exceeds 2,000 entries. Remove unused entries in Finder.".into(),
            );
        }
        let id = path
            .file_stem()
            .and_then(|value| value.to_str())
            .ok_or("Invalid memory filename.")?;
        // Inspect metadata with settings access, then filter; never return another chat's data to tools.
        match read(root, id, MemoryAccess::Settings) {
            Ok(entry) if visible(&entry, access) => entries.push(entry),
            Ok(_) => {}
            Err(_)
                if fs::symlink_metadata(&path)
                    .is_err_and(|error| error.kind() == std::io::ErrorKind::NotFound) => {}
            Err(error) => return Err(format!("Memory file {id}.md: {error}")),
        }
    }
    entries.sort_by(|a, b| {
        b.meta
            .updated_at
            .cmp(&a.meta.updated_at)
            .then_with(|| a.meta.id.cmp(&b.meta.id))
    });
    Ok(entries)
}

fn lock(root: &Path) -> Result<fs::File, String> {
    let base = check_directory(root)?;
    fs::create_dir_all(&base).map_err(|error| error.to_string())?;
    let path = base.join(".write.lock");
    check_path(&path, false)?;
    let file = fs::OpenOptions::new()
        .create(true)
        .truncate(false)
        .read(true)
        .write(true)
        .open(path)
        .map_err(|error| error.to_string())?;
    file.try_lock()
        .map_err(|_| "Memory is being updated. Retry after the current operation finishes.")?;
    Ok(file)
}

pub(crate) fn write(
    root: &Path,
    input: MemoryWrite,
    access: MemoryAccess<'_>,
    source: Option<MemorySource>,
) -> Result<MemoryEntry, String> {
    let _lock = lock(root)?;
    let existing = input
        .id
        .as_deref()
        .map(|id| read(root, id, access))
        .transpose()?;
    if let Some(existing) = &existing {
        if input.expected_revision.as_deref() != Some(&existing.revision) {
            return Err(
                "Memory changed or its revision was not supplied. Read it again before updating."
                    .into(),
            );
        }
        if input.scope != existing.meta.scope {
            return Err(
                "Memory scope cannot be changed. Create a separate explicitly requested entry."
                    .into(),
            );
        }
    } else {
        if input.expected_revision.is_some() {
            return Err("A new memory cannot have an expected revision.".into());
        }
        if list(root, MemoryAccess::Settings)?.len() >= MAX_ENTRIES {
            return Err("Memory storage is full (2,000 entries).".into());
        }
    }
    let owner = match (&input.scope, &existing, access) {
        (MemoryScope::Workspace, _, _) => None,
        (_, Some(entry), _) => entry.meta.conversation_id.clone(),
        (_, None, MemoryAccess::Conversation(id)) => Some(id.to_owned()),
        _ => return Err("Create conversation memory from its conversation.".into()),
    };
    let now = Utc::now().to_rfc3339_opts(SecondsFormat::Nanos, true);
    let mut seen = HashSet::new();
    let tags = input
        .tags
        .into_iter()
        .map(|tag| tag.trim().to_owned())
        .filter(|tag| seen.insert(tag.to_lowercase()))
        .collect();
    let mut entry = MemoryEntry {
        meta: MemoryMeta {
            id: existing
                .as_ref()
                .map(|entry| entry.meta.id.clone())
                .unwrap_or_else(|| Uuid::new_v4().to_string()),
            title: input.title.trim().to_owned(),
            tags,
            scope: input.scope,
            conversation_id: owner,
            source: source.or_else(|| {
                existing
                    .as_ref()
                    .and_then(|entry| entry.meta.source.clone())
            }),
            created_at: existing
                .as_ref()
                .map(|entry| entry.meta.created_at.clone())
                .unwrap_or_else(|| now.clone()),
            updated_at: now,
        },
        content: input.content.trim().to_owned(),
        revision: String::new(),
    };
    let text = render(&entry)?;
    entry.revision = format!("{:x}", Sha256::digest(text.as_bytes()));
    let path = entry_path(root, &entry.meta.id)?;
    let mut temporary = tempfile::NamedTempFile::new_in(check_directory(root)?)
        .map_err(|error| error.to_string())?;
    temporary
        .write_all(text.as_bytes())
        .and_then(|_| temporary.as_file().sync_all())
        .map_err(|error| error.to_string())?;
    if existing.is_some() {
        temporary.persist(path).map_err(|error| error.to_string())?;
    } else {
        temporary
            .persist_noclobber(path)
            .map_err(|error| error.to_string())?;
    }
    Ok(entry)
}

pub(crate) fn delete(
    root: &Path,
    id: &str,
    expected_revision: &str,
    access: MemoryAccess<'_>,
) -> Result<(), String> {
    let _lock = lock(root)?;
    let entry = read(root, id, access)?;
    if entry.revision != expected_revision {
        return Err("Memory changed. Read it again before deleting.".into());
    }
    fs::remove_file(entry_path(root, id)?).map_err(|error| error.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;
    fn input(scope: MemoryScope) -> MemoryWrite {
        MemoryWrite {
            id: None,
            expected_revision: None,
            title: "Architecture decision".into(),
            content: "Use PostgreSQL for Lantern.".into(),
            tags: vec!["database".into()],
            scope,
        }
    }
    fn update(entry: &MemoryEntry) -> MemoryWrite {
        MemoryWrite {
            id: Some(entry.meta.id.clone()),
            expected_revision: Some(entry.revision.clone()),
            title: entry.meta.title.clone(),
            content: entry.content.clone(),
            tags: entry.meta.tags.clone(),
            scope: entry.meta.scope.clone(),
        }
    }
    #[test]
    fn portable_markdown_round_trips_and_does_not_create_storage_on_read() {
        let root = tempfile::tempdir().unwrap();
        assert!(list(root.path(), MemoryAccess::Settings)
            .unwrap()
            .is_empty());
        assert!(!directory(root.path()).exists());
        let entry = write(
            root.path(),
            input(MemoryScope::Workspace),
            MemoryAccess::Settings,
            None,
        )
        .unwrap();
        let text = fs::read_to_string(directory(root.path()).join(format!("{}.md", entry.meta.id)))
            .unwrap();
        assert!(text.starts_with("---\n"));
        assert!(text.ends_with("Use PostgreSQL for Lantern.\n"));
        assert_eq!(
            read(root.path(), &entry.meta.id, MemoryAccess::Settings)
                .unwrap()
                .content,
            entry.content
        );
    }
    #[test]
    fn conversation_memory_is_not_exposed_to_other_chats() {
        let root = tempfile::tempdir().unwrap();
        let owner = Uuid::new_v4().to_string();
        let other = Uuid::new_v4().to_string();
        let private = write(
            root.path(),
            input(MemoryScope::Conversation),
            MemoryAccess::Conversation(&owner),
            None,
        )
        .unwrap();
        write(
            root.path(),
            input(MemoryScope::Workspace),
            MemoryAccess::Settings,
            None,
        )
        .unwrap();
        assert_eq!(
            list(root.path(), MemoryAccess::Conversation(&owner))
                .unwrap()
                .len(),
            2
        );
        assert_eq!(
            list(root.path(), MemoryAccess::Conversation(&other))
                .unwrap()
                .len(),
            1
        );
        assert!(read(
            root.path(),
            &private.meta.id,
            MemoryAccess::Conversation(&other)
        )
        .is_err());
        assert!(write(
            root.path(),
            update(&private),
            MemoryAccess::Conversation(&other),
            None
        )
        .is_err());
        assert!(delete(
            root.path(),
            &private.meta.id,
            &private.revision,
            MemoryAccess::Conversation(&other)
        )
        .is_err());
    }
    #[test]
    fn updates_preserve_identity_creation_and_owner_and_reject_stale_writes() {
        let root = tempfile::tempdir().unwrap();
        let owner = Uuid::new_v4().to_string();
        let first = write(
            root.path(),
            input(MemoryScope::Conversation),
            MemoryAccess::Conversation(&owner),
            None,
        )
        .unwrap();
        let mut change = update(&first);
        change.content = "Use SQLite instead.".into();
        let second = write(root.path(), change.clone(), MemoryAccess::Settings, None).unwrap();
        assert_eq!(first.meta.created_at, second.meta.created_at);
        assert_eq!(first.meta.id, second.meta.id);
        assert_eq!(second.meta.conversation_id, Some(owner));
        assert!(write(root.path(), change, MemoryAccess::Settings, None).is_err());
        assert!(delete(
            root.path(),
            &second.meta.id,
            &first.revision,
            MemoryAccess::Settings
        )
        .is_err());
        assert_eq!(list(root.path(), MemoryAccess::Settings).unwrap().len(), 1);
        delete(
            root.path(),
            &second.meta.id,
            &second.revision,
            MemoryAccess::Settings,
        )
        .unwrap();
        assert!(list(root.path(), MemoryAccess::Settings)
            .unwrap()
            .is_empty());
    }
    #[test]
    fn rejects_paths_invalid_limits_and_scope_changes() {
        let root = tempfile::tempdir().unwrap();
        for id in ["../secret", "outputs/test.md", "UPPERCASE", ""] {
            assert!(read(root.path(), id, MemoryAccess::Settings).is_err());
        }
        let mut invalid = input(MemoryScope::Workspace);
        invalid.content = "x".repeat(4001);
        assert!(write(root.path(), invalid, MemoryAccess::Settings, None).is_err());
        let first = write(
            root.path(),
            input(MemoryScope::Workspace),
            MemoryAccess::Settings,
            None,
        )
        .unwrap();
        let mut change = update(&first);
        change.scope = MemoryScope::Conversation;
        assert!(write(root.path(), change, MemoryAccess::Settings, None).is_err());
        assert_eq!(list(root.path(), MemoryAccess::Settings).unwrap().len(), 1);
    }
    #[test]
    fn concurrent_writers_use_a_cross_process_lock() {
        let root = tempfile::tempdir().unwrap();
        let guard = lock(root.path()).unwrap();
        assert!(write(
            root.path(),
            input(MemoryScope::Workspace),
            MemoryAccess::Settings,
            None
        )
        .is_err());
        drop(guard);
        assert!(write(
            root.path(),
            input(MemoryScope::Workspace),
            MemoryAccess::Settings,
            None
        )
        .is_ok());
    }
    #[test]
    fn rejects_external_edits_even_when_the_timestamp_is_unchanged() {
        let root = tempfile::tempdir().unwrap();
        let entry = write(
            root.path(),
            input(MemoryScope::Workspace),
            MemoryAccess::Settings,
            None,
        )
        .unwrap();
        let path = directory(root.path()).join(format!("{}.md", entry.meta.id));
        let text = fs::read_to_string(&path)
            .unwrap()
            .replace("Use PostgreSQL for Lantern.", "Use SQLite for Lantern.");
        fs::write(&path, text).unwrap();
        assert!(write(root.path(), update(&entry), MemoryAccess::Settings, None).is_err());
        assert!(delete(
            root.path(),
            &entry.meta.id,
            &entry.revision,
            MemoryAccess::Settings
        )
        .is_err());
    }
    #[cfg(unix)]
    #[test]
    fn rejects_symbolic_links_for_storage_entries_and_lock() {
        use std::os::unix::fs::symlink;
        let root = tempfile::tempdir().unwrap();
        let outside = tempfile::tempdir().unwrap();
        fs::create_dir(root.path().join(".chatmark")).unwrap();
        symlink(outside.path(), directory(root.path())).unwrap();
        assert!(list(root.path(), MemoryAccess::Settings).is_err());
        fs::remove_file(directory(root.path())).unwrap();
        fs::create_dir(directory(root.path())).unwrap();
        let id = Uuid::new_v4().to_string();
        symlink(
            outside.path().join("entry"),
            directory(root.path()).join(format!("{id}.md")),
        )
        .unwrap();
        assert!(read(root.path(), &id, MemoryAccess::Settings).is_err());
        fs::remove_file(directory(root.path()).join(format!("{id}.md"))).unwrap();
        symlink(
            outside.path().join("lock"),
            directory(root.path()).join(".write.lock"),
        )
        .unwrap();
        assert!(write(
            root.path(),
            input(MemoryScope::Workspace),
            MemoryAccess::Settings,
            None
        )
        .is_err());
    }
    #[test]
    fn malformed_files_are_reported_without_silent_partial_results() {
        let root = tempfile::tempdir().unwrap();
        fs::create_dir_all(directory(root.path())).unwrap();
        let id = Uuid::new_v4().to_string();
        fs::write(
            directory(root.path()).join(format!("{id}.md")),
            "broken metadata",
        )
        .unwrap();
        assert!(list(root.path(), MemoryAccess::Settings)
            .unwrap_err()
            .contains("Invalid memory Markdown"));
    }
}
