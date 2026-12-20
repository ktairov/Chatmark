package desktop

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *app) sidebarSearch(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Height(33).MarginX(2).Padding(0, 9).Gap(7).AlignItems(ui.Center).
		Radius(9).Border(1, t.Border).Background(a.paletteColor("code", t.Background)).
		Children(func() {
			ui.Icon(c, iconSearch).Size(17, 17).TextColor(a.chromeMuted(c))
			c.Key("search")
			input := ui.TextInputBase(c, &a.query).Placeholder(a.t("Search or tag:name, name")).
				Label(a.t("Search conversations")).FontSize(14).PlaceholderColor(a.chromeMuted(c)).Grow(1).MinWidth(0)
			if a.focusSearch {
				input.Focus()
				a.focusSearch = false
			}
			if a.query == "" {
				ui.Text(c, "⌘ K").Font("monospace").FontSize(10).TextColor(t.TextMuted).
					Padding(2, 4).Radius(4).Border(1, t.Border)
			} else if iconButton(c, a.t("Clear search"), iconClose).Size(22, 24).Clicked() {
				a.query = ""
				input.Focus()
			}
		})
}

func (a *app) sidebarTabs(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Gap(3).Wrap().FillWidth().Margin(3, 2, 2).AlignItems(ui.Center).Children(func() {
		for i, label := range []string{"Conversations", "Archive", "Tasks"} {
			active := a.tasksPage == nil && a.showArchive == (i == 1)
			if i == 2 {
				active = a.tasksPage != nil
			}
			name := a.t(label)
			accessibleName := name
			if i == 2 {
				accessibleName = a.t("Scheduled tasks")
			}
			button := ui.ButtonBase(c).Key("sidebar-tab:"+label).Label(accessibleName).
				Height(26).Padding(0, 8).Radius(7).AlignItems(ui.Center).Disabled(a.pageNavigationBlocked() || i == 2 && a.store == nil)
			ink := a.chromeMuted(c)
			if active {
				button.Background(a.paletteColor("selected", t.Selection))
				ink = t.Text
			} else if button.Hovered() {
				button.Background(t.SurfaceHover)
			}
			button.Children(func() { ui.Text(c, name).FontSize(12).TextColor(ink).SingleLine() })
			if button.Clicked() {
				if i == 2 {
					a.openTasks()
				} else {
					a.tasksPage, a.showArchive = nil, i == 1
				}
			}
		}
		ui.Row(c).Grow(1).MinWidth(56).Height(14).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			sorting, label := &a.sidebarSort, "Sort conversations"
			if a.tasksPage != nil {
				sorting, label = &a.state.TaskSort, "Sort tasks"
			}
			options := []string{"Updated", "Created", "Title"}
			mode := *sorting
			if !slices.Contains(options, mode) {
				mode = "Updated"
			}
			c.Key(label)
			picker := ui.SelectBase(c, &mode)
			picker.Trigger.Label(a.t(label)).Gap(2).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.t(mode)).FontSize(10).TextColor(a.chromeMuted(c))
				ui.Icon(c, iconChevronDown).Size(12, 12).TextColor(a.chromeMuted(c))
			})
			selectList(c, picker, mode, options, a.t, nil, 122)
			if picker.Trigger.Changed() {
				*sorting = mode
				if page := a.tasksPage; page != nil {
					page.rememberSelectedTask()
					sortTaskEntries(page.entries, mode)
					a.persistSession()
				}
			}
		})
	})
}

func (a *app) sidebarChip(c *ui.Context, tag, count string, active bool) ui.Element {
	t := c.Theme()
	chip := ui.ButtonBase(c).Key("tag:"+tag).Label(tag).Gap(6).Padding(3, 7).Radius(6).
		Background(a.paletteColor("code", t.Background)).Border(1, t.Border)
	if active {
		chip.Background(t.Selection).BorderColor(t.Accent)
	} else if chip.Hovered() {
		chip.Background(t.SurfaceHover)
	}
	return chip.Children(func() {
		ui.Text(c, tag).FontSize(11).SingleLine().MinWidth(0).MaxWidth(110).Ellipsis("…")
		ui.Text(c, count).FontSize(10).TextColor(t.TextMuted)
	})
}

func (a *app) workspaceRoots() []string {
	roots := a.workspaceOptions
	if current := a.currentWorkspaceRoot(); current != "" && !slices.Contains(roots, current) {
		roots = append(slices.Clone(roots), current)
	}
	return roots
}

func workspaceName(root string, roots []string) string {
	name := filepath.Base(root)
	for _, other := range roots {
		if other != root && filepath.Base(other) == name {
			return name + " — " + root
		}
	}
	return name
}

func (a *app) workspaceFooter(c *ui.Context) {
	t := c.Theme()
	roots := a.workspaceRoots()
	current := ""
	if a.store != nil {
		current = a.store.Root
	}
	ui.Row(c).BorderWidth(1, 0, 0).BorderColor(t.Border).FillWidth().Height(34).AlignItems(ui.Center).Gap(3).Children(func() {
		if len(roots) == 0 {
			if quietButton(c, a.t("Open workspace…")).Grow(1).Disabled(a.navigationBlocked()).Clicked() {
				a.choose()
			}
		} else {
			c.Key("workspace-picker")
			picker := ui.SelectBase(c, &current)
			button := picker.Trigger.Label(a.t("Workspace")).Grow(1).MinWidth(0).
				Height(27).Padding(0, 4).Gap(6).Radius(6).AlignItems(ui.Center).Disabled(a.navigationBlocked())
			if button.Hovered() || picker.Open() {
				button.Background(t.SurfaceHover)
			}
			button.Children(func() {
				ui.Icon(c, iconWorkspace).Size(13, 13).TextColor(t.TextMuted)
				label := a.t("Workspace")
				if current != "" {
					label = filepath.Base(current)
				}
				ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).SingleLine().MinWidth(0).Grow(1)
				ui.Icon(c, iconChevronDown).Size(13, 13).TextColor(t.TextMuted)
			})
			button.Tooltip(current)
			selectList(c, picker, current, roots, func(root string) string { return workspaceName(root, roots) }, iconFolderClosed, 170)
			if button.Changed() {
				a.switchWorkspace(current)
			}
		}
		if iconButton(c, a.t("Manage workspaces"), iconFolder).Size(24, 26).Disabled(a.ioBusy || a.taskRun != nil).Clicked() {
			a.openWorkspaceManager()
		}
		if iconButton(c, a.t("Import conversation"), iconImport).Size(24, 26).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
			a.importChat()
		}
	})
}

func (a *app) tagManagerDialog(c *ui.Context) {
	t := c.Theme()
	muted := a.chromeMuted(c)
	close := func() { a.tagManager = false }
	counts := map[string]int{}
	names := map[string]string{}
	for _, entry := range a.entries {
		seen := map[string]bool{}
		for _, tag := range entry.Tags {
			name := strings.TrimSpace(tag)
			key := strings.ToLower(name)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			if counts[key] == 0 {
				names[key] = name
			}
			counts[key]++
		}
	}
	keys := make([]string, 0, len(names))
	for key := range names {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	_, height := c.Size()
	a.dialogWithAppearance(c, a.t("Manage tags"), 720, 0, a.organizationBusy(), close, func() {
		scroll := ui.Scroll(c).FillWidth().MinHeight(0).MaxHeight(min(394, max(60, height-160)))
		scroll.Children(func() {
			ui.Column(c).FillWidth().Padding(17, 20, 21).Gap(12).Children(func() {
				message := "Tags are stored with conversations in this workspace. Deleting a tag removes it from every conversation, including archived and encrypted ones."
				ui.Text(c, a.t(message)).FillWidth().FontSize(11).TextColor(muted)
				if len(keys) == 0 {
					ui.Text(c, a.t("No tags yet. Open a conversation to add one.")).
						FillWidth().FontSize(11).TextColor(muted).Margin(6, 0, 10)
					return
				}
				ui.Column(c).FillWidth().Children(func() {
					for _, key := range keys {
						tag, count := names[key], counts[key]
						ui.Row(c).Key("manage-tag:"+key).FillWidth().Height(38).AlignItems(ui.Center).
							Gap(8).BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
							ui.Icon(c, iconTag).Size(14, 14).Shrink(0).TextColor(muted)
							ui.Text(c, tag).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(tag)
							label := "conversations"
							if count == 1 {
								label = "conversation"
							}
							ui.Text(c, strconv.Itoa(count)+" "+a.t(label)).FontSize(11).TextColor(muted).SingleLine()
							remove := ui.ButtonBase(c).Label(a.t("Delete")+" · "+tag).Disabled(a.organizationBusy()).
								Height(24).Padding(3, 5).Radius(5).AlignItems(ui.Center).Gap(4)
							if remove.Hovered() {
								remove.Background(t.SurfaceHover)
							}
							remove.Children(func() {
								ui.Icon(c, iconTrash).Size(13, 13).TextColor(t.Danger)
								ui.Text(c, a.t("Delete")).FontSize(11).TextColor(t.Danger)
							})
							if remove.Clicked() {
								a.form = &organizationForm{operation: "delete-tag", value: tag}
							}
						})
					}
				})
			})
		})
		dialogFooter(c, func() {
			addDisabled := a.organizationUnavailable() || a.file == nil || a.file.Document.Meta.Archived
			if a.dialogActionButton(c, a.t("Add to current conversation"), "").Disabled(addDisabled).Clicked() {
				close()
				a.beginChatForm("tags", a.file.Path)
			}
			if a.dialogActionButton(c, a.t("Done"), "").Disabled(a.organizationBusy()).Clicked() {
				close()
			}
		})
	}, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(2, 6, 16, .55))
		panel.Background(t.Surface).Radius(14).BorderColor(t.Border)
	})
}
