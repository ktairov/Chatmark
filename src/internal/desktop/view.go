package desktop

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

func (a *app) workspaceContent(c *ui.Context, locked, contextDocked bool) {
	t := c.Theme()
	column := ui.Column(c).Key("workspace-content").Grow(1).AlignSelf(ui.Stretch).MinWidth(0).
		Margin(workspaceInset).
		Radius(workspaceRadius).Border(1, t.Border).Background(t.Background).Clip()
	if a.tasksPage != nil || a.file == nil {
		column.Padding(0, 0, 8).Gap(7)
	}
	column.Children(func() {
		if a.tasksPage != nil {
			a.taskPageView(c)
			return
		}
		if locked {
			a.lockedConversation(c)
			return
		}
		if a.file == nil {
			a.workspaceToolbar(c).Children(func() {
				a.sidebarToggle(c)
				a.workspaceTitleArea(c)
				if a.sidebarHidden {
					a.settingsButton(c)
				}
			})
			ui.Column(c).Grow(1).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, assistantAvatar).Size(38, 38).TextColor(t.Accent)
				ui.Text(c, a.t("Open a chat or create a new conversation.")).TextColor(t.TextMuted).Margin(12, 0)
			})
		} else {
			a.chatHeader(c)
			messages := a.prepareHistory()
			a.chatFindBar(c, messages, contextDocked)
			ui.Row(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
				ui.Column(c).Grow(1).FillHeight().MinWidth(0).Padding(7, chatColumnPadding, 8).Gap(7).Children(func() {
					a.systemDisclosure(c)
					ui.Box(c).Height(13).Shrink(0)

					if reason := a.file.Document.Reason(); reason != "" && !a.file.Document.Meta.Archived {
						ui.Text(c, a.t(reason)).TextColor(t.TextMuted)
					}
					documentKey := filepath.Join(a.store.Root, a.file.Path)
					a.historyView(c, messages)
					if len(a.pending) > 0 {
						ui.Text(c, a.t("Reply is in memory; disk save failed. Copy it before resolving an external edit.")).TextColor(t.Danger)
						if a.actionButton(c, a.t("Retry saving reply"), "primary").Disabled(a.busy()).Clicked() {
							a.retry()
						}
						if a.actionButton(c, a.t("Reload disk version (keep reply)"), "").Disabled(a.busy()).Clicked() {
							a.reloadPending()
						}
					}
					a.composer(c, documentKey)

				})
				if a.contextOpen && contextDocked {
					a.contextPanel(c)
				}
			})

		}
	})
}

func (a *app) drawModals(c *ui.Context) {
	a.drawTreeMenu(c)
	if a.workspaceManager != nil {
		a.workspaceDialog(c)
	}
	if a.tagManager {
		a.tagManagerDialog(c)
	}
	if a.settingsOpen {
		a.settingsView(c)
		a.memoryDeleteDialog(c)
	}
	if a.renaming {
		a.renameDialog(c)
	}
	if a.form != nil {
		a.organizationFormView(c)
	}
	if a.password != nil {
		a.passwordView(c)
	}
	if a.tasksPage != nil && a.tasksPage.draft != nil {
		a.taskDialog(c)
	}
	if a.tasksPage != nil && a.tasksPage.remove != nil {
		a.taskRemoveDialog(c)
	}
	if a.quitPrompt {
		a.quitDialog(c)
	}
}

func (a *app) viewShortcuts(c *ui.Context) {
	dialogOpen := a.modalOpen()
	settingsKey := parseShortcutChord(a.configuredShortcut(settingsShortcut))
	if !dialogOpen && settingsKey.key != ui.KeyUnknown && c.Shortcut(settingsKey.mods, settingsKey.key) {
		a.openSettings()
	}
	if a.win != nil && c.Shortcut(ui.Cmd, ui.KeyW) {
		a.win.Close()
	}
	if !dialogOpen && a.systemDraft != nil && c.Shortcut(ui.Cmd, ui.KeyEnter) {
		a.saveSystemPrompt()
	}
	if ((!dialogOpen && a.editingID != "") || a.renaming) && c.Shortcut(ui.Cmd, ui.KeyEnter) {
		if a.editingID != "" {
			a.saveEdit()
		} else {
			a.saveTitle()
		}
	}
	if !dialogOpen && a.win == nil {
		for _, action := range []struct {
			id  string
			run func()
		}{{"chatmark.find", a.openChatFind}, {"chatmark.search", a.searchFromMenu}} {
			chord := parseShortcutChord(a.configuredShortcut(action.id))
			if chord.key != ui.KeyUnknown && c.Shortcut(chord.mods, chord.key) {
				action.run()
			}
		}
	}
	if !dialogOpen && c.Shortcut(ui.Cmd, ui.KeyR) {
		a.refresh()
	}
	if !dialogOpen && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyO) {
		a.importChat()
	}
	if !dialogOpen && c.Shortcut(0, ui.KeyF2) {
		a.startRename()
	}
	if !dialogOpen && c.Shortcut(ui.Cmd|ui.Alt, ui.KeyZ) {
		a.undoLast()
	}
	if !dialogOpen && c.Shortcut(0, ui.KeyEscape) {
		if a.find.open {
			a.find = chatFind{}
		} else if a.tasksPage != nil && a.tasksPage.running && a.taskRun != nil {
			a.taskRun.cancel()
		} else if a.cancel != nil {
			a.stopCurrentResponse()
		} else if !a.busy() {
			a.editingID, a.editDraft, a.renaming, a.systemDraft = "", "", false, nil
			a.settingsOpen, a.settingsDraft, a.form = false, nil, nil
			a.password = nil
		}
	}
	if a.win != nil {
		a.menu()
	}
}
