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
	ui.Row(c).FillWidth().Height(36).MarginX(2).Padding(0, 9).Gap(7).AlignItems(ui.Center).
		Radius(8).Border(1, t.Border).Background(a.paletteColor("code", t.Background)).
		Children(func() {
			ui.Icon(c, iconSearch).Size(17, 17).TextColor(a.chromeMuted(c))
			c.Key("search")
			input := ui.TextInputBase(c, &a.query).Placeholder(a.t("Search or tag:name, name")).
				Label(a.t("Search conversations")).PlaceholderColor(a.chromeMuted(c)).Grow(1).MinWidth(0)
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
	ui.Row(c).Gap(4).Wrap().FillWidth().Margin(6, 2, 4).AlignItems(ui.Center).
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
				Height(33).Padding(0, 7).Radius(0).AlignItems(ui.Center).Disabled(a.navigationBlocked() || i == 2 && a.store == nil)
			ink := a.chromeMuted(c)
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
		if a.tasksPage != nil {
			return
		}
		ui.Row(c).Grow(1).MinWidth(56).Height(14).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			mode := a.sidebarSort
			if mode == "" {
				mode = "Updated"
			}
			c.Key("sidebar-sort")
			picker := ui.SelectBase(c, &mode)
			picker.Trigger.Label(a.t("Sort conversations")).Gap(2).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.t(mode)).FontSize(10).TextColor(a.chromeMuted(c))
				ui.Icon(c, iconChevronDown).Size(12, 12).TextColor(a.chromeMuted(c))
			})
			selectList(c, picker, mode, []string{"Updated", "Created", "Title"}, a.t, nil, 122)
			if picker.Trigger.Changed() {
				a.sidebarSort = mode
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
			const listHeight, rowHeight, rowGap = 270, 36, 4
			scroll := ui.Scroll(c).MaxHeight(listHeight).FillWidth()
			if len(roots)*(rowHeight+rowGap)-rowGap > listHeight {
				scroll.PaddingEnd(scrollbarGutter(c))
			}
			scroll.Children(func() {
				ui.Column(c).FillWidth().Gap(rowGap).Children(func() {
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
	a.dialogWithAppearance(c, a.t("Manage tags"), 720, 0, a.busy, close, func() {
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
							remove := ui.ButtonBase(c).Label(a.t("Delete")+" · "+tag).Disabled(a.busy).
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
		ui.Row(c).FillWidth().Height(58).Shrink(0).Padding(0, 16).AlignItems(ui.Center).
			Justify(ui.End).Gap(7).BorderWidth(1, 0, 0).BorderColor(t.Border).Children(func() {
			addDisabled := a.navigationBlocked() || a.file == nil || a.file.Document.Meta.Archived
			if a.actionButton(c, a.t("Add to current conversation"), "").Height(35).Radius(8).FontSize(14).Disabled(addDisabled).Clicked() {
				close()
				a.beginChatForm("tags", a.file.Path)
			}
			if a.actionButton(c, a.t("Done"), "").Height(35).Radius(8).FontSize(14).Disabled(a.busy).Clicked() {
				close()
			}
		})
	}, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(2, 6, 16, .55))
		panel.Background(t.Surface).Radius(14).BorderColor(t.Border)
	})
}
