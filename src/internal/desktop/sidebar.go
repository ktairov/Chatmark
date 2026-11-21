package desktop

import (
	"path/filepath"
	"slices"
	"strings"

	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func (a *app) sidebar(c *ui.Context) {
	ui.Column(c).Width(250).FillHeight().Padding(12).Gap(8).Background(c.Theme().Surface).Children(func() {
		ui.Text(c, "Chatmark").Bold().FontSize(22)
		if ui.Button(c, a.t("Open workspace…")).FillWidth().Disabled(a.navigationBlocked()).Clicked() {
			a.choose()
		}
		ui.Row(c).Gap(6).Children(func() {
			if ui.Button(c, a.t("New chat")).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
				a.create()
			}
			if ui.Button(c, a.t("New folder")).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
				a.beginFolderForm("new-folder", a.activeFolder)
			}
		})
		ui.Row(c).Gap(6).Children(func() {
			if ui.Button(c, a.t("Chats")).Selected(!a.showArchive).Disabled(a.navigationBlocked()).Clicked() {
				a.showArchive = false
			}
			if ui.Button(c, a.t("Archive")).Selected(a.showArchive).Disabled(a.navigationBlocked()).Clicked() {
				a.showArchive = true
			}
			if ui.Button(c, a.t("Refresh")).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
				a.refresh()
			}
		})
		if ui.Button(c, a.t("Scheduled tasks")).FillWidth().Selected(a.tasksPage != nil).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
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
		c.Key("search")
		search := ui.TextInput(c, &a.query).Placeholder(a.t("Search conversations or tag:name")).Label(a.t("Search conversations")).FillWidth()
		if a.focusSearch {
			search.Focus()
			a.focusSearch = false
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
					root := ui.Button(c, a.t("Workspace root")).Key("root-folder").FillWidth().Selected(a.activeFolder == "").Disabled(a.navigationBlocked())
					if root.Clicked() {
						a.activeFolder = ""
					}
					a.dropFolder(root, "", c.Theme().Accent)
					ui.Tree(c, func() { a.folderChildren(c, "") }).FillWidth()
				}
			})
		})
		if a.store != nil {
			ui.Text(c, a.store.Root).FontSize(11).TextColor(c.Theme().TextMuted)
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
	row := ui.Button(c, label).Key("chat:" + e.Path).FillWidth().Selected(active).Disabled(a.navigationBlocked()).Tooltip(e.Path)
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
