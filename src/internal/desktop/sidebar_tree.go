package desktop

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"chatmark/internal/timestamps"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type sidebarTree struct {
	folders  map[string][]string
	chats    map[string][]*workspace.Entry
	branches map[string][]*workspace.Entry
}

type sidebarRowKind uint8

const (
	sidebarChat sidebarRowKind = iota
	sidebarFolder
	sidebarPinned
	sidebarChats
	sidebarPlaceholder
)

type sidebarRow struct {
	kind          sidebarRowKind
	key           string
	label         string
	depth         int
	entry, parent *workspace.Entry
	hasChildren   bool
}

func (a *app) sidebarTasks(c *ui.Context) {
	for _, entry := range a.tasksPage.entries {
		a.sidebarTaskRow(c, entry)
	}
	if !a.busy() && !a.tasksPage.loading && len(a.tasksPage.entries) == 0 {
		a.sidebarEmpty(c, "No scheduled tasks")
	}
}

func (a *app) sidebarTree(c *ui.Context, inset float32) {
	rows := a.sidebarRows()
	key := ""
	if a.store != nil {
		key = a.store.Root
	}
	c.Key("sidebar-tree:" + key)
	panel := ui.Column(c).Grow(1).FillWidth().MinHeight(0)
	state := ui.Local(panel, "list", func() ui.ListState { return ui.ListState{} })
	state.Key = func(i int) any { return rows[i].key }
	panel.Children(func() {
		ui.List(c, state, len(rows)).Grow(1).FillWidth().MinHeight(0).PaddingStart(inset).
			PaddingEnd(scrollbarTrackWidth(c)).Gap(2).Rows(func(row ui.ListRow) {
			item := rows[row.Index]
			if item.depth == 0 {
				a.renderSidebarRow(row.Context, item)
				return
			}
			a.indentedSidebarRow(row.Context, item)
		})
	})
}

type sidebarSearchCache struct {
	query   string
	matches []bool
	request *sidebarSearchRequest
}

type sidebarSearchRequest struct {
	cancel context.CancelFunc
	done   bool
}

func (a *app) invalidateSidebarSearch() {
	if a.sidebarSearchCache.request != nil {
		a.sidebarSearchCache.request.cancel()
	}
	a.sidebarSearchCache = sidebarSearchCache{}
}

func (a *app) setEntries(entries []workspace.Entry) {
	a.entries = entries
	a.invalidateSidebarSearch()
	if a.store != nil {
		a.store.ClearSearchCache()
	}
}

func (a *app) sidebarSearchMatches() []bool {
	query := strings.ToLower(strings.TrimSpace(a.query))
	if query == "" {
		a.invalidateSidebarSearch()
		return nil
	}
	cache := &a.sidebarSearchCache
	if cache.query == query && len(cache.matches) == len(a.entries) {
		return cache.matches
	}
	a.invalidateSidebarSearch()
	cache.query = query
	cache.matches = make([]bool, len(a.entries))
	for i, entry := range a.entries {
		cache.matches[i] = workspace.Matches(entry, query)
	}
	if a.store == nil || strings.HasPrefix(query, "tag:") {
		return cache.matches
	}
	ctx, cancel := context.WithCancel(context.Background())
	request := &sidebarSearchRequest{cancel: cancel}
	cache.request = request
	store, entries := a.store, slices.Clone(a.entries)
	matches := slices.Clone(cache.matches)
	go func() {
		defer cancel()
		timer := time.NewTimer(120 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		for i, entry := range entries {
			if ctx.Err() != nil {
				return
			}
			if !matches[i] {
				match, err := store.Match(ctx, entry, query)
				if err == nil {
					matches[i] = match
				}
			}
		}
		if ctx.Err() != nil {
			return
		}
		a.update(func() {
			if a.store != store || a.sidebarSearchCache.request != request {
				return
			}
			a.sidebarSearchCache.matches = matches
			request.done = true
		})
	}()
	return cache.matches
}

func (a *app) sidebarRows() []sidebarRow {
	var pinned []*workspace.Entry
	chats := make([]*workspace.Entry, 0, len(a.entries))
	filtered := strings.TrimSpace(a.query) != "" || a.tagFilter != ""
	matches := a.sidebarSearchMatches()
	for i := range a.entries {
		entry := &a.entries[i]
		if (matches != nil && !matches[i]) || !a.entryMatchesFilters(*entry) {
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
	tree := makeSidebarTree(chats, a.folders, a.showArchive || filtered)
	if !a.showArchive && !filtered {
		a.revealSidebarSelection(tree)
	}
	rows := make([]sidebarRow, 0, len(pinned)+len(chats)+3)
	if len(pinned) > 0 {
		rows = append(rows, sidebarRow{kind: sidebarPinned, key: "pinned-root"})
		if !a.pinnedCollapsed {
			rows = a.appendSidebarChats(rows, pinned, nil, nil, 0)
		}
	}
	if !a.showArchive && !filtered {
		rows = append(rows, sidebarRow{kind: sidebarChats, key: "root-folder"})
		if a.chatsCollapsed {
			return rows
		}
	}
	rows = a.appendSidebarFolder(rows, tree, "", 0)
	if len(chats) == 0 && len(pinned) == 0 && len(tree.folders[""]) == 0 {
		label := "Create your first conversation"
		switch {
		case filtered:
			label = "Nothing found"
			if request := a.sidebarSearchCache.request; request != nil && !request.done {
				label = "Searching…"
			}
		case a.showArchive:
			label = "Archive is empty"
		}
		rows = append(rows, sidebarRow{kind: sidebarPlaceholder, key: "empty", label: label})
	}
	return rows
}

func (a *app) renderSidebarRow(c *ui.Context, row sidebarRow) {
	switch row.kind {
	case sidebarPinned:
		if a.sidebarRoot(c, row.key, a.t("Pinned"), iconPin, !a.pinnedCollapsed, false).Clicked() {
			a.pinnedCollapsed = !a.pinnedCollapsed
			c.Invalidate()
		}
	case sidebarChats:
		root := a.sidebarRoot(c, row.key, a.t("Chats"), iconFolderOpen, !a.chatsCollapsed, a.activeFolder == "").Label(a.t("Workspace root"))
		if root.Clicked() {
			a.activeFolder = ""
			a.chatsCollapsed = !a.chatsCollapsed
			c.Invalidate()
		}
		a.dropFolder(root, "", c.Theme().Accent)
		a.folderMenu(root, "")
	case sidebarFolder:
		a.sidebarFolderRow(c, row.label, row.hasChildren)
	case sidebarChat:
		a.chatRow(c, *row.entry, row.hasChildren, row.parent)
	case sidebarPlaceholder:
		a.sidebarEmpty(c, row.label)
	}
}

func (a *app) indentedSidebarRow(c *ui.Context, row sidebarRow) {
	const indent = 19
	ui.Row(c).FillWidth().PaddingStart(float32(row.depth * indent)).Children(func() {
		for i := 0; i < row.depth; i++ {
			ui.Box(c).Absolute().Left(float32(14 + i*indent)).Top(0).Bottom(-2).Width(1).Background(c.Theme().Border)
		}
		a.renderSidebarRow(c, row)
	})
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
		a.expanded = map[string]bool{}
	}
	folder := folderFor(a.file.Path)
	for folder != "" {
		a.expanded[folder] = true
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

func (a *app) sortSidebarEntries(entries []*workspace.Entry) {
	if a.sidebarSort == "" || a.sidebarSort == "Updated" {
		return
	}
	slices.SortStableFunc(entries, func(x, y *workspace.Entry) int {
		if a.sidebarSort == "Title" {
			return strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title))
		}
		return timestamps.Compare(y.Created, x.Created)
	})
}

// Nest branches only when both messages' conversations appear in the same folder.
func makeSidebarTree(entries []*workspace.Entry, folders []string, flat bool) sidebarTree {
	tree := sidebarTree{map[string][]string{}, map[string][]*workspace.Entry{}, map[string][]*workspace.Entry{}}
	byID := map[string]*workspace.Entry{}
	if !flat {
		for _, entry := range entries {
			byID[entry.ID] = entry
		}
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

func branchCycle(entries map[string]*workspace.Entry, id string) bool {
	seen := map[string]bool{}
	for id != "" {
		if seen[id] {
			return true
		}
		seen[id] = true
		entry := entries[id]
		if entry == nil || entry.ParentID == nil {
			return false
		}
		id = *entry.ParentID
	}
	return false
}

func (a *app) appendSidebarFolder(rows []sidebarRow, tree sidebarTree, folder string, depth int) []sidebarRow {
	for _, path := range tree.folders[folder] {
		hasChildren := len(tree.folders[path])+len(tree.chats[path]) > 0
		rows = append(rows, sidebarRow{kind: sidebarFolder, key: "folder:" + path, label: path, depth: depth, hasChildren: hasChildren})
		if hasChildren && a.expanded[path] {
			rows = a.appendSidebarFolder(rows, tree, path, depth+1)
		}
	}
	return a.appendSidebarChats(rows, tree.chats[folder], tree.branches, nil, depth)
}

func (a *app) appendSidebarChats(rows []sidebarRow, entries []*workspace.Entry, branches map[string][]*workspace.Entry, parent *workspace.Entry, depth int) []sidebarRow {
	for _, entry := range entries {
		children := branches[entry.ID]
		rows = append(rows, sidebarRow{
			kind: sidebarChat, key: "chat:" + entry.Path, depth: depth, entry: entry, parent: parent, hasChildren: len(children) > 0,
		})
		if len(children) > 0 && a.branchExpanded[entry.ID] {
			rows = a.appendSidebarChats(rows, children, branches, entry, depth+1)
		}
	}
	return rows
}

func (a *app) sidebarFolderRow(c *ui.Context, path string, hasChildren bool) {
	open := a.expanded[path]
	label := a.t("Folder") + " " + path
	row := a.sidebarTreeRow(c, "folder:"+path, label, a.activeFolder == path, true, a.organizationUnavailable() || a.form != nil).
		Padding(0, 8, 0, 2).Gap(6).Drag(fileDrag{Path: path, Folder: true})
	if hasChildren {
		row.Expanded(open)
	}
	row.Children(func() {
		if hasChildren {
			if a.sidebarDisclosure(c, label, open).Disabled(a.organizationUnavailable() || a.form != nil).Clicked() {
				if a.expanded == nil {
					a.expanded = map[string]bool{}
				}
				a.expanded[path] = !open
				c.Invalidate()
			}
		} else {
			ui.Box(c).Width(22)
		}
		ink := a.sidebarFolderInk(c, row, a.activeFolder == path)
		size := a.sidebarFontSize()
		iconInk := ink
		if a.activeFolder == path {
			iconInk = c.Theme().Accent
		}
		ui.Icon(c, iconFolderClosed).Size(size, size).TextColor(iconInk)
		ui.Text(c, filepath.Base(path)).FontSize(size).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
	})
	if row.Clicked() {
		a.activeFolder = path
	}
	a.folderMenu(row, path)
	a.dropFolder(row, path, c.Theme().Accent)
}

func (a *app) sidebarTreeRow(c *ui.Context, key, label string, active, folder, disabled bool) ui.Element {
	t := c.Theme()
	row := ui.ButtonBase(c).Key(key).Label(label).FillWidth().Height(33).Padding(0, 8, 0, 4).Gap(4).
		Radius(8).Justify(ui.Start).AlignItems(ui.Center).Disabled(disabled)
	if active {
		bg := a.paletteColor("selected", t.Selection)
		row.Background(bg)
		if !folder {
			row.Border(1, t.Accent.Mix(t.Border, .35))
		}
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	return row
}

func (a *app) sidebarRoot(c *ui.Context, key, label string, icon *ui.SVG, open, selected bool) ui.Element {
	row := a.sidebarTreeRow(c, key, label, selected, true, a.organizationUnavailable() || a.form != nil).Expanded(open)
	row.Height(26)
	row.Padding(0, 9).Gap(6).Children(func() {
		ink := a.sidebarFolderInk(c, row, selected)
		size := max(11, a.sidebarFontSize()-1)
		iconInk := ink
		if selected {
			iconInk = c.Theme().Accent
		}
		ui.Icon(c, icon).Size(size, size).TextColor(iconInk)
		ui.Text(c, label).FontSize(size).FontWeight(650).TextColor(ink)
		ui.Spacer(c)
		chevron := iconChevronRight
		if open {
			chevron = iconChevronDown
		}
		ui.Icon(c, chevron).Size(13, 13).TextColor(ink)
	})
	return row
}

func (a *app) sidebarFolderInk(c *ui.Context, row ui.Element, selected bool) ui.Color {
	if selected || row.Hovered() {
		return c.Theme().Text
	}
	return a.chromeMuted(c)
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
	button := ui.ButtonBase(c).Label(a.t(action)+" "+label).Size(22, 28).AlignItems(ui.Center).Justify(ui.Center).Expanded(open)
	return button.Children(func() { ui.Icon(c, chevron).Size(14, 14).TextColor(a.chromeMuted(c)) })
}

func (a *app) chatRow(c *ui.Context, e workspace.Entry, hasChildren bool, parent *workspace.Entry) {
	label := e.Title
	if e.Encrypted {
		label = a.t("[Locked] ") + label
	}
	if e.Pinned {
		label = "★ " + label
	}
	active := a.file != nil && a.file.Document.Meta.ID == e.ID
	open := a.branchExpanded[e.ID]
	row := a.sidebarTreeRow(c, "chat:"+e.Path, label, active, false, a.chatNavigationBlocked()).Tooltip(e.Path)
	if parent != nil {
		row.Height(49)
	}
	if hasChildren {
		row.Expanded(open)
	}
	row.Children(func() {
		if hasChildren {
			if a.sidebarDisclosure(c, e.Title, open).Disabled(a.organizationUnavailable() || a.form != nil).Clicked() {
				if a.branchExpanded == nil {
					a.branchExpanded = map[string]bool{}
				}
				a.branchExpanded[e.ID] = !open
				c.Invalidate()
			}
		} else {
			ui.Box(c).Width(18)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ink := a.paletteColor("textSecondary", c.Theme().Text)
			if active {
				ink = c.Theme().Text
			}
			ui.Text(c, e.Title).SingleLine().TextColor(ink)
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
		if generation := a.generations[generationKey(a.store, e.Path)]; generation != nil {
			if generation.pending != nil {
				ui.Icon(c, iconWarning).Size(13, 13).Shrink(0).TextColor(c.Theme().Accent).
					Tooltip(a.t("Reply is in memory; disk save failed. Copy it before resolving an external edit."))
			} else {
				label := a.t("Receiving response…")
				generationIndicator(c, label, 16, 2).Tooltip(label)
			}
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
	a.chatTreeMenu(row, e)
}
