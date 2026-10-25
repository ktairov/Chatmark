use super::*;

fn document(root: &Path, relative: &str, id: &str, content: &str) -> Conversation {
    ensure_layout(root).unwrap();
    let conversation: Conversation = serde_json::from_value(json!({
        "chatmark_version":1,"id":id,"title":content,
        "created_at":"2026-10-25T09:00:00Z","updated_at":"2026-10-25T09:00:00Z",
        "messages":[{"id":"message","role":"user","content":content,"created_at":"2026-10-25T09:00:00Z"}]
    })).unwrap();
    atomic_write(&root.join(relative), &render(&conversation).unwrap()).unwrap();
    conversation
}

fn must_not_scan(_: &Path) -> Result<Vec<PathBuf>, String> {
    panic!("A valid cached path must not scan unrelated workspace files");
}

#[test]
fn warm_lookups_skip_scans_but_read_fresh_content_and_isolate_workspaces() {
    let first = tempfile::tempdir().unwrap();
    let second = tempfile::tempdir().unwrap();
    let index = PathIndex::default();
    for (root, content) in [
        (first.path(), "First workspace"),
        (second.path(), "Second workspace"),
    ] {
        document(root, "Notes/chat.md", "same-id", content);
        let (path, meta, _) = raw_for_id_using(root, "same-id", &index, files).unwrap();
        assert_eq!(path, root.join("Notes/chat.md"));
        assert_eq!(meta.folder, "Notes");
    }
    document(first.path(), "Notes/chat.md", "same-id", "External edit");
    let (_, meta, body) = raw_for_id_using(first.path(), "same-id", &index, must_not_scan).unwrap();
    assert_eq!(meta.title, "External edit");
    assert!(body.contains("External edit"));
    let (_, meta, body) =
        raw_for_id_using(second.path(), "same-id", &index, must_not_scan).unwrap();
    assert_eq!(meta.title, "Second workspace");
    assert!(body.contains("Second workspace"));
}

#[test]
fn stale_paths_rediscover_external_moves_and_id_changes_without_caching_misses() {
    let directory = tempfile::tempdir().unwrap();
    let root = directory.path();
    let index = PathIndex::default();
    document(root, "old.md", "wanted", "Original");
    raw_for_id_using(root, "wanted", &index, files).unwrap();
    fs::create_dir(root.join("Moved")).unwrap();
    fs::rename(root.join("old.md"), root.join("Moved/new.md")).unwrap();
    document(root, "old.md", "replacement", "Unrelated conversation");
    let (path, meta, body) = raw_for_id_using(root, "wanted", &index, files).unwrap();
    assert_eq!(path, root.join("Moved/new.md"));
    assert_eq!(meta.folder, "Moved");
    assert!(body.contains("Original"));
    assert!(!body.contains("Unrelated conversation"));
    fs::remove_file(path).unwrap();
    assert!(raw_for_id_using(root, "wanted", &index, files)
        .unwrap_err()
        .contains("not found"));
    document(root, "recreated.md", "wanted", "Recreated conversation");
    assert_eq!(
        raw_for_id_using(root, "wanted", &index, files).unwrap().0,
        root.join("recreated.md")
    );
}

#[cfg(unix)]
#[test]
fn cached_files_and_parent_folders_cannot_be_replaced_with_symlinks() {
    for replace_folder in [false, true] {
        let directory = tempfile::tempdir().unwrap();
        let outside = tempfile::tempdir().unwrap();
        let root = directory.path();
        document(root, "Notes/chat.md", "private", "Must not follow symlinks");
        let index = PathIndex::default();
        raw_for_id_using(root, "private", &index, files).unwrap();
        let relative = if replace_folder {
            "Notes"
        } else {
            "Notes/chat.md"
        };
        let moved = outside.path().join("moved");
        fs::rename(root.join(relative), &moved).unwrap();
        std::os::unix::fs::symlink(&moved, root.join(relative)).unwrap();
        assert!(raw_for_id_using(root, "private", &index, files)
            .unwrap_err()
            .contains("not found"));
    }
}
