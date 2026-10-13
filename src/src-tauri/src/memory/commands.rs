use super::{MemoryAccess, MemoryEntry, MemoryWrite};
use crate::state::{WorkspaceRoot, WorkspaceState};
use tauri::State;
use tauri_plugin_opener::OpenerExt;

fn workspace(state: &WorkspaceState, expected: &str) -> Result<WorkspaceRoot, String> {
    let root = state.shared_root()?;
    if root.to_string_lossy() != expected {
        return Err("The workspace changed. Reopen Memory settings.".into());
    }
    Ok(root)
}

#[tauri::command]
pub(crate) async fn list_memory(
    state: State<'_, WorkspaceState>,
    workspace_root: String,
) -> Result<Vec<MemoryEntry>, String> {
    let root = workspace(&state, &workspace_root)?;
    tokio::task::spawn_blocking(move || super::list(&root, MemoryAccess::Settings))
        .await
        .map_err(|error| error.to_string())?
}

#[tauri::command]
pub(crate) async fn update_memory(
    state: State<'_, WorkspaceState>,
    workspace_root: String,
    input: MemoryWrite,
) -> Result<MemoryEntry, String> {
    if input.id.is_none() {
        return Err("Create memory through an explicitly requested chat tool call.".into());
    }
    let root = workspace(&state, &workspace_root)?;
    tokio::task::spawn_blocking(move || super::write(&root, input, MemoryAccess::Settings, None))
        .await
        .map_err(|error| error.to_string())?
}

#[tauri::command]
pub(crate) async fn remove_memory(
    state: State<'_, WorkspaceState>,
    workspace_root: String,
    id: String,
    expected_revision: String,
) -> Result<(), String> {
    let root = workspace(&state, &workspace_root)?;
    tokio::task::spawn_blocking(move || {
        super::delete(&root, &id, &expected_revision, MemoryAccess::Settings)
    })
    .await
    .map_err(|error| error.to_string())?
}

#[tauri::command]
pub(crate) fn open_memory_folder(
    app: tauri::AppHandle,
    state: State<WorkspaceState>,
    workspace_root: String,
) -> Result<(), String> {
    let root = workspace(&state, &workspace_root)?;
    let base = super::check_directory(&root)?;
    std::fs::create_dir_all(&base).map_err(|error| error.to_string())?;
    app.opener()
        .open_path(base.to_string_lossy().into_owned(), None::<&str>)
        .map_err(|error| error.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn settings_commands_reject_outdated_workspace_identity() {
        let root = tempfile::tempdir().unwrap();
        let state = WorkspaceState::new(root.path().to_path_buf());
        assert!(workspace(&state, "/other-workspace").is_err());
        assert!(workspace(&state, root.path().to_str().unwrap()).is_ok());
    }
}
