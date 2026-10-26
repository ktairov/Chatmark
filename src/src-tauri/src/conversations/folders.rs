use std::{fs, path::Path};
use tauri::State;
use crate::state::WorkspaceState;
use super::{
    archive_dir, assets_dir, checked_directory, collect_markdown_files, files, folder_for_path, now,
    parse_meta, require_layout, split_frontmatter, user_folder_roots,
    scan_entry, validate_folder_name, validate_folder_path, write_raw, FolderEntry, PATHS,
};

fn collect_folders(
    base: &Path,
    directory: &Path,
    result: &mut Vec<FolderEntry>,
) -> Result<(), String> {
    if !directory.exists() {
        return Ok(());
    }
    for entry in fs::read_dir(directory).map_err(|error| error.to_string())? {
        let Some((entry, file_type)) = scan_entry(entry, directory)? else { continue; };
        if !file_type.is_dir() {
            continue;
        }
        let path = entry.path();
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
    let root = state.read_root()?;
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
    let path = checked_directory(&root, &relative)?;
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

pub(super) fn remap_folder(folder: &str, from: &str, to: &str) -> Option<String> {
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

pub(super) fn relocate_conversation_folder(
    root: &Path,
    relative: &Path,
    destination_relative: &Path,
) -> Result<FolderEntry, String> {
    if relative.as_os_str().is_empty() {
        return Err("The workspace root cannot be moved.".into());
    }
    validate_folder_path(&destination_relative.to_string_lossy())?;
    let relative = validate_folder_path(&relative.to_string_lossy())?;
    let source = checked_directory(root, &relative)?;
    if !source.is_dir() {
        return Err("Folder not found.".into());
    }
    let name = destination_relative
        .file_name()
        .and_then(|value| value.to_str())
        .ok_or("Invalid folder name.")?;
    let destination = checked_directory(root, destination_relative)?;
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
    PATHS.relocate(root, &source, &destination);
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
    let source = checked_directory(&root, &relative)?;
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
    PATHS.forget_path(&root, &source);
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
