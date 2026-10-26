use std::{
    collections::HashMap,
    path::{Path, PathBuf},
    sync::{LazyLock, Mutex},
    time::{Duration, Instant},
};

const STATUS_TTL: Duration = Duration::from_secs(30);
const MAX_ENTRIES: usize = 512;
static CACHE: LazyLock<Mutex<RegistrationCache>> = LazyLock::new(Mutex::default);

#[derive(Default)]
struct RegistrationCache {
    entries: HashMap<(PathBuf, String), (Instant, bool)>,
}

impl RegistrationCache {
    fn check(&mut self, root: &Path, id: &str, now: Instant, probe: impl FnOnce() -> Result<bool, String>) -> Result<bool, String> {
        let key = (root.to_path_buf(), id.to_string());
        if let Some((checked, value)) = self.entries.get(&key) {
            if now.duration_since(*checked) < STATUS_TTL { return Ok(*value); }
        }
        let value = probe()?;
        if self.entries.len() >= MAX_ENTRIES {
            self.entries.retain(|_, (checked, _)| now.duration_since(*checked) < STATUS_TTL);
            if self.entries.len() >= MAX_ENTRIES { self.entries.clear(); }
        }
        self.entries.insert(key, (now, value));
        Ok(value)
    }

    fn invalidate(&mut self, root: &Path, id: &str) {
        self.entries.remove(&(root.to_path_buf(), id.to_string()));
    }
}

pub(super) fn invalidate(root: &Path, id: &str) {
    if let Ok(mut cache) = CACHE.lock() { cache.invalidate(root, id); }
}

pub(super) fn registered(root: &Path, id: &str) -> Result<bool, String> {
    if !super::plist_path(root, id)?.exists() {
        invalidate(root, id);
        return Ok(false);
    }
    let probe = || Ok(super::launchctl(&["print".into(), format!("{}/{}", super::domain()?, super::label(root, id))]).is_ok());
    match CACHE.lock() {
        Ok(mut cache) => cache.check(root, id, Instant::now(), probe),
        Err(_) => probe(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::cell::Cell;

    #[test]
    fn status_probes_expire_and_invalidation_does_not_affect_other_workspaces() {
        let mut cache = RegistrationCache::default();
        let now = Instant::now();
        let calls = Cell::new(0);
        let probe = || { calls.set(calls.get() + 1); Ok(true) };
        let one = Path::new("/one");
        let two = Path::new("/two");
        assert!(cache.check(one, "task", now, probe).unwrap());
        assert!(cache.check(one, "task", now + Duration::from_secs(3), probe).unwrap());
        assert_eq!(calls.get(), 1);
        assert!(cache.check(two, "task", now, probe).unwrap());
        cache.invalidate(one, "task");
        assert!(!cache.check(one, "task", now, || Ok(false)).unwrap());
        assert!(cache.check(two, "task", now + Duration::from_secs(3), probe).unwrap());
        assert_eq!(calls.get(), 2);
        assert!(!cache.check(two, "task", now + STATUS_TTL, || Ok(false)).unwrap());
    }
}
