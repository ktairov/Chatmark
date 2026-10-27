use super::*;
use serde_json::{json, Value};
use sha2::{Digest, Sha256};

fn result(
    root: &Path,
    path: &Path,
    meta: &ConversationMeta,
    created: bool,
) -> Result<String, String> {
    Ok(json!({"id":meta.id,"title":meta.title,"folder":meta.folder,
        "path":path.strip_prefix(root).map_err(|error|error.to_string())?.to_string_lossy(),
        "url":format!("chatmark://conversation/{}",meta.id),"created":created})
    .to_string())
}

// The response ID and content make retries idempotent without overwriting an
// existing article. A later request gets a new response ID and a new document.
pub(crate) fn create_article(
    root: &Path,
    source: &Conversation,
    message_id: &str,
    args: &Value,
) -> Result<String, String> {
    require_layout(root)?;
    let title = args["title"]
        .as_str()
        .ok_or("title must be a string.")?
        .trim();
    let content = args["content"]
        .as_str()
        .ok_or("content must be a string.")?;
    if title.is_empty() || title.chars().count() > 200 || title.chars().any(char::is_control) {
        return Err(
            "Use a nonempty article title of at most 200 characters without control characters."
                .into(),
        );
    }
    if content.trim().is_empty() || content.len() > 1_000_000 {
        return Err("Article content must be nonempty and at most 1 MB of UTF-8 text.".into());
    }
    let folder = match args.get("folder") {
        Some(Value::String(folder)) => folder.as_str(),
        Some(Value::Null) | None => &source.meta.folder,
        _ => return Err("folder must be a string or null.".into()),
    };
    let folder = validate_folder_path(folder)?
        .to_string_lossy()
        .replace('\\', "/");
    checked_directory(root, Path::new(&folder))?;
    let digest = Sha256::digest(
        serde_json::to_vec(&json!([source.meta.id, message_id, title, content, folder]))
            .map_err(|error| error.to_string())?,
    );
    let mut bytes = [0u8; 16];
    bytes.copy_from_slice(&digest[..16]);
    let id = uuid::Builder::from_random_bytes(bytes)
        .into_uuid()
        .to_string();
    match raw_for_id(root, &id) {
        Ok((path, meta, _)) => return result(root, &path, &meta, false),
        Err(error) if error == "Conversation not found." => {}
        Err(error) => return Err(error),
    }
    let timestamp = now();
    let mut meta = source.meta.clone();
    meta.id = id;
    meta.title = title.into();
    meta.created_at = timestamp.clone();
    meta.updated_at = timestamp.clone();
    meta.archived = false;
    meta.pinned = false;
    meta.parent_conversation_id = None;
    meta.forked_from_message_id = None;
    meta.encrypted = false;
    meta.crypto = None;
    meta.tasks.clear();
    meta.tags.clear();
    meta.attachment_count = 0;
    meta.folder = folder;
    meta.article_source = Some(ArticleSource {
        conversation_id: source.meta.id.clone(),
        message_id: message_id.into(),
    });
    let message: Message = serde_json::from_value(json!({
        "id":Uuid::new_v4().to_string(),"role":"assistant","content":content,"created_at":timestamp,
        "provider":source.meta.default_provider,"model":source.meta.default_model
    }))
    .map_err(|error| error.to_string())?;
    let article = Conversation {
        meta,
        system_prompt: String::new(),
        messages: vec![message],
        context: ContextSettings::default(),
        task_runs: vec![],
    };
    let path = destination_for_meta(root, &article.meta, None)?;
    atomic_write(&path, &render(&article)?)?;
    PATHS.remember(root, &article.meta.id, &path);
    result(root, &path, &article.meta, true)
}

fn markdown(article: &Conversation) -> Result<String, String> {
    if article.meta.article_source.is_none() {
        return Err("This document is not a generated article.".into());
    }
    let text = article
        .messages
        .iter()
        .filter(|message| message.state == MessageState::Active)
        .map(|message| message.content.as_str())
        .collect::<Vec<_>>()
        .join("\n\n");
    if text.trim().is_empty() {
        return Err("The article has no active content to export.".into());
    }
    Ok(format!("{}\n", text.trim_end()))
}

#[tauri::command]
pub(crate) fn export_article(
    id: String,
    workspace_root: String,
    directory: String,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<String, String> {
    let root = state.root_for_conversation(&id)?;
    if root.as_path() != Path::new(&workspace_root) {
        return Err(
            "The workspace changed. Open the article in its original workspace before exporting."
                .into(),
        );
    }
    export_to(&root, &id, Path::new(&directory), &unlocks)
}

fn export_to(
    root: &Path,
    id: &str,
    directory: &Path,
    unlocks: &UnlockedChats,
) -> Result<String, String> {
    let article = crate::crypto::load_unlocked(root, id, unlocks)?;
    let text = markdown(&article)?;
    if !directory.is_dir() {
        return Err("Choose an existing export folder.".into());
    }
    // Plain exports belong outside the managed workspace to avoid creating a
    // second .md file that the conversation scanner would try to open.
    let target_root = directory
        .canonicalize()
        .map_err(|error| error.to_string())?;
    let source_root = root.canonicalize().map_err(|error| error.to_string())?;
    if target_root.starts_with(&source_root) {
        return Err("Choose an export folder outside this workspace.".into());
    }
    let title = slug(&article.meta.title);
    let destination = unique_file(
        &target_root,
        &format!("{}.md", if title.is_empty() { "article" } else { &title }),
    );
    atomic_write(&destination, &text)?;
    Ok(destination.to_string_lossy().into_owned())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn source(root: &Path) -> Conversation {
        ensure_layout(root).unwrap();
        let source: Conversation = serde_json::from_value(json!({
            "chatmark_version":1,"id":Uuid::new_v4().to_string(),"title":"Source conversation",
            "created_at":"2026-10-27T09:00:00Z","updated_at":"2026-10-27T09:00:00Z","folder":"Research",
            "default_provider":"ollama","default_model":"test-model","system_prompt":"Source-only instructions"
        })).unwrap();
        atomic_write(
            &destination_for_meta(root, &source.meta, None).unwrap(),
            &render(&source).unwrap(),
        )
        .unwrap();
        source
    }

    #[test]
    fn creates_readable_article_preserves_markdown_and_deduplicates_retries() {
        let root = tempfile::tempdir().unwrap();
        let source = source(root.path());
        let content="# Findings\n\n| Item | Value |\n| --- | --- |\n| **Example** | *42* |\n\n```python\nprint(42)\n```\n\n[Source](https://example.com)";
        let args =
            json!({"title":"Detailed findings","content":content,"folder":"Articles/Research"});
        let result: Value = serde_json::from_str(
            &create_article(root.path(), &source, "response-1", &args).unwrap(),
        )
        .unwrap();
        assert_eq!(result["created"], true);
        assert!(result["path"]
            .as_str()
            .unwrap()
            .starts_with("Articles/Research/"));
        let id = result["id"].as_str().unwrap();
        let mut article = load_from_root(root.path(), id).unwrap();
        assert_eq!(article.messages[0].content, content);
        assert_eq!(
            article.meta.article_source,
            Some(ArticleSource {
                conversation_id: source.meta.id.clone(),
                message_id: "response-1".into()
            })
        );
        assert!(article.system_prompt.is_empty());
        assert!(article.meta.tasks.is_empty());
        assert_eq!(article.meta.default_model, source.meta.default_model);
        article.messages[0].content = "Manually edited article".into();
        save_loaded(root.path(), &article, &UnlockedChats::default()).unwrap();
        let repeated: Value = serde_json::from_str(
            &create_article(root.path(), &source, "response-1", &args).unwrap(),
        )
        .unwrap();
        assert_eq!(repeated["id"], result["id"]);
        assert_eq!(repeated["created"], false);
        assert_eq!(
            load_from_root(root.path(), id).unwrap().messages[0].content,
            "Manually edited article"
        );
        let next: Value = serde_json::from_str(
            &create_article(root.path(), &source, "response-2", &args).unwrap(),
        )
        .unwrap();
        assert_ne!(next["id"], result["id"]);
        let inherited: Value = serde_json::from_str(
            &create_article(
                root.path(),
                &source,
                "response-3",
                &json!({"title":"Inherited folder","content":"Body"}),
            )
            .unwrap(),
        )
        .unwrap();
        assert_eq!(inherited["folder"], "Research");
    }

    #[test]
    fn rejects_unsafe_folders_and_invalid_content_before_writing() {
        let root = tempfile::tempdir().unwrap();
        let source = source(root.path());
        for folder in ["../outside", "/tmp/outside", ".chatmark/assets"] {
            assert!(create_article(
                root.path(),
                &source,
                "response",
                &json!({"title":"Article","content":"Body","folder":folder})
            )
            .is_err());
        }
        for args in [
            json!({"title":"","content":"Body"}),
            json!({"title":"Article","content":" "}),
            json!({"title":"Article","content":"x".repeat(1_000_001)}),
            json!({"title":"Article","content":"Body","folder":42}),
        ] {
            assert!(create_article(root.path(), &source, "response", &args).is_err());
        }
        #[cfg(unix)]
        {
            let outside = tempfile::tempdir().unwrap();
            std::os::unix::fs::symlink(outside.path(), root.path().join("Linked")).unwrap();
            assert!(create_article(
                root.path(),
                &source,
                "response",
                &json!({"title":"Article","content":"Body","folder":"Linked/Articles"})
            )
            .is_err());
            assert_eq!(fs::read_dir(outside.path()).unwrap().count(), 0);
        }
        assert_eq!(files(root.path()).unwrap().len(), 1);
    }

    #[test]
    fn exports_only_article_markdown_without_overwriting_files() {
        let root = tempfile::tempdir().unwrap();
        let source = source(root.path());
        let export = tempfile::tempdir().unwrap();
        let result: Value = serde_json::from_str(
            &create_article(
                root.path(),
                &source,
                "response",
                &json!({"title":"Article","content":"# Article\n\n**Details**","folder":""}),
            )
            .unwrap(),
        )
        .unwrap();
        let id = result["id"].as_str().unwrap();
        let unlocks = UnlockedChats::default();
        let first = export_to(root.path(), id, export.path(), &unlocks).unwrap();
        let second = export_to(root.path(), id, export.path(), &unlocks).unwrap();
        assert_ne!(first, second);
        assert_eq!(
            fs::read_to_string(first).unwrap(),
            "# Article\n\n**Details**\n"
        );
        assert!(export_to(root.path(), id, root.path(), &unlocks).is_err());
        assert!(export_to(root.path(), &source.meta.id, export.path(), &unlocks).is_err());
    }

    #[test]
    fn unlocked_encrypted_source_produces_plain_article_without_changing_source() {
        let root = tempfile::tempdir().unwrap();
        let source = source(root.path());
        let unlocks = UnlockedChats::default();
        let path = raw_for_id(root.path(), &source.meta.id).unwrap().0;
        let source = crate::crypto::encrypt_new(&path, source, "test-password", &unlocks).unwrap();
        let original = fs::read(&path).unwrap();
        let unlocked =
            crate::crypto::load_unlocked(root.path(), &source.meta.id, &unlocks).unwrap();
        let result: Value = serde_json::from_str(
            &create_article(
                root.path(),
                &unlocked,
                "response",
                &json!({"title":"Public article","content":"Selected findings"}),
            )
            .unwrap(),
        )
        .unwrap();
        let article = load_from_root(root.path(), result["id"].as_str().unwrap()).unwrap();
        assert!(!article.meta.encrypted);
        assert!(article.meta.crypto.is_none());
        assert_eq!(fs::read(path).unwrap(), original);
    }
}
