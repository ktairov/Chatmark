use crate::WorkspaceState;
use serde::Deserialize;
use std::{collections::BTreeMap, sync::Mutex};
use tauri::{
    menu::{Menu, MenuBuilder, MenuItem, MenuItemBuilder, MenuItemKind, Submenu, SubmenuBuilder},
    AppHandle, Runtime, State,
};
use tauri_plugin_opener::OpenerExt;

#[derive(Clone, Default, Deserialize, PartialEq)]
pub(crate) struct NativeMenuState {
    #[serde(default)]
    language: String,
    #[serde(default)]
    items: BTreeMap<String, ItemState>,
    #[serde(default)]
    recent_workspaces: Vec<String>,
    #[serde(default)]
    workspace_switch_enabled: bool,
    #[serde(default)]
    keybindings: BTreeMap<String, String>,
    #[serde(default)]
    shortcuts_suspended: bool,
}

#[derive(Clone, Debug, Deserialize, PartialEq)]
struct ItemState {
    enabled: bool,
    text: Option<String>,
}

#[derive(Default)]
pub(crate) struct MenuSyncState(Mutex<NativeMenuState>);

const RECENT_MENU_ID: &str = "chatmark.workspace.recent-menu";

fn translated(text: &str, language: &str) -> String {
    static RUSSIAN: std::sync::LazyLock<BTreeMap<String,String>> = std::sync::LazyLock::new(|| serde_json::from_str(include_str!("../../src/locales/ru.json")).expect("Bundled translations must be valid"));
    if language == "ru" { RUSSIAN.get(text).or_else(||RUSSIAN.get(&text.replace('&',""))).cloned().unwrap_or_else(||text.into()) } else { text.into() }
}

fn localize_menu<R:Runtime>(items:Vec<MenuItemKind<R>>,language:&str)->tauri::Result<()> {
    for item in items {
        match item {
            MenuItemKind::MenuItem(item) if !item.id().as_ref().starts_with("chatmark.workspace.recent:") => {let text=item.text()?;let next=translated(&text,language);if next!=text{item.set_text(next)?;}},
            MenuItemKind::Submenu(submenu) => {let text=submenu.text()?;let next=translated(&text,language);if next!=text{submenu.set_text(next)?;}localize_menu(submenu.items()?,language)?;},
            MenuItemKind::Predefined(item) => {let text=item.text()?;let next=translated(&text,language);if next!=text{item.set_text(next)?;}},
            _ => {},
        }
    }
    Ok(())
}

struct MenuChanges {
    accelerators: BTreeMap<String, Option<String>>,
    items: BTreeMap<String, ItemState>,
    recent_workspaces: Option<Vec<String>>,
    workspace_switch_enabled: Option<bool>,
}

impl MenuChanges {
    fn between(previous: &NativeMenuState, next: &NativeMenuState) -> Self {
        Self {
            accelerators: crate::keybindings::native_actions().filter_map(|id| {
                let effective = |state: &NativeMenuState| (!state.shortcuts_suspended)
                    .then(|| crate::keybindings::binding(id, &state.keybindings)).flatten();
                let next_binding = effective(next);
                (effective(previous) != next_binding).then(|| (id.to_owned(), next_binding))
            }).collect(),
            items: next
                .items
                .iter()
                .filter(|(id, value)| previous.items.get(*id) != Some(value))
                .map(|(id, value)| (id.clone(), value.clone()))
                .collect(),
            recent_workspaces: (previous.recent_workspaces != next.recent_workspaces)
                .then(|| next.recent_workspaces.clone()),
            workspace_switch_enabled: (previous.workspace_switch_enabled
                != next.workspace_switch_enabled)
                .then_some(next.workspace_switch_enabled),
        }
    }

    fn is_empty(&self) -> bool {
        self.accelerators.is_empty() && self.items.is_empty()
            && self.recent_workspaces.is_none()
            && self.workspace_switch_enabled.is_none()
    }
}

fn item<R: Runtime>(
    app: &AppHandle<R>,
    state: &NativeMenuState,
    id: &str,
    text: &str,
) -> tauri::Result<MenuItem<R>> {
    let value = state.items.get(id);
    let mut builder = MenuItemBuilder::with_id(
        id,
        value
            .and_then(|value| value.text.as_deref())
            .unwrap_or(text),
    )
    .enabled(
        value
            .map(|value| value.enabled)
            .unwrap_or(matches!(id, "chatmark.quit" | "chatmark.help.shortcuts")),
    );
    if let Some(shortcut) = (!state.shortcuts_suspended).then(|| crate::keybindings::binding(id, &state.keybindings)).flatten() {
        builder = builder.accelerator(shortcut);
    }
    builder.build(app)
}

pub(crate) fn build_app_menu<R: Runtime>(
    app: &AppHandle<R>,
    state: &NativeMenuState,
) -> tauri::Result<Menu<R>> {
    let make = |id, text| item(app, state, id, text);
    let app_menu = SubmenuBuilder::new(app, "Chatmark")
        .about(None)
        .separator()
        .item(&make("chatmark.settings", "Settings…")?)
        .separator()
        .services()
        .separator()
        .hide()
        .hide_others()
        .show_all()
        .separator()
        .item(&make("chatmark.quit", "Quit Chatmark")?)
        .build()?;
    let mut recent = SubmenuBuilder::with_id(app, RECENT_MENU_ID, "Recent Workspaces");
    if state.recent_workspaces.is_empty() {
        recent = recent.item(
            &MenuItemBuilder::with_id("recent-empty", "No Other Workspaces")
                .enabled(false)
                .build(app)?,
        );
    } else {
        for path in &state.recent_workspaces {
            recent = recent.item(
                &MenuItemBuilder::with_id(format!("chatmark.workspace.recent:{path}"), path)
                    .enabled(state.workspace_switch_enabled)
                    .build(app)?,
            );
        }
    }
    let file_menu = SubmenuBuilder::new(app, "File")
        .item(&make("chatmark.new-conversation", "New Conversation")?)
        .item(&make("chatmark.new-folder", "New Folder…")?)
        .separator()
        .item(&make("chatmark.workspace.open", "Open Workspace…")?)
        .item(&recent.build()?)
        .item(&make("chatmark.workspace.manage", "Manage Workspaces…")?)
        .item(&make("chatmark.workspace.reveal", "Reveal Workspace in Finder")?)
        .separator()
        .item(&make("chatmark.import", "Import Conversation…")?)
        .item(&make("chatmark.export", "Export Conversation…")?)
        .build()?;
    let edit_menu = SubmenuBuilder::new(app, "Edit")
        .undo()
        .redo()
        .separator()
        .cut()
        .copy()
        .paste()
        .select_all()
        .separator()
        .item(&make("chatmark.search", "Search Conversations")?)
        .build()?;
    let conversation_menu = SubmenuBuilder::new(app, "Conversation")
        .item(&make("chatmark.conversation.rename", "Rename…")?)
        .item(&make("chatmark.conversation.tags", "Edit Tags…")?)
        .item(&make("chatmark.conversation.move", "Move to Folder…")?)
        .item(&make("chatmark.conversation.pin", "Pin Conversation")?)
        .separator()
        .item(&make("chatmark.conversation.system", "Show System Prompt")?)
        .item(&make("chatmark.toggle-context", "Show Context Panel")?)
        .separator()
        .item(&make("chatmark.conversation.encrypt", "Encrypt Conversation…")?)
        .item(&make("chatmark.conversation.password", "Change Password…")?)
        .item(&make("chatmark.conversation.decrypt", "Remove Encryption…")?)
        .separator()
        .item(&make("chatmark.archive", "Archive Conversation")?)
        .item(&make("chatmark.conversation.trash", "Move to Trash…")?)
        .build()?;
    let tasks_menu = SubmenuBuilder::new(app, "Tasks")
        .item(&make("chatmark.task.schedule", "Schedule Current Conversation…")?)
        .item(&make("chatmark.task.edit", "Edit Schedule…")?)
        .separator()
        .item(&make("chatmark.task.run", "Run Now")?)
        .item(&make("chatmark.task.stop", "Stop Run")?)
        .separator()
        .item(&make("chatmark.task.toggle", "Pause Schedule")?)
        .item(&make("chatmark.task.remove", "Remove Schedule…")?)
        .build()?;
    let appearance = SubmenuBuilder::new(app, "Appearance")
        .item(&make("chatmark.theme.day", "Light")?)
        .item(&make("chatmark.theme.night", "Dark")?)
        .item(&make("chatmark.theme.settings", "Use Settings")?)
        .build()?;
    let view_menu = SubmenuBuilder::new(app, "View")
        .item(&make("chatmark.view.conversations", "Conversations")?)
        .item(&make("chatmark.view.archive", "Archive")?)
        .item(&make("chatmark.view.tasks", "Tasks")?)
        .separator()
        .item(&make("chatmark.toggle-sidebar", "Hide Sidebar")?)
        .separator()
        .item(&appearance)
        .separator()
        .fullscreen()
        .build()?;
    let window_menu = SubmenuBuilder::new(app, "Window")
        .minimize()
        .maximize()
        .build()?;
    let help_menu = SubmenuBuilder::new(app, "Help")
        .item(&make("chatmark.help.shortcuts", "Keyboard Shortcuts")?)
        .separator()
        .item(&make("chatmark.help.skills", "Open Skills Folder")?)
        .item(&make("chatmark.help.instructions", "Open Workspace Instructions")?)
        .build()?;
    let menu = MenuBuilder::new(app)
        .items(&[
            &app_menu,
            &file_menu,
            &edit_menu,
            &conversation_menu,
            &tasks_menu,
            &view_menu,
            &window_menu,
            &help_menu,
        ])
        .build()?;
    localize_menu(menu.items()?, &state.language)?;
    Ok(menu)
}

#[tauri::command]
pub(crate) fn update_app_menu(
    app: AppHandle,
    state: NativeMenuState,
    sync: State<MenuSyncState>,
) -> Result<(), String> {
    crate::keybindings::validate(&state.keybindings)?;
    let mut previous = sync
        .0
        .lock()
        .map_err(|_| "Menu synchronization lock is unavailable.")?;
    let changes = MenuChanges::between(&previous, &state);
    // Language changes are explicit and rare. Keep incremental updates for
    // ordinary navigation, but replace the menu once to translate every label.
    if previous.language != state.language {
        app.set_menu(build_app_menu(&app, &state).map_err(|error|error.to_string())?).map_err(|error|error.to_string())?;
        *previous = state;
        return Ok(());
    }
    if changes.is_empty() {
        return Ok(());
    }
    let menu = app.menu().ok_or("The application menu is unavailable.")?;
    update_menu_items(
        &app,
        menu.items().map_err(|error| error.to_string())?,
        &changes,
        &state,
    )
    .map_err(|error| error.to_string())?;
    *previous = state;
    Ok(())
}

fn update_menu_items<R: Runtime>(
    app: &AppHandle<R>,
    items: Vec<MenuItemKind<R>>,
    changes: &MenuChanges,
    state: &NativeMenuState,
) -> tauri::Result<()> {
    for entry in items {
        match entry {
            MenuItemKind::MenuItem(item) => {
                if let Some(value) = changes.items.get(item.id().as_ref()) {
                    if item.is_enabled()? != value.enabled {
                        item.set_enabled(value.enabled)?;
                    }
                    if let Some(text) = &value.text {
                        if item.text()? != *text {
                            item.set_text(text)?;
                        }
                    }
                }
            }
            MenuItemKind::Submenu(submenu) if submenu.id().as_ref() == RECENT_MENU_ID => {
                update_recent_workspaces(app, &submenu, changes, state)?;
            }
            MenuItemKind::Submenu(submenu) => {
                // muda 0.19 on macOS leaves the NSMenuItem key equivalent intact
                // when set_accelerator(None) is called. Replace only changed rows
                // so suspended and removed shortcuts really stop intercepting keys.
                for (index, child) in submenu.items()?.iter().enumerate() {
                    if let MenuItemKind::MenuItem(child) = child {
                        if changes.accelerators.contains_key(child.id().as_ref()) {
                            let replacement = item(app, state, child.id().as_ref(), &translated(&child.text()?, &state.language))?;
                            submenu.remove_at(index)?;
                            submenu.insert(&replacement, index)?;
                        }
                    }
                }
                update_menu_items(app, submenu.items()?, changes, state)?
            }
            _ => {}
        }
    }
    Ok(())
}

fn update_recent_workspaces<R: Runtime>(
    app: &AppHandle<R>,
    submenu: &Submenu<R>,
    changes: &MenuChanges,
    state: &NativeMenuState,
) -> tauri::Result<()> {
    // Keep the menu bar and its submenus installed. Only workspace list changes
    // require replacing rows; chat selection changes labels and availability.
    if let Some(paths) = &changes.recent_workspaces {
        while submenu.remove_at(0)?.is_some() {}
        if paths.is_empty() {
            submenu.append(
                &MenuItemBuilder::with_id("recent-empty", translated("No Other Workspaces", &state.language))
                    .enabled(false)
                    .build(app)?,
            )?;
        } else {
            for path in paths {
                submenu.append(
                    &MenuItemBuilder::with_id(format!("chatmark.workspace.recent:{path}"), path)
                        .enabled(state.workspace_switch_enabled)
                        .build(app)?,
                )?;
            }
        }
    } else if let Some(enabled) = changes.workspace_switch_enabled {
        for item in submenu.items()? {
            if let MenuItemKind::MenuItem(item) = item {
                if item.id().as_ref().starts_with("chatmark.workspace.recent:")
                    && item.is_enabled()? != enabled
                {
                    item.set_enabled(enabled)?;
                }
            }
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn native_menu_uses_the_shared_catalog_and_keeps_unknown_labels() {
        let catalog:serde_json::Value=serde_json::from_str(include_str!("../../src/locales/ru.json")).unwrap();
        assert_eq!(translated("File","ru"),catalog["File"].as_str().unwrap());
        assert_eq!(translated("&Copy","ru"),catalog["Copy"].as_str().unwrap());
        assert_eq!(translated("Cu&t","ru"),catalog["Cut"].as_str().unwrap());
        assert_eq!(translated("File","en"),"File");
        assert_eq!(translated("/workspace/Personal","ru"),"/workspace/Personal");
    }
    #[test]
    fn keybinding_and_modal_changes_update_accelerators_without_replacing_menus() {
        let previous = NativeMenuState::default();
        let mut next = previous.clone();
        next.keybindings.insert("chatmark.new-conversation".into(), "CmdOrCtrl+J".into());
        let changes = MenuChanges::between(&previous, &next);
        assert_eq!(changes.accelerators, BTreeMap::from([("chatmark.new-conversation".into(), Some("CmdOrCtrl+J".into()))]));
        assert!(changes.items.is_empty());
        assert!(changes.recent_workspaces.is_none());
        assert!(!changes.is_empty());
        let mut suspended = next.clone();
        suspended.shortcuts_suspended = true;
        let removed = MenuChanges::between(&next, &suspended).accelerators;
        assert!(removed.contains_key("chatmark.search"));
        assert!(removed.values().all(Option::is_none));
        assert!(!removed.contains_key("chatmark.composer.submit"));
        let restored = MenuChanges::between(&suspended, &next).accelerators;
        assert_eq!(removed.len(), restored.len());
        assert_eq!(restored["chatmark.new-conversation"].as_deref(), Some("CmdOrCtrl+J"));
        next.keybindings.insert("chatmark.new-conversation".into(), "".into());
        assert_eq!(MenuChanges::between(&previous, &next).accelerators["chatmark.new-conversation"], None);
        next.keybindings.insert("chatmark.new-conversation".into(), "CmdOrCtrl+N".into());
        assert!(MenuChanges::between(&previous, &next).is_empty());
    }


    #[test]
    fn chat_changes_update_commands_without_replacing_workspace_rows() {
        let previous: NativeMenuState = serde_json::from_value(serde_json::json!({
            "items":{"chatmark.conversation.pin":{"enabled":true,"text":"Pin Conversation"}},
            "recent_workspaces":["/workspace/other"],"workspace_switch_enabled":true
        }))
        .unwrap();
        assert!(MenuChanges::between(&previous, &previous).is_empty());
        let mut next = previous.clone();
        next.items
            .get_mut("chatmark.conversation.pin")
            .unwrap()
            .text = Some("Unpin Conversation".into());
        let changes = MenuChanges::between(&previous, &next);
        assert_eq!(
            changes.items["chatmark.conversation.pin"].text.as_deref(),
            Some("Unpin Conversation")
        );
        assert!(changes.recent_workspaces.is_none());
        assert!(changes.workspace_switch_enabled.is_none());
        next.items
            .get_mut("chatmark.conversation.pin")
            .unwrap()
            .enabled = false;
        assert!(!MenuChanges::between(&previous, &next).items["chatmark.conversation.pin"].enabled);
    }

    #[test]
    fn workspace_availability_changes_do_not_replace_rows_but_new_paths_do() {
        let previous = NativeMenuState {
            recent_workspaces: vec!["/workspace/other".into()],
            workspace_switch_enabled: true,
            ..Default::default()
        };
        let mut next = previous.clone();
        next.workspace_switch_enabled = false;
        let changes = MenuChanges::between(&previous, &next);
        assert!(changes.items.is_empty());
        assert!(changes.recent_workspaces.is_none());
        assert_eq!(changes.workspace_switch_enabled, Some(false));
        for paths in [vec!["/workspace/new".into()], vec![]] {
            next.recent_workspaces = paths.clone();
            assert_eq!(
                MenuChanges::between(&previous, &next).recent_workspaces,
                Some(paths)
            );
        }
    }
}

#[tauri::command]
pub(crate) fn open_workspace_instructions(
    app: AppHandle,
    state: State<WorkspaceState>,
) -> Result<(), String> {
    let root = state.root()?;
    crate::tools::workspace_context(&root)?;
    app.opener()
        .open_path(
            root.join(".chatmark/chatmark.md")
                .to_string_lossy()
                .into_owned(),
            None::<&str>,
        )
        .map_err(|error| error.to_string())
}
