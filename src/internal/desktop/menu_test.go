package desktop

import (
	"path/filepath"
	"runtime"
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
	want := []string{"File", "Edit", "Conversation", "Tasks", "View", "Window", "Help"}
	if runtime.GOOS == "darwin" {
		want = append([]string{"Chatmark"}, want...)
	}
	if !slices.Equal(labels, want) {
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

func TestSettingsMenuMatchesPlatform(t *testing.T) {
	for _, platform := range []string{"darwin", "linux", "windows"} {
		t.Run(platform, func(t *testing.T) {
			a, tt, queue := testApp(t)
			wantSettings, wantQuit := "Edit", "File"
			if platform == "darwin" {
				wantSettings, wantQuit = "Chatmark", "Chatmark"
			}
			var settingsItem *mygo.MenuItem
			var settingsCount, quitCount int
			for _, group := range a.menuItemsForPlatform(platform) {
				if platform != "darwin" && group.Role == mygo.RoleAppMenu {
					t.Fatal("A macOS application menu was installed on another platform")
				}
				for _, item := range group.Submenu {
					switch item.ID {
					case settingsShortcut:
						settingsCount++
						settingsItem = item
						if group.Label != wantSettings {
							t.Fatalf("Settings is in %q, want %q", group.Label, wantSettings)
						}
					case "chatmark.quit":
						quitCount++
						if group.Label != wantQuit {
							t.Fatalf("Quit is in %q, want %q", group.Label, wantQuit)
						}
					}
				}
			}
			if settingsCount != 1 || quitCount != 1 || settingsItem.Disabled || settingsItem.Accelerator != "CmdOrCtrl+," {
				t.Fatalf("Invalid settings or quit entries: %+v, count %d/%d", settingsItem, settingsCount, quitCount)
			}
			settingsItem.Click(settingsItem, nil)
			pump(t, tt, queue, func() bool { return a.settingsOpen })
			if a.settingsSection != "General" || mygo.NewMenu(a.menuItemsForPlatform(platform)).ItemByID(settingsShortcut).IsEnabled() {
				t.Fatal("Settings did not open General or remained enabled while the dialog was open")
			}
		})
	}
}

func TestSettingsShortcutOpensAndHonorsOverride(t *testing.T) {
	a, tt, queue := testApp(t)
	tt.Key(ui.Cmd, ui.KeyComma)
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	a.preferences.Keybindings = map[string]string{settingsShortcut: "CmdOrCtrl+Shift+Comma"}
	tt.Key(ui.Cmd, ui.KeyComma)
	if a.busy() || a.settingsOpen {
		t.Fatal("The default shortcut remained active after overriding it")
	}
	a.form = &organizationForm{}
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyComma)
	if a.busy() || a.settingsOpen {
		t.Fatal("The Settings shortcut opened over another dialog")
	}
	a.form = nil
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyComma)
	pump(t, tt, queue, func() bool { return a.settingsOpen })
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
	pump(t, tt, queue, func() bool { return !a.busy() })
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
	pump(t, tt, queue, func() bool { return !a.busy() })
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
	pump(t, tt, queue, func() bool { return !a.busy() })
	click("Message")
	tt.Type("first")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Type("second")
	tt.Key(ui.Shift, ui.KeyEnter)
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.file.Document.Messages) != 2 || a.file.Document.Messages[1].Content != "first\nsecond" {
		t.Fatalf("Saved shortcuts did not take effect: %v", a.file.Document.Messages)
	}
}

func TestUnchangedMenuDoesNotAllocateAndInvalidatesInputs(t *testing.T) {
	a, _, _ := testApp(t)
	a.menu()
	if allocations := testing.AllocsPerRun(100, func() { a.menu() }); allocations != 0 {
		t.Fatalf("Unchanged menu allocated %.0f times", allocations)
	}
	menu := mygo.App.Menu()
	a.preferences.Keybindings = map[string]string{"chatmark.search": "Cmd+J"}
	a.menu()
	if menu.ItemByID("chatmark.search").Accelerator != "Cmd+J" {
		t.Fatal("Shortcut change did not invalidate menu")
	}
	a.preferences.Keybindings["chatmark.search"] = "Cmd+L"
	a.menu()
	if menu.ItemByID("chatmark.search").Accelerator != "Cmd+L" {
		t.Fatal("In-place shortcut edit was missed")
	}
	a.file.Document.Meta.Pinned = true
	a.menu()
	if menu.ItemByID("chatmark.conversation.pin").Label != "Unpin Conversation" {
		t.Fatal("Metadata change was missed")
	}
	a.ioBusy = true
	a.menu()
	if menu.ItemByID("chatmark.search").IsEnabled() {
		t.Fatal("Busy state did not update menu")
	}
}
