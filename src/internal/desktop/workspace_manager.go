package desktop

import (
	"path/filepath"
	"slices"
	"strings"

	"chatmark/internal/settings"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type workspaceManager struct {
	availability map[string]bool
	creating     bool
	parent, name string
}

func (a *app) currentWorkspaceRoot() string {
	if a.recovery.path != "" {
		return a.recovery.path
	}
	if a.store != nil {
		return a.store.Root
	}
	return ""
}

func (a *app) openWorkspaceManager() {
	if a.workspaceManager != nil {
		return
	}
	manager := &workspaceManager{}
	a.workspaceManager = manager
	roots := slices.Clone(a.workspaceRoots())
	go func() {
		availability := make(map[string]bool, len(roots))
		for _, root := range roots {
			_, err := workspace.Open(root)
			availability[root] = err == nil
		}
		a.update(func() {
			if a.workspaceManager == manager {
				manager.availability = availability
			}
		})
	}()
}

func (a *app) chooseWorkspaceFolder(title, start string) string {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.win, Title: title, DefaultPath: start, Directory: true,
	})
	if err != nil {
		a.reportProblem(err.Error())
	}
	if err != nil || len(paths) == 0 {
		return ""
	}
	return paths[0]
}

func (a *app) forgetWorkspace(root string) {
	if root == "" || a.ioBusy || a.taskRun != nil || !slices.Contains(a.workspaceRoots(), root) {
		return
	}
	current, config := a.currentWorkspaceRoot(), a.configPath
	if root == current && len(a.generations) != 0 {
		return
	}
	fallback := a.preferences.Clone()
	a.ioBusy = true
	go func() {
		prefs, err := fallback, error(nil)
		forgotten := canonicalWorkspacePath(root)
		matches := func(path string) bool { return canonicalWorkspacePath(path) == forgotten }
		detach := matches(current)
		if detach {
			if _, err := workspace.Open(root); err == nil {
				a.update(func() {
					a.ioBusy = false
					a.reportProblem("Switch to another workspace before removing this one from the list.")
				})
				return
			}
		}
		if config != "" {
			prefs, err = settings.Load(config)
		}
		known := slices.DeleteFunc(slices.Clone(fallback.WorkspaceRoots), matches)
		if err == nil {
			prefs.WorkspaceRoots = slices.DeleteFunc(prefs.WorkspaceRoots, matches)
			if matches(prefs.WorkspaceRoot) {
				prefs.WorkspaceRoot = ""
			}
			if config != "" {
				prefs, err = settings.Save(config, prefs)
			}
		}
		a.update(func() {
			a.ioBusy = false
			if err != nil {
				a.reportProblem(err.Error())
				return
			}
			if detach {
				a.recovery.path = current
				a.clearUnavailableWorkspace()
				a.state.Workspace = ""
				a.tasksPage = nil
			}
			a.preferences.WorkspaceRoot = a.currentWorkspaceRoot()
			a.preferences.WorkspaceRoots = known
			a.workspaceOptions = slices.DeleteFunc(a.workspaceOptions, func(path string) bool { return path == root || path == forgotten })
			delete(a.state.Workspaces, root)
			delete(a.state.Workspaces, forgotten)
			a.writeNavigationState()
		})
	}()
}

func (a *app) workspaceDialog(c *ui.Context) {
	manager := a.workspaceManager
	roots, current := a.workspaceRoots(), a.currentWorkspaceRoot()
	t, muted := c.Theme(), a.chromeMuted(c)
	_, height := c.Size()
	disabled := a.ioBusy || a.taskRun != nil
	switchDisabled := a.workspaceRecoveryBusy() || len(a.generations) != 0
	close := func() { a.workspaceManager = nil }
	a.dialogWithAppearance(c, a.t("Workspaces"), 720, 0, disabled, close, func() {
		listHeight := min(400, max(96, height-158))
		bodyHeight := float32(210)
		if manager.creating {
			bodyHeight = 216
		}
		scroll := ui.Scroll(c).FillWidth().MinHeight(0).MaxHeight(listHeight)
		if !manager.creating && 58+53*float32(len(roots)) > listHeight {
			scroll.PaddingEnd(scrollbarGutter(c))
		}
		scroll.Children(func() {
			ui.Column(c).FillWidth().MinHeight(min(bodyHeight, listHeight)).Padding(16, 20, 20).Gap(10).Children(func() {
				if manager.creating {
					a.workspaceCreationForm(c, manager, disabled)
					return
				}
				ui.Text(c, a.t("Removing a workspace from this list does not delete its files.")).
					FillWidth().FontSize(11).TextColor(muted)
				ui.Column(c).FillWidth().Children(func() {
					for _, root := range roots {
						a.workspaceManagerRow(c, manager, root, root == current, disabled, switchDisabled)
					}
				})
			})
		})
		dialogFooter(c, func() {
			if manager.creating {
				if a.dialogActionButton(c, a.t("Back"), "").Disabled(disabled).Clicked() {
					manager.creating = false
				}
				if a.dialogActionButton(c, a.t("Create Workspace"), "primary").
					Disabled(switchDisabled || strings.TrimSpace(manager.parent) == "" || strings.TrimSpace(manager.name) == "").Clicked() {
					a.openWorkspaceLocation(manager.parent, strings.TrimSpace(manager.name))
				}
				return
			}
			if a.dialogActionButton(c, a.t("Create Workspace…"), "").Disabled(disabled).Clicked() {
				manager.creating = true
			}
			if a.dialogActionButton(c, a.t("Open Existing…"), "").Disabled(switchDisabled).Clicked() {
				a.choose()
			}
			if a.dialogActionButton(c, a.t("Done"), "").Disabled(disabled).Clicked() {
				close()
			}
		})
	}, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(2, 6, 16, .55))
		panel.Background(t.Surface).Radius(14).BorderColor(t.Border)
	})
}

func (a *app) workspaceCreationForm(c *ui.Context, manager *workspaceManager, disabled bool) {
	t, muted := c.Theme(), a.chromeMuted(c)
	input := func(label string, value *string) ui.Element {
		return textControl(c, label, value).Height(37).FontSize(14).Radius(7).
			Border(1, t.Border).Background(a.paletteColor("code", t.Background)).Disabled(disabled)
	}
	ui.Text(c, a.t("Create a new Chatmark folder inside an existing location.")).
		FillWidth().FontSize(11).TextColor(muted).Margin(0, 0, 4)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		label := a.t("Location")
		ui.Text(c, label).FontSize(12).TextColor(muted)
		ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Children(func() {
			input(label, &manager.parent).Grow(1).MinWidth(0).
				Placeholder(a.t("Choose a parent folder")).PlaceholderColor(muted)
			if a.dialogActionButton(c, a.t("Choose"), "").Height(37).Padding(0, 9).FontSize(12).Disabled(disabled).Clicked() {
				if chosen := a.chooseWorkspaceFolder(a.t("Choose a parent folder"), strings.TrimSpace(manager.parent)); chosen != "" {
					manager.parent = chosen
				}
			}
		})
	})
	ui.Column(c).FillWidth().Gap(6).Margin(6, 0, 0).Children(func() {
		label := a.t("Workspace name")
		ui.Text(c, label).FontSize(12).TextColor(muted)
		input(label, &manager.name).FillWidth()
	})
}

func (a *app) workspaceManagerRow(c *ui.Context, manager *workspaceManager, root string, current, disabled, switchDisabled bool) {
	t := c.Theme()
	available, checked := manager.availability[root]
	name := filepath.Base(root)
	ui.Row(c).Key(root).FillWidth().MinHeight(53).Gap(7).AlignItems(ui.Center).
		BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			title := name
			if current {
				title += a.t(" · Current")
			}
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(13).Bold().MinWidth(0).SingleLine().Ellipsis("…")
				if checked && !available {
					ui.Text(c, a.t("· Unavailable")).FontSize(13).FontWeight(650).TextColor(t.Danger).SingleLine()
				}
			})
			ui.Text(c, root).FontSize(12).TextColor(a.chromeMuted(c)).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(root)
		})
		if a.dialogActionButton(c, a.t("Open"), "").Label(a.t("Open")+" · "+name).
			Height(31).Padding(0, 9).FontSize(12).Disabled(switchDisabled || current || !available).Clicked() {
			a.switchWorkspace(root)
		}
		if a.dialogActionButton(c, a.t("Show in Finder"), "").Label(a.t("Show in Finder")+" · "+name).
			Height(31).Padding(0, 9).FontSize(12).Disabled(disabled || !available).Clicked() {
			mygo.Shell.ShowItemInFolder(root)
		}
		if a.dialogActionButton(c, a.t("Remove"), "").Label(a.t("Remove")+" · "+name).
			Height(31).Padding(0, 9).FontSize(12).Disabled(disabled || current && (switchDisabled || !checked || available)).Clicked() {
			a.forgetWorkspace(root)
		}
	})
}
