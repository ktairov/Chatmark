use crate::WorkspaceState;
use serde::Deserialize;
use std::collections::BTreeMap;
use tauri::{
    menu::{Menu, MenuBuilder, MenuItem, MenuItemBuilder, SubmenuBuilder},
    AppHandle, Runtime, State,
};
use tauri_plugin_opener::OpenerExt;

#[derive(Default, Deserialize)]
pub(crate) struct NativeMenuState {
    #[serde(default)]
    items: BTreeMap<String, ItemState>,
    #[serde(default)]
    recent_workspaces: Vec<String>,
    #[serde(default)]
    workspace_switch_enabled: bool,
}

#[derive(Deserialize)]
struct ItemState {
    enabled: bool,
    text: Option<String>,
}

fn item<R: Runtime>(
    app: &AppHandle<R>,
    state: &NativeMenuState,
    id: &str,
    text: &str,
    shortcut: Option<&str>,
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
    if let Some(shortcut) = shortcut {
        builder = builder.accelerator(shortcut);
    }
    builder.build(app)
}

pub(crate) fn build_app_menu<R: Runtime>(
    app: &AppHandle<R>,
    state: &NativeMenuState,
) -> tauri::Result<Menu<R>> {
    let make = |id, text, shortcut| item(app, state, id, text, shortcut);
    let app_menu = SubmenuBuilder::new(app, "Chatmark")
        .about(None)
        .separator()
        .item(&make(
            "chatmark.settings",
            "Settings…",
            Some("CmdOrCtrl+,"),
        )?)
        .separator()
        .services()
        .separator()
        .hide()
        .hide_others()
        .show_all()
        .separator()
        .item(&make(
            "chatmark.quit",
            "Quit Chatmark",
            Some("CmdOrCtrl+Q"),
        )?)
        .build()?;
    let mut recent = SubmenuBuilder::new(app, "Recent Workspaces");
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
        .item(&make(
            "chatmark.new-conversation",
            "New Conversation",
            Some("CmdOrCtrl+N"),
        )?)
        .item(&make("chatmark.new-folder", "New Folder…", None)?)
        .separator()
        .item(&make(
            "chatmark.workspace.open",
            "Open Workspace…",
            Some("CmdOrCtrl+O"),
        )?)
        .item(&recent.build()?)
        .item(&make(
            "chatmark.workspace.manage",
            "Manage Workspaces…",
            None,
        )?)
        .item(&make(
            "chatmark.workspace.reveal",
            "Reveal Workspace in Finder",
            None,
        )?)
        .separator()
        .item(&make("chatmark.import", "Import Conversation…", None)?)
        .item(&make("chatmark.export", "Export Conversation…", None)?)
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
        .item(&make(
            "chatmark.search",
            "Search Conversations",
            Some("CmdOrCtrl+K"),
        )?)
        .build()?;
    let conversation_menu = SubmenuBuilder::new(app, "Conversation")
        .item(&make("chatmark.conversation.rename", "Rename…", None)?)
        .item(&make("chatmark.conversation.tags", "Edit Tags…", None)?)
        .item(&make(
            "chatmark.conversation.move",
            "Move to Folder…",
            None,
        )?)
        .item(&make(
            "chatmark.conversation.pin",
            "Pin Conversation",
            None,
        )?)
        .separator()
        .item(&make(
            "chatmark.conversation.system",
            "Show System Prompt",
            None,
        )?)
        .item(&make(
            "chatmark.toggle-context",
            "Show Context Panel",
            None,
        )?)
        .separator()
        .item(&make(
            "chatmark.conversation.encrypt",
            "Encrypt Conversation…",
            None,
        )?)
        .item(&make(
            "chatmark.conversation.password",
            "Change Password…",
            None,
        )?)
        .item(&make(
            "chatmark.conversation.decrypt",
            "Remove Encryption…",
            None,
        )?)
        .separator()
        .item(&make(
            "chatmark.archive",
            "Archive Conversation",
            Some("CmdOrCtrl+Shift+A"),
        )?)
        .item(&make(
            "chatmark.conversation.trash",
            "Move to Trash…",
            None,
        )?)
        .build()?;
    let tasks_menu = SubmenuBuilder::new(app, "Tasks")
        .item(&make(
            "chatmark.task.schedule",
            "Schedule Current Conversation…",
            None,
        )?)
        .item(&make("chatmark.task.edit", "Edit Schedule…", None)?)
        .separator()
        .item(&make("chatmark.task.run", "Run Now", None)?)
        .item(&make("chatmark.task.stop", "Stop Run", None)?)
        .separator()
        .item(&make("chatmark.task.toggle", "Pause Schedule", None)?)
        .item(&make("chatmark.task.remove", "Remove Schedule…", None)?)
        .build()?;
    let appearance = SubmenuBuilder::new(app, "Appearance")
        .item(&make("chatmark.theme.day", "Light", None)?)
        .item(&make("chatmark.theme.night", "Dark", None)?)
        .item(&make("chatmark.theme.settings", "Use Settings", None)?)
        .build()?;
    let view_menu = SubmenuBuilder::new(app, "View")
        .item(&make("chatmark.view.conversations", "Conversations", None)?)
        .item(&make("chatmark.view.archive", "Archive", None)?)
        .item(&make("chatmark.view.tasks", "Tasks", None)?)
        .separator()
        .item(&make(
            "chatmark.toggle-sidebar",
            "Hide Sidebar",
            Some("CmdOrCtrl+B"),
        )?)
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
        .item(&make(
            "chatmark.help.shortcuts",
            "Keyboard Shortcuts",
            None,
        )?)
        .separator()
        .item(&make("chatmark.help.skills", "Open Skills Folder", None)?)
        .item(&make(
            "chatmark.help.instructions",
            "Open Workspace Instructions",
            None,
        )?)
        .build()?;
    MenuBuilder::new(app)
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
        .build()
}

#[tauri::command]
pub(crate) fn update_app_menu(app: AppHandle, state: NativeMenuState) -> Result<(), String> {
    let menu = build_app_menu(&app, &state).map_err(|error| error.to_string())?;
    app.set_menu(menu).map_err(|error| error.to_string())?;
    Ok(())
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
