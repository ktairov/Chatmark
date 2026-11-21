package desktop

import (
	"path/filepath"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
)

func (a *app) sidebarSearch(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Height(36).Padding(0, 8).Gap(5).AlignItems(ui.Center).
		Radius(8).Border(1, t.Border).Background(a.paletteColor("code", t.Background)).
		Children(func() {
			ui.Icon(c, iconSearch).Size(15, 15).TextColor(t.TextMuted)
			c.Key("search")
			input := ui.TextInputBase(c, &a.query).Placeholder(a.t("Search or tag:name, name")).
				Label(a.t("Search conversations")).Grow(1).MinWidth(0)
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
	ui.Row(c).Gap(3).FillWidth().Height(34).Margin(4, 0, 0).AlignItems(ui.Stretch).
		BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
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
				Padding(0, 7).Radius(0).AlignItems(ui.Center).Disabled(a.navigationBlocked() || i == 2 && a.store == nil)
			ink := t.TextMuted
			if active {
				button.BorderWidth(0, 0, 2).BorderColor(t.Accent)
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
	})
	if a.tasksPage == nil {
		ui.Row(c).FillWidth().Height(17).Justify(ui.End).Children(func() {
			mode := a.sidebarSort
			if mode == "" {
				mode = "Updated"
			}
			button := ui.ButtonBase(c).Label(a.t("Sort conversations")).Gap(2).AlignItems(ui.Center)
			button.Children(func() {
				ui.Text(c, a.t(mode)).FontSize(10).TextColor(t.TextMuted)
				ui.Icon(c, iconChevronDown).Size(12, 12).TextColor(t.TextMuted)
			})
			if button.Clicked() {
				a.sidebarSortOpen = !a.sidebarSortOpen
			}
			chromePopover(c, button, &a.sidebarSortOpen, func() {
				for _, option := range []string{"Updated", "Created", "Title"} {
					if a.sidebarItem(c, "sort:"+option, a.t(option), mode == option, false).Clicked() {
						a.sidebarSort, a.sidebarSortOpen = option, false
					}
				}
			})
		})
	}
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
		ui.Text(c, tag).FontSize(11).SingleLine()
		ui.Text(c, count).FontSize(10).TextColor(t.TextMuted)
	})
}

func (a *app) workspaceRoots() []string {
	roots := a.workspaceOptions
	if a.store != nil && !slices.Contains(roots, a.store.Root) {
		roots = append(slices.Clone(roots), a.store.Root)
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
		button := ui.ButtonBase(c).Key("workspace-picker").Label(a.t("Workspace")).Grow(1).MinWidth(0).
			Height(27).Padding(0, 4).Gap(6).Radius(6).AlignItems(ui.Center).Disabled(a.navigationBlocked())
		if button.Hovered() || a.workspacePicker {
			button.Background(t.SurfaceHover)
		}
		button.Children(func() {
			ui.Icon(c, iconWorkspace).Size(13, 13).TextColor(t.TextMuted)
			label := a.t("Open workspace…")
			if current != "" {
				label = filepath.Base(current)
			}
			ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).SingleLine().MinWidth(0).Grow(1)
			ui.Icon(c, iconChevronDown).Size(13, 13).TextColor(t.TextMuted)
		})
		button.Tooltip(current)
		if button.Clicked() {
			if len(roots) == 0 {
				a.choose()
			} else {
				a.workspacePicker = !a.workspacePicker
			}
		}
		chromePopover(c, button, &a.workspacePicker, func() {
			ui.Column(c).Width(250).Gap(3).Children(func() {
				ui.Scroll(c).Height(float32(min(len(roots), 7) * 36)).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(2).Children(func() {
						for _, root := range roots {
							label := workspaceName(root, roots)
							row := a.workspaceOption(c, "workspace:"+root, label, root == current, a.navigationBlocked()).Tooltip(root)
							if row.Clicked() {
								a.workspacePicker = false
								if root != current {
									a.switchWorkspace(root)
								}
							}
						}
					})
				})
			})
		})
		if iconButton(c, a.t("Manage workspaces"), iconFolder).Size(24, 26).Disabled(a.navigationBlocked()).Clicked() {
			a.workspaceManager = true
		}
		if iconButton(c, a.t("Import conversation"), iconImport).Size(24, 26).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
			a.importChat()
		}
	})
}

func (a *app) workspaceOption(c *ui.Context, key, label string, selected, disabled bool) ui.Element {
	t := c.Theme()
	row := a.sidebarTreeRow(c, key, label, selected, true, disabled).Padding(0, 8).Gap(7)
	return row.Children(func() {
		ui.Icon(c, iconFolderClosed).Size(14, 14).TextColor(t.TextMuted)
		ui.Text(c, label).SingleLine().Grow(1).MinWidth(0)
		if selected {
			ui.Icon(c, iconCheck).Size(14, 14).TextColor(t.Accent)
		}
	})
}

func (a *app) workspaceDialog(c *ui.Context) {
	close := func() { a.workspaceManager = false }
	roots := a.workspaceRoots()
	a.dialog(c, a.t("Manage workspaces"), 520, 0, a.busy, close, func() {
		dialogBody(c, func() {
			ui.Scroll(c).MaxHeight(270).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, root := range roots {
						current := a.store != nil && root == a.store.Root
						if a.workspaceOption(c, "manage:"+root, workspaceName(root, roots), current, a.busy).Tooltip(root).Clicked() {
							close()
							if !current {
								a.switchWorkspace(root)
							}
						}
					}
				})
			})
		})
		dialogFooter(c, func() {
			if a.store != nil && a.actionButton(c, a.t("Refresh"), "").Clicked() {
				close()
				a.refresh()
			}
			if a.actionButton(c, a.t("Close"), "").Clicked() {
				close()
			}
			if a.actionButton(c, a.t("Open workspace…"), "primary").Clicked() {
				close()
				a.choose()
			}
		})
	})
}

func (a *app) tagManagerDialog(c *ui.Context) {
	close := func() { a.tagManager = false }
	tags := map[string]int{}
	for _, entry := range a.entries {
		for _, tag := range entry.Tags {
			tags[tag]++
		}
	}
	if len(tags) == 0 {
		a.dialog(c, a.t("Manage tags"), 440, 0, a.busy, close, func() {
			dialogBody(c, func() { ui.Text(c, a.t("No tags yet")).TextColor(c.Theme().TextMuted) })
			dialogFooter(c, func() {
				if a.actionButton(c, a.t("Close"), "").Clicked() {
					close()
				}
			})
		})
		return
	}
	a.dialog(c, a.t("Manage tags"), 460, 480, a.busy, close, func() {
		ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
			dialogBody(c, func() {
				names := make([]string, 0, len(tags))
				for tag := range tags {
					names = append(names, tag)
				}
				slices.Sort(names)
				for _, tag := range names {
					ui.Row(c).Key("manage-tag:" + tag).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
						ui.Icon(c, iconTag).Size(13, 13).TextColor(c.Theme().TextMuted)
						ui.Text(c, tag).Grow(1)
						ui.Text(c, strconv.Itoa(tags[tag])).TextColor(c.Theme().TextMuted).FontSize(11)
						if quietButton(c, a.t("Delete")).TextColor(c.Theme().Danger).Clicked() {
							close()
							a.form = &organizationForm{operation: "delete-tag", value: tag}
						}
					})
				}
			})
		})
		dialogFooter(c, func() {
			if a.actionButton(c, a.t("Close"), "").Clicked() {
				close()
			}
		})
	})
}
