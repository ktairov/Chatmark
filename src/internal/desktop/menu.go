package desktop

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/tasks"
	"github.com/egoist/mygo"
)

func (a *app) modalOpen() bool {
	return a.quitPrompt || a.tagManager || a.workspaceManager != nil || a.renaming || a.settingsOpen || a.recovery.review ||
		a.form != nil || a.password != nil || a.tasksPage != nil && (a.tasksPage.draft != nil || a.tasksPage.remove != nil)
}

func (a *app) menu() {
	state := a.currentMenuState()
	if a.menuUnchanged(state) {
		return
	}
	a.rememberMenu(state)
	items := a.menuItems()
	if !sameMenuStructure(a.nativeMenuItems, items) {
		a.nativeMenuItems = items
		mygo.App.SetMenu(mygo.NewMenu(items))
		return
	}
	updateMenuItems(a.nativeMenuItems, items)
}

func sameMenuStructure(current, next []*mygo.MenuItem) bool {
	if len(current) != len(next) {
		return false
	}
	for i, item := range next {
		old := current[i]
		if old.ID != item.ID || old.Role != item.Role || item.Type != "" && old.Type != item.Type {
			return false
		}
		// MyGo supplies default submenu items for some roles when it installs them.
		if item.Submenu != nil && !sameMenuStructure(old.Submenu, item.Submenu) {
			return false
		}
	}
	return true
}

func updateMenuItems(current, next []*mygo.MenuItem) {
	for i, item := range next {
		old := current[i]
		if item.Label != "" && old.Label != item.Label {
			old.SetLabel(item.Label)
		}
		if item.Role == "" && old.Accelerator != item.Accelerator {
			old.SetAccelerator(item.Accelerator)
		}
		if old.IsEnabled() == item.Disabled {
			old.SetEnabled(!item.Disabled)
		}
		if item.Submenu != nil {
			updateMenuItems(old.Submenu, item.Submenu)
		}
	}
}

func (a *app) menuItems() []*mygo.MenuItem {
	return a.menuItemsForPlatform(runtime.GOOS)
}

func (a *app) menuItemsForPlatform(goos string) []*mygo.MenuItem {
	ready := !a.navigationBlocked() && !a.modalOpen()
	organize := !a.organizationUnavailable() && !a.modalOpen()
	viewReady := !a.pageNavigationBlocked() && !a.modalOpen()
	if a.recovery.path != "" {
		ready = !a.workspaceRecoveryBusy() && !a.modalOpen()
		viewReady = ready
	}
	workspace := a.store != nil && a.recovery.path == ""
	chat := workspace && a.file != nil && a.tasksPage == nil
	archived, protected, unlocked, pinned, writable, scheduled := false, false, false, false, false, false
	if chat {
		meta := a.file.Document.Meta
		archived, pinned = meta.Archived, meta.Pinned
		protected, unlocked = a.file.IsProtected(), a.file.IsUnlocked()
		writable, scheduled = !a.file.Document.ReadOnly, len(meta.Tasks) != 0
	}
	var selected *tasks.Entry
	if a.tasksPage != nil {
		selected = a.tasksPage.selectedTask()
	}
	running := selected != nil && selected.Last != nil && selected.Last.FinishedAt == nil
	canTask := ready && selected != nil && selected.Err == nil && !running
	canSchedule := ready && workspace && a.file != nil && !a.file.IsProtected() &&
		!a.file.Document.Meta.Archived && !a.file.Document.ReadOnly
	item := func(id, label, shortcut string, enabled bool, run func()) *mygo.MenuItem {
		if binding, ok := a.preferences.Keybindings[id]; ok {
			shortcut = binding
		}
		if a.settingsOpen && a.settingsSection == "Keybindings" && a.shortcutEditing != "" {
			shortcut = ""
		}
		entry := &mygo.MenuItem{ID: id, Label: a.t(label), Accelerator: nativeAccelerator(shortcut), Disabled: !enabled}
		entry.Click = func(*mygo.MenuItem, *mygo.Window) {
			a.update(func() {
				if entry.IsEnabled() {
					run()
				}
			})
		}
		return entry
	}
	role := func(role mygo.MenuRole) *mygo.MenuItem { return &mygo.MenuItem{Role: role} }
	sep := mygo.Separator
	group := func(label string, items ...*mygo.MenuItem) *mygo.MenuItem {
		return &mygo.MenuItem{Label: a.t(label), Submenu: items}
	}
	recent := group("Recent Workspaces")
	for _, root := range a.workspaceRoots() {
		if workspace && root == a.store.Root {
			continue
		}
		recent.Submenu = append(recent.Submenu, &mygo.MenuItem{ID: "workspace:" + root, Label: root, Disabled: !ready,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.update(func() { a.switchWorkspace(root) }) }})
	}
	if len(recent.Submenu) == 0 {
		recent.Submenu = []*mygo.MenuItem{{Label: a.t("No Other Workspaces"), Disabled: true}}
	}

	verb := func(state bool, on, off string) string {
		if state {
			return on
		}
		return off
	}
	form := func(operation string) func() { return func() { a.beginChatForm(operation, a.file.Path) } }
	password := func(operation string) func() { return func() { a.password = &passwordForm{operation: operation} } }
	view := func(archive bool) func() { return func() { a.tasksPage, a.showArchive = nil, archive } }
	withTask := func(run func(tasks.Entry)) func() {
		return func() {
			if a.tasksPage != nil {
				if current := a.tasksPage.selectedTask(); current != nil {
					run(*current)
				}
			}
		}
	}
	settingsItem := item(settingsShortcut, "Settings…", "CmdOrCtrl+Comma", ready, a.openSettings)
	quitItem := item("chatmark.quit", "Quit Chatmark", "CmdOrCtrl+Q", true, mygo.App.Quit)
	windowMenu := group("Window", role(mygo.RoleMinimize), &mygo.MenuItem{Role: mygo.RoleZoom, Label: a.t("Maximize")})
	windowMenu.Role = mygo.RoleWindow
	helpMenu := group("Help",
		item("chatmark.help.shortcuts", "Keyboard Shortcuts", "", ready, func() { a.openSettingsSection("Keybindings") }), sep(),
		item("chatmark.help.skills", "Open Skills Folder", "", ready && workspace, func() { a.openWorkspaceResource("skills", true) }),
		item("chatmark.help.instructions", "Open Workspace Instructions", "", ready && workspace, func() { a.openWorkspaceResource("chatmark.md", false) }))
	helpMenu.Role = mygo.RoleHelp

	menus := []*mygo.MenuItem{
		group("File",
			item("chatmark.new-conversation", "New Conversation", "CmdOrCtrl+N", ready && workspace, a.create),
			item("chatmark.new-folder", "New Folder…", "", organize && workspace, func() { a.beginFolderForm("new-folder", a.activeFolder) }), sep(),
			item("chatmark.workspace.open", "Open Workspace…", "CmdOrCtrl+O", ready, a.choose), recent,
			item("chatmark.workspace.manage", "Manage Workspaces…", "", !a.ioBusy && a.taskRun == nil && !a.modalOpen(), a.openWorkspaceManager),
			item("chatmark.workspace.reveal", "Reveal Workspace in Finder", "", ready && workspace, func() { mygo.Shell.ShowItemInFolder(a.store.Root) }), sep(),
			item("chatmark.import", "Import Conversation…", "", ready && workspace, a.importChat),
			item("chatmark.export", "Export Conversation…", "", ready && chat, func() { a.exportChat(false) })),
		group("Edit", role(mygo.RoleUndo), role(mygo.RoleRedo), sep(), role(mygo.RoleCut), role(mygo.RoleCopy), role(mygo.RolePaste), role(mygo.RoleSelectAll), sep(),
			item("chatmark.find", "Find in Chat", "CmdOrCtrl+F", chat && (!protected || unlocked) && !a.modalOpen(), a.openChatFind),
			item("chatmark.search", "Search Conversations", "CmdOrCtrl+K", ready && workspace, a.searchFromMenu)),
		group("Conversation",
			item("chatmark.conversation.rename", "Rename…", "", ready && chat && !archived, a.startRename),
			item("chatmark.conversation.tags", "Edit Tags…", "", organize && chat && !archived, form("tags")),
			item("chatmark.conversation.move", "Move to Folder…", "", organize && chat && !archived, form("move-chat")),
			item("chatmark.conversation.pin", verb(pinned, "Unpin Conversation", "Pin Conversation"), "", organize && chat && !archived, func() {
				file := *a.file
				a.changeMetadata(file, conversation.MetadataPatch{Pinned: conversation.Bool(!file.Document.Meta.Pinned)})
			}), sep(),
			item("chatmark.conversation.system", verb(a.systemOpen, "Hide System Prompt", "Show System Prompt"), "", ready && chat && !protected, func() { a.systemOpen = !a.systemOpen }),
			item("chatmark.toggle-context", verb(a.contextOpen, "Hide Context Panel", "Show Context Panel"), "", ready && chat, func() { a.contextOpen = !a.contextOpen }), sep(),
			item("chatmark.conversation.restore-messages", "Restore Hidden Messages", "", ready && chat && writable && a.file.Document.HasRestorableMessages(), a.restoreHiddenMessages),
			item("chatmark.conversation.encrypt", verb(protected, verb(unlocked, "Lock Conversation", "Unlock Conversation…"), "Encrypt Conversation…"), "",
				ready && chat && !a.hasDraft() && (protected || !archived && !scheduled && writable), func() {
					switch {
					case a.file.IsUnlocked():
						a.lockChat()
					case a.file.IsProtected():
						password("unlock")()
					default:
						password("protect")()
					}
				}),
			item("chatmark.conversation.password", "Change Password…", "", ready && chat && protected && !archived && !a.hasDraft(), password("change")),
			item("chatmark.conversation.decrypt", "Remove Encryption…", "", ready && chat && unlocked && !archived && !a.hasDraft(), password("remove")), sep(),
			item("chatmark.archive", verb(archived, "Restore Conversation", "Archive Conversation"), "CmdOrCtrl+Shift+A", organize && chat && !a.file.IsDraft(), func() {
				file := *a.file
				a.changeMetadata(file, conversation.MetadataPatch{Archived: conversation.Bool(!file.Document.Meta.Archived)})
			}),
			item("chatmark.conversation.trash", "Move to Trash…", "", organize && chat, form("trash-chat"))),
		group("Tasks",
			item("chatmark.task.schedule", "Schedule Current Conversation…", "", canSchedule, a.scheduleCurrentConversation),
			item("chatmark.task.edit", "Edit Schedule…", "", canTask, withTask(func(entry tasks.Entry) { a.taskDraftFor(&entry) })), sep(),
			item("chatmark.task.run", "Run Now", "", canTask, withTask(a.runTask)),
			item("chatmark.task.stop", "Stop Run", "", !a.modalOpen() && (running || a.tasksPage != nil && a.tasksPage.running), withTask(a.stopTaskFromMenu)), sep(),
			item("chatmark.task.toggle", verb(selected != nil && !selected.Task.Enabled, "Resume Schedule", "Pause Schedule"), "", canTask, withTask(func(entry tasks.Entry) { a.updateTask(entry, false) })),
			item("chatmark.task.remove", "Remove Schedule…", "", canTask, withTask(func(entry tasks.Entry) { a.tasksPage.remove = &entry })), sep(),
			item("chatmark.task.refresh", "Refresh", "", ready && a.tasksPage != nil, a.refreshTasks),
			item("chatmark.task.background", a.backgroundScheduleLabel(), "", ready && a.tasksPage != nil && goos == "darwin", a.toggleBackgroundSchedule)),
		group("View",
			item("chatmark.view.conversations", "Conversations", "", viewReady, view(false)),
			item("chatmark.view.archive", "Archive", "", viewReady, view(true)),
			item("chatmark.view.tasks", "Tasks", "", viewReady && workspace, a.openTasks), sep(),
			item("chatmark.toggle-sidebar", verb(a.sidebarHidden, "Show Sidebar", "Hide Sidebar"), "CmdOrCtrl+B", ready, func() { a.sidebarHidden = !a.sidebarHidden }), sep(),
			group("Appearance",
				item("chatmark.theme.toggle", "Toggle Day/Night Mode", "CmdOrCtrl+D", ready, a.toggleMenuTheme),
				item("chatmark.theme.settings", "Use Settings", "", ready && a.menuColorMode != "", func() { a.menuColorMode = "" })), sep(),
			role(mygo.RoleToggleFullScreen)),
		windowMenu, helpMenu,
	}
	if goos == "darwin" {
		appMenu := group("Chatmark", role(mygo.RoleAbout), sep(), settingsItem, sep(),
			role(mygo.RoleServices), sep(), role(mygo.RoleHide), role(mygo.RoleHideOthers), role(mygo.RoleUnhide), sep(), quitItem)
		appMenu.Role = mygo.RoleAppMenu
		return append([]*mygo.MenuItem{appMenu}, menus...)
	}
	fileMenu, editMenu := menus[0], menus[1]
	fileMenu.Submenu = append(fileMenu.Submenu, sep(), quitItem)
	editMenu.Submenu = append(editMenu.Submenu, sep(), settingsItem)
	return menus
}

// Keybindings store punctuation as key names. MyGo accelerators use literal characters.
func nativeAccelerator(shortcut string) string {
	i := strings.LastIndexByte(shortcut, '+')
	if i < 0 {
		return shortcut
	}
	key := shortcut[i+1:]
	punctuation := map[string]string{
		"Comma": ",", "Period": ".", "Slash": "/", "Backslash": "\\",
		"Minus": "-", "Equal": "=", "Semicolon": ";", "Quote": "'", "Backquote": "`",
		"BracketLeft": "[", "BracketRight": "]",
	}
	if symbol, ok := punctuation[key]; ok {
		return shortcut[:i+1] + symbol
	}
	return shortcut
}

func (a *app) searchFromMenu() {
	a.sidebarHidden, a.focusSearch = false, true
}

func (a *app) toggleMenuTheme() {
	a.menuColorMode = "dark"
	if a.nativeDark != nil && *a.nativeDark {
		a.menuColorMode = "light"
	}
}

func (a *app) scheduleCurrentConversation() {
	a.openTasks()
	if a.tasksPage != nil {
		a.taskDraftFor(nil)
	}
}

func (a *app) stopTaskFromMenu(entry tasks.Entry) {
	if a.taskRun != nil && a.taskRun.id == entry.Task.ID {
		a.taskRun.cancel()
	} else if entry.Last != nil && entry.Last.FinishedAt == nil {
		store, taskID, runID := a.store, entry.Task.ID, entry.Last.ID
		a.taskOperation(func() error { return tasks.Stop(store, taskID, runID) }, nil)
	}
}

func (a *app) openWorkspaceResource(name string, directory bool) {
	if a.store == nil {
		return
	}
	root, err := os.OpenRoot(a.store.Root)
	if err != nil {
		a.reportProblem(err.Error())
		return
	}
	defer root.Close()
	relative := filepath.Join(".chatmark", name)
	if directory {
		err = root.MkdirAll(relative, 0700)
	} else if _, statErr := root.Stat(relative); errors.Is(statErr, fs.ErrNotExist) {
		err = root.MkdirAll(".chatmark", 0700)
		if err == nil {
			var file *os.File
			file, err = root.OpenFile(relative, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err == nil {
				err = file.Close()
			} else if errors.Is(err, fs.ErrExist) {
				err = nil
			}
		}
	} else {
		err = statErr
	}
	if err == nil {
		err = mygo.Shell.OpenPath(filepath.Join(a.store.Root, relative))
	}
	if err != nil {
		a.reportProblem(err.Error())
	}
}
