package desktop

import (
	"maps"
	"slices"

	"chatmark/internal/workspace"
)

type menuState struct {
	ready, viewReady, workspace, chat, organize, manageWorkspace                bool
	file                                                                        *workspace.File
	raw, root, language                                                         string
	archived, protected, unlocked, pinned, writable, scheduled, draft, hasDraft bool
	systemOpen, contextOpen, sidebarHidden, themeOverride, editingShortcut      bool
	hasTask, taskEnabled, taskInvalid, taskRunning, pageRunning                 bool
}

type menuCache struct {
	valid       bool
	state       menuState
	keybindings map[string]string
	roots       []string
}

func (a *app) currentMenuState() menuState {
	state := menuState{
		organize: !a.organizationUnavailable() && !a.modalOpen(), manageWorkspace: !a.ioBusy && a.taskRun == nil && !a.modalOpen(),
		ready: !a.navigationBlocked() && !a.modalOpen(), viewReady: !a.pageNavigationBlocked() && !a.modalOpen(),
		workspace: a.store != nil && a.recovery.path == "", file: a.file, root: a.currentWorkspaceRoot(), language: a.language(),
		systemOpen: a.systemOpen, contextOpen: a.contextOpen, sidebarHidden: a.sidebarHidden, themeOverride: a.menuColorMode != "",
		editingShortcut: a.settingsOpen && a.settingsSection == "Keybindings" && a.shortcutEditing != "", hasDraft: a.hasDraft(),
	}
	if a.recovery.path != "" {
		state.ready = !a.workspaceRecoveryBusy() && !a.modalOpen()
		state.viewReady = state.ready
	}
	state.chat = state.workspace && a.file != nil && a.tasksPage == nil
	if a.file != nil {
		meta := a.file.Document.Meta
		state.raw = a.file.Document.Raw
		state.archived, state.protected, state.unlocked, state.pinned = meta.Archived, a.file.IsProtected(), a.file.IsUnlocked(), meta.Pinned
		state.writable, state.scheduled, state.draft = !a.file.Document.ReadOnly, len(meta.Tasks) > 0, a.file.IsDraft()
	}
	if page := a.tasksPage; page != nil {
		state.pageRunning = page.running
		if selected := page.selectedTask(); selected != nil {
			state.hasTask, state.taskEnabled, state.taskInvalid = true, selected.Task.Enabled, selected.Err != nil
			state.taskRunning = selected.Last != nil && selected.Last.FinishedAt == nil
		}
	}
	return state
}

func (a *app) menuUnchanged(state menuState) bool {
	cache := &a.nativeMenuCache
	return cache.valid && cache.state == state && maps.Equal(cache.keybindings, a.preferences.Keybindings) && slices.Equal(cache.roots, a.workspaceOptions)
}

func (a *app) rememberMenu(state menuState) {
	a.nativeMenuCache = menuCache{valid: true, state: state, keybindings: maps.Clone(a.preferences.Keybindings), roots: slices.Clone(a.workspaceOptions)}
}
