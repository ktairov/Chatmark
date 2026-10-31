use serde::Deserialize;
use std::{collections::{BTreeMap, HashMap}, sync::LazyLock};

#[derive(Deserialize)]
struct Action { id: String, label: String, shortcut: String }
#[derive(Deserialize)]
struct Registry { actions: Vec<Action>, reserved: Vec<String> }
static REGISTRY: LazyLock<Registry> = LazyLock::new(|| serde_json::from_str(include_str!("../../keybindings.json")).expect("Bundled keybinding registry must be valid"));

pub(crate) fn known(id: &str) -> bool { REGISTRY.actions.iter().any(|action| action.id == id) }

pub(crate) fn native_actions() -> impl Iterator<Item = &'static str> {
    REGISTRY.actions.iter().map(|action| action.id.as_str()).filter(|id| !id.starts_with("chatmark.composer."))
}

pub(crate) fn binding(id: &str, overrides: &BTreeMap<String, String>) -> Option<String> {
    overrides.get(id).or_else(|| REGISTRY.actions.iter().find(|action| action.id == id).map(|action| &action.shortcut)).filter(|value| !value.is_empty()).cloned()
}

pub(crate) fn validate(overrides: &BTreeMap<String, String>) -> Result<(), String> {
    for (id, value) in overrides {
        if !known(id) { return Err("Unknown shortcut action.".into()); }
        if value.is_empty() { continue; }
        if ["chatmark.composer.submit", "chatmark.composer.newline"].contains(&id.as_str()) && ["Enter", "Shift+Enter"].contains(&value.as_str()) { continue; }
        let (modifiers, key) = value.rsplit_once('+').ok_or("Invalid shortcut.")?;
        let valid_key = (key.len() == 1 && key.bytes().all(|byte| byte.is_ascii_uppercase() || byte.is_ascii_digit()))
            || key.strip_prefix('F').and_then(|value| value.parse::<u8>().ok()).is_some_and(|number| (1..=24).contains(&number) && key == format!("F{number}"))
            || ["Enter", "Space", "Backspace", "Delete", "Home", "End", "PageUp", "PageDown", "Up", "Down", "Left", "Right", "Comma", "Period", "Slash", "Backslash", "Minus", "Equal", "Semicolon", "Quote", "Backquote", "BracketLeft", "BracketRight"].contains(&key);
        if !["CmdOrCtrl", "CmdOrCtrl+Alt", "CmdOrCtrl+Shift", "CmdOrCtrl+Alt+Shift"].contains(&modifiers) || !valid_key {
            return Err("Use Cmd/Ctrl with a supported key.".into());
        }
    }
    let mut seen = HashMap::new();
    for action in &REGISTRY.actions {
        let Some(value) = binding(&action.id, overrides) else { continue; };
        if REGISTRY.reserved.contains(&value) { return Err("This shortcut is reserved for editing or window controls.".into()); }
        if let Some(previous) = seen.insert(value, &action.label) { return Err(format!("Shortcut is already assigned to {previous}.")); }
    }
    Ok(())
}

// Preserve one existing theme shortcut while retiring the two directional actions.
pub(crate) fn upgrade_theme_bindings(overrides: &mut BTreeMap<String, String>) {
    let day = overrides.remove("chatmark.theme.day");
    let night = overrides.remove("chatmark.theme.night");
    if day.is_some() || night.is_some() {
        overrides.entry("chatmark.theme.toggle".into()).or_insert_with(|| {
            day.filter(|value| !value.is_empty()).or(night).unwrap_or_default()
        });
    }
}

// Older settings could explicitly assign Cmd/Ctrl Enter to another action.
// Keep that assignment and give the newly introduced newline action a free key.
pub(crate) fn upgrade_composer_bindings(overrides: &mut BTreeMap<String, String>) {
    if !overrides.contains_key("chatmark.composer.newline") && overrides.values().any(|value| value == "CmdOrCtrl+Enter") {
        overrides.insert("chatmark.composer.newline".into(), "Shift+Enter".into());
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn directional_theme_shortcuts_become_one_toggle_without_overriding_an_explicit_choice() {
        for (day, night, toggle, expected) in [
            (Some("CmdOrCtrl+Shift+L"), Some("CmdOrCtrl+Alt+L"), None, "CmdOrCtrl+Shift+L"),
            (Some(""), Some("CmdOrCtrl+Alt+L"), None, "CmdOrCtrl+Alt+L"),
            (Some("CmdOrCtrl+Shift+L"), None, Some(""), ""),
        ] {
            let mut bindings = BTreeMap::new();
            for (id, value) in [("chatmark.theme.day", day), ("chatmark.theme.night", night), ("chatmark.theme.toggle", toggle)] {
                if let Some(value) = value { bindings.insert(id.into(), value.into()); }
            }
            upgrade_theme_bindings(&mut bindings);
            assert_eq!(bindings["chatmark.theme.toggle"], expected);
            assert!(!bindings.contains_key("chatmark.theme.day"));
            assert!(!bindings.contains_key("chatmark.theme.night"));
            validate(&bindings).unwrap();
        }
    }

    #[test]
    fn composer_bindings_allow_enter_and_keep_existing_assignments_conflict_free() {
        let mut bindings = BTreeMap::from([
            ("chatmark.composer.submit".into(), "Shift+Enter".into()),
            ("chatmark.composer.newline".into(), "Enter".into()),
        ]);
        validate(&bindings).unwrap();
        bindings.insert("chatmark.search".into(), "Enter".into());
        assert!(validate(&bindings).is_err());
        bindings = BTreeMap::from([("chatmark.composer.submit".into(), "CmdOrCtrl+Enter".into())]);
        upgrade_composer_bindings(&mut bindings);
        assert_eq!(bindings["chatmark.composer.newline"], "Shift+Enter");
        validate(&bindings).unwrap();
        let mut defaults = BTreeMap::new();
        upgrade_composer_bindings(&mut defaults);
        assert!(defaults.is_empty());
        assert_eq!(binding("chatmark.composer.submit", &defaults).as_deref(), Some("Enter"));
        assert_eq!(binding("chatmark.composer.newline", &defaults).as_deref(), Some("CmdOrCtrl+Enter"));
    }

    #[test]
    fn overrides_resolve_defaults_disable_actions_and_reject_conflicts() {
        let mut bindings = BTreeMap::new();
        validate(&bindings).unwrap();
        assert_eq!(binding("chatmark.theme.toggle", &bindings).as_deref(), Some("CmdOrCtrl+D"));
        assert_eq!(binding("chatmark.new-conversation", &bindings).as_deref(), Some("CmdOrCtrl+N"));
        bindings.insert("chatmark.new-conversation".into(), "CmdOrCtrl+K".into());
        assert!(validate(&bindings).unwrap_err().contains("already assigned"));
        bindings.insert("chatmark.search".into(), "".into());
        validate(&bindings).unwrap();
        assert!(binding("chatmark.search", &bindings).is_none());
        for invalid in ["CmdOrCtrl+C", "A", "CmdOrCtrl+Escape", "CmdOrCtrl+F01", "CmdOrCtrl+Shift+Alt+N"] {
            bindings.insert("chatmark.new-conversation".into(), invalid.into());
            assert!(validate(&bindings).is_err(), "Must reject {invalid}");
        }
        bindings.clear();bindings.insert("unknown".into(), "".into());
        assert!(validate(&bindings).is_err());
    }
}
