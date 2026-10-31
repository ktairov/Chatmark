//! Register the bundled LaunchAgent so Login Items attributes it to Chatmark.app.
use super::*;
use std::ffi::{c_char, CStr};

unsafe extern "C" {
    fn chatmark_scheduler_service_status() -> i32;
    fn chatmark_scheduler_service_update(
        enabled: bool,
        replace: bool,
        message: *mut c_char,
        capacity: usize,
    ) -> i32;
}

fn bundle(exe: &Path) -> Option<&Path> {
    exe.ancestors()
        .find(|path| path.extension().is_some_and(|extension| extension == "app"))
}

pub(super) fn available(exe: &Path) -> bool {
    status(exe).is_some()
}

pub(super) fn status(exe: &Path) -> Option<bool> {
    if !bundle(exe).is_some_and(|bundle| {
        bundle
            .join("Contents/Library/LaunchAgents/com.chatmark.scheduler.plist")
            .is_file()
    }) { return None; }
    match unsafe { chatmark_scheduler_service_status() } {
        status if status < 0 => None,
        status => Some(status == 1),
    }
}

fn update(enabled: bool, replace: bool) -> Result<(), String> {
    let mut message = [0 as c_char; 2048];
    // The bridge writes a bounded, NUL-terminated error message and retains no pointers.
    let result = unsafe {
        chatmark_scheduler_service_update(enabled, replace, message.as_mut_ptr(), message.len())
    };
    if result == 0 {
        return Ok(());
    }
    let detail = unsafe { CStr::from_ptr(message.as_ptr()) }.to_string_lossy();
    Err(format!(
        "Cannot update Chatmark background permission: {detail}"
    ))
}

fn revision(p: &LaunchPaths) -> Result<String, String> {
    let metadata = fs::metadata(&p.exe).map_err(|e| e.to_string())?;
    let modified = metadata
        .modified()
        .map_err(|e| e.to_string())?
        .duration_since(std::time::UNIX_EPOCH)
        .map_err(|e| e.to_string())?;
    Ok(format!(
        "{}:{}:{}",
        p.exe.display(),
        metadata.len(),
        modified.as_nanos()
    ))
}

pub(super) fn sync(p: &LaunchPaths, needed: bool) -> Result<(), String> {
    let file = path()?;
    let domain = domain()?;
    let marker = p
        .config
        .parent()
        .ok_or("Invalid settings path.")?
        .join("scheduler-service-revision");
    let revision = revision(p)?;
    let replace = fs::read_to_string(&marker).ok().as_deref() != Some(revision.as_str());
    let previous = match fs::symlink_metadata(&file) {
        Ok(metadata) if metadata.file_type().is_symlink() => {
            return Err("Scheduler registration cannot be a symbolic link.".into())
        }
        Ok(_) => Some(fs::read_to_string(&file).map_err(|e| e.to_string())?),
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => None,
        Err(error) => return Err(error.to_string()),
    };
    if previous.is_some() {
        let service = format!("{domain}/{LABEL}");
        if let Err(error) = launchctl(&["bootout".into(), service.clone()]) {
            if launchctl(&["print".into(), service]).is_ok() {
                return Err(error);
            }
        }
        fs::remove_file(&file).map_err(|e| e.to_string())?;
        if needed {
            launchctl(&["enable".into(), format!("{domain}/{LABEL}")])?;
        }
    }
    if let Err(error) = update(needed, replace) {
        // A failed migration must not silently discard a working legacy schedule.
        if let Some(previous) = previous {
            let _ = sync_registration(
                &file,
                &domain,
                &format!("{domain}/{LABEL}"),
                Some(&previous),
                false,
                launchctl,
            );
        }
        return Err(error);
    }
    if needed {
        atomic_write(&marker, &revision)?;
    }
    remove_legacy(
        file.parent().ok_or("Invalid scheduler path.")?,
        &domain,
        launchctl,
    )?;
    registration::invalidate();
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bundled_agent_uses_relative_program_and_never_starts_the_gui() {
        let agent = include_str!("../../../resources/com.chatmark.scheduler.plist");
        assert!(agent.contains("<key>BundleProgram</key><string>Contents/MacOS/chatmark</string>"));
        assert!(agent.contains("<string>scheduler-tick</string>"));
        assert!(agent.contains("<integer>60</integer>"));
        assert!(!agent.contains("/Users/"));
        assert!(!available(Path::new("/tmp/unbundled/chatmark")));
    }
}
