package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func (a *app) sidebar(c *ui.Context) {
	size := a.preferences.SidebarFontSize
	if size == 0 {
		size = 13
	}
	ui.Column(c).Width(290).FillHeight().Padding(8, 12).Gap(8).FontSize(float32(min(21, max(11, size)))).
		BorderEndWidth(1).BorderColor(c.Theme().Border).Background(c.Theme().Surface).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).MinHeight(52).Children(func() {
			if iconButton(c, a.t("Settings"), iconSettings).Border(1, c.Theme().Border).Disabled(a.navigationBlocked()).Clicked() {
				a.openSettings()
			}
			ui.Column(c).MinWidth(0).Grow(1).Gap(2).Children(func() {
				ui.Text(c, "Chatmark").FontWeight(700).FontSize(15)
				ui.Text(c, a.t("Local conversations")).TextColor(c.Theme().TextMuted).FontSize(11).SingleLine()
			})
			if iconButton(c, a.t("New folder"), iconFolder).Border(1, c.Theme().Border).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
				a.beginFolderForm("new-folder", a.activeFolder)
			}
			if iconButton(c, a.t("New chat"), iconNewChat).Border(1, c.Theme().Border).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
				a.create()
			}
		})

		c.Key("search")
		search := ui.TextInput(c, &a.query).Placeholder(a.t("Search or tag:name, name")).Label(a.t("Search conversations")).FillWidth()
		if a.focusSearch {
			search.Focus()
			a.focusSearch = false
		}
		ui.Row(c).Gap(4).FillWidth().Height(35).Margin(4, 0, 0).AlignItems(ui.End).BorderWidth(0, 0, 1).BorderColor(c.Theme().Border).Children(func() {
			if tabButton(c, a.t("Conversations"), !a.showArchive && a.tasksPage == nil).Disabled(a.navigationBlocked()).Clicked() {
				a.showArchive = false
				a.tasksPage = nil
			}
			if tabButton(c, a.t("Archive"), a.showArchive && a.tasksPage == nil).Disabled(a.navigationBlocked()).Clicked() {
				a.showArchive = true
				a.tasksPage = nil
			}
			if tabButton(c, a.t("Tasks"), a.tasksPage != nil).Label(a.t("Scheduled tasks")).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
				a.openTasks()
			}
		})

		tags := map[string]int{}
		for _, entry := range a.entries {
			for _, tag := range entry.Tags {
				tags[tag]++
			}
		}
		if tags[a.tagFilter] == 0 {
			a.tagFilter = ""
		}

		ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				if a.showArchive || strings.TrimSpace(a.query) != "" || a.tagFilter != "" {
					for _, entry := range a.entries {
						if a.entryMatches(entry) {
							a.chatRow(c, entry)
						}
					}
				} else {
					for _, entry := range a.entries {
						if entry.Pinned && !entry.Archived {
							a.chatRow(c, entry)
						}
					}
					root := a.sidebarItem(c, "root-folder", a.t("Chats")+"  ⌄", a.activeFolder == "", a.navigationBlocked()).Label(a.t("Workspace root"))
					if a.activeFolder == "" {
						root.Background(c.Theme().Selection)
					}
					if root.Clicked() {
						a.activeFolder = ""
					}
					a.dropFolder(root, "", c.Theme().Accent)
					ui.Tree(c, func() { a.folderChildren(c, "") }).FillWidth()
				}
			})
		})
		if a.tasksPage == nil {
			ui.Column(c).FillWidth().Padding(6, 0).Gap(3).BorderWidth(1, 0, 0).BorderColor(c.Theme().Border).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
					ui.Icon(c, iconTag).Size(13, 13).TextColor(c.Theme().TextMuted)
					ui.Text(c, a.t("Tags")).FontSize(11).TextColor(c.Theme().TextMuted)
					ui.Spacer(c)
					if a.tagFilter != "" && quietButton(c, a.t("Delete tag everywhere")).Disabled(a.navigationBlocked()).Clicked() {
						a.form = &organizationForm{operation: "delete-tag", value: a.tagFilter}
					}
				})
				if len(tags) == 0 {
					ui.Text(c, a.t("No tags yet")).FontSize(11).TextColor(c.Theme().TextMuted)
					return
				}
				ui.ScrollHorizontal(c).FillWidth().Children(func() {
					ui.Row(c).Gap(5).Shrink(0).Children(func() {
						names := make([]string, 0, len(tags))
						for tag := range tags {
							names = append(names, tag)
						}
						slices.Sort(names)
						for _, tag := range names {
							if tabButton(c, fmt.Sprintf("%s · %d", tag, tags[tag]), a.tagFilter == tag).Clicked() {
								if a.tagFilter == tag {
									a.tagFilter = ""
								} else {
									a.tagFilter = tag
								}
							}
						}
					})
				})
			})
		}

		ui.Row(c).BorderWidth(1, 0, 0).BorderColor(c.Theme().Border).FillWidth().MinHeight(32).AlignItems(ui.Center).Gap(4).Children(func() {
			if len(a.workspaceOptions) > 1 {
				selected := ""
				if a.store != nil {
					selected = a.store.Root
				}
				c.Key("recent-workspaces")
				if ui.Select(c, &selected, a.workspaceOptions).Label(a.t("Recent workspaces")).Grow(1).MinWidth(0).Disabled(a.navigationBlocked()).Changed() {
					a.switchWorkspace(selected)
				}
			} else if a.store != nil {
				ui.Text(c, filepath.Base(a.store.Root)).FontSize(11).TextColor(c.Theme().TextMuted).Tooltip(a.store.Root).Grow(1).SingleLine()
			} else {
				ui.Spacer(c)
			}
			if iconButton(c, a.t("Refresh"), iconRefresh).Size(24, 24).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
				a.refresh()
			}
			if iconButton(c, a.t("Open workspace…"), iconWorkspace).Size(24, 24).Disabled(a.navigationBlocked()).Clicked() {
				a.choose()
			}
			if iconButton(c, a.t("Import conversation"), iconImport).Size(24, 24).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
				a.importChat()
			}
		})

	})
}

func (a *app) entryMatches(e workspace.Entry) bool {
	return e.Archived == a.showArchive && workspace.Matches(e, a.query) && (a.tagFilter == "" || slices.ContainsFunc(e.Tags, func(tag string) bool { return strings.EqualFold(tag, a.tagFilter) }))
}

func (a *app) folderChildren(c *ui.Context, folder string) {
	if a.expanded == nil {
		a.expanded = map[string]*bool{}
	}
	for _, path := range a.folders {
		if folderFor(path) != folder {
			continue
		}
		open := a.expanded[path]
		if open == nil {
			value := true
			open = &value
			a.expanded[path] = open
		}
		c.Key("folder:" + path)
		row := ui.TreeItem(c, filepath.Base(path), open, func() { a.folderChildren(c, path) }).Label(a.t("Folder") + " " + path).Selected(a.activeFolder == path).Disabled(a.navigationBlocked()).Drag(fileDrag{Path: path, Folder: true})
		if row.Clicked() {
			a.activeFolder = path
			*open = !*open
		}
		row.ContextMenu(func(m *ui.Menu) {
			if m.Item(a.t("New folder")).Disabled(a.navigationBlocked()).Chosen() {
				a.beginFolderForm("new-folder", path)
			}
			if m.Item(a.t("Rename folder")).Disabled(a.navigationBlocked()).Chosen() {
				a.beginFolderForm("rename-folder", path)
			}
			if m.Item(a.t("Move folder")).Disabled(a.navigationBlocked()).Chosen() {
				a.beginFolderForm("move-folder", path)
			}
			if m.Item(a.t("Move folder to Trash")).Disabled(a.navigationBlocked()).Chosen() {
				a.beginFolderForm("trash-folder", path)
			}
		})
		a.dropFolder(row, path, c.Theme().Accent)
	}
	for _, entry := range a.entries {
		if !entry.Archived && !entry.Pinned && entry.Folder == folder {
			a.chatRow(c, entry)
		}
	}
}

func (a *app) chatRow(c *ui.Context, e workspace.Entry) {
	label := e.Title
	if e.Encrypted {
		label = a.t("[Locked] ") + label
	}
	if e.Pinned {
		label = "★ " + label
	}
	active := a.file != nil && a.file.Document.Meta.ID == e.ID
	row := a.sidebarItem(c, "chat:"+e.Path, label, active, a.navigationBlocked()).Tooltip(e.Path)
	if !e.Archived {
		row.Drag(fileDrag{Path: e.Path})
	}
	if row.Clicked() {
		a.open(e.Path)
	}
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(a.t("Tags")).Disabled(a.navigationBlocked()).Chosen() {
			a.beginChatForm("tags", e.Path)
		}
		if m.Item(a.t("Move conversation")).Disabled(a.navigationBlocked() || e.Archived).Chosen() {
			a.beginChatForm("move-chat", e.Path)
		}
		if m.Item(a.t("Move conversation to Trash")).Disabled(a.navigationBlocked()).Chosen() {
			a.beginChatForm("trash-chat", e.Path)
		}
	})
}
