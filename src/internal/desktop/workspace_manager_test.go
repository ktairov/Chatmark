package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"chatmark/internal/settings"
	"chatmark/internal/workspace"
)

func TestWorkspaceManagerCreatesAndForgetsFolders(t *testing.T) {
	a, tt, queue := testApp(t)
	current := a.store.Root
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other, err := workspace.CreateRoot(parent, "Personal")
	if err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(parent, "External drive")
	kept := filepath.Join(other, "keep.txt")
	if err := os.WriteFile(kept, []byte("Keep my files"), 0600); err != nil {
		t.Fatal(err)
	}
	a.workspaceOptions = []string{current, other, missing}
	a.configPath = filepath.Join(parent, "config", "settings.json")
	prefs := settings.Defaults()
	prefs.WorkspaceRoot, prefs.WorkspaceRoots = current, slices.Clone(a.workspaceOptions)
	if a.preferences, err = settings.Save(a.configPath, prefs); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(filepath.Dir(a.configPath), "native-state.json")
	a.state.Workspace = current
	a.state.Workspaces = map[string]settings.Navigation{current: {}, other: {}, missing: {}}
	a.stateWriter = settings.NewStateWriter(statePath)
	t.Cleanup(func() { _ = a.stateWriter.Close() })
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	settle := func() {
		t.Helper()
		pump(t, tt, queue, func() bool { return !a.busy() })
	}
	focusField := func(label string) {
		t.Helper()
		bounds, ok := tt.Find(label)
		if !ok {
			t.Fatalf("Missing field %q", label)
		}
		tt.ClickAt(bounds.X+15, bounds.Y+bounds.H+24)
	}
	open := func() {
		t.Helper()
		click("Manage workspaces")
		pump(t, tt, queue, func() bool { return a.workspaceManager != nil && a.workspaceManager.availability != nil })
	}

	open()
	if !tt.HasText("· Unavailable") || !tt.HasText(filepath.Base(current)+" · Current") || tt.HasText("Refresh") {
		t.Fatalf("Unexpected manager layout: %v", tt.Texts())
	}
	click("Remove · " + filepath.Base(current))
	click("Open · External drive")
	if a.busy() || a.store.Root != current || len(a.workspaceRoots()) != 3 {
		t.Fatal("The manager allowed removing the current workspace or opening an unavailable one")
	}
	click("Open · Personal")
	settle()
	if a.workspaceManager != nil || a.store.Root != other {
		t.Fatal("Opening a workspace did not switch to it and dismiss the manager")
	}
	open()
	click("Open · " + filepath.Base(current))
	settle()
	open()
	click("Remove · Personal")
	settle()
	if slices.Contains(a.workspaceRoots(), other) || a.workspaceManager == nil || a.store.Root != current {
		t.Fatal("Forgetting a workspace did not update the list in place")
	}
	if data, err := os.ReadFile(kept); err != nil || string(data) != "Keep my files" {
		t.Fatalf("Forgetting a workspace changed its files: %q, %v", data, err)
	}
	click("Remove · External drive")
	settle()
	click("Create Workspace…")
	focusField("Location")
	tt.Type(parent)
	focusField("Workspace name")
	tt.Type("..")
	click("Create Workspace")
	settle()
	if a.workspaceManager == nil || !a.workspaceManager.creating || a.store.Root != current ||
		a.status != "Enter a folder name without path separators." {
		t.Fatal("An invalid name should leave the creation form open")
	}
	focusField("Workspace name")
	tt.Command("selectAll")
	tt.Type("Research")
	click("Back")
	click("Create Workspace…")
	create, found := tt.Find("Create Workspace")
	click("Create Workspace")
	if pending, ok := tt.Find("Create Workspace"); !found || !a.busy() || !ok || pending != create {
		t.Fatal("The workspace confirmation changed while creating the workspace")
	}
	settle()
	created := filepath.Join(parent, "Research")
	if a.workspaceManager != nil || a.store.Root != created || !slices.Contains(a.workspaceRoots(), current) {
		t.Fatalf("The new workspace was not selected: %v; form: %+v; status: %s", a.workspaceRoots(), a.workspaceManager, a.status)
	}
	for _, dir := range []string{"archive", "assets"} {
		if info, err := os.Stat(filepath.Join(created, ".chatmark", dir)); err != nil || !info.IsDir() {
			t.Fatalf("Missing workspace directory %q: %v", dir, err)
		}
	}
	if err := a.stateWriter.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHATMARK_CONFIG_DIR", filepath.Dir(a.configPath))
	reopened, err := loadApp("")
	if err != nil {
		t.Fatal(err)
	}
	if reopened.store == nil || reopened.store.Root != created || len(reopened.workspaceRoots()) != 2 ||
		slices.Contains(reopened.workspaceRoots(), other) || slices.Contains(reopened.workspaceRoots(), missing) {
		t.Fatalf("The updated workspace list did not survive restart: %v", reopened.workspaceRoots())
	}
}
