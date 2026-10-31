# Application menu

The native menu groups actions by scope:

- **Chatmark:** application settings and standard system actions.
- **File:** new conversations/folders, workspace selection and Finder access, import/export.
- **Edit:** native text editing and conversation search.
- **Conversation:** organization, prompt/context visibility, encryption, archive/restore and trash.
- **Tasks:** scheduling the current conversation, editing and controlling the selected task, and removing its schedule.
- **View:** Conversations/Archive/Tasks, sidebar visibility, appearance and full screen.
- **Window:** native window controls.
- **Help:** keyboard shortcuts, the installed skills folder, and `.chatmark/chatmark.md` workspace instructions.

Context-dependent commands are disabled without an eligible selection, during conflicting operations, or while an application dialog is open. Labels reflect the selected object's state: Archive/Restore, Pin/Unpin, Encrypt/Lock and Pause/Resume. In the Tasks view, conversation commands cannot act on the conversation hidden behind task details. Task controls require an explicitly selected task. Removing a schedule asks for confirmation and leaves the conversation and messages intact; moving a conversation to Trash is a separate command.

Recent Workspaces lists other configured workspace paths. Switching and workspace-wide import are disabled while generations or tasks run. Paths not present in the current settings are not accepted as recent-workspace menu actions.

Default shortcuts are Cmd/Ctrl+N (new conversation), Cmd/Ctrl+, (settings), Cmd/Ctrl+K (search), Cmd/Ctrl+B (sidebar), Cmd/Ctrl+Shift+A (archive/restore), Cmd/Ctrl+Q (quit), and Cmd/Ctrl+O (open workspace). Settings → Keybindings records, disables or restores application shortcuts and the independent Send message / Insert new line composer actions. Their defaults are Enter to send and Cmd/Ctrl+Enter for a new line; Enter and Shift+Enter can be assigned to composer actions without a modifier. Explicit older Cmd/Ctrl+Enter assignments are retained, with Shift+Enter chosen for the new newline action when needed to avoid a conflict. Standard editing/window shortcuts are reserved; picker keys and message editing remain fixed. Menu accelerators update existing items without rebuilding the menu, and are suspended during dialogs or message editing so shortcut recording does not execute commands. Composer actions remain in the composer rather than duplicating its controls in the menu.

`appMenu.ts` derives the menu's availability and dynamic labels. The same snapshot guards frontend command dispatch and updates the native Rust menu. Updates are serialized and keyed by menu state rather than streaming content. No documentation or issue-report links are displayed without an established public destination.

The installed native menu is retained while changing chats. Rust changes only existing item labels/enabled flags; identical snapshots do nothing. Recent-workspace rows are replaced only when the path list changes, not when a busy state merely enables/disables workspace switching.

Appearance uses one **Toggle Day/Night Mode** command and one configurable keybinding, **Cmd+D** on macOS (**Ctrl+D** elsewhere) by default. The document theme icon invokes the same action. **Use Settings** clears the temporary override. Older directional theme bindings are removed on settings load; an existing toggle binding wins, otherwise the former Day binding is retained when nonempty, falling back to Night.
