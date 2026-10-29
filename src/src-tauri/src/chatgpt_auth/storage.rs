use super::Registration;
use serde::{Deserialize, Serialize};
use std::{
    collections::BTreeMap,
    fs::{self, File, OpenOptions},
    io::{Read, Write},
    path::Path,
    time::Duration,
};
use tauri::{AppHandle, Manager};
use zeroize::Zeroizing;

#[derive(Default, Serialize, Deserialize)]
#[serde(default)]
struct AuthFile {
    host_id: Option<String>,
    registrations: BTreeMap<String, Registration>,
}

fn protect_directory(directory: &Path) -> Result<(), String> {
    if fs::symlink_metadata(directory).is_ok_and(|metadata| metadata.file_type().is_symlink()) {
        return Err("ChatGPT credential folder cannot be a symbolic link.".into());
    }
    fs::create_dir_all(directory).map_err(|_| "Cannot create ChatGPT credential folder.")?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::{MetadataExt, PermissionsExt};
        let metadata =
            fs::metadata(directory).map_err(|_| "Cannot inspect ChatGPT credential folder.")?;
        if metadata.uid() != unsafe { libc::geteuid() } {
            return Err("ChatGPT credential folder must belong to the current user.".into());
        }
        fs::set_permissions(directory, fs::Permissions::from_mode(0o700))
            .map_err(|_| "Cannot protect ChatGPT credential folder.")?;
    }
    #[cfg(not(unix))]
    {
        return Err(
            "Protected ChatGPT credential files are currently supported only on Unix systems."
                .into(),
        );
    }
    Ok(())
}

fn credential_file(path: &Path) -> Result<Option<File>, String> {
    let mut options = OpenOptions::new();
    options.read(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        options.custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK);
    }
    let file = match options.open(path) {
        Ok(file) => file,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Ok(None),
        Err(_) => return Err("Cannot open auth.json. Symbolic links are not allowed.".into()),
    };
    let metadata = file.metadata().map_err(|_| "Cannot inspect auth.json.")?;
    if !metadata.is_file() {
        return Err("auth.json must be a regular file.".into());
    }
    #[cfg(unix)]
    {
        use std::os::unix::fs::{MetadataExt, PermissionsExt};
        if metadata.uid() != unsafe { libc::geteuid() } || metadata.nlink() != 1 {
            return Err("auth.json must be an owner-only file without hard links.".into());
        }
        file.set_permissions(fs::Permissions::from_mode(0o600))
            .map_err(|_| "Cannot protect auth.json.")?;
    }
    Ok(Some(file))
}

fn read_bytes(directory: &Path) -> Result<Option<Zeroizing<Vec<u8>>>, String> {
    protect_directory(directory)?;
    let Some(file) = credential_file(&directory.join("auth.json"))? else {
        return Ok(None);
    };
    let mut bytes = Zeroizing::new(Vec::new());
    file.take(2_097_153)
        .read_to_end(&mut bytes)
        .map_err(|_| "Cannot read auth.json.")?;
    if bytes.len() > 2_097_152 {
        return Err("auth.json exceeds the credential storage limit.".into());
    }
    Ok(Some(bytes))
}

fn read_auth(directory: &Path) -> Result<AuthFile, String> {
    let Some(bytes) = read_bytes(directory)? else {
        return Ok(AuthFile::default());
    };
    let auth: AuthFile=serde_json::from_slice(&bytes).map_err(|_| "Invalid auth.json. Existing credentials were not changed; restore the file before continuing.")?;
    if auth
        .host_id
        .as_deref()
        .is_some_and(|host| !valid_host(host))
    {
        return Err(
            "Invalid host identity in auth.json. Existing credentials were not changed.".into(),
        );
    }
    Ok(auth)
}

fn write_auth(directory: &Path, auth: &AuthFile) -> Result<(), String> {
    protect_directory(directory)?;
    // Inspect an existing target without following links before atomic replacement.
    let _ = credential_file(&directory.join("auth.json"))?;
    let bytes = Zeroizing::new(
        serde_json::to_vec(auth).map_err(|_| "Cannot serialize ChatGPT credentials.")?,
    );
    if bytes.len() > 2_097_152 {
        return Err("ChatGPT credentials exceed the storage limit.".into());
    }
    let mut temp =
        tempfile::NamedTempFile::new_in(directory).map_err(|_| "Cannot prepare auth.json.")?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        temp.as_file()
            .set_permissions(fs::Permissions::from_mode(0o600))
            .map_err(|_| "Cannot protect temporary credentials.")?;
    }
    temp.write_all(&bytes)
        .map_err(|_| "Cannot write auth.json.")?;
    temp.as_file()
        .sync_all()
        .map_err(|_| "Cannot synchronize auth.json.")?;
    temp.persist(directory.join("auth.json"))
        .map_err(|_| "Cannot replace auth.json atomically.")?;
    File::open(directory)
        .and_then(|directory| directory.sync_all())
        .map_err(|_| "Cannot synchronize the credential directory.")?;
    let verified = read_bytes(directory)?.ok_or("Cannot verify auth.json after saving.")?;
    if *verified != *bytes {
        return Err("Credential verification failed after saving auth.json.".into());
    }
    Ok(())
}

fn valid_host(host: &str) -> bool {
    host.strip_prefix("urn:uuid:")
        .is_some_and(|id| uuid::Uuid::parse_str(id).is_ok())
}

// Callers hold the cross-process lock while loading or replacing credentials.
pub(super) fn load(directory: &Path, id: &str) -> Result<Option<Registration>, String> {
    uuid::Uuid::parse_str(id).map_err(|_| "Invalid ChatGPT provider ID.")?;
    Ok(read_auth(directory)?.registrations.remove(id))
}

pub(super) fn save(directory: &Path, id: &str, registration: &Registration) -> Result<(), String> {
    uuid::Uuid::parse_str(id).map_err(|_| "Invalid ChatGPT provider ID.")?;
    let mut auth = read_auth(directory)?;
    auth.registrations.insert(id.into(), registration.clone());
    write_auth(directory, &auth)
}

pub(super) fn host_id(directory: &Path) -> Result<String, String> {
    let mut auth = read_auth(directory)?;
    if let Some(host) = &auth.host_id {
        return Ok(host.clone());
    }
    let host = format!("urn:uuid:{}", uuid::Uuid::new_v4());
    auth.host_id = Some(host.clone());
    write_auth(directory, &auth)?;
    Ok(host)
}

pub(super) fn directory(app: &AppHandle) -> Result<std::path::PathBuf, String> {
    app.path()
        .app_config_dir()
        .map_err(|_| "Chatmark application settings are unavailable.".into())
}

fn lock_file(directory: &Path) -> Result<File, String> {
    if fs::symlink_metadata(directory).is_ok_and(|metadata| metadata.file_type().is_symlink()) {
        return Err("ChatGPT authentication folder cannot be a symbolic link.".into());
    }
    fs::create_dir_all(directory)
        .map_err(|_| "Cannot create ChatGPT authentication folder.".to_string())?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        fs::set_permissions(directory, fs::Permissions::from_mode(0o700))
            .map_err(|_| "Cannot protect ChatGPT authentication folder.".to_string())?;
    }
    let path = directory.join("session.lock");
    if fs::symlink_metadata(&path).is_ok_and(|metadata| metadata.file_type().is_symlink()) {
        return Err("ChatGPT authentication lock cannot be a symbolic link.".into());
    }
    let mut options = OpenOptions::new();
    options.read(true).write(true).create(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        options.mode(0o600).custom_flags(libc::O_NOFOLLOW);
    }
    options
        .open(path)
        .map_err(|_| "Cannot open ChatGPT authentication lock.".into())
}

pub(super) async fn lock_at(directory: &Path) -> Result<File, String> {
    lock_named(directory, "chatgpt-auth", Duration::from_secs(10)).await
}

pub(super) async fn provider_lock(directory: &Path, id: &str) -> Result<File, String> {
    uuid::Uuid::parse_str(id).map_err(|_| "Invalid ChatGPT provider ID.")?;
    lock_named(directory, &format!("chatgpt-auth/{id}"), Duration::from_secs(120)).await
}

async fn lock_named(directory: &Path, name: &str, timeout: Duration) -> Result<File, String> {
    protect_directory(directory)?;
    // Validate every parent before opening a provider-specific lock.
    protect_directory(&directory.join("chatgpt-auth"))?;
    let file = lock_file(&directory.join(name))?;
    let started = std::time::Instant::now();
    loop {
        if file.try_lock().is_ok() {
            return Ok(file);
        }
        if started.elapsed() >= timeout {
            return Err(
                "Another ChatGPT account operation is in progress. Finish or cancel it first."
                    .into(),
            );
        }
        tokio::time::sleep(std::time::Duration::from_millis(100)).await;
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    fn host() -> String {
        format!("urn:uuid:{}", uuid::Uuid::nil())
    }
    fn registration() -> Registration {
        Registration {
            generation: String::new(),
            identity: None,
            client_id: "oaiapp_file_test".into(),
            host_id: host(),
            tokens: Some(super::super::Tokens {
                access: "test-access".into(),
                refresh: Some("test-refresh".into()),
                id_token: Some("test-id".into()),
                scopes: vec!["chatgpt.tokens.use.direct".into()],
                expires_at: 12345,
                earliest_refresh_at: None,
            }),
        }
    }

    #[test]
    fn reads_saved_accounts_and_protects_files_without_writing_on_a_missing_lookup() {
        let directory = tempfile::tempdir().unwrap();
        let id = uuid::Uuid::new_v4().to_string();
        assert!(load(directory.path(), &id).unwrap().is_none());
        assert!(!directory.path().join("auth.json").exists());
        save(directory.path(), &id, &registration()).unwrap();
        assert_eq!(
            load(directory.path(), &id)
                .unwrap()
                .unwrap()
                .tokens
                .as_ref()
                .unwrap()
                .access,
            "test-access"
        );
        assert!(load(directory.path(), &uuid::Uuid::new_v4().to_string())
            .unwrap()
            .is_none());
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            assert_eq!(
                fs::metadata(directory.path()).unwrap().permissions().mode() & 0o777,
                0o700
            );
            assert_eq!(
                fs::metadata(directory.path().join("auth.json"))
                    .unwrap()
                    .permissions()
                    .mode()
                    & 0o777,
                0o600
            );
        }
        assert_eq!(fs::read_dir(directory.path()).unwrap().count(), 1);
    }

    #[test]
    fn host_identity_survives_saves_and_is_not_regenerated_for_existing_files() {
        let directory = tempfile::tempdir().unwrap();
        let first = host_id(directory.path()).unwrap();
        assert!(valid_host(&first));
        save(
            directory.path(),
            &uuid::Uuid::new_v4().to_string(),
            &registration(),
        )
        .unwrap();
        assert_eq!(host_id(directory.path()).unwrap(), first);
    }

    #[test]
    fn obsolete_fields_are_ignored_without_changing_host_or_accounts() {
        let directory = tempfile::tempdir().unwrap();
        let id = uuid::Uuid::new_v4().to_string();
        let file = directory.path().join("auth.json");
        let value = serde_json::json!({"host_id":host(),"registrations":{id.clone():registration()},"legacy_checked":[id.clone()],"legacy_cleanup":["host-id"]});
        fs::write(&file, value.to_string()).unwrap();
        let mut loaded = load(directory.path(), &id).unwrap().unwrap();
        assert_eq!(host_id(directory.path()).unwrap(), host());
        assert_eq!(loaded.client_id, "oaiapp_file_test");
        assert_eq!(
            loaded.tokens.as_ref().unwrap().refresh.as_deref(),
            Some("test-refresh")
        );
        loaded.tokens = None;
        save(directory.path(), &id, &loaded).unwrap();
        let stored = load(directory.path(), &id).unwrap().unwrap();
        assert!(stored.tokens.is_none());
        assert_eq!(stored.client_id, loaded.client_id);
        assert_eq!(host_id(directory.path()).unwrap(), host());
        let saved: serde_json::Value = serde_json::from_slice(&fs::read(file).unwrap()).unwrap();
        assert!(saved.get("legacy_checked").is_none());
        assert!(saved.get("legacy_cleanup").is_none());
    }

    #[test]
    fn corruption_and_invalid_host_are_not_overwritten_or_exposed() {
        for contents in [
            "{invalid-private-value",
            r#"{"host_id":"invalid-private-value"}"#,
        ] {
            let directory = tempfile::tempdir().unwrap();
            let file = directory.path().join("auth.json");
            let id = uuid::Uuid::new_v4().to_string();
            fs::write(&file, contents).unwrap();
            assert!(!load(directory.path(), &id)
                .err()
                .unwrap()
                .contains("private-value"));
            assert!(save(directory.path(), &id, &registration()).is_err());
            assert!(host_id(directory.path()).is_err());
            assert_eq!(fs::read_to_string(file).unwrap(), contents);
        }
    }

    #[test]
    fn oversized_reads_and_writes_do_not_replace_existing_credentials() {
        let directory = tempfile::tempdir().unwrap();
        let id = uuid::Uuid::new_v4().to_string();
        let file = directory.path().join("auth.json");
        save(directory.path(), &id, &registration()).unwrap();
        let before = fs::read(&file).unwrap();
        let mut too_large = registration();
        too_large.tokens.as_mut().unwrap().access = "x".repeat(2_097_152);
        assert!(save(directory.path(), &id, &too_large).is_err());
        assert_eq!(fs::read(&file).unwrap(), before);
        fs::write(&file, vec![b'x'; 2_097_153]).unwrap();
        assert!(load(directory.path(), &id).is_err());
        assert_eq!(fs::metadata(file).unwrap().len(), 2_097_153);
    }

    #[cfg(unix)]
    #[test]
    fn credential_symlinks_and_hard_links_cannot_read_or_replace_external_files() {
        let directory = tempfile::tempdir().unwrap();
        let outside = tempfile::tempdir().unwrap();
        let target = outside.path().join("secret");
        fs::write(&target, b"untouched").unwrap();
        let path = directory.path().join("auth.json");
        let id = uuid::Uuid::new_v4().to_string();
        std::os::unix::fs::symlink(&target, &path).unwrap();
        assert!(load(directory.path(), &id).is_err());
        assert!(save(directory.path(), &id, &registration()).is_err());
        fs::remove_file(&path).unwrap();
        fs::hard_link(&target, &path).unwrap();
        assert!(load(directory.path(), &id).is_err());
        assert!(save(directory.path(), &id, &registration()).is_err());
        assert_eq!(fs::read(target).unwrap(), b"untouched");
    }

    #[tokio::test]
    async fn concurrent_file_updates_preserve_separate_accounts_under_the_process_lock() {
        let directory = tempfile::tempdir().unwrap();
        let mut handles = Vec::new();
        for _ in 0..4 {
            let path = directory.path().to_path_buf();
            handles.push(tokio::spawn(async move {
                let _lock = lock_at(&path).await.unwrap();
                let id = uuid::Uuid::new_v4().to_string();
                save(&path, &id, &registration()).unwrap();
            }));
        }
        for handle in handles {
            handle.await.unwrap();
        }
        assert_eq!(read_auth(directory.path()).unwrap().registrations.len(), 4);
        assert_eq!(
            fs::read(directory.path().join("chatgpt-auth/session.lock")).unwrap(),
            b""
        );
    }
    #[test]
    fn authentication_lock_serializes_processes_without_storing_secrets() {
        let directory = tempfile::tempdir().unwrap();
        let path = directory.path().join("auth");
        let first = lock_file(&path).unwrap();
        first.try_lock().unwrap();
        assert!(lock_file(&path).unwrap().try_lock().is_err());
        drop(first);
        assert!(lock_file(&path).unwrap().try_lock().is_ok());
        assert_eq!(fs::read(path.join("session.lock")).unwrap(), b"");
    }
    #[cfg(unix)]
    #[test]
    fn authentication_storage_rejects_symbolic_links() {
        let directory = tempfile::tempdir().unwrap();
        let target = directory.path().join("target");
        fs::create_dir(&target).unwrap();
        let link = directory.path().join("link");
        std::os::unix::fs::symlink(&target, &link).unwrap();
        assert!(lock_file(&link).is_err());
        std::os::unix::fs::symlink(
            directory.path().join("external"),
            target.join("session.lock"),
        )
        .unwrap();
        assert!(lock_file(&target).is_err());
    }
}
