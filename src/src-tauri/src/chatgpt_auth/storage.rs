use super::Registration;
use serde::{Deserialize, Serialize};
use std::{
    collections::{BTreeMap, BTreeSet},
    fs::{self, File, OpenOptions},
    io::{Read, Write},
    path::Path,
};
use tauri::{AppHandle, Manager};
use zeroize::Zeroizing;

const SERVICE: &str = "com.chatmark.desktop.chatgpt-oauth";

#[cfg(any(target_os = "macos", test))]
fn keychain_error(operation: &str, code: i32) -> String {
    let guidance = match code {
        -128 => "Keychain access was cancelled. Retry and approve the macOS access prompt for Chatmark.",
        -25308 => "macOS could not show a Keychain access prompt. Unlock the login keychain, open Chatmark in the foreground and retry.",
        -25293 | -67050 | -67062 => "macOS did not authorize this application. Quit and reopen the latest Chatmark build, then approve its Keychain access prompt. Development rebuilds can change the app signature.",
        -25291 => "The keychain is unavailable. Check that the login keychain is unlocked, then retry.",
        _ => "Quit and reopen the latest Chatmark build, check access in Keychain Access and retry.",
    };
    format!("Cannot {operation} ChatGPT credentials in macOS Keychain (OSStatus {code}). {guidance} Existing credentials were not reset.")
}

#[cfg(target_os = "macos")]
fn legacy_read(key: &str) -> Result<Option<Zeroizing<Vec<u8>>>, String> {
    match security_framework::passwords::get_generic_password(SERVICE, key) {
        Ok(bytes) => Ok(Some(Zeroizing::new(bytes))),
        Err(error) if error.code() == -25300 => Ok(None),
        Err(error) => Err(keychain_error("read", error.code())),
    }
}

#[cfg(target_os = "macos")]
fn legacy_delete(key: &str) -> Result<(), String> {
    match security_framework::passwords::delete_generic_password(SERVICE, key) {
        Ok(()) => Ok(()),
        Err(error) if error.code() == -25300 => Ok(()),
        Err(error) => Err(keychain_error("remove migrated", error.code())),
    }
}

#[cfg(not(target_os = "macos"))]
fn legacy_read(_: &str) -> Result<Option<Zeroizing<Vec<u8>>>, String> {
    Ok(None)
}
#[cfg(not(target_os = "macos"))]
fn legacy_delete(_: &str) -> Result<(), String> {
    Ok(())
}

trait LegacyStore {
    fn read(&self, key: &str) -> Result<Option<Zeroizing<Vec<u8>>>, String>;
    fn delete(&self, key: &str) -> Result<(), String>;
}
struct Keychain;
impl LegacyStore for Keychain {
    fn read(&self, key: &str) -> Result<Option<Zeroizing<Vec<u8>>>, String> {
        legacy_read(key)
    }
    fn delete(&self, key: &str) -> Result<(), String> {
        legacy_delete(key)
    }
}

#[derive(Default, Serialize, Deserialize)]
#[serde(default)]
struct AuthFile {
    host_id: Option<String>,
    registrations: BTreeMap<String, Registration>,
    legacy_checked: BTreeSet<String>,
    legacy_cleanup: BTreeSet<String>,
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
        return Err("Credential verification failed. Keychain entries were not removed.".into());
    }
    Ok(())
}

fn valid_host(host: &str) -> bool {
    host.strip_prefix("urn:uuid:")
        .is_some_and(|id| uuid::Uuid::parse_str(id).is_ok())
}

fn finish_migration(
    directory: &Path,
    auth: &mut AuthFile,
    legacy: &impl LegacyStore,
) -> Result<(), String> {
    // Verification must precede deletion. A cleanup failure is recoverable:
    // retain its journal entry but never fall back to stale Keychain tokens.
    write_auth(directory, auth)?;
    let pending = auth.legacy_cleanup.clone();
    for key in pending {
        if legacy.delete(&key).is_ok() {
            auth.legacy_cleanup.remove(&key);
        }
    }
    write_auth(directory, auth)
}

fn load_from(
    directory: &Path,
    id: &str,
    legacy: &impl LegacyStore,
) -> Result<Option<Registration>, String> {
    uuid::Uuid::parse_str(id).map_err(|_| "Invalid ChatGPT provider ID.")?;
    let mut auth = read_auth(directory)?;
    if auth.registrations.contains_key(id) || auth.legacy_checked.contains(id) {
        return Ok(auth.registrations.remove(id));
    }
    let key = format!("provider:{id}");
    if let Some(bytes) = legacy.read(&key)? {
        let registration: Registration = serde_json::from_slice(&bytes).map_err(|_| {
            "Stored ChatGPT registration is invalid. Keychain credentials were not changed."
        })?;
        if !valid_host(&registration.host_id) {
            return Err(
                "Stored ChatGPT host ID is invalid. Keychain credentials were not changed.".into(),
            );
        }
        if auth.host_id.is_none() {
            if let Some(bytes) = legacy.read("host-id")? {
                let host = String::from_utf8(bytes.to_vec())
                    .map_err(|_| "Stored ChatGPT host ID is invalid.")?;
                if !valid_host(&host) || host != registration.host_id {
                    return Err("Stored ChatGPT host identities do not match. Keychain credentials were not changed.".into());
                }
                auth.legacy_cleanup.insert("host-id".into());
            }
            auth.host_id = Some(registration.host_id.clone());
        }
        auth.registrations.insert(id.into(), registration);
        auth.legacy_cleanup.insert(key);
    }
    auth.legacy_checked.insert(id.into());
    finish_migration(directory, &mut auth, legacy)?;
    Ok(auth.registrations.remove(id))
}

// Every caller holds the cross-process authentication lock while reading or
// replacing the complete credential set, including during token rotation.
pub(super) fn load(directory: &Path, id: &str) -> Result<Option<Registration>, String> {
    load_from(directory, id, &Keychain)
}

// Inference, including unattended tasks, must never prompt for Keychain access.
// Legacy migration is an explicit foreground account-settings operation.
pub(super) fn load_local(directory: &Path, id: &str) -> Result<Option<Registration>, String> {
    uuid::Uuid::parse_str(id).map_err(|_| "Invalid ChatGPT provider ID.")?;
    Ok(read_auth(directory)?.registrations.remove(id))
}

pub(super) fn save(directory: &Path, id: &str, registration: &Registration) -> Result<(), String> {
    uuid::Uuid::parse_str(id).map_err(|_| "Invalid ChatGPT provider ID.")?;
    let mut auth = read_auth(directory)?;
    auth.registrations.insert(id.into(), registration.clone());
    auth.legacy_checked.insert(id.into());
    write_auth(directory, &auth)
}

fn host_from(directory: &Path, legacy: &impl LegacyStore) -> Result<String, String> {
    let mut auth = read_auth(directory)?;
    if let Some(host) = &auth.host_id {
        return Ok(host.clone());
    }
    let host = if let Some(bytes) = legacy.read("host-id")? {
        let host =
            String::from_utf8(bytes.to_vec()).map_err(|_| "Stored ChatGPT host ID is invalid.")?;
        if !valid_host(&host) {
            return Err("Stored ChatGPT host ID is invalid.".into());
        }
        auth.legacy_cleanup.insert("host-id".into());
        host
    } else {
        format!("urn:uuid:{}", uuid::Uuid::new_v4())
    };
    auth.host_id = Some(host.clone());
    finish_migration(directory, &mut auth, legacy)?;
    Ok(host)
}

pub(super) fn host_id(directory: &Path) -> Result<String, String> {
    host_from(directory, &Keychain)
}

pub(super) fn migration_warning(directory: &Path) -> Result<Option<String>, String> {
    Ok((!read_auth(directory)?.legacy_cleanup.is_empty()).then(|| "Credentials were moved to auth.json, but an old Keychain copy could not be removed. The file is now authoritative; you can remove the old com.chatmark.desktop.chatgpt-oauth entry in Keychain Access.".into()))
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

pub(super) async fn lock(app: &AppHandle) -> Result<File, String> {
    let directory = directory(app)?;
    lock_at(&directory).await
}

pub(super) async fn lock_at(directory: &Path) -> Result<File, String> {
    protect_directory(directory)?;
    let file = lock_file(&directory.join("chatgpt-auth"))?;
    let started = std::time::Instant::now();
    loop {
        if file.try_lock().is_ok() {
            return Ok(file);
        }
        if started.elapsed() >= std::time::Duration::from_secs(10) {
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
    use std::cell::{Cell, RefCell};

    struct FakeKeychain {
        values: RefCell<BTreeMap<String, Vec<u8>>>,
        reads: Cell<usize>,
        deletes: Cell<usize>,
        fail_delete: bool,
        directory: std::path::PathBuf,
    }
    impl FakeKeychain {
        fn new(directory: &Path) -> Self {
            Self {
                values: RefCell::new(BTreeMap::new()),
                reads: Cell::new(0),
                deletes: Cell::new(0),
                fail_delete: false,
                directory: directory.into(),
            }
        }
        fn insert(&self, key: &str, value: Vec<u8>) {
            self.values.borrow_mut().insert(key.into(), value);
        }
    }
    impl LegacyStore for FakeKeychain {
        fn read(&self, key: &str) -> Result<Option<Zeroizing<Vec<u8>>>, String> {
            self.reads.set(self.reads.get() + 1);
            Ok(self.values.borrow().get(key).cloned().map(Zeroizing::new))
        }
        fn delete(&self, key: &str) -> Result<(), String> {
            self.deletes.set(self.deletes.get() + 1);
            let auth = read_auth(&self.directory).unwrap();
            // Every deletion observes an already-persisted, parseable copy.
            if key == "host-id" {
                assert_eq!(auth.host_id.as_deref(), Some(host().as_str()));
            } else {
                assert!(auth
                    .registrations
                    .contains_key(key.strip_prefix("provider:").unwrap()));
            }
            if self.fail_delete {
                return Err("Simulated denied cleanup".into());
            }
            self.values.borrow_mut().remove(key);
            Ok(())
        }
    }
    fn host() -> String {
        format!("urn:uuid:{}", uuid::Uuid::nil())
    }
    fn registration() -> Registration {
        Registration {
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
    fn inference_reads_only_local_credentials_without_attempting_migration() {
        let directory=tempfile::tempdir().unwrap();let id=uuid::Uuid::new_v4().to_string();
        assert!(load_local(directory.path(),&id).unwrap().is_none());
        assert!(!directory.path().join("auth.json").exists());
        save(directory.path(),&id,&registration()).unwrap();
        assert_eq!(load_local(directory.path(),&id).unwrap().unwrap().tokens.unwrap().access,"test-access");
        assert!(load_local(directory.path(),&uuid::Uuid::new_v4().to_string()).unwrap().is_none());
    }

    #[test]
    fn migrates_verified_account_and_host_once_without_subsequent_keychain_access() {
        let directory = tempfile::tempdir().unwrap();
        let legacy = FakeKeychain::new(directory.path());
        let id = uuid::Uuid::new_v4().to_string();
        legacy.insert(
            &format!("provider:{id}"),
            serde_json::to_vec(&registration()).unwrap(),
        );
        legacy.insert("host-id", host().into_bytes());
        let loaded = load_from(directory.path(), &id, &legacy).unwrap().unwrap();
        assert_eq!(loaded.client_id, "oaiapp_file_test");
        assert_eq!(loaded.tokens.as_ref().unwrap().access, "test-access");
        assert_eq!(legacy.reads.get(), 2);
        assert_eq!(legacy.deletes.get(), 2);
        assert!(legacy.values.borrow().is_empty());
        assert_eq!(host_from(directory.path(), &legacy).unwrap(), host());
        for _ in 0..5 {
            assert!(load_from(directory.path(), &id, &legacy).unwrap().is_some());
        }
        assert_eq!(legacy.reads.get(), 2);
        assert_eq!(legacy.deletes.get(), 2);
        assert!(migration_warning(directory.path()).unwrap().is_none());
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
    fn records_missing_legacy_accounts_and_preserves_host_across_restarts() {
        let directory = tempfile::tempdir().unwrap();
        let legacy = FakeKeychain::new(directory.path());
        let id = uuid::Uuid::new_v4().to_string();
        assert!(load_from(directory.path(), &id, &legacy).unwrap().is_none());
        assert!(load_from(directory.path(), &id, &legacy).unwrap().is_none());
        assert_eq!(legacy.reads.get(), 1);
        let first = host_from(directory.path(), &legacy).unwrap();
        assert!(valid_host(&first));
        assert_eq!(host_from(directory.path(), &legacy).unwrap(), first);
        assert_eq!(legacy.reads.get(), 2);
    }

    #[test]
    fn host_only_migration_reuses_the_original_host_and_deletes_only_after_persistence() {
        let directory = tempfile::tempdir().unwrap();
        let legacy = FakeKeychain::new(directory.path());
        legacy.insert("host-id", host().into_bytes());
        assert_eq!(host_from(directory.path(), &legacy).unwrap(), host());
        assert!(legacy.values.borrow().is_empty());
        assert_eq!(host_from(directory.path(), &legacy).unwrap(), host());
        assert_eq!(legacy.reads.get(), 1);
    }

    #[test]
    fn failed_cleanup_warns_but_never_resurrects_old_tokens_after_sign_out() {
        let directory = tempfile::tempdir().unwrap();
        let mut legacy = FakeKeychain::new(directory.path());
        legacy.fail_delete = true;
        let id = uuid::Uuid::new_v4().to_string();
        legacy.insert(
            &format!("provider:{id}"),
            serde_json::to_vec(&registration()).unwrap(),
        );
        let mut loaded = load_from(directory.path(), &id, &legacy).unwrap().unwrap();
        assert!(migration_warning(directory.path()).unwrap().is_some());
        loaded.tokens = None;
        save(directory.path(), &id, &loaded).unwrap();
        assert!(load_from(directory.path(), &id, &legacy)
            .unwrap()
            .unwrap()
            .tokens
            .is_none());
        assert_eq!(legacy.reads.get(), 2);
        assert_eq!(legacy.deletes.get(), 1);
    }

    #[test]
    fn corruption_is_not_overwritten_and_does_not_fall_back_to_keychain() {
        let directory = tempfile::tempdir().unwrap();
        let legacy = FakeKeychain::new(directory.path());
        let id = uuid::Uuid::new_v4().to_string();
        fs::write(
            directory.path().join("auth.json"),
            b"{invalid-private-value",
        )
        .unwrap();
        let error = load_from(directory.path(), &id, &legacy).err().unwrap();
        assert!(!error.contains("private-value"));
        assert!(save(directory.path(), &id, &registration()).is_err());
        assert_eq!(legacy.reads.get(), 0);
        assert_eq!(legacy.deletes.get(), 0);
        assert_eq!(
            fs::read(directory.path().join("auth.json")).unwrap(),
            b"{invalid-private-value"
        );
    }

    #[test]
    fn invalid_legacy_data_never_deletes_or_replaces_credentials() {
        let directory = tempfile::tempdir().unwrap();
        let legacy = FakeKeychain::new(directory.path());
        let id = uuid::Uuid::new_v4().to_string();
        legacy.insert(
            &format!("provider:{id}"),
            b"invalid-sensitive-value".to_vec(),
        );
        assert!(load_from(directory.path(), &id, &legacy).is_err());
        assert_eq!(legacy.deletes.get(), 0);
        assert!(!directory.path().join("auth.json").exists());
        assert_eq!(legacy.values.borrow().len(), 1);
    }

    #[test]
    fn failed_credential_write_keeps_all_legacy_entries() {
        let directory=tempfile::tempdir().unwrap();let legacy=FakeKeychain::new(directory.path());let id=uuid::Uuid::new_v4().to_string();
        let mut record=registration();record.tokens.as_mut().unwrap().access="x".repeat(2_097_152);
        legacy.insert(&format!("provider:{id}"),serde_json::to_vec(&record).unwrap());legacy.insert("host-id",host().into_bytes());
        assert!(load_from(directory.path(),&id,&legacy).is_err());
        assert_eq!(legacy.deletes.get(),0);assert_eq!(legacy.values.borrow().len(),2);
        assert!(!directory.path().join("auth.json").exists());
    }

    #[cfg(unix)]
    #[test]
    fn credential_symlinks_hard_links_and_failed_writes_cannot_remove_legacy_data() {
        let directory = tempfile::tempdir().unwrap();
        let outside = tempfile::tempdir().unwrap();
        let target = outside.path().join("secret");
        fs::write(&target, b"untouched").unwrap();
        let legacy = FakeKeychain::new(directory.path());
        let id = uuid::Uuid::new_v4().to_string();
        legacy.insert(
            &format!("provider:{id}"),
            serde_json::to_vec(&registration()).unwrap(),
        );
        let path = directory.path().join("auth.json");
        std::os::unix::fs::symlink(&target, &path).unwrap();
        assert!(load_from(directory.path(), &id, &legacy).is_err());
        assert!(save(directory.path(), &id, &registration()).is_err());
        fs::remove_file(&path).unwrap();
        fs::hard_link(&target, &path).unwrap();
        assert!(save(directory.path(), &id, &registration()).is_err());
        assert_eq!(legacy.deletes.get(), 0);
        assert_eq!(fs::read(&target).unwrap(), b"untouched");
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
    fn keychain_failures_explain_recovery_without_claiming_credentials_are_missing() {
        for (code, expected) in [
            (-128, "cancelled"),
            (-25308, "foreground"),
            (-25293, "signature"),
            (-67050, "authorize"),
            (-25291, "unavailable"),
            (-1, "retry"),
        ] {
            let message = keychain_error("read", code);
            assert!(message.contains(&format!("OSStatus {code}")));
            assert!(message.contains(expected));
            assert!(message.contains("Existing credentials were not reset"));
            assert!(!message.contains("not signed in"));
        }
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
