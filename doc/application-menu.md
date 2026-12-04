# Application menu

Chatmark groups native commands by what they act on.

| Menu | Commands |
| --- | --- |
| **Chatmark** | Settings and standard application actions on macOS. |
| **File** | New conversations and folders, recent and managed workspaces, import and export. |
| **Edit** | Standard text editing and conversation search. |
| **Conversation** | Rename, tags, move, pin, prompt and context visibility, protection, archive, and Trash. |
| **Tasks** | Create or edit a schedule, run or stop a task, pause or resume it, remove its schedule, and manage background scheduling on macOS. |
| **View** | Conversations, Archive, Tasks, sidebar visibility, appearance, and full screen. |
| **Window** | Native minimize and maximize controls. |
| **Help** | Keyboard shortcuts, the workspace skills folder, and workspace instructions. |

On other desktop platforms, use **Edit → Settings…** and **File → Quit Chatmark**. Commands that need a conversation or task are enabled only with an eligible selection. In the Tasks view, task commands act on the selected task. Removing a schedule keeps its conversation and messages.

**Settings → Keybindings** lists configurable shortcuts. Common defaults include **Cmd/Ctrl+N** for a new conversation, **Cmd/Ctrl+,** for settings, **Cmd/Ctrl+K** for search, and **Cmd/Ctrl+B** for the sidebar. **Cmd/Ctrl+D** toggles Day/Night mode, and **View → Appearance → Use Settings** clears the temporary override. Composer send and newline bindings are configured separately.

The menu implementation is in [menu.go](../src/internal/desktop/menu.go). Chatmark updates labels, enabled states, and shortcuts in place when the menu structure is unchanged.
