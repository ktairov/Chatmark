package desktop

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"chatmark/internal/settings"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type workspaceRecovery struct {
	path     string
	checking *workspace.Store
	next     time.Time
	items    map[string]recoveryText
	review   bool
}

type recoveryText struct{ title, content string }

func (a *app) monitorWorkspace(c *ui.Context) {
	if a.win == nil || a.store == nil || a.recovery.path != "" {
		return
	}
	now := c.Now()
	if a.recovery.checking != a.store && !now.Before(a.recovery.next) {
		a.checkWorkspace(now)
	}
	if a.recovery.checking != a.store {
		c.After(max(time.Second, a.recovery.next.Sub(now)))
	}
}

func (a *app) checkWorkspace(now time.Time) {
	store := a.store
	if store == nil || a.recovery.path != "" || a.recovery.checking == store {
		return
	}
	a.recovery.checking = store
	go func() {
		err := store.CheckRoot()
		if err == nil {
			var directory *os.File
			directory, err = os.Open(store.Root)
			if err == nil {
				_ = directory.Close()
			}
		}
		a.update(func() {
			if a.recovery.checking == store {
				a.recovery.checking = nil
			}
			if a.store != store || a.recovery.path != "" {
				return
			}
			a.recovery.next = now.Add(3 * time.Second)
			if err != nil {
				a.recovery.path = store.Root
				a.captureWorkspaceText()
				a.cancelGenerations()
				a.tasksPage, a.form, a.password, a.treeMenu = nil, nil, nil, nil
				a.editingID, a.editDraft, a.renaming, a.titleDraft = "", "", false, ""
			}
		})
	}()
}

func (a *app) workspaceRecoveryBusy() bool {
	if a.busy {
		return true
	}
	for _, generation := range a.generations {
		if generation.cancel != nil {
			return true
		}
	}
	return false
}

func (a *app) captureWorkspaceText() {
	if a.recovery.items == nil {
		a.recovery.items = map[string]recoveryText{}
	}
	add := func(key, title, value string) {
		if strings.TrimSpace(value) != "" {
			a.recovery.items[key] = recoveryText{title, value}
		}
	}
	root := a.recovery.path
	if a.file != nil {
		id, title := a.file.Document.Meta.ID, a.file.Document.Meta.Title
		add(root+id+":draft", title+" · "+a.t("Message draft"), a.draft)
		if a.editingID != "" {
			add(root+id+":edit", title+" · "+a.t("Unsaved message edit"), a.editDraft)
		}
		if a.renaming {
			add(root+id+":title", title+" · "+a.t("Rename conversation"), a.titleDraft)
		}
	}
	for path, draft := range a.drafts {
		rel, err := filepath.Rel(root, path)
		if err == nil && filepath.IsLocal(rel) && (a.file == nil || rel != a.file.Path) {
			add(path+":draft", rel+" · "+a.t("Message draft"), draft)
		}
	}
	for _, generation := range a.generations {
		if generation.pending != nil {
			add(root+generation.pending.ID, a.t("Unsaved response"), generation.pending.Content)
		} else if generation.live != nil {
			add(root+generation.live.ID, a.t("Unsaved response"), generation.live.Content)
		}
	}
	for _, reply := range a.pending {
		add(root+reply.ID, a.t("Unsaved response"), reply.Content)
	}
	if a.live != nil {
		add(root+a.live.ID, a.t("Unsaved response"), a.live.Content)
	}
	if a.pendingCompact != nil {
		add(root+a.pendingCompact.summary.ID, a.t("Unsaved summary"), a.pendingCompact.summary.Content)
	}
}

func (a *app) clearUnavailableWorkspace() {
	a.captureWorkspaceText()
	a.file, a.store, a.live, a.activeGeneration, a.openingChat = nil, nil, nil, nil, nil
	a.entries, a.folders, a.pending, a.pendingCompact, a.pendingAttachments = nil, nil, nil, nil, nil
	a.generations, a.toolActivities, a.assetPreview = nil, nil, nil
	a.cancel, a.draft, a.selectedMessages, a.showHidden = nil, "", nil, false
	a.recovery.path, a.recovery.checking, a.recovery.next = "", nil, time.Time{}
}

func (a *app) reopenWorkspace(root string) {
	if a.workspaceRecoveryBusy() {
		return
	}
	nav := maps.Clone(a.state.Workspaces)
	if nav == nil {
		nav = map[string]settings.Navigation{}
	}
	previous, draft, previousStore := a.file, a.draft, a.store
	if previous != nil && !previous.IsDraft() {
		nav[a.recovery.path] = settings.Navigation{ChatID: previous.Document.Meta.ID, ChatPath: previous.Path, Provider: a.config.ID, Model: a.config.Model}
	}
	a.busy = true
	go func() {
		store, rows, selected, err := loadWorkspace(root, nav)
		var folders []string
		if store != nil {
			folders, _ = store.Folders()
		}
		restoreDraft := false
		if store != nil && previous != nil && previousStore != nil && store.Root == previousStore.Root && previousStore.CheckRoot() == nil && !previous.IsProtected() {
			if previous.IsDraft() {
				selected = previous
			}
			restoreDraft = selected != nil && selected.Document.Meta.ID == previous.Document.Meta.ID && !selected.IsProtected()
		}
		a.update(func() {
			a.busy = false
			if store == nil {
				a.reportProblem(err.Error())
				return
			}
			a.clearUnavailableWorkspace()
			a.store, a.entries, a.file, a.folders = store, rows, selected, folders
			a.expanded, a.branchExpanded = nil, nil
			a.activeFolder, a.showArchive, a.tagFilter = "", false, ""
			if selected != nil {
				a.showArchive = selected.Document.Meta.Archived
				a.activeFolder = folderFor(selected.Path)
			}
			if restoreDraft {
				a.draft = draft
			}
			a.restoreSelection()
			a.rememberWorkspace()
			a.result("Workspace opened", err)
		})
	}()
}

func (a *app) forgetUnavailableWorkspace() {
	if a.workspaceRecoveryBusy() {
		return
	}
	root, config := a.recovery.path, a.configPath
	a.busy = true
	fallback := a.preferences.Clone()
	go func() {
		prefs, err := fallback, error(nil)
		if config != "" {
			prefs, err = settings.Load(config)
		}
		if err == nil {
			prefs.WorkspaceRoots = slices.DeleteFunc(prefs.WorkspaceRoots, func(path string) bool { return path == root })
			if prefs.WorkspaceRoot == root {
				prefs.WorkspaceRoot = ""
			}
			if config != "" {
				prefs, err = settings.Save(config, prefs)
			}
		}
		a.update(func() {
			a.busy = false
			if err != nil {
				a.reportProblem(err.Error())
				return
			}
			a.clearUnavailableWorkspace()
			a.preferences = prefs
			a.workspaceOptions = slices.DeleteFunc(a.workspaceOptions, func(path string) bool { return path == root })
			delete(a.state.Workspaces, root)
			a.state.Workspace = ""
			if a.stateWriter != nil {
				result := a.stateWriter.Write(a.state)
				go func() {
					if err := <-result; err != nil {
						a.update(func() { a.reportProblem(err.Error()) })
					}
				}()
			}
		})
	}()
}

func (a *app) workspaceRecoveryView(c *ui.Context) {
	a.captureWorkspaceText()
	disabled := a.workspaceRecoveryBusy()
	ui.Scroll(c).FillWidth().FillHeight().Children(func() {
		ui.Column(c).FillWidth().AlignSelf(ui.Center).MaxWidth(840).Padding(48, 28).Gap(12).Children(func() {
			ui.Icon(c, iconFolder).Size(30, 30).TextColor(c.Theme().TextMuted)
			ui.Text(c, a.t("Workspace unavailable")).FontSize(22).Bold()
			ui.Text(c, a.recovery.path).FillWidth().Selectable().TextColor(c.Theme().TextMuted)
			ui.Text(c, a.t("The folder may have been moved, removed or be on a disconnected drive.")).FillWidth()
			ui.Row(c).FillWidth().Gap(8).Margin(8, 0).Wrap().Children(func() {
				for _, action := range []struct {
					label, style string
					run          func()
				}{
					{"Retry", "primary", func() { a.reopenWorkspace(a.recovery.path) }},
					{"Open Existing…", "", a.choose},
					{"Workspaces", "", func() { a.workspaceManager = true }},
					{"Settings", "", a.openSettings},
					{"Remove from list", "", a.forgetUnavailableWorkspace},
				} {
					if a.actionButton(c, a.t(action.label), action.style).Height(34).Disabled(disabled).Clicked() {
						action.run()
					}
				}
			})
			a.recoveryTextView(c)
		})
	})
	if a.workspaceManager {
		a.workspaceDialog(c)
	}
	if a.settingsOpen {
		a.settingsView(c)
	}
	if a.quitPrompt {
		a.quitDialog(c)
	}
	if a.problem != "" {
		c.AddToast(ui.Toast{ID: "chatmark-error", Title: a.t(a.problem), Timeout: -1})
		a.problem = ""
	}
	a.errorToasts(c)
	if a.win != nil {
		a.menu()
	}
}

func (a *app) recoveryTextView(c *ui.Context) {
	if len(a.recovery.items) == 0 {
		return
	}
	ui.Text(c, a.t("Unsaved text is kept in memory. Copy it before closing the application.")).FillWidth()
	for _, key := range slices.Sorted(maps.Keys(a.recovery.items)) {
		item := a.recovery.items[key]
		c.Key(key)
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, item.title).Bold().FillWidth()
			value := item.content
			textAreaControl(c, item.title, &value, 120).ReadOnly(true).FillWidth()
			if a.actionButton(c, a.t("Copy"), "").AlignSelf(ui.Start).Clicked() {
				mygo.Clipboard.WriteText(item.content)
			}
		})
	}
}

func (a *app) recoveredTextNotice(c *ui.Context) {
	ui.Overlay(c, func() {
		ui.Row(c).Absolute().Bottom(18).Left(18).Padding(8, 12).Gap(9).AlignItems(ui.Center).
			Background(c.Theme().Surface).Border(1, c.Theme().Border).Radius(9).Children(func() {
			ui.Text(c, a.t("Unsaved text from an unavailable workspace"))
			if a.actionButton(c, a.t("Review"), "").Clicked() {
				a.recovery.review = true
			}
			if iconButton(c, a.t("Dismiss"), iconClose).Clicked() {
				a.recovery.items = nil
			}
		})
	})
	if a.recovery.review {
		close := func() { a.recovery.review = false }
		a.dialog(c, a.t("Unsaved text"), 660, 0, false, close, func() {
			dialogBody(c, func() {
				ui.Scroll(c).MaxHeight(430).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(12).Children(func() { a.recoveryTextView(c) })
				})
			})
			dialogFooter(c, func() {
				if a.dialogActionButton(c, a.t("Done"), "").Clicked() {
					close()
				}
			})
		})
	}
}
