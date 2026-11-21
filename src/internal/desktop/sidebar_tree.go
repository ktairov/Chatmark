package desktop

import (
	"path/filepath"
	"slices"
	"strings"

	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type sidebarTree struct {
	folders  map[string][]string
	chats    map[string][]workspace.Entry
	branches map[string][]workspace.Entry
}

func (a *app) sidebarTree(c *ui.Context) {
	t := c.Theme()
	if a.tasksPage != nil {
		for _, entry := range a.tasksPage.entries {
			ink := t.TextMuted
			if entry.Err != nil {
				ink = t.Danger
			} else if entry.Task.Enabled {
				ink = t.Accent
			}
			row := a.sidebarTreeRow(c, "sidebar-task:"+entry.Path+":"+entry.Task.ID, entry.Task.Name, false, false, a.busy)
			row.Children(func() {
				ui.Box(c).Size(7, 7).Radius(4).Background(ink)
				ui.Text(c, entry.Task.Name).SingleLine().Grow(1).MinWidth(0)
			})
			if row.Clicked() {
				a.tasksPage.focusTask = entry.Task.ID
			}
		}
		if !a.busy && len(a.tasksPage.entries) == 0 {
			a.sidebarEmpty(c, "No scheduled tasks")
		}
		return
	}
	var pinned, chats []workspace.Entry
	filtered := strings.TrimSpace(a.query) != "" || a.tagFilter != ""
	for _, entry := range a.entries {
		if !a.entryMatches(entry) {
			continue
		}
		if !a.showArchive && entry.Pinned && !filtered {
			pinned = append(pinned, entry)
		} else {
			chats = append(chats, entry)
		}
	}
	a.sortSidebarEntries(pinned)
	a.sortSidebarEntries(chats)
	if len(pinned) > 0 {
		root := a.sidebarRoot(c, "pinned-root", a.t("Pinned"), iconPin, !a.pinnedCollapsed, false)
		if root.Clicked() {
			a.pinnedCollapsed = !a.pinnedCollapsed
		}
		if !a.pinnedCollapsed {
			for _, entry := range pinned {
				a.chatRow(c, entry, nil, nil)
			}
		}
	}
	tree := makeSidebarTree(chats, a.folders, a.showArchive || filtered)
	if !a.showArchive && !filtered {
		a.revealSidebarSelection(tree)
		root := a.sidebarRoot(c, "root-folder", a.t("Chats"), iconFolderOpen, !a.chatsCollapsed, a.activeFolder == "").Label(a.t("Workspace root"))
		if root.Clicked() {
			a.activeFolder = ""
			a.chatsCollapsed = !a.chatsCollapsed
		}
		a.dropFolder(root, "", t.Accent)
		a.folderMenu(root, "")
		if a.chatsCollapsed {
			return
		}
	}
	a.renderSidebarTree(c, tree, "")
	if len(chats) == 0 && len(pinned) == 0 && len(tree.folders[""]) == 0 {
		switch {
		case filtered:
			a.sidebarEmpty(c, "Nothing found")
		case a.showArchive:
			a.sidebarEmpty(c, "Archive is empty")
		default:
			a.sidebarEmpty(c, "Create your first conversation")
		}
	}
}

// Reveal a conversation opened through history, a link or workspace restore.
func (a *app) revealSidebarSelection(tree sidebarTree) {
	if a.file == nil || a.file.Document.Meta.Archived || a.key() == a.sidebarSelectionKey {
		return
	}
	a.sidebarSelectionKey = a.key()
	if a.file.Document.Meta.Pinned {
		a.pinnedCollapsed = false
		return
	}
	a.chatsCollapsed = false
	if a.expanded == nil {
		a.expanded = map[string]*bool{}
	}
	folder := folderFor(a.file.Path)
	for folder != "" {
		open := true
		a.expanded[folder] = &open
		folder = folderFor(folder)
	}
	parentByChild := map[string]string{}
	for parent, children := range tree.branches {
		for _, child := range children {
			parentByChild[child.ID] = parent
		}
	}
	if a.branchExpanded == nil {
		a.branchExpanded = map[string]bool{}
	}
	for parent := parentByChild[a.file.Document.Meta.ID]; parent != ""; parent = parentByChild[parent] {
		a.branchExpanded[parent] = true
	}
}

func (a *app) sidebarEmpty(c *ui.Context, label string) {
	ui.Text(c, a.t(label)).FillWidth().TextAlign(ui.Center).FontSize(12).TextColor(c.Theme().TextMuted).Padding(24, 10)
}

func (a *app) sortSidebarEntries(entries []workspace.Entry) {
	if a.sidebarSort == "" || a.sidebarSort == "Updated" {
		return
	}
	slices.SortStableFunc(entries, func(x, y workspace.Entry) int {
		if a.sidebarSort == "Title" {
			return strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title))
		}
		return strings.Compare(y.Created, x.Created)
	})
}

// Nest branches only when both messages' conversations appear in the same folder.
func makeSidebarTree(entries []workspace.Entry, folders []string, flat bool) sidebarTree {
	tree := sidebarTree{map[string][]string{}, map[string][]workspace.Entry{}, map[string][]workspace.Entry{}}
	byID := map[string]workspace.Entry{}
	for _, entry := range entries {
		byID[entry.ID] = entry
	}
	if !flat {
		for _, folder := range folders {
			parent := folderFor(folder)
			tree.folders[parent] = append(tree.folders[parent], folder)
		}
	}
	for _, entry := range entries {
		folder := entry.Folder
		if flat {
			folder = ""
		}
		if !flat && entry.ParentID != nil {
			parent, ok := byID[*entry.ParentID]
			if ok && parent.Folder == entry.Folder && !branchCycle(byID, entry.ID) {
				tree.branches[parent.ID] = append(tree.branches[parent.ID], entry)
				continue
			}
		}
		tree.chats[folder] = append(tree.chats[folder], entry)
	}
	return tree
}

func branchCycle(entries map[string]workspace.Entry, id string) bool {
	seen := map[string]bool{}
	for id != "" {
		if seen[id] {
			return true
		}
		seen[id] = true
		parent := entries[id].ParentID
		if parent == nil {
			return false
		}
		id = *parent
	}
	return false
}

func (a *app) renderSidebarTree(c *ui.Context, tree sidebarTree, folder string) {
	for _, path := range tree.folders[folder] {
		if a.expanded == nil {
			a.expanded = map[string]*bool{}
		}
		open := a.expanded[path]
		if open == nil {
			initial := false
			open = &initial
			a.expanded[path] = open
		}
		hasChildren := len(tree.folders[path])+len(tree.chats[path]) > 0
		row := a.sidebarTreeRow(c, "folder:"+path, a.t("Folder")+" "+path, a.activeFolder == path, true, a.navigationBlocked()).
			Drag(fileDrag{Path: path, Folder: true})
		if hasChildren {
			row.Expanded(*open)
		}
		row.Children(func() {
			if hasChildren {
				if a.sidebarDisclosure(c, a.t("Folder")+" "+path, *open).Disabled(a.navigationBlocked()).Clicked() {
					*open = !*open
				}
			} else {
				ui.Box(c).Width(20)
			}
			icon := iconFolderClosed
			if hasChildren && *open {
				icon = iconFolderOpen
			}
			ui.Icon(c, icon).Size(14, 14).TextColor(c.Theme().TextMuted)
			ui.Text(c, filepath.Base(path)).SingleLine().Grow(1).MinWidth(0)
		})
		if row.Clicked() {
			a.activeFolder = path
		}
		a.folderMenu(row, path)
		a.dropFolder(row, path, c.Theme().Accent)
		if hasChildren && *open {
			sidebarIndent(c, func() { a.renderSidebarTree(c, tree, path) })
		}
	}
	for _, entry := range tree.chats[folder] {
		a.chatRow(c, entry, tree.branches, nil)
	}
}

func sidebarIndent(c *ui.Context, children func()) {
	ui.Column(c).AlignSelf(ui.Stretch).Margin(0, 0, 0, 14).Padding(0, 0, 0, 4).Gap(2).
		BorderStartWidth(1).BorderColor(c.Theme().Border).Children(children)
}

func (a *app) sidebarTreeRow(c *ui.Context, key, label string, active, folder, disabled bool) ui.Element {
	t := c.Theme()
	row := ui.ButtonBase(c).Key(key).Label(label).FillWidth().Height(36).Padding(0, 8, 0, 4).Gap(4).
		Radius(7).Justify(ui.Start).AlignItems(ui.Center).Disabled(disabled)
	if active {
		bg := a.paletteColor("selected", t.Selection)
		if folder {
			bg = t.Selection
		}
		row.Background(bg)
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	return row
}

func (a *app) sidebarRoot(c *ui.Context, key, label string, icon *ui.SVG, open, selected bool) ui.Element {
	row := a.sidebarTreeRow(c, key, label, selected, true, a.navigationBlocked()).Expanded(open)
	row.Padding(0, 9).Gap(7).Children(func() {
		t := c.Theme()
		ui.Icon(c, icon).Size(14, 14).TextColor(t.TextMuted)
		ui.Text(c, label)
		chevron := iconChevronRight
		if open {
			chevron = iconChevronDown
		}
		ui.Icon(c, chevron).Size(13, 13).TextColor(t.TextMuted)
	})
	return row
}

func (a *app) sidebarDisclosure(c *ui.Context, label string, open bool) ui.Element {
	chevron := iconChevronRight
	if open {
		chevron = iconChevronDown
	}
	action := "Expand"
	if open {
		action = "Collapse"
	}
	return iconButton(c, a.t(action)+" "+label, chevron).Size(20, 26).Expanded(open)
}

func (a *app) folderMenu(row ui.Element, path string) {
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(a.t("New folder")).Disabled(a.navigationBlocked()).Chosen() {
			a.beginFolderForm("new-folder", path)
		}
		if path == "" {
			return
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
}

func (a *app) chatRow(c *ui.Context, e workspace.Entry, branches map[string][]workspace.Entry, parent *workspace.Entry) {
	label := e.Title
	if e.Encrypted {
		label = a.t("[Locked] ") + label
	}
	if e.Pinned {
		label = "★ " + label
	}
	active := a.file != nil && a.file.Document.Meta.ID == e.ID
	children := branches[e.ID]
	open := a.branchExpanded[e.ID]
	row := a.sidebarTreeRow(c, "chat:"+e.Path, label, active, false, a.navigationBlocked()).Tooltip(e.Path)
	if parent != nil {
		row.Height(49)
	}
	if len(children) > 0 {
		row.Expanded(open)
	}
	row.Children(func() {
		if len(children) > 0 {
			if a.sidebarDisclosure(c, e.Title, open).Disabled(a.navigationBlocked()).Clicked() {
				if a.branchExpanded == nil {
					a.branchExpanded = map[string]bool{}
				}
				a.branchExpanded[e.ID] = !open
			}
		} else {
			ui.Box(c).Width(18)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, e.Title).SingleLine().TextColor(a.paletteColor("textSecondary", c.Theme().Text))
			if parent != nil {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconBranch).Size(11, 11).TextColor(c.Theme().TextMuted)
					ui.Text(c, parent.Title).FontSize(10).SingleLine().TextColor(c.Theme().TextMuted).MinWidth(0)
				})
			}
		})
		if e.Encrypted {
			ui.Icon(c, iconLock).Size(13, 13).TextColor(c.Theme().TextMuted)
		}
		if e.Pinned {
			ui.Icon(c, iconPin).Size(13, 13).TextColor(c.Theme().TextMuted)
		}
	})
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
	if len(children) > 0 && open {
		sidebarIndent(c, func() {
			for _, child := range children {
				a.chatRow(c, child, branches, &e)
			}
		})
	}
}
