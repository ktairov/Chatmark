use tauri::{
    menu::{Menu, MenuBuilder, MenuItemBuilder, SubmenuBuilder},
    Runtime,
};

pub(crate) fn build_app_menu<R: Runtime>(app: &tauri::App<R>) -> tauri::Result<Menu<R>> {
    let new_chat = MenuItemBuilder::with_id("chatmark.new-conversation", "New Conversation")
        .accelerator("CmdOrCtrl+N")
        .build(app)?;
    let new_folder = MenuItemBuilder::with_id("chatmark.new-folder", "New Folder…").build(app)?;
    let import_chat = MenuItemBuilder::with_id("chatmark.import", "Import Conversation…").build(app)?;
    let export_chat = MenuItemBuilder::with_id("chatmark.export", "Export Current Conversation…").build(app)?;
    let settings = MenuItemBuilder::with_id("chatmark.settings", "Settings…")
        .accelerator("CmdOrCtrl+,")
        .build(app)?;
    let search = MenuItemBuilder::with_id("chatmark.search", "Search Conversations")
        .accelerator("CmdOrCtrl+K")
        .build(app)?;
    let archive = MenuItemBuilder::with_id("chatmark.archive", "Archive or Restore Current Conversation")
        .accelerator("CmdOrCtrl+Shift+A")
        .build(app)?;
    let toggle_sidebar = MenuItemBuilder::with_id("chatmark.toggle-sidebar", "Toggle Sidebar")
        .accelerator("CmdOrCtrl+B")
        .build(app)?;
    let toggle_context = MenuItemBuilder::with_id("chatmark.toggle-context", "Toggle Context Panel").build(app)?;
    let theme_day = MenuItemBuilder::with_id("chatmark.theme.day", "Day").build(app)?;
    let theme_night = MenuItemBuilder::with_id("chatmark.theme.night", "Night").build(app)?;
    let theme_settings = MenuItemBuilder::with_id("chatmark.theme.settings", "Use Appearance Setting").build(app)?;
    let quit = MenuItemBuilder::with_id("chatmark.quit", "Quit Chatmark")
        .accelerator("CmdOrCtrl+Q")
        .build(app)?;

    let app_menu = SubmenuBuilder::new(app, "Chatmark")
        .about(None)
        .separator()
        .item(&settings)
        .separator()
        .services()
        .separator()
        .hide()
        .hide_others()
        .show_all()
        .separator()
        .item(&quit)
        .build()?;
    let file_menu = SubmenuBuilder::new(app, "File")
        .item(&new_chat)
        .item(&new_folder)
        .separator()
        .item(&import_chat)
        .item(&export_chat)
        .separator()
        .item(&archive)
        .build()?;
    let edit_menu = SubmenuBuilder::new(app, "Edit")
        .undo()
        .redo()
        .separator()
        .cut()
        .copy()
        .paste()
        .select_all()
        .build()?;
    let theme_menu = SubmenuBuilder::new(app, "Appearance")
        .item(&theme_day)
        .item(&theme_night)
        .item(&theme_settings)
        .build()?;
    let view_menu = SubmenuBuilder::new(app, "View")
        .item(&search)
        .item(&toggle_sidebar)
        .item(&toggle_context)
        .item(&theme_menu)
        .separator()
        .fullscreen()
        .build()?;
    let window_menu = SubmenuBuilder::new(app, "Window")
        .minimize()
        .maximize()
        .build()?;

    MenuBuilder::new(app)
        .items(&[
            &app_menu,
            &file_menu,
            &edit_menu,
            &view_menu,
            &window_menu,
        ])
        .build()
}
