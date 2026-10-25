//! Disposable ID-to-path hints. File contents and metadata are never cached.

use std::{
    collections::{HashMap, VecDeque},
    path::{Path, PathBuf},
    sync::{LazyLock, Mutex},
};

const MAX_WORKSPACES: usize = 8;
const MAX_PATHS: usize = 50_000;

#[derive(Default)]
pub(super) struct PathIndex {
    workspaces: Mutex<VecDeque<WorkspacePaths>>,
}

struct WorkspacePaths {
    root: PathBuf,
    paths: HashMap<String, PathBuf>,
}

pub(super) static PATHS: LazyLock<PathIndex> = LazyLock::new(PathIndex::default);

fn workspace<'a>(
    entries: &'a mut VecDeque<WorkspacePaths>,
    root: &Path,
    create: bool,
) -> Option<&'a mut WorkspacePaths> {
    if let Some(index) = entries.iter().position(|entry| entry.root == root) {
        let entry = entries.remove(index)?;
        entries.push_back(entry);
    } else if create {
        if entries.len() >= MAX_WORKSPACES {
            entries.pop_front();
        }
        entries.push_back(WorkspacePaths {
            root: root.into(),
            paths: HashMap::new(),
        });
    } else {
        return None;
    }
    entries.back_mut()
}

impl PathIndex {
    pub(super) fn get(&self, root: &Path, id: &str) -> Option<PathBuf> {
        let mut entries = self.workspaces.lock().ok()?;
        workspace(&mut entries, root, false)?.paths.get(id).cloned()
    }

    pub(super) fn remember(&self, root: &Path, id: &str, path: &Path) {
        if let Ok(mut entries) = self.workspaces.lock() {
            let Some(entry) = workspace(&mut entries, root, true) else {
                return;
            };
            if entry.paths.len() >= MAX_PATHS && !entry.paths.contains_key(id) {
                if let Some(evicted) = entry.paths.keys().next().cloned() {
                    entry.paths.remove(&evicted);
                }
            }
            entry.paths.insert(id.into(), path.into());
        }
    }

    pub(super) fn forget_path(&self, root: &Path, path: &Path) {
        if let Ok(mut entries) = self.workspaces.lock() {
            if let Some(entry) = workspace(&mut entries, root, false) {
                entry.paths.retain(|_, cached| !cached.starts_with(path));
            }
        }
    }

    pub(super) fn relocate(&self, root: &Path, from: &Path, to: &Path) {
        if let Ok(mut entries) = self.workspaces.lock() {
            if let Some(entry) = workspace(&mut entries, root, false) {
                for path in entry.paths.values_mut() {
                    if let Ok(suffix) = path.strip_prefix(from) {
                        *path = to.join(suffix);
                    }
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn workspace_paths_are_isolated_relocated_and_evicted_without_touching_files() {
        let index = PathIndex::default();
        index.remember(Path::new("/one"), "same", Path::new("/one/Old/chat.md"));
        index.remember(Path::new("/two"), "same", Path::new("/two/chat.md"));
        index.relocate(
            Path::new("/one"),
            Path::new("/one/Old"),
            Path::new("/one/New"),
        );
        assert_eq!(
            index.get(Path::new("/one"), "same"),
            Some("/one/New/chat.md".into())
        );
        assert_eq!(
            index.get(Path::new("/two"), "same"),
            Some("/two/chat.md".into())
        );
        index.forget_path(Path::new("/one"), Path::new("/one/New"));
        assert!(index.get(Path::new("/one"), "same").is_none());
        for number in 0..MAX_WORKSPACES {
            index.remember(
                Path::new(&format!("/workspace-{number}")),
                "chat",
                Path::new("chat.md"),
            );
        }
        assert!(index.get(Path::new("/two"), "same").is_none());
    }
}
