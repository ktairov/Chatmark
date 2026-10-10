use std::{
    fs::{self, File, OpenOptions},
    ops::Deref,
    path::Path,
    path::PathBuf,
    sync::{atomic::AtomicBool, Mutex},
};

pub(crate) struct WorkspaceRoot {
    path: PathBuf,
    _lock: File,
}

impl Deref for WorkspaceRoot {
    type Target = PathBuf;
    fn deref(&self) -> &PathBuf {
        &self.path
    }
}

impl AsRef<Path> for WorkspaceRoot {
    fn as_ref(&self) -> &Path {
        &self.path
    }
}

pub(crate) fn task_workspace_lock(root: &Path) -> Result<File, String> {
    if !root.is_dir() {
        return Err("Workspace folder is unavailable.".into());
    }
    let folder = root.join(".chatmark/tasks");
    if fs::symlink_metadata(root.join(".chatmark"))
        .is_ok_and(|metadata| metadata.file_type().is_symlink())
    {
        return Err("The workspace metadata folder must not be a symbolic link.".into());
    }
    fs::create_dir_all(&folder).map_err(|error| error.to_string())?;
    if fs::symlink_metadata(&folder)
        .map_err(|error| error.to_string())?
        .file_type()
        .is_symlink()
    {
        return Err("The tasks folder must not be a symbolic link.".into());
    }
    let path = folder.join(".workspace.lock");
    if fs::symlink_metadata(&path).is_ok_and(|metadata| metadata.file_type().is_symlink()) {
        return Err("The workspace lock must not be a symbolic link.".into());
    }
    OpenOptions::new()
        .create(true)
        .truncate(false)
        .read(true)
        .write(true)
        .open(path)
        .map_err(|error| error.to_string())
}

pub(crate) struct WorkspaceState {
    root: Mutex<PathBuf>,
}

impl WorkspaceState {
    pub(crate) fn new(root: PathBuf) -> Self {
        Self {
            root: Mutex::new(root),
        }
    }

    pub(crate) fn read_root(&self) -> Result<PathBuf, String> {
        self.root
            .lock()
            .map(|root| root.clone())
            .map_err(|_| "Workspace lock is unavailable.".into())
    }

    pub(crate) fn root(&self) -> Result<WorkspaceRoot, String> {
        let path = self.read_root()?;
        let lock = task_workspace_lock(&path)?;
        lock.try_lock_shared().map_err(|_| {
            "A scheduled task is writing this workspace. Try again after it finishes.".to_string()
        })?;
        Ok(WorkspaceRoot { path, _lock: lock })
    }

    pub(crate) fn set_root(&self, root: PathBuf) -> Result<(), String> {
        *self
            .root
            .lock()
            .map_err(|_| "Workspace lock is unavailable.".to_string())? = root;
        Ok(())
    }
}

#[derive(Default)]
pub(crate) struct LifecycleState {
    pub(crate) allow_exit: AtomicBool,
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn background_lock_excludes_writes_but_allows_reads() {
        let directory = tempfile::tempdir().unwrap();
        let state = WorkspaceState::new(directory.path().to_path_buf());
        let gui = state.root().unwrap();
        let job = task_workspace_lock(directory.path()).unwrap();
        assert!(job.try_lock().is_err());
        drop(gui);
        job.try_lock().unwrap();
        assert!(state.root().is_err());
        assert_eq!(state.read_root().unwrap(), directory.path());
        drop(job);
        assert!(state.root().is_ok());
    }
}
