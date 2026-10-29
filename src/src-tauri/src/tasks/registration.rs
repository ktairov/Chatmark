use std::{
    path::Path,
    sync::{LazyLock, Mutex},
    time::{Duration, Instant},
};

const STATUS_TTL: Duration = Duration::from_secs(30);
static CACHE: LazyLock<Mutex<RegistrationCache>> = LazyLock::new(Mutex::default);

#[derive(Default)]
struct RegistrationCache {
    entry: Option<(Instant, bool)>,
}

impl RegistrationCache {
    fn check(
        &mut self,
        now: Instant,
        probe: impl FnOnce() -> Result<bool, String>,
    ) -> Result<bool, String> {
        if let Some((checked, value)) = self.entry {
            if now.duration_since(checked) < STATUS_TTL {
                return Ok(value);
            }
        }
        let value = probe()?;
        self.entry = Some((now, value));
        Ok(value)
    }
}

pub(super) fn invalidate() {
    if let Ok(mut cache) = CACHE.lock() {
        cache.entry = None;
    }
}

pub(super) fn registered(_root: &Path, _id: &str) -> Result<bool, String> {
    if let Some(enabled) = super::scheduler::bundled_status() { return Ok(enabled); }
    if !super::scheduler::path()?.exists() {
        invalidate();
        return Ok(false);
    }
    let probe = || {
        Ok(super::launchctl(&[
            "print".into(),
            format!("{}/{}", super::domain()?, super::scheduler::LABEL),
        ])
        .is_ok())
    };
    match CACHE.lock() {
        Ok(mut cache) => cache.check(Instant::now(), probe),
        Err(_) => probe(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::cell::Cell;

    #[test]
    fn tasks_share_one_status_probe_until_expiry_or_invalidation() {
        let mut cache = RegistrationCache::default();
        let now = Instant::now();
        let calls = Cell::new(0);
        let probe = || {
            calls.set(calls.get() + 1);
            Ok(true)
        };
        assert!(cache.check(now, probe).unwrap());
        assert!(cache.check(now + Duration::from_secs(3), probe).unwrap());
        assert_eq!(calls.get(), 1);
        assert!(!cache.check(now + STATUS_TTL, || Ok(false)).unwrap());
        cache.entry = None;
        assert!(cache.check(now + STATUS_TTL, probe).unwrap());
        assert_eq!(calls.get(), 2);
    }
}
