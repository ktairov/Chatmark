package desktop

import (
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
	ui.Column(c).Width(290).FillHeight().Padding(12).Gap(8).FontSize(float32(min(21, max(11, size)))).
		BorderEndWidth(1).BorderColor(c.Theme().Border).Background(c.Theme().Surface).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(5).MinHeight(42).Children(func() {
			ui.Text(c, "Chatmark").FontWeight(700).FontSize(16).Grow(1)
			if quietButton(c, a.t("Open workspace…")).Disabled(a.navigationBlocked()).Clicked() {
				a.choose()
			}
		})
		ui.Row(c).Gap(6).Children(func() {
			if ui.Button(c, a.t("New chat")).Grow(1).Height(34).Background(c.Theme().Selection).TextColor(c.Theme().Accent).FontWeight(650).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
				a.create()
			}
			if quietButton(c, a.t("New folder")).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
				a.beginFolderForm("new-folder", a.activeFolder)
			}
		})
		c.Key("search")
		search := ui.TextInput(c, &a.query).Placeholder(a.t("Search conversations or tag:name")).Label(a.t("Search conversations")).FillWidth()
		if a.focusSearch {
			search.Focus()
			a.focusSearch = false
		}
		ui.Row(c).Gap(6).FillWidth().BorderWidth(0, 0, 1).BorderColor(c.Theme().Border).Children(func() {
			if tabButton(c, a.t("Chats"), !a.showArchive).Disabled(a.navigationBlocked()).Clicked() {
				a.showArchive = false
			}
			if tabButton(c, a.t("Archive"), a.showArchive).Disabled(a.navigationBlocked()).Clicked() {
				a.showArchive = true
			}
			if quietButton(c, a.t("Refresh")).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
				a.refresh()
			}
		})
		if tabButton(c, a.t("Scheduled tasks"), a.tasksPage != nil).FillWidth().Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
			a.openTasks()
		}
		if len(a.workspaceOptions) > 1 {
			selected := ""
			if a.store != nil {
				selected = a.store.Root
			}
			c.Key("recent-workspaces")
			if ui.Select(c, &selected, a.workspaceOptions).Label(a.t("Recent workspaces")).FillWidth().Disabled(a.navigationBlocked()).Changed() {
				a.switchWorkspace(selected)
			}
		}

		tags := []string{a.t("All tags")}
		for _, entry := range a.entries {
			for _, tag := range entry.Tags {
				if !slices.Contains(tags, tag) {
					tags = append(tags, tag)
				}
			}
		}
		if a.tagFilter != "" && !slices.Contains(tags, a.tagFilter) {
			a.tagFilter = ""
		}
		if len(tags) > 1 {
			selected := a.tagFilter
			if selected == "" {
				selected = a.t("All tags")
			}
			c.Key("tag-filter")
			if ui.Select(c, &selected, tags).Label(a.t("Filter by tag")).FillWidth().Changed() {
				a.tagFilter = selected
				if selected == a.t("All tags") {
					a.tagFilter = ""
				}
			}
		}
		if a.tagFilter != "" && ui.Button(c, a.t("Delete tag everywhere")).Disabled(a.navigationBlocked()).Clicked() {
			a.form = &organizationForm{operation: "delete-tag", value: a.tagFilter}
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
					root := a.sidebarItem(c, "root-folder", a.t("Workspace root"), a.activeFolder == "", a.navigationBlocked())
					if root.Clicked() {
						a.activeFolder = ""
					}
					a.dropFolder(root, "", c.Theme().Accent)
					ui.Tree(c, func() { a.folderChildren(c, "") }).FillWidth()
				}
			})
		})
		if a.store != nil {
			ui.Row(c).BorderWidth(1, 0, 0).BorderColor(c.Theme().Border).FillWidth().Padding(8, 4, 0).
				Children(func() {
					ui.Text(c, filepath.Base(a.store.Root)).FontSize(11).TextColor(c.Theme().TextMuted).NoWrap().Tooltip(a.store.Root)
				})
		}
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
