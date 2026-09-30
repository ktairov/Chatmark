use std::{
    path::PathBuf,
    sync::{atomic::AtomicBool, Mutex},
};

pub(crate) struct WorkspaceState {
    root: Mutex<PathBuf>,
}

impl WorkspaceState {
    pub(crate) fn new(root: PathBuf) -> Self {
        Self {
            root: Mutex::new(root),
        }
    }

    pub(crate) fn root(&self) -> Result<PathBuf, String> {
        self.root
            .lock()
            .map(|root| root.clone())
            .map_err(|_| "Workspace lock is unavailable.".into())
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
