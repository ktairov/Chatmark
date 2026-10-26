use super::*;
use std::os::unix::fs::symlink;
use tauri::Manager;

fn new_conversation(folder: &str) -> NewConversation {
    serde_json::from_value(json!({"title":"A conversation","folder":folder,"tags":[]})).unwrap()
}

#[test]
fn folder_listing_skips_external_dangling_and_cyclic_links() {
    let directory = tempfile::tempdir().unwrap();
    let root = directory.path().join("workspace");
    let outside = directory.path().join("outside");
    ensure_layout(&root).unwrap();
    fs::create_dir_all(root.join("Work/Real")).unwrap();
    fs::create_dir_all(outside.join("External child")).unwrap();
    symlink(&outside, root.join("Link")).unwrap();
    symlink(&outside, root.join("Work/linked")).unwrap();
    symlink(&root, root.join("Work/cycle")).unwrap();
    symlink(directory.path().join("missing"), root.join("Work/dangling")).unwrap();
    let app = tauri::test::mock_app();
    app.manage(WorkspaceState::new(root));
    let folders = list_conversation_folders(app.state()).unwrap();
    assert_eq!(folders.into_iter().map(|folder| folder.path).collect::<Vec<_>>(), ["Work", "Work/Real"]);
}

#[test]
fn folder_and_conversation_commands_reject_symlink_ancestors_without_touching_targets() {
    let directory = tempfile::tempdir().unwrap();
    let root = directory.path().join("workspace");
    let outside = directory.path().join("outside");
    ensure_layout(&root).unwrap();
    fs::create_dir_all(root.join("Work/Real")).unwrap();
    fs::create_dir_all(outside.join("Child")).unwrap();
    fs::write(outside.join("Child/keep.txt"), "Keep this content").unwrap();
    symlink(&outside, root.join("Link")).unwrap();
    symlink(&outside, root.join("Work/linked")).unwrap();
    symlink(directory.path().join("missing"), root.join("Work/dangling")).unwrap();
    let app = tauri::test::mock_app();
    app.manage(WorkspaceState::new(root.clone()));
    app.manage(UnlockedChats::default());
    let chat = create_conversation(new_conversation(""), app.state()).unwrap();
    let original_path = raw_for_id(&root, &chat.meta.id).unwrap().0;
    let original = fs::read(&original_path).unwrap();
    for folder in ["Link", "Work/linked", "Work/linked/Child", "Work/dangling"] {
        assert!(create_conversation_folder(folder.into(), "New".into(), app.state()).unwrap_err().contains("symbolic"));
        assert!(rename_conversation_folder(folder.into(), "Renamed".into(), app.state()).unwrap_err().contains("symbolic"));
        assert!(move_conversation_folder(folder.into(), "Work/Real".into(), app.state()).unwrap_err().contains("symbolic"));
        assert!(delete_conversation_folder(folder.into(), app.state()).unwrap_err().contains("symbolic"));
        assert!(create_conversation(new_conversation(folder), app.state()).unwrap_err().contains("symbolic"));
        assert!(move_conversation_to_folder(chat.meta.id.clone(), folder.into(), app.state(), app.state()).unwrap_err().contains("symbolic"));
        let mut edited = chat.clone();
        edited.meta.folder = folder.into();
        assert!(save_conversation(edited, app.state(), app.state()).unwrap_err().contains("symbolic"));
    }
    assert!(move_conversation_folder("Work/Real".into(), "Work/linked".into(), app.state()).unwrap_err().contains("symbolic"));
    assert!(root.join("Work/Real").is_dir());
    assert_eq!(fs::read(&original_path).unwrap(), original);
    assert_eq!(fs::read_to_string(outside.join("Child/keep.txt")).unwrap(), "Keep this content");
    assert_eq!(fs::read_dir(&outside).unwrap().count(), 1);
    assert_eq!(fs::read_dir(outside.join("Child")).unwrap().count(), 1);
    assert!(!directory.path().join("missing").exists());
}

#[test]
fn archive_scans_and_destinations_reject_a_symlink_without_moving_the_conversation() {
    let directory = tempfile::tempdir().unwrap();
    let root = directory.path().join("workspace");
    let outside = directory.path().join("outside");
    ensure_layout(&root).unwrap();
    fs::create_dir(&outside).unwrap();
    let app = tauri::test::mock_app();
    app.manage(WorkspaceState::new(root.clone()));
    let chat = create_conversation(new_conversation(""), app.state()).unwrap();
    let source = raw_for_id(&root, &chat.meta.id).unwrap().0;
    fs::remove_dir(archive_dir(&root)).unwrap();
    symlink(&outside, archive_dir(&root)).unwrap();
    assert!(files(&root).unwrap_err().contains("symbolic"));
    assert!(set_conversation_archived(chat.meta.id.clone(), true, app.state()).unwrap_err().contains("symbolic"));
    assert!(source.is_file());
    assert_eq!(fs::read_dir(&outside).unwrap().count(), 0);
}
