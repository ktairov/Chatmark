use super::Registration;
use std::{
    fs::{self, File, OpenOptions},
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
fn read(key: &str) -> Result<Option<Zeroizing<Vec<u8>>>, String> {
    match security_framework::passwords::get_generic_password(SERVICE, key) {
        Ok(bytes) => Ok(Some(Zeroizing::new(bytes))),
        Err(error) if error.code() == -25300 => Ok(None),
        Err(error) => Err(keychain_error("read", error.code())),
    }
}

#[cfg(target_os = "macos")]
fn write(key: &str, bytes: &[u8]) -> Result<(), String> {
    security_framework::passwords::set_generic_password(SERVICE, key, bytes)
        .map_err(|error| keychain_error("save", error.code()))
}

#[cfg(not(target_os = "macos"))]
fn read(_: &str) -> Result<Option<Zeroizing<Vec<u8>>>, String> {
    Err("ChatGPT OAuth secure storage is currently supported only on macOS.".into())
}
#[cfg(not(target_os = "macos"))]
fn write(_: &str, _: &[u8]) -> Result<(), String> {
    Err("ChatGPT OAuth secure storage is currently supported only on macOS.".into())
}

pub(super) fn load(id: &str) -> Result<Option<Registration>, String> {
    let Some(bytes) = read(&format!("provider:{id}"))? else {
        return Ok(None);
    };
    serde_json::from_slice(&bytes).map(Some).map_err(|_| {
        "Stored ChatGPT registration is invalid. Keychain credentials were not changed.".into()
    })
}

pub(super) fn save(id: &str, registration: &Registration) -> Result<(), String> {
    let bytes = Zeroizing::new(
        serde_json::to_vec(registration)
            .map_err(|_| "Cannot serialize ChatGPT credentials.".to_string())?,
    );
    write(&format!("provider:{id}"), &bytes)
}

// Called while holding the cross-process authentication lock.
pub(super) fn host_id() -> Result<String, String> {
    if let Some(bytes) = read("host-id")? {
        let host =
            String::from_utf8(bytes.to_vec()).map_err(|_| "Stored ChatGPT host ID is invalid.")?;
        if host
            .strip_prefix("urn:uuid:")
            .is_some_and(|id| uuid::Uuid::parse_str(id).is_ok())
        {
            return Ok(host);
        }
        return Err("Stored ChatGPT host ID is invalid.".into());
    }
    let host = format!("urn:uuid:{}", uuid::Uuid::new_v4());
    write("host-id", host.as_bytes())?;
    Ok(host)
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
    let directory = app
        .path()
        .app_data_dir()
        .map_err(|_| "Chatmark application data is unavailable.")?
        .join("chatgpt-auth");
    lock_at(&directory).await
}

pub(super) async fn lock_at(directory: &Path) -> Result<File, String> {
    let file = lock_file(directory)?;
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
    #[test]
    fn keychain_failures_explain_recovery_without_claiming_credentials_are_missing() {
        for (code, expected) in [(-128,"cancelled"),(-25308,"foreground"),(-25293,"signature"),(-67050,"authorize"),(-25291,"unavailable"),(-1,"retry")] {
            let message=keychain_error("read",code);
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
