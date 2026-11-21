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
	menu := mygo.NewMenu(a.menuItems())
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
	if got := mygo.NewMenu(a.menuItems()).ItemByID("chatmark.toggle-sidebar").Label; got != "Show Sidebar" {
		t.Fatalf("Sidebar label is %q", got)
	}
	menu.ItemByID("chatmark.help.shortcuts").Click(nil, nil)
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	if a.settingsSection != "Keybindings" || mygo.NewMenu(a.menuItems()).ItemByID("chatmark.conversation.rename").IsEnabled() {
		t.Fatal("Help did not open Keybindings or the dialog left navigation enabled")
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
