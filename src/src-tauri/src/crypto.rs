use argon2::{Algorithm, Argon2, Params, Version};
use base64::{engine::general_purpose::STANDARD, Engine as _};
use chacha20poly1305::{
    aead::{rand_core::RngCore, Aead, AeadCore, KeyInit, OsRng, Payload},
    XChaCha20Poly1305, XNonce,
};
use serde::{Deserialize, Serialize};
use std::{collections::HashMap, sync::Mutex};
use tauri::State;
use zeroize::Zeroizing;

use crate::{
    conversations::{
        atomic_write, atomic_write_bytes, load_from_root, parse_body, raw_for_id, render_body,
        render_frontmatter, require_editable, Conversation, CryptoMetadata,
    },
    conversation_format::FORMAT_VERSION,
    state::WorkspaceState,
};

const SALT_LEN: usize = 16;

#[derive(Default)]
pub(crate) struct UnlockedChats {
    keys: Mutex<HashMap<String, Zeroizing<Vec<u8>>>>,
}

#[derive(Serialize, Deserialize)]
struct EncryptedPayload {
    nonce: String,
    ciphertext: String,
}

fn derive(password: &str, salt: &[u8]) -> Result<Zeroizing<Vec<u8>>, String> {
    let params = Params::new(64 * 1024, 3, 4, Some(32)).map_err(|e| e.to_string())?;
    let argon = Argon2::new(Algorithm::Argon2id, Version::V0x13, params);
    let mut key = Zeroizing::new(vec![0u8; 32]);
    argon
        .hash_password_into(password.as_bytes(), salt, &mut key)
        .map_err(|_| "Could not derive encryption key.".to_string())?;
    Ok(key)
}
fn encrypt(key: &[u8], nonce: &[u8], plaintext: &[u8], aad: &[u8]) -> Result<Vec<u8>, String> {
    let nonce = checked_nonce(nonce)?;
    XChaCha20Poly1305::new_from_slice(key)
        .map_err(|_| "Invalid encryption key.".to_string())?
        .encrypt(
            &nonce,
            Payload {
                msg: plaintext,
                aad,
            },
        )
        .map_err(|_| "Could not encrypt conversation.".into())
}
fn decrypt(key: &[u8], nonce: &[u8], ciphertext: &[u8], aad: &[u8]) -> Result<Vec<u8>, String> {
    let nonce = checked_nonce(nonce)?;
    XChaCha20Poly1305::new_from_slice(key)
        .map_err(|_| "Invalid encryption key.".to_string())?
        .decrypt(
            &nonce,
            Payload {
                msg: ciphertext,
                aad,
            },
        )
        .map_err(|_| "Incorrect password or damaged encrypted conversation.".into())
}

fn checked_nonce(value: &[u8]) -> Result<XNonce, String> {
    let bytes: [u8; 24] = value.try_into().map_err(|_| "Invalid encryption nonce: expected 24 bytes.")?;
    Ok(bytes.into())
}
fn key_aad(id: &str) -> Vec<u8> {
    format!("chatmark:key:{id}:v1").into_bytes()
}
fn body_aad(id: &str) -> Vec<u8> {
    format!("chatmark:body:{id}:v1").into_bytes()
}
fn payload_block(value: &EncryptedPayload) -> Result<String, String> {
    Ok(format!(
        "```chatmark-encrypted\n{}\n```\n",
        serde_json::to_string(value).map_err(|e| e.to_string())?
    ))
}
fn parse_payload(body: &str) -> Result<EncryptedPayload, String> {
    let body = body.trim_start_matches(['\r', '\n']);
    let json = body
        .strip_prefix("```chatmark-encrypted\n")
        .and_then(|v| {
            v.strip_suffix("\n```\n")
                .or_else(|| v.strip_suffix("\n```"))
        })
        .ok_or("Invalid encrypted conversation block.")?;
    serde_json::from_str(json).map_err(|e| e.to_string())
}
fn encrypt_body(conversation: &Conversation, key: &[u8]) -> Result<String, String> {
    let nonce = XChaCha20Poly1305::generate_nonce(&mut OsRng);
    let ciphertext = encrypt(
        key,
        &nonce,
        render_body(conversation)?.as_bytes(),
        &body_aad(&conversation.meta.id),
    )?;
    payload_block(&EncryptedPayload {
        nonce: STANDARD.encode(nonce),
        ciphertext: STANDARD.encode(ciphertext),
    })
}
fn unlocked_key(unlocks: &UnlockedChats, id: &str) -> Result<Zeroizing<Vec<u8>>, String> {
    unlocks
        .keys
        .lock()
        .map_err(|_| "Unlock state is unavailable.".to_string())?
        .get(id)
        .map(|value| Zeroizing::new(value.to_vec()))
        .ok_or("Unlock this conversation first.".into())
}

pub(crate) fn load_unlocked(
    root: &std::path::Path,
    id: &str,
    unlocks: &UnlockedChats,
) -> Result<Conversation, String> {
    let (_, meta, body) = raw_for_id(root, id)?;
    if !meta.encrypted {
        return load_from_root(root, id);
    }
    let key = unlocked_key(unlocks, id)?;
    let payload = parse_payload(&body)?;
    let nonce = STANDARD
        .decode(payload.nonce)
        .map_err(|_| "Invalid encrypted nonce.".to_string())?;
    let ciphertext = STANDARD
        .decode(payload.ciphertext)
        .map_err(|_| "Invalid encrypted payload.".to_string())?;
    let plaintext = decrypt(&key, &nonce, &ciphertext, &body_aad(id))?;
    let markdown = String::from_utf8(plaintext)
        .map_err(|_| "Encrypted conversation is not valid UTF-8.".to_string())?;
    parse_body(meta, &markdown)
}

pub(crate) fn save_unlocked(
    root: &std::path::Path,
    conversation: &Conversation,
    unlocks: &UnlockedChats,
) -> Result<(), String> {
    let (path, _, _) = raw_for_id(root, &conversation.meta.id)?;
    let key = unlocked_key(unlocks, &conversation.meta.id)?;
    if conversation.meta.chatmark_version != FORMAT_VERSION {
        return Err("Unsupported Chatmark format version.".into());
    }
    let mut output = render_frontmatter(&conversation.meta)?;
    output.push_str(&encrypt_body(conversation, &key)?);
    atomic_write(&path, &output)
}

pub(crate) fn encrypt_asset(
    id: &str,
    bytes: &[u8],
    unlocks: &UnlockedChats,
) -> Result<Vec<u8>, String> {
    let key = unlocked_key(unlocks, id)?;
    let nonce = XChaCha20Poly1305::generate_nonce(&mut OsRng);
    let encrypted = encrypt(
        &key,
        &nonce,
        bytes,
        format!("chatmark:asset:{id}:v1").as_bytes(),
    )?;
    let mut output = b"CHATMARK-ASSET-V1\n".to_vec();
    output.extend_from_slice(&nonce);
    output.extend_from_slice(&encrypted);
    Ok(output)
}
pub(crate) fn decrypt_asset(
    id: &str,
    bytes: &[u8],
    unlocks: &UnlockedChats,
) -> Result<Vec<u8>, String> {
    let prefix = b"CHATMARK-ASSET-V1\n";
    if !bytes.starts_with(prefix) {
        return Ok(bytes.to_vec());
    }
    let payload = &bytes[prefix.len()..];
    if payload.len() < 24 {
        return Err("Invalid encrypted attachment.".into());
    }
    let key = unlocked_key(unlocks, id)?;
    decrypt(
        &key,
        &payload[..24],
        &payload[24..],
        format!("chatmark:asset:{id}:v1").as_bytes(),
    )
}
fn transform_assets(
    root: &std::path::Path,
    id: &str,
    encrypting: bool,
    unlocks: &UnlockedChats,
) -> Result<(), String> {
    let directory = crate::conversations::assets_dir(root).join(id);
    if !directory.exists() {
        return Ok(());
    }
    for entry in std::fs::read_dir(directory).map_err(|e| e.to_string())? {
        let path = entry.map_err(|e| e.to_string())?.path();
        if !path.is_file() {
            continue;
        }
        let bytes = std::fs::read(&path).map_err(|e| e.to_string())?;
        let next = if encrypting {
            if bytes.starts_with(b"CHATMARK-ASSET-V1\n") {
                continue;
            }
            encrypt_asset(id, &bytes, unlocks)?
        } else {
            decrypt_asset(id, &bytes, unlocks)?
        };
        atomic_write_bytes(&path, &next)?
    }
    Ok(())
}

#[tauri::command]
pub(crate) fn encrypt_conversation(
    id: String,
    password: String,
    workspace: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Conversation, String> {
    if password.is_empty() {
        return Err("Password cannot be empty.".into());
    }
    let root = workspace.root_for_conversation(&id)?;
    let (path, meta, _) = raw_for_id(&root, &id)?;
    if !meta.tasks.is_empty() {return Err("Delete scheduled tasks before encrypting this conversation.".into());}
    require_editable(&meta)?;
    let conversation = load_from_root(&root, &id)?;
    let encrypted = encrypt_new(&path, conversation, &password, &unlocks)?;
    transform_assets(&root, &id, true, &unlocks)?;
    Ok(encrypted)
}

pub(crate) fn encrypt_new(
    path: &std::path::Path,
    mut conversation: Conversation,
    password: &str,
    unlocks: &UnlockedChats,
) -> Result<Conversation, String> {
    if password.is_empty() {
        return Err("Password cannot be empty.".into());
    }
    if conversation.meta.chatmark_version != FORMAT_VERSION {
        return Err("Unsupported Chatmark format version.".into());
    }
    let id = conversation.meta.id.clone();
    let mut content_key = Zeroizing::new(vec![0u8; 32]);
    OsRng.fill_bytes(&mut content_key);
    let mut salt = [0u8; SALT_LEN];
    OsRng.fill_bytes(&mut salt);
    let wrap_key = derive(password, &salt)?;
    let nonce = XChaCha20Poly1305::generate_nonce(&mut OsRng);
    let wrapped = encrypt(&wrap_key, &nonce, &content_key, &key_aad(&id))?;
    conversation.meta.encrypted = true;
    conversation.meta.crypto = Some(CryptoMetadata {
        kdf: "argon2id".into(),
        cipher: "xchacha20-poly1305".into(),
        salt: STANDARD.encode(salt),
        wrap_nonce: STANDARD.encode(nonce),
        wrapped_content_key: STANDARD.encode(wrapped),
    });
    let mut output = render_frontmatter(&conversation.meta)?;
    output.push_str(&encrypt_body(&conversation, &content_key)?);
    atomic_write(path, &output)?;
    unlocks
        .keys
        .lock()
        .map_err(|_| "Unlock state is unavailable.".to_string())?
        .insert(id, content_key);
    Ok(conversation)
}

#[tauri::command]
pub(crate) fn unlock_conversation(
    id: String,
    password: String,
    workspace: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Conversation, String> {
    let root = workspace.root_for_conversation(&id)?;
    let (_, meta, _) = raw_for_id(&root, &id)?;
    let crypto = meta
        .crypto
        .as_ref()
        .ok_or("Conversation has no encryption metadata.")?;
    let salt = STANDARD
        .decode(&crypto.salt)
        .map_err(|_| "Invalid encryption salt.".to_string())?;
    let nonce = STANDARD
        .decode(&crypto.wrap_nonce)
        .map_err(|_| "Invalid key nonce.".to_string())?;
    let wrapped = STANDARD
        .decode(&crypto.wrapped_content_key)
        .map_err(|_| "Invalid wrapped key.".to_string())?;
    let wrap_key = derive(&password, &salt)?;
    let content_key = Zeroizing::new(decrypt(&wrap_key, &nonce, &wrapped, &key_aad(&id))?);
    unlocks
        .keys
        .lock()
        .map_err(|_| "Unlock state is unavailable.".to_string())?
        .insert(id.clone(), content_key);
    let result = load_unlocked(&root, &id, &unlocks);
    if result.is_err() {
        if let Ok(mut keys) = unlocks.keys.lock() {
            keys.remove(&id);
        }
    }
    result
}

#[tauri::command]
pub(crate) fn lock_conversation(id: String, unlocks: State<UnlockedChats>) -> Result<(), String> {
    unlocks
        .keys
        .lock()
        .map_err(|_| "Unlock state is unavailable.".to_string())?
        .remove(&id);
    Ok(())
}

#[tauri::command]
pub(crate) fn lock_all_conversations(unlocks: State<UnlockedChats>) -> Result<(), String> {
    lock_all(&unlocks)
}

pub(crate) fn lock_all(unlocks: &UnlockedChats) -> Result<(), String> {
    unlocks
        .keys
        .lock()
        .map_err(|_| "Unlock state is unavailable.".to_string())?
        .clear();
    Ok(())
}

#[tauri::command]
pub(crate) fn change_conversation_password(
    id: String,
    password: String,
    workspace: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<(), String> {
    if password.is_empty() {
        return Err("Password cannot be empty.".into());
    }
    let root = workspace.root_for_conversation(&id)?;
    let (path, mut meta, body) = raw_for_id(&root, &id)?;
    require_editable(&meta)?;
    let content_key = unlocked_key(&unlocks, &id)?;
    let mut salt = [0u8; SALT_LEN];
    OsRng.fill_bytes(&mut salt);
    let wrap_key = derive(&password, &salt)?;
    let nonce = XChaCha20Poly1305::generate_nonce(&mut OsRng);
    let wrapped = encrypt(&wrap_key, &nonce, &content_key, &key_aad(&id))?;
    meta.crypto = Some(CryptoMetadata {
        kdf: "argon2id".into(),
        cipher: "xchacha20-poly1305".into(),
        salt: STANDARD.encode(salt),
        wrap_nonce: STANDARD.encode(nonce),
        wrapped_content_key: STANDARD.encode(wrapped),
    });
    let mut output = render_frontmatter(&meta)?;
    output.push_str(&body);
    atomic_write(&path, &output)
}

#[tauri::command]
pub(crate) fn remove_conversation_encryption(
    id: String,
    workspace: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<Conversation, String> {
    let root = workspace.root_for_conversation(&id)?;
    let (path, meta, _) = raw_for_id(&root, &id)?;
    require_editable(&meta)?;
    let mut conversation = load_unlocked(&root, &id, &unlocks)?;
    transform_assets(&root, &id, false, &unlocks)?;
    conversation.meta.encrypted = false;
    conversation.meta.crypto = None;
    atomic_write(&path, &crate::conversations::render(&conversation)?)?;
    unlocks.keys.lock().ok().map(|mut keys| keys.remove(&id));
    Ok(conversation)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::conversations::{
        split_frontmatter, ContextSettings, ConversationMeta, Message, MessageRole, MessageState,
    };
    #[test]
    fn go_protection_fixture_unlocks_in_rust() {
        let root = tempfile::tempdir().unwrap();
        crate::conversations::ensure_layout(root.path()).unwrap();
        let path = root.path().join("fixture.md");
        let raw = include_str!("../../internal/conversation/testdata/go-protected.md");
        atomic_write(&path, raw).unwrap();
        let meta = crate::conversations::parse_meta(raw).unwrap();
        let crypto = meta.crypto.as_ref().unwrap();
        let salt = STANDARD.decode(&crypto.salt).unwrap();
        let nonce = STANDARD.decode(&crypto.wrap_nonce).unwrap();
        let wrapped = STANDARD.decode(&crypto.wrapped_content_key).unwrap();
        let derived = derive("fixture λ", &salt).unwrap();
        let key = decrypt(&derived, &nonce, &wrapped, &key_aad(&meta.id)).unwrap();
        let unlocks = UnlockedChats::default();
        unlocks.keys.lock().unwrap().insert(meta.id.clone(), Zeroizing::new(key));
        let mut chat = load_unlocked(root.path(), &meta.id, &unlocks).unwrap();
        assert_eq!(chat.messages[0].content, "Go body λ");
        let asset = STANDARD.decode(include_str!("../../internal/conversation/testdata/go-asset.b64").trim()).unwrap();
        assert_eq!(decrypt_asset(&meta.id, &asset, &unlocks).unwrap(), "Go asset λ".as_bytes());
        if let Some(directory) = std::env::var_os("CHATMARK_RUST_CRYPTO_FIXTURES") {
            let directory = std::path::PathBuf::from(directory);
            chat.messages[0].content = "Rust body λ".into();
            let path = directory.join("rust-protected.md");
            let chat = encrypt_new(&path, chat, "fixture λ", &unlocks).unwrap();
            let asset = encrypt_asset(&chat.meta.id, "Rust asset λ".as_bytes(), &unlocks).unwrap();
            std::fs::write(directory.join("rust-asset.b64"), format!("{}\n", STANDARD.encode(asset))).unwrap();
        }
    }
    #[test]
    fn malformed_nonce_lengths_return_errors_without_panicking() {
        for length in [0, 1, 23, 25, 4096] {
            let nonce = vec![0; length];
            assert!(decrypt(&[1; 32], &nonce, &[0; 32], b"aad").unwrap_err().contains("expected 24 bytes"));
            assert!(encrypt(&[1; 32], &nonce, b"content", b"aad").unwrap_err().contains("expected 24 bytes"));
        }
    }

    #[test]
    fn loading_a_damaged_body_nonce_returns_an_error_and_leaves_the_file_untouched() {
        let root = tempfile::tempdir().unwrap();
        crate::conversations::ensure_layout(root.path()).unwrap();
        let path = root.path().join("private.md");
        let chat: Conversation = serde_json::from_value(serde_json::json!({"chatmark_version":1,"id":"damaged-chat","title":"Private","created_at":"2026-10-29T00:00:00Z","updated_at":"2026-10-29T00:00:00Z"})).unwrap();
        let unlocks = UnlockedChats::default();
        let encrypted = encrypt_new(&path, chat, "password", &unlocks).unwrap();
        let original = std::fs::read_to_string(&path).unwrap();
        let (_, body) = split_frontmatter(&original).unwrap();
        let mut payload = parse_payload(body).unwrap();
        payload.nonce = STANDARD.encode([0]);
        let damaged = format!("{}{}", render_frontmatter(&encrypted.meta).unwrap(), payload_block(&payload).unwrap());
        atomic_write(&path, &damaged).unwrap();
        assert!(load_unlocked(root.path(), &encrypted.meta.id, &unlocks).unwrap_err().contains("expected 24 bytes"));
        assert_eq!(std::fs::read_to_string(&path).unwrap(), damaged);
        atomic_write(&path, &original).unwrap();
        assert!(load_unlocked(root.path(), &encrypted.meta.id, &unlocks).is_ok());
    }
    #[test]
    fn wrong_password_cannot_unwrap() {
        let salt = [3u8; 16];
        let nonce = [7u8; 24];
        let key = [9u8; 32];
        let wrapped = encrypt(&derive("right", &salt).unwrap(), &nonce, &key, b"aad").unwrap();
        assert!(decrypt(&derive("wrong", &salt).unwrap(), &nonce, &wrapped, b"aad").is_err())
    }
    #[test]
    fn encrypted_assets_round_trip() {
        let temp = tempfile::tempdir().unwrap();
        let id = "asset-chat";
        let directory = crate::conversations::assets_dir(temp.path()).join(id);
        std::fs::create_dir_all(&directory).unwrap();
        let path = directory.join("sample.txt");
        std::fs::write(&path, b"private attachment").unwrap();
        let unlocks = UnlockedChats::default();
        unlocks
            .keys
            .lock()
            .unwrap()
            .insert(id.into(), Zeroizing::new(vec![4u8; 32]));
        transform_assets(temp.path(), id, true, &unlocks).unwrap();
        let encrypted = std::fs::read(&path).unwrap();
        assert!(encrypted.starts_with(b"CHATMARK-ASSET-V1\n"));
        assert!(!String::from_utf8_lossy(&encrypted).contains("private attachment"));
        transform_assets(temp.path(), id, false, &unlocks).unwrap();
        assert_eq!(std::fs::read(&path).unwrap(), b"private attachment")
    }
    #[test]
    fn encrypted_file_contains_no_plaintext_and_unlocks_in_memory() {
        let temp = tempfile::tempdir().unwrap();
        crate::conversations::ensure_layout(temp.path()).unwrap();
        let path = temp.path().join("private.md");
        let conversation = Conversation {
            task_runs: vec![],
            meta: ConversationMeta {
                article_source: None,
                tasks: vec![],
                chatmark_version: 1,
                id: "secret-chat".into(),
                title: "Visible title".into(),
                created_at: "2026-01-01T00:00:00Z".into(),
                updated_at: "2026-01-01T00:00:00Z".into(),
                archived: false,
                encrypted: false,
                parent_conversation_id: None,
                forked_from_message_id: None,
                default_provider: None,
                default_model: None,
                thinking_mode: "off".into(),
                tags: vec![],
                pinned: false,
                folder: String::new(),
                attachment_count: 0,
                crypto: None,
            },
            system_prompt: "secret system".into(),
            messages: vec![Message {
                task_id: None, run_id: None,
                id: "m1".into(),
                role: MessageRole::User,
                content: "secret message".into(),
                reasoning: String::new(),
                created_at: "2026-01-01T00:00:00Z".into(),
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
                skill_ids: vec!["private-once".into()],
            }],
            context: ContextSettings { skill_ids: vec!["private-always".into()], ..ContextSettings::default() },
        };
        let unlocks = UnlockedChats::default();
        let encrypted = encrypt_new(&path, conversation, "correct horse", &unlocks).unwrap();
        let disk = std::fs::read_to_string(&path).unwrap();
        assert!(disk.contains("Visible title"));
        assert!(!disk.contains("secret message"));
        assert!(!disk.contains("private-once"));
        assert!(!disk.contains("private-always"));
        let loaded = load_unlocked(temp.path(), &encrypted.meta.id, &unlocks).unwrap();
        assert_eq!(loaded.messages[0].content, "secret message");
        assert_eq!(loaded.messages[0].skill_ids, vec!["private-once"]);
        assert_eq!(loaded.context.skill_ids, vec!["private-always"]);
        let payload = parse_payload(split_frontmatter(&disk).unwrap().1).unwrap();
        assert!(!payload.ciphertext.is_empty());

    }
}
