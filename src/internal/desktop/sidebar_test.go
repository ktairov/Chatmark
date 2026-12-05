package desktop

import (
	"chatmark/internal/conversation"
	"fmt"
	"path/filepath"
	"testing"

	"chatmark/internal/settings"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestSidebarWorkspaceMenuAndResize(t *testing.T) {
	a, tt, queue := testApp(t)
	other, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file, err := other.Create("Second workspace")
	if err != nil {
		t.Fatal(err)
	}
	a.state.Workspaces = map[string]settings.Navigation{other.Root: {ChatID: file.Document.Meta.ID}}
	a.workspaceOptions = []string{a.store.Root, other.Root}
	tt.Frame()
	if err := tt.Click("Workspace"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(workspaceName(other.Root, a.workspaceOptions)); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.store.Root != other.Root || a.file == nil || a.file.Document.Meta.Title != "Second workspace" {
		t.Fatal("Workspace menu did not switch to the chosen workspace")
	}

	if err := tt.Click("Manage workspaces"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Open Existing…") {
		t.Fatal("Workspace dialog is missing the Open Existing… action")
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	if a.workspaceManager != nil {
		t.Fatal("Done did not dismiss the workspace dialog")
	}

	if err := tt.Click("Archive"); err != nil {
		t.Fatal(err)
	}
	if !a.showArchive || !tt.HasText("Archive is empty") {
		t.Fatal("Archive tab did not switch the sidebar")
	}
	if err := tt.Click("Conversations"); err != nil {
		t.Fatal(err)
	}
	if a.showArchive || !tt.HasText("Second workspace") {
		t.Fatal("Conversations tab did not restore the workspace tree")
	}

	start := a.sidebarWidth
	tt.Press(start, 350)
	tt.Move(start+32, 350)
	tt.Release(start+32, 350)
	if a.sidebarWidth != start {
		t.Fatal("Dragging beside the sidebar resized it before reaching the chat border")
	}
	tt.Press(start+workspaceInset, 350)
	tt.Move(550, 350)
	tt.Move(620, 350)
	tt.Release(620, 350)
	if a.sidebarWidth < 600 || a.sidebarWidth > maxSidebarWidth {
		t.Fatalf("Dragging the divider did not widen the sidebar past the old limit: %.0f → %.0f", start, a.sidebarWidth)
	}
	dragged := a.sidebarWidth
	tt.Key(0, ui.KeyLeft)
	if a.sidebarWidth >= dragged {
		t.Fatal("The focused divider could not be resized with the keyboard")
	}
	preferred := a.sidebarWidth
	tt.SetSize(900, 800)
	divider, ok := tt.Find("Divider")
	if !ok || divider.X+divider.W/2 != clampSidebarWidth(preferred, 900)+workspaceInset || a.sidebarWidth != preferred {
		t.Fatalf("A narrower window did not preserve the chat and its preferred sidebar width: %+v, %.0f", divider, a.sidebarWidth)
	}
	tt.SetSize(1120, 800)
	divider, ok = tt.Find("Divider")
	if !ok || divider.X+divider.W/2 != preferred+workspaceInset {
		t.Fatalf("The divider did not return to the preferred sidebar width: %+v", divider)
	}
	a.contextOpen = true
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if a.contextOpen {
		t.Fatal("With a wide sidebar, context should open as a dismissible drawer")
	}

	path := filepath.Join(t.TempDir(), "native-state.json")
	a.stateWriter = settings.NewStateWriter(path)
	a.persistSession()
	if err := a.stateWriter.Close(); err != nil {
		t.Fatal(err)
	}
	state, err := settings.LoadState(path)
	if err != nil || state.SidebarWidth != a.sidebarWidth {
		t.Fatalf("Sidebar width was not saved: %+v, %v", state, err)
	}
}

func TestSidebarBuildsVisibleRowsAndOpensChatsAfterScrolling(t *testing.T) {
	a, tt, queue := testApp(t)
	file := *a.file
	a.file = nil
	for i := range 200 {
		title := fmt.Sprintf("Fixture chat %03d", i)
		a.entries = append(a.entries, workspace.Entry{ID: title, Path: title + ".md", Title: title})
	}
	a.entries = append(a.entries, workspace.Entry{ID: file.Document.Meta.ID, Path: file.Path, Title: file.Document.Meta.Title})
	tt.Frame()
	if !tt.HasText("Fixture chat 000") || tt.HasText(file.Document.Meta.Title) {
		t.Fatal("The chat list did not initially build just the visible rows")
	}
	tt.Scroll(150, 450, 0, 10000)
	if !tt.HasText(file.Document.Meta.Title) || tt.HasText("Fixture chat 000") {
		t.Fatal("Scrolling did not reveal the off-screen chat")
	}
	if err := tt.Click(file.Document.Meta.Title); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.file == nil || a.file.Document.Meta.ID != file.Document.Meta.ID {
		t.Fatal("The revealed row did not open its conversation")
	}
}

func TestSidebarToggleKeepsConversationToolbarFocusAndPosition(t *testing.T) {
	a, tt, _ := testApp(t)
	a.sidebarWidth = defaultSidebarWidth
	tt.SetSize(1440, 800)
	if err := tt.Click("Context"); err != nil {
		t.Fatal(err)
	}
	if !a.contextOpen {
		t.Fatal("Context did not open")
	}
	context, ok := tt.Find("Context")
	if !ok {
		t.Fatal("Context button is missing")
	}
	a.sidebarHidden = true
	tt.Frame()
	if got, ok := tt.Find("Context"); !ok || got != context {
		t.Fatalf("Context button moved when the sidebar was hidden: %+v -> %+v", context, got)
	}
	tt.Key(0, ui.KeyEnter)
	if a.contextOpen {
		t.Fatal("Hiding the sidebar lost keyboard focus on the toolbar")
	}
	if err := tt.Click("Show sidebar"); err != nil {
		t.Fatal(err)
	}
	if got, ok := tt.Find("Context"); !ok || got != context {
		t.Fatalf("Context button moved when the sidebar was shown: %+v -> %+v", context, got)
	}
}

func TestChatTreeUsesTheSpaceBesideTheSidebarScrollbar(t *testing.T) {
	a, tt, _ := testApp(t)
	for i := range 32 {
		a.folders = append(a.folders, fmt.Sprintf("Folder %02d", i))
	}
	tt.Frame()
	row, ok := tt.Find("Workspace root")
	if gap := a.sidebarWidth - row.X - row.W; !ok || gap > 14 {
		t.Fatalf("Unexpected gap between the chat tree and sidebar divider: %v", gap)
	}

	x, y := a.sidebarWidth-8, row.Y+16
	tt.Move(row.X+row.W/2, y)
	tt.Move(x, y)
	tt.Press(x, y)
	tt.Move(x, y+40)
	tt.Move(x, y+80)
	tt.Release(x, y+80)
	if scrolled, ok := tt.Find("Workspace root"); ok && scrolled.H > 0 && scrolled.Y >= row.Y-50 {
		t.Fatalf("Dragging the scrollbar did not scroll the chat tree: %+v → %+v", row, scrolled)
	}

	tt.Scroll(x, y, 0, -1e6)
	x, y = row.X+row.W-1, row.Y+row.H/2
	tt.Move(x, y)
	tt.ClickAt(x, y)
	if !a.chatsCollapsed {
		t.Fatal("The visible scrollbar intercepted the edge of the chat tree row")
	}
}

func TestManageTagsButtonFitsInTheSidebar(t *testing.T) {
	a, tt, _ := testApp(t)
	a.entries = []workspace.Entry{{Path: a.file.Path, ID: a.file.Document.Meta.ID, Title: "Tagged conversation", Tags: []string{"buffet", "power"}}}
	for _, width := range []float32{240, 503, 640} {
		a.sidebarWidth = width
		tt.Frame()
		bounds, ok := tt.Find("Manage")
		if !ok || bounds.W == 0 || bounds.X+bounds.W > width-8 {
			t.Fatalf("Manage button is clipped in a %.0f px sidebar: %+v", width, bounds)
		}
		tt.ClickAt(bounds.X+bounds.W-2, bounds.Y+bounds.H/2)
		if !a.tagManager || !tt.HasText("Manage tags") {
			t.Fatalf("Could not open Manage tags in a %.0f px sidebar", width)
		}
		tt.Key(0, ui.KeyEscape)
	}
}

func TestSidebarBranchTreeRecoversCyclesAndCrossFolderReferences(t *testing.T) {
	root, child, cycleA, cycleB := "root", "child", "a", "b"
	entries := []*workspace.Entry{
		{ID: root, Folder: "Notes"},
		{ID: child, ParentID: &root, Folder: "Notes"},
		{ID: "elsewhere", ParentID: &root},
		{ID: cycleA, ParentID: &cycleB, Folder: "Notes"},
		{ID: cycleB, ParentID: &cycleA, Folder: "Notes"},
	}
	tree := makeSidebarTree(entries, []string{"Notes"}, false)
	if len(tree.chats["Notes"]) != 3 || len(tree.chats[""]) != 1 || len(tree.branches[root]) != 1 || tree.branches[root][0].ID != child {
		t.Fatalf("Unexpected tree: %+v", tree)
	}
}

func TestSidebarFolderDisclosureKeepsConversationSelected(t *testing.T) {
	a, tt, queue := testApp(t)
	if err := a.store.CreateFolder("Notes"); err != nil {
		t.Fatal(err)
	}
	child, err := a.store.Create("Nested conversation")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.Move(child, "Notes"); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	pump(t, tt, queue, func() bool { return !a.busy() })
	active := a.file.Document.Meta.ID
	if tt.HasText("Nested conversation") {
		t.Fatal("A collapsed folder showed its child")
	}
	if err := tt.Click("Expand Folder Notes"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Nested conversation") || active != a.file.Document.Meta.ID {
		t.Fatal("Expanding the folder changed the selected conversation or hid its child")
	}
	if err := tt.Click("Collapse Folder Notes"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Nested conversation") {
		t.Fatal("The folder did not collapse")
	}
}

func TestChatTreeMenuDismissesAndOpensRename(t *testing.T) {
	a, tt, queue := testApp(t)
	a.refresh()
	pump(t, tt, queue, func() bool { return !a.busy() })
	title := a.file.Document.Meta.Title
	if err := tt.RightClick(title); err != nil {
		t.Fatal(err)
	}
	if a.treeMenu == nil || !tt.HasText("Move to Folder") {
		t.Fatal("The chat menu did not open")
	}
	tt.Key(0, ui.KeyEscape)
	if a.treeMenu != nil {
		t.Fatal("Escape did not dismiss the chat menu")
	}
	if err := tt.RightClick(title); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if a.form == nil && !a.busy() {
		t.Fatal("The menu did not accept Enter on its first action")
	}
	if a.treeMenu != nil {
		t.Fatal("The menu stayed open after choosing Rename")
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.treeMenu != nil || a.form == nil || a.form.operation != "rename-chat" || a.form.value != title {
		t.Fatal("Rename did not open the dialog for the selected chat")
	}
	if !tt.HasText("Confirm") {
		t.Fatal("Rename dialog is missing the Confirm button")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if a.form != nil {
		t.Fatal("Cancel did not dismiss the rename dialog")
	}
}

func TestSidebarSearchRefreshesAfterEntryChanges(t *testing.T) {
	a, _, _ := testApp(t)
	a.query = "наЙти"
	entry := workspace.Entry{Path: "a.md", Title: "НАЙТИ"}
	a.setEntries([]workspace.Entry{entry})
	if !a.sidebarSearchMatches()[0] {
		t.Fatal("Missing initial match")
	}
	entry.Title = "Different title"
	a.updateChatEntry(a.store, entry)
	if a.sidebarSearchMatches()[0] {
		t.Fatal("Search retained a stale match after saving")
	}
	entry.Title = "Найти"
	a.setEntries([]workspace.Entry{entry})
	if !a.sidebarSearchMatches()[0] {
		t.Fatal("Search did not refresh after reloading the workspace")
	}
}

func TestSidebarSearchLoadsBodiesAndDropsObsoleteResults(t *testing.T) {
	a, tt, queue := testApp(t)
	file, err := a.store.Append(*a.file, conversation.NewMessage("user", "Body needle λ"))
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	a.setEntries([]workspace.Entry{file.ListingEntry()})
	a.query = "needle λ"
	if a.sidebarSearchMatches()[0] {
		t.Fatal("Body was eagerly indexed")
	}
	pump(t, tt, queue, func() bool { request := a.sidebarSearchCache.request; return request != nil && request.done })
	if !a.sidebarSearchMatches()[0] {
		t.Fatal("Missing lazy full-text result")
	}
	a.query = "obsolete"
	a.sidebarSearchMatches()
	previous := a.sidebarSearchCache.request
	a.query = "Body"
	a.sidebarSearchMatches()
	if a.sidebarSearchCache.request == previous {
		t.Fatal("Query reused the obsolete request")
	}
	pump(t, tt, queue, func() bool { return a.sidebarSearchCache.request.done })
	if !a.sidebarSearchMatches()[0] {
		t.Fatal("Obsolete search replaced current results")
	}
	a.query = ""
	a.sidebarSearchMatches()
	if a.sidebarSearchCache.request != nil {
		t.Fatal("Clearing search retained the request")
	}
}
