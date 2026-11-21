package desktop

import (
	"path/filepath"
	"slices"
	"testing"

	"chatmark/internal/settings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestSystemMenuMatchesChatmarkGroupsAndChangesWithState(t *testing.T) {
	a, tt, queue := testApp(t)
	a.preferences = settings.Defaults()
	a.workspaceOptions = []string{a.store.Root, "/other/workspace"}
	a.menu()
	menu := mygo.App.Menu()
	var labels []string
	for _, item := range menu.Items() {
		labels = append(labels, item.Label)
	}
	if !slices.Equal(labels, []string{"Chatmark", "File", "Edit", "Conversation", "Tasks", "View", "Window", "Help"}) {
		t.Fatalf("Unexpected menu groups: %v", labels)
	}
	if menu.ItemByID("chatmark.settings").Accelerator != "CmdOrCtrl+," ||
		menu.ItemByID("chatmark.task.run").IsEnabled() ||
		!menu.ItemByID("chatmark.conversation.rename").IsEnabled() {
		t.Fatal("Unexpected shortcut or available actions")
	}
	menu.ItemByID("chatmark.toggle-sidebar").Click(nil, nil)
	pump(t, tt, queue, func() bool { return a.sidebarHidden })
	a.menu()
	if mygo.App.Menu() != menu {
		t.Fatal("Sidebar visibility replaced the native menu")
	}
	if got := menu.ItemByID("chatmark.toggle-sidebar").Label; got != "Show Sidebar" {
		t.Fatalf("Sidebar label is %q", got)
	}
	menu.ItemByID("chatmark.help.shortcuts").Click(nil, nil)
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	a.menu()
	if a.settingsSection != "Keybindings" || menu.ItemByID("chatmark.conversation.rename").IsEnabled() {
		t.Fatal("Help did not open Keybindings or the dialog left navigation enabled")
	}
	a.workspaceOptions[1] = "/another/workspace"
	a.menu()
	if mygo.App.Menu() == menu || mygo.App.Menu().ItemByID("workspace:/another/workspace") == nil {
		t.Fatal("Changing recent workspaces did not update the menu structure")
	}
}

func TestRecordingShortcutUpdatesNativeMenuAfterSaving(t *testing.T) {
	a, tt, queue := testApp(t)
	a.configPath = filepath.Join(t.TempDir(), "settings.json")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Settings")
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	click("Keybindings")
	click("Search keybindings")
	tt.Type("Search conversations")
	click("Edit shortcut · Search conversations")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	if a.settingsDraft.Keybindings["chatmark.search"] != "CmdOrCtrl+Shift+K" {
		t.Fatalf("Shortcut was not recorded: %v", a.settingsDraft.Keybindings)
	}
	click("Save settings")
	pump(t, tt, queue, func() bool { return !a.busy })
	menu := mygo.NewMenu(a.menuItems())
	if item := menu.ItemByID("chatmark.search"); item.Accelerator != "CmdOrCtrl+Shift+K" {
		t.Fatalf("Saved shortcut did not reach menu: %q", item.Accelerator)
	}
}

func TestComposerShortcutsMatchRegistryAndHonorSavedOverrides(t *testing.T) {
	a, tt, queue := testApp(t)
	a.configPath = filepath.Join(t.TempDir(), "settings.json")
	a.sendAction = "send-only"
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Message")
	tt.Type("abc")
	tt.Key(0, ui.KeyLeft)
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	tt.Type("X")
	if a.draft != "ab\nXc" {
		t.Fatalf("Default newline did not preserve the caret: %q", a.draft)
	}
	tt.Key(0, ui.KeyEnter)
	pump(t, tt, queue, func() bool { return !a.busy })
	if len(a.file.Document.Messages) != 1 || a.file.Document.Messages[0].Content != "ab\nXc" {
		t.Fatal("Enter did not run the selected send action")
	}

	a.openSettingsSection("Keybindings")
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	click("Search keybindings")
	tt.Type("Send message")
	click("Edit shortcut · Send message")
	tt.Key(ui.Shift, ui.KeyEnter)
	if a.settingsDraft.Keybindings[composerSubmit] != "Shift+Enter" {
		t.Fatal("Could not record Shift Enter for Send message")
	}
	click("Search keybindings")
	tt.Command("selectAll")
	tt.Type("Insert new line")
	click("Edit shortcut · Insert new line")
	tt.Key(0, ui.KeyEnter)
	if a.settingsDraft.Keybindings[composerNewline] != "Enter" {
		t.Fatal("Could not record Enter for Insert new line")
	}
	click("Save settings")
	pump(t, tt, queue, func() bool { return !a.busy })
	click("Message")
	tt.Type("first")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Type("second")
	tt.Key(ui.Shift, ui.KeyEnter)
	pump(t, tt, queue, func() bool { return !a.busy })
	if len(a.file.Document.Messages) != 2 || a.file.Document.Messages[1].Content != "first\nsecond" {
		t.Fatalf("Saved shortcuts did not take effect: %v", a.file.Document.Messages)
	}
}
