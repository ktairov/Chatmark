package desktop

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestSettingsControlsSaveLanguageAndCancelKeyChange(t *testing.T) {
	a, tt, queue := testApp(t)
	a.configPath = filepath.Join(t.TempDir(), "settings.json")
	prefs := settings.Defaults()
	prefs.Providers[0].APIKey = "original-secret"
	if _, err := settings.Save(a.configPath, prefs); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if !a.settingsOpen {
		t.Fatal("Settings did not open")
	}
	if err := tt.Click("Language"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Interface language"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Русский"); err != nil {
		t.Fatal(err)
	}
	if a.settingsDraft.Language != "ru" {
		t.Fatal("Language selector did not change")
	}
	a.settingsDraft.ColorMode = "dark"
	a.settingsDraft.NightTheme = "nord"
	if err := tt.Click("Сохранить настройки"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.settingsOpen {
		t.Fatal(a.settingsError)
	}
	saved, err := settings.Load(a.configPath)
	if err != nil || saved.Language != "ru" || saved.ColorMode != "dark" || saved.NightTheme != "nord" {
		t.Fatalf("Preferences not saved: %+v %v", saved, err)
	}
	if !tt.HasText("Настройки") {
		t.Fatal("Russian interface did not activate")
	}
	before, _ := os.ReadFile(a.configPath)
	if err := tt.Click("Настройки"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	a.settingsDraft.Providers[0].APIKey = "do-not-save"
	if err := tt.Click("Отмена"); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(a.configPath)
	if string(before) != string(after) {
		t.Fatal("Cancel wrote provider credentials")
	}
}

func TestAntigravityProviderIsConfigurableAndLimitedToInteractiveChat(t *testing.T) {
	a, tt, queue := testApp(t)
	a.configPath = filepath.Join(t.TempDir(), "settings.json")
	prefs := settings.Defaults()
	prefs.Language = "en"
	if _, err := settings.Save(a.configPath, prefs); err != nil {
		t.Fatal(err)
	}
	a.openSettingsSection("Providers")
	pump(t, tt, queue, func() bool { return !a.busy() })
	for _, label := range []string{"Add provider", "Provider type"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	visible, ok := tt.Find("ChatGPT Plan")
	if !ok {
		t.Fatal("Missing provider type menu")
	}
	tt.Scroll(visible.X+visible.W/2, visible.Y+visible.H/2, 0, 64)
	if err := tt.Click("Google Antigravity (ACP)"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Check Antigravity connection"); !ok {
		t.Fatal("Missing Antigravity connection check")
	}
	for _, label := range []string{"Base URL", "API key"} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("Unexpected HTTP credential control: %s", label)
		}
	}
	for _, label := range []string{"Done", "Save settings"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	prefs, err := settings.Load(a.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(prefs.Providers) != 2 {
		t.Fatalf("Unexpected provider count: %d", len(prefs.Providers))
	}
	p := prefs.Providers[1]
	if p.Kind != provider.AntigravityKind || !slices.Equal(p.Models, []string{provider.AntigravityModel}) {
		t.Fatalf("Wrong Antigravity configuration: %+v", p)
	}
	if _, allowed := a.taskModel(modelChoice{p.ID, provider.AntigravityModel}); allowed {
		t.Fatal("An interactive Antigravity session could be scheduled")
	}
	groups := a.modelGroups()
	if len(groups) != 1 || groups[0].id != p.ID || len(groups[0].models) != 1 || groups[0].models[0].ID != provider.AntigravityModel {
		t.Fatalf("Antigravity was not available in the chat model picker: %+v", groups)
	}
}

func TestBraveSearchSettingsReplaceAndRemoveKey(t *testing.T) {
	a, tt, queue := testApp(t)
	a.configPath = filepath.Join(t.TempDir(), "settings.json")
	prefs := settings.Defaults()
	prefs.Language = "en"
	prefs.BraveSearchKey = "fixture-brave-key1234"
	if _, err := settings.Save(a.configPath, prefs); err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	reopen := func() {
		t.Helper()
		a.openSettingsSection("Tools")
		pump(t, tt, queue, func() bool { return !a.busy() })
	}
	checkStored := func(want string) {
		t.Helper()
		stored, err := settings.Load(a.configPath)
		if err != nil || stored.BraveSearchKey != want {
			t.Fatalf("Unexpected Brave Search key on disk: %v", err)
		}
	}

	reopen()
	if !tt.HasText("••••1234") || !tt.HasText("Replace API key") || tt.HasText(prefs.BraveSearchKey) {
		t.Fatal("The saved key should appear only as a masked hint")
	}
	click("Close")
	if a.settingsOpen || a.settingsDraft != nil {
		t.Fatal("Closing Tools did not dismiss Settings")
	}
	reopen()
	click("Remove key")
	if !tt.HasText("Removal pending") || !tt.HasText("The saved key will be removed when you save settings.") {
		t.Fatal("Remove key did not show the pending removal")
	}
	checkStored(prefs.BraveSearchKey)
	click("Undo removal")
	if a.settingsBraveRemove || !tt.HasText("Key saved") {
		t.Fatal("Undo removal did not restore the saved-key state")
	}
	click("Remove key")
	label, ok := tt.Find("Replace API key")
	if !ok {
		t.Fatal("The replacement field is missing")
	}
	tt.ClickAt(label.X+28, label.Y+label.H+18)
	tt.Type("fixture-replacement5678")
	if a.settingsBraveRemove || !tt.HasText("New key pending") || !tt.HasText("The new key will be stored when you save settings.") {
		t.Fatal("Typing a replacement did not cancel the pending removal")
	}
	checkStored(prefs.BraveSearchKey)
	click("Save settings")
	pump(t, tt, queue, func() bool { return !a.busy() })
	checkStored("fixture-replacement5678")
	reopen()
	if !tt.HasText("••••5678") {
		t.Fatal("The saved replacement did not update the masked hint")
	}
	click("Remove key")
	click("Cancel")
	checkStored("fixture-replacement5678")
	reopen()
	click("Remove key")
	if !a.settingsBraveRemove {
		t.Fatal("The reopened dialog did not stage removal")
	}
	click("Save settings")
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.settingsOpen {
		t.Fatalf("Saving the key removal did not close settings: %s", a.settingsError)
	}
	checkStored("")
	reopen()
	if !tt.HasText("No key saved") || tt.HasText("Remove key") || tt.HasText("Replace API key") {
		t.Fatal("The empty state should show the initial API key field")
	}
}

func TestRestartRestoresMovedChatAndModelWithoutDrafts(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CHATMARK_CONFIG_DIR", configDir)
	for _, name := range []string{"CHATMARK_BASE_URL", "CHATMARK_MODEL", "CHATMARK_API_KEY"} {
		t.Setenv(name, "")
	}
	s, _ := workspace.Open(t.TempDir())
	f, err := s.Create("Restore λ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(s.Root, f.Path), filepath.Join(s.Root, "moved.md")); err != nil {
		t.Fatal(err)
	}
	prefs := settings.Defaults()
	prefs.DefaultProvider, prefs.DefaultModel = settings.Ptr("ollama"), settings.Ptr("default-model")
	prefs.Providers[0].APIKey = "never-in-navigation"
	if _, err := settings.Save(filepath.Join(configDir, "settings.json"), prefs); err != nil {
		t.Fatal(err)
	}
	w := settings.NewStateWriter(filepath.Join(configDir, "native-state.json"))
	result := w.Write(settings.State{Workspace: s.Root, Workspaces: map[string]settings.Navigation{s.Root: {ChatID: f.Document.Meta.ID, ChatPath: f.Path, Provider: "ollama", Model: "selected-model"}}})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	a, err := loadApp("")
	if err != nil || a.file == nil || a.file.Path != "moved.md" || a.config.Model != "selected-model" || a.draft != "" {
		t.Fatalf("Restore failed: %+v %v", a, err)
	}
	data, _ := os.ReadFile(filepath.Join(configDir, "native-state.json"))
	if strings.Contains(string(data), "never-in-navigation") {
		t.Fatal("Session exposed API key")
	}
	otherRoot := t.TempDir()
	other, err := loadApp(otherRoot)
	if err != nil || other.store.Root == s.Root || other.file != nil {
		t.Fatal("Explicit workspace did not override restoration")
	}
}

func TestNewConversationUsesSavedDefaultAndModelMetadata(t *testing.T) {
	a, tt, queue := testApp(t)
	a.preferences = settings.Defaults()
	a.preferences.DefaultProvider, a.preferences.DefaultModel = settings.Ptr("ollama"), settings.Ptr("default-model")
	if err := a.store.CreateFolder("Research"); err != nil {
		t.Fatal(err)
	}
	a.activeFolder = "Research"
	a.create()
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.config.Model != "default-model" || settings.Value(a.file.Document.Meta.DefaultModel) != "default-model" || settings.Value(a.file.Document.Meta.DefaultProvider) != "ollama" {
		t.Fatal("New chat ignored saved defaults")
	}
	draft := *a.file
	if !draft.IsDraft() {
		t.Fatal("New conversation was published before the first message")
	}
	entries, err := a.store.ListAll()
	if err != nil || len(entries) != 1 {
		t.Fatalf("Draft appeared in workspace index: %+v, %v", entries, err)
	}
	if _, err := a.store.Read(draft.Path); !os.IsNotExist(err) {
		t.Fatalf("Draft has an on-disk file: %v", err)
	}
	a.entries = entries
	a.draft = "First message in the new chat"
	a.generate("send-only", "")
	pump(t, tt, queue, func() bool { return !a.busy() })
	saved, err := a.store.Read(a.file.Path)
	if err != nil {
		t.Fatal(err)
	}
	if a.file.IsDraft() || saved.Document.Meta.ID != draft.Document.Meta.ID ||
		saved.Document.Meta.Folder != "Research" || saved.Document.Meta.Title != "First message in the new chat" ||
		!strings.HasPrefix(filepath.Base(saved.Path), "first_messag-or") || saved.Path == draft.Path ||
		len(saved.Document.Messages) != 1 || len(a.entries) != 2 {
		t.Fatalf("First send did not publish the draft: %+v", saved.Document.Meta)
	}
	data, _ := json.Marshal(a.preferences)
	if !strings.Contains(string(data), `"default_model":"default-model"`) {
		t.Fatal("Defaults are not in original settings schema")
	}
}

func TestComposerShortcutAndEditEscape(t *testing.T) {
	a, tt, queue := testApp(t)
	m := conversation.NewMessage("user", "Original")
	f, _ := a.store.Append(*a.file, m)
	a.file = &f
	tt.Frame()
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Edit message"); err != nil {
		t.Fatal(err)
	}
	tt.Command("selectAll")
	tt.Type("Saved with shortcut")
	tt.Key(ui.Cmd, ui.KeyEnter)
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.editingID != "" || a.file.Document.Messages[0].Content != "Saved with shortcut" {
		t.Fatal("Edit shortcut failed")
	}
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	a.editDraft = "Discard me"
	tt.Key(0, ui.KeyEscape)
	if a.editingID != "" || a.file.Document.Messages[0].Content != "Saved with shortcut" {
		t.Fatal("Escape persisted cancelled edit")
	}
}

func TestAppearanceKeepsFollowingSystemChanges(t *testing.T) {
	a, tt, _ := testApp(t)
	a.preferences = settings.Defaults()
	a.preferences.DayTheme, a.preferences.NightTheme = "solarized", "nord"
	check := func(expected string) {
		t.Helper()
		tt.Frame()
		want := ui.Hex(expected)
		r, g, b, _ := tt.Image().At(1119-workspaceInset-16, 799-workspaceInset-16).RGBA()
		if uint8(r>>8) != want.R || uint8(g>>8) != want.G || uint8(b>>8) != want.B {
			t.Fatalf("Theme background = #%02x%02x%02x, want %s", r>>8, g>>8, b>>8, expected)
		}
	}
	tt.SetDark(false)
	check("#fdf6e3")
	tt.SetDark(true)
	check("#2e3440")
	a.preferences.ColorMode = "light"
	check("#fdf6e3")
	a.preferences.ColorMode = "system"
	check("#2e3440")
	tt.SetDark(false)
	check("#fdf6e3")
}

func TestLegacyTypographyAndCodePaletteApplyToChat(t *testing.T) {
	a, tt, _ := testApp(t)
	a.preferences.ColorMode, a.preferences.NightTheme = "dark", "nord"
	a.preferences.ReadingFont = "serif"
	a.preferences.ContentFontSize, a.preferences.ContentWidth = 23, 680
	tt.Frame()
	theme := a.markdownOptions.Theme
	if theme.Font != "Charter, Iowan Old Style, Georgia, serif" || theme.FontSize != 23 || a.readingWidth() != 680 {
		t.Fatalf("Unexpected reading layout: %+v, width %v", theme, a.readingWidth())
	}
	if a.palette["syntax-keyword"] != "#81a1c1" || theme.CodeColors == nil {
		t.Fatal("The selected theme did not reach the code renderer")
	}
	tt.Frame()
	if a.markdownOptions.Theme.CodeColors != theme.CodeColors {
		t.Fatal("An unchanged theme replaced the token styles during redraw")
	}
}

func TestSettingsOverlayDismissesWithoutChangingTheConversation(t *testing.T) {
	a, tt, queue := testApp(t)
	a.draft = "Unsent text"
	conversationID := a.file.Document.Meta.ID
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if err := tt.Click("Appearance"); err != nil {
		t.Fatal(err)
	}
	if a.settingsSection != "Appearance" {
		t.Fatal("Settings section did not open")
	}
	if err := tt.Click("Reading text size"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	if a.settingsDraft.ContentFontSize != 26 {
		t.Fatal("Keyboard selection did not reach the last font size")
	}
	tt.Key(0, ui.KeyEscape)
	if a.settingsOpen || a.settingsDraft != nil || a.file.Document.Meta.ID != conversationID || a.draft != "Unsent text" {
		t.Fatal("Dismissing the overlay changed the active conversation or its draft")
	}
}

func TestSettingsDropdownKeyboardAndEscape(t *testing.T) {
	a, tt, queue := testApp(t)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Settings")
	pump(t, tt, queue, func() bool { return !a.busy() })
	click("Language")
	click("Interface language")
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	if a.settingsDraft.Language != "ru" {
		t.Fatal("Keyboard selection did not update the language")
	}
	click("Язык интерфейса")
	tt.Key(0, ui.KeyEscape)
	if !a.settingsOpen || tt.HasText("English") {
		t.Fatal("Escape should close only the dropdown")
	}
	tt.Key(0, ui.KeyEscape)
	if a.settingsOpen {
		t.Fatal("Escape did not dismiss settings")
	}
}

func TestComposerModelMenuOffersOnlyModels(t *testing.T) {
	a, tt, _ := testApp(t)
	a.preferences = settings.Defaults()
	a.preferences.Providers = append(a.preferences.Providers, settings.Provider{
		ID: "review", Name: "Review provider", Kind: "openai", Models: []string{"review-model"},
	})
	a.selectProvider(a.preferences.Providers[0].ID)
	tt.Frame()
	for _, label := range []string{"Model", "review-model"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if a.config.ID != "review" || a.config.Model != "review-model" {
		t.Fatal("Selecting a grouped model did not update the provider and model")
	}
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	if _, found := tt.Find("Connection settings"); found {
		t.Fatal("The model menu shows a connection settings action")
	}
	tt.Key(0, ui.KeyEscape)
	a.preferences.Providers = nil
	tt.Frame()
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("No models configured. Add one in Providers.") {
		t.Fatal("The empty model menu is missing its guidance")
	}
	if _, found := tt.Find("Connection settings"); found {
		t.Fatal("The empty model menu shows a connection settings action")
	}
}

func TestChatGPTPlanCatalogOrderAndSavedSelection(t *testing.T) {
	a, tt, queue := testApp(t)
	a.configPath = filepath.Join(t.TempDir(), "settings.json")
	prefs := settings.Defaults()
	prefs.Providers = []settings.Provider{{
		ID: "plan", Name: "ChatGPT Plan", Kind: "chatgpt", BaseURL: "https://api.openai.com/v1",
		Models: []string{"saved-model"}, ModelNames: map[string]string{"saved-model": "Saved model"},
	}}
	var err error
	a.preferences, err = settings.Save(a.configPath, prefs)
	if err != nil {
		t.Fatal(err)
	}
	a.selectProvider("plan")
	a.catalogs = map[string][]provider.Model{"plan": {
		{ID: "z-model", Name: "Model Z"}, {ID: "a-model", Name: "Model A"},
	}}
	groups := a.modelGroups()
	if len(groups) != 1 || !slices.Equal(groups[0].models, []provider.Model{{ID: "saved-model", Name: "Saved model"}}) {
		t.Fatalf("Unselected catalog models appeared in the composer: %v", groups)
	}
	a.openSettingsSection("Providers")
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	z, hasZ := tt.Find("Model Z")
	first, hasA := tt.Find("Model A")
	saved, hasSaved := tt.Find("Saved model")
	if !hasZ || !hasA || !hasSaved || z.Y >= first.Y || first.Y >= saved.Y {
		t.Fatalf("Provider settings did not preserve catalog order: Z=%+v A=%+v saved=%+v", z, first, saved)
	}
	if err := tt.Click("Model A"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Save settings"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	groups = a.modelGroups()
	want := []provider.Model{{ID: "saved-model", Name: "Saved model"}, {ID: "a-model", Name: "Model A"}}
	if len(groups) != 1 || !slices.Equal(groups[0].models, want) {
		t.Fatalf("Friendly names or enabled models were lost after saving: %v", groups)
	}
}

func TestOpenRouterCatalogNamesSurviveSavingSettings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/models" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"vendor/example","name":"Vendor: Example"}]}`)
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.configPath = filepath.Join(t.TempDir(), "settings.json")
	prefs := settings.Defaults()
	prefs.Providers = []settings.Provider{{
		ID: "router", Name: "OpenRouter", Kind: "openrouter", BaseURL: server.URL + "/api/v1",
		Models: []string{"vendor/example"},
	}}
	prefs.DefaultProvider, prefs.DefaultModel = settings.Ptr("router"), settings.Ptr("vendor/example")
	var err error
	a.preferences, err = settings.Save(a.configPath, prefs)
	if err != nil {
		t.Fatal(err)
	}
	a.selectProvider("router")
	a.config.Model = "vendor/example"
	a.openSettingsSection("Providers")
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	if err := tt.Click("Refresh model catalog"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.catalogBusy })
	if !tt.HasText("Vendor: Example") || !tt.HasText("OpenRouter · Vendor: Example") {
		t.Fatal("The provider catalog did not show the display name")
	}
	if err := tt.Click("Save settings"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	saved, err := settings.Load(a.configPath)
	if err != nil || saved.Providers[0].ModelNames["vendor/example"] != "Vendor: Example" {
		t.Fatalf("Missing saved model name: %v", err)
	}
	if a.config.Model != "vendor/example" || !tt.HasText("OpenRouter · Vendor: Example") {
		t.Fatalf("The selected model lost its name or ID: %v", tt.Texts())
	}
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	if _, found := tt.Find("Vendor: Example"); !found {
		t.Fatal("The composer menu did not show the stored display name")
	}
}

func TestModelMenuSetsDefaultWithoutChangingActiveModel(t *testing.T) {
	a, tt, queue := testApp(t)
	a.configPath = filepath.Join(t.TempDir(), "settings.json")
	prefs := settings.Defaults()
	prefs.Providers[0].Models = []string{"active-model", "next-model"}
	for i := range 40 {
		prefs.Providers[0].Models = append(prefs.Providers[0].Models, fmt.Sprintf("other-model-%02d", i))
	}
	var err error
	a.preferences, err = settings.Save(a.configPath, prefs)
	if err != nil {
		t.Fatal(err)
	}
	a.selectProvider("ollama")
	a.config.Model = "active-model"
	tt.Frame()
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	star, ok := tt.Find("Make default for new conversations · next-model")
	if !ok {
		t.Fatal("Default model button was not visible")
	}
	menu, ok := tt.Find("Available provider models")
	if gap := menu.X + menu.W - star.X - star.W; !ok || gap > 15 {
		t.Fatalf("The scrollable menu leaves too much space after the default model button: %v", gap)
	}
	// Hover before clicking so the model list's scrollbar is visible and can take pointer input.
	x, y := star.X+star.W-2, star.Y+star.H/2
	tt.Move(x, y)
	tt.ClickAt(x, y)
	pump(t, tt, queue, func() bool { return !a.busy() })
	saved, err := settings.Load(a.configPath)
	if err != nil || settings.Value(saved.DefaultModel) != "next-model" || a.config.Model != "active-model" {
		t.Fatalf("Default model was not saved independently of the active model: %v", err)
	}
}

func TestProviderBrowserAddsManualModelAndKeepsSettingsOpen(t *testing.T) {
	a, tt, queue := testApp(t)
	a.preferences = settings.Defaults()
	a.configPath = filepath.Join(t.TempDir(), "settings.json")
	if _, err := settings.Save(a.configPath, a.preferences); err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Settings")
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	click("Providers")
	catalog, ok := tt.Find("Model catalog")
	tt.SetSize(1120, 670)
	shortCatalog, shortOK := tt.Find("Model catalog")
	if !ok || !shortOK || catalog.H-shortCatalog.H < 120 || shortCatalog.H <= 0 {
		t.Fatalf("Catalog did not resize with the dialog: tall %+v, short %+v", catalog, shortCatalog)
	}
	tt.SetSize(750, 800)
	narrowCatalog, narrowOK := tt.Find("Model catalog")
	manual, manualOK := tt.Find("Model ID")
	footer, footerOK := tt.Find("Save settings")
	if !narrowOK || !manualOK || !footerOK || narrowCatalog.H <= 0 || manual.Y+manual.H >= footer.Y {
		t.Fatalf("Provider controls did not fit in the narrow dialog: catalog %+v, input %+v, footer %+v", narrowCatalog, manual, footer)
	}
	tt.SetSize(1120, 800)
	click("Configure")
	if !a.providerEditorOpen {
		t.Fatal("Provider editor did not open")
	}
	tt.Key(0, ui.KeyEscape)
	if !a.settingsOpen || a.providerEditorOpen {
		t.Fatal("Escape should close only the provider editor")
	}
	click("Model ID")
	tt.Type("new-local-model")
	click("Add")
	click("Save settings")
	pump(t, tt, queue, func() bool { return !a.busy() })
	saved, err := settings.Load(a.configPath)
	if err != nil || a.settingsOpen || len(saved.Providers[0].Models) != 1 || saved.Providers[0].Models[0] != "new-local-model" {
		t.Fatalf("Manual model did not persist: %+v %v", saved.Providers, err)
	}
}

func TestSaveSettingsFailureHasCorrectDiagnosticOperation(t *testing.T) {
	a, tt, queue := testApp(t)
	a.configPath = filepath.Join(t.TempDir(), "settings.json")
	prefs, err := settings.Save(a.configPath, settings.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	a.settingsDraft = &prefs
	a.settingsHeaders = "{}"
	data, err := os.ReadFile(a.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.configPath, append(data, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	a.saveSettings()
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.settingsError == "" {
		t.Fatal("Missing settings error")
	}
	if err := tt.Click("Details"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Operation: Saving settings") {
		t.Fatal("Incorrect settings save operation")
	}
}
