use crate::{
    conversations::{atomic_write_bytes, load_from_root, raw_for_id, require_editable, Attachment, Conversation},
    crypto::{decrypt_asset, encrypt_asset, UnlockedChats},
    state::WorkspaceState,
};
use std::{
    collections::HashMap,
    fs,
    path::{Path, PathBuf},
};
use base64::{engine::general_purpose::STANDARD, Engine as _};
use tauri::State;
use uuid::Uuid;

fn safe_name(path: &Path) -> String {
    path.file_name()
        .and_then(|value| value.to_str())
        .unwrap_or("attachment")
        .chars()
        .map(|ch| {
            if ch.is_alphanumeric() || matches!(ch, '.' | '-' | '_') {
                ch
            } else {
                '_'
            }
        })
        .collect()
}
fn unique_target(directory: &Path, name: &str) -> PathBuf {
    let first = directory.join(name);
    if !first.exists() {
        return first;
    }
    let path = Path::new(name);
    let stem = path
        .file_stem()
        .and_then(|v| v.to_str())
        .unwrap_or("attachment");
    let ext = path
        .extension()
        .and_then(|v| v.to_str())
        .map(|v| format!(".{v}"))
        .unwrap_or_default();
    for index in 2..10000 {
        let candidate = directory.join(format!("{stem}-{index}{ext}"));
        if !candidate.exists() {
            return candidate;
        }
    }
    directory.join(format!("{}-{name}", Uuid::new_v4()))
}

pub(crate) fn copy_assets_for_fork(
    root: &Path,
    parent_id: &str,
    fork: &mut Conversation,
    parent_encrypted: bool,
    fork_encrypted: bool,
    unlocks: &UnlockedChats,
) -> Result<(), String> {
    let directory = root.join("assets").join(&fork.meta.id);
    let mut copied = HashMap::<String, String>::new();
    for message in &mut fork.messages {
        for attachment in &mut message.attachments {
            if !attachment.copied {
                continue;
            }
            if let Some(relative) = copied.get(&attachment.path) {
                attachment.path = relative.clone();
                continue;
            }
            let source = root.join(&attachment.path);
            if !source.is_file() {
                return Err(format!("Copied attachment is missing: {}", attachment.name));
            }
            fs::create_dir_all(&directory).map_err(|e| e.to_string())?;
            let target = unique_target(&directory, &safe_name(Path::new(&attachment.name)));
            let bytes = fs::read(&source).map_err(|e| e.to_string())?;
            let plaintext = if parent_encrypted {
                decrypt_asset(parent_id, &bytes, unlocks)?
            } else {
                bytes
            };
            let output = if fork_encrypted {
                encrypt_asset(&fork.meta.id, &plaintext, unlocks)?
            } else {
                plaintext
            };
            atomic_write_bytes(&target, &output)?;
            let relative = target
                .strip_prefix(root)
                .map_err(|e| e.to_string())?
                .to_string_lossy()
                .replace('\\', "/");
            copied.insert(attachment.path.clone(), relative.clone());
            attachment.path = relative;
        }
    }
    fork.meta.attachment_count = fork
        .messages
        .iter()
        .map(|message| message.attachments.len())
        .sum();
    Ok(())
}

#[tauri::command]
pub(crate) fn attach_file(
    conversation_id: String,
    source: String,
    copy: bool,
    workspace: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Attachment, String> {
    let source_path = PathBuf::from(&source);
    if !source_path.is_file() {
        return Err("Attachment source is not a file.".into());
    }
    let name = safe_name(&source_path);
    let id = Uuid::new_v4().to_string();
    if !copy {
        return Ok(Attachment {
            id,
            name,
            kind: "file".into(),
            path: source,
            copied: false,
        });
    }
    let root = workspace.root()?;
    let (_, meta, _) = raw_for_id(&root, &conversation_id)?;
    require_editable(&meta)?;
    let directory = root.join("assets").join(&conversation_id);
    fs::create_dir_all(&directory).map_err(|e| e.to_string())?;
    let target = unique_target(&directory, &name);
    let bytes = fs::read(&source_path).map_err(|e| e.to_string())?;
    if meta.encrypted {
        atomic_write_bytes(&target, &encrypt_asset(&conversation_id, &bytes, &unlocks)?)?
    } else {
        atomic_write_bytes(&target, &bytes)?
    }
    let relative = target
        .strip_prefix(&root)
        .map_err(|e| e.to_string())?
        .to_string_lossy()
        .replace('\\', "/");
    Ok(Attachment {
        id,
        name,
        kind: "file".into(),
        path: relative,
        copied: true,
    })
}

#[tauri::command]
pub(crate) fn attach_image(
    conversation_id: String,
    image_data: String,
    mime_type: String,
    workspace: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Attachment, String> {
    let extension = match mime_type.as_str() {
        "image/png" => "png",
        "image/jpeg" => "jpg",
        "image/webp" => "webp",
        "image/gif" => "gif",
        _ => return Err("Unsupported image type. Use PNG, JPEG, WebP, or GIF.".into()),
    };
    if image_data.len() > 14_000_000 {
        return Err("Image is too large (maximum 10 MB).".into());
    }
    let bytes = STANDARD.decode(image_data).map_err(|_| "Invalid image data.".to_string())?;
    if bytes.len() > 10_000_000 {
        return Err("Image is too large (maximum 10 MB).".into());
    }
    let valid = match extension {
        "png" => bytes.starts_with(b"\x89PNG\r\n\x1a\n"),
        "jpg" => bytes.starts_with(b"\xff\xd8\xff"),
        "webp" => bytes.starts_with(b"RIFF") && bytes.get(8..12) == Some(b"WEBP"),
        "gif" => bytes.starts_with(b"GIF87a") || bytes.starts_with(b"GIF89a"),
        _ => false,
    };
    if !valid { return Err("Image content does not match its file type.".into()); }
    let root = workspace.root()?;
    let (_, meta, _) = raw_for_id(&root, &conversation_id)?;
    require_editable(&meta)?;
    let directory = root.join("assets").join(&conversation_id);
    fs::create_dir_all(&directory).map_err(|error| error.to_string())?;
    let name = format!("pasted-{}.{}", Uuid::new_v4(), extension);
    let target = directory.join(&name);
    let output = if meta.encrypted { encrypt_asset(&conversation_id, &bytes, &unlocks)? } else { bytes };
    atomic_write_bytes(&target, &output)?;
    Ok(Attachment { id: Uuid::new_v4().to_string(), name, kind: "image".into(), path: target.strip_prefix(&root).map_err(|error| error.to_string())?.to_string_lossy().replace('\\', "/"), copied: true })
}

#[tauri::command]
pub(crate) fn read_image_attachment(
    conversation_id: String,
    attachment_id: String,
    workspace: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<String, String> {
    let root = workspace.root()?;
    let (_, meta, _) = raw_for_id(&root, &conversation_id)?;
    let conversation = if meta.encrypted {
        crate::crypto::load_unlocked(&root, &conversation_id, &unlocks)?
    } else {
        load_from_root(&root, &conversation_id)?
    };
    let attachment = conversation.messages.iter().flat_map(|message| &message.attachments)
        .find(|attachment| attachment.id == attachment_id)
        .ok_or("Image attachment not found.")?;
    if !attachment.copied { return Err("Linked images cannot be previewed here.".into()); }
    let mime = match Path::new(&attachment.name).extension().and_then(|extension| extension.to_str()).unwrap_or("").to_ascii_lowercase().as_str() {
        "png" => "image/png", "jpg" | "jpeg" => "image/jpeg", "webp" => "image/webp", "gif" => "image/gif",
        _ => return Err("Attachment is not a supported image.".into()),
    };
    let relative = Path::new(&attachment.path);
    let expected = Path::new("assets").join(&conversation_id);
    if !relative.starts_with(&expected) || relative.components().any(|part| matches!(part, std::path::Component::ParentDir | std::path::Component::RootDir | std::path::Component::Prefix(_))) {
        return Err("Invalid image attachment path.".into());
    }
    let bytes = fs::read(root.join(relative)).map_err(|error| error.to_string())?;
    let bytes = if meta.encrypted { decrypt_asset(&conversation_id, &bytes, &unlocks)? } else { bytes };
    if bytes.len() > 10_000_000 { return Err("Image is too large to preview.".into()); }
    Ok(format!("data:{mime};base64,{}", STANDARD.encode(bytes)))
}
