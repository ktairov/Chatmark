package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRustSettingsRoundTripPreservesSecretsAndUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	original := `{"language":"ru","workspace_root":"/notes","providers":[{"id":"p","name":"Custom","kind":"openai_compatible","base_url":"https://example.test/v1","api_key":"secret","models":["m"],"default_model":"m","headers":{"X-Custom":"private"},"context_windows":{"m":8192},"thinking_modes":["auto"],"model_names":{"m":"Friendly"},"future":{"enabled":true}}],"default_provider":"p","default_model":"m","brave_search_key":"another-secret","compact_prompt":"Keep me","keybindings":{"send":"Cmd+Enter"},"ui_font":"serif","future_top":{"nested":[1,2]}}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	s = s.Clone()
	s.ColorMode, s.NightTheme = "dark", "nord"
	if _, err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var before, after map[string]any
	_ = json.Unmarshal([]byte(original), &before)
	_ = json.Unmarshal(data, &after)
	for _, key := range []string{"brave_search_key", "compact_prompt", "keybindings", "ui_font", "future_top", "providers"} {
		old, _ := json.Marshal(before[key])
		next, _ := json.Marshal(after[key])
		if key == "providers" {
			// Preserve compatible provider settings after removing the obsolete preference.
			var oldProviders, newProviders []map[string]any
			_ = json.Unmarshal(old, &oldProviders)
			_ = json.Unmarshal(next, &newProviders)
			delete(oldProviders[0], "default_model")
			if _, exists := newProviders[0]["default_model"]; exists {
				t.Fatal("Obsolete provider-level model preference was exported")
			}
			for field, value := range oldProviders[0] {
				a, _ := json.Marshal(value)
				b, _ := json.Marshal(newProviders[0][field])
				if string(a) != string(b) {
					t.Fatalf("Provider field %s changed", field)
				}
			}
		} else if string(old) != string(next) {
			t.Fatalf("Settings field %s changed", key)
		}
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatal("Settings permissions expose keys")
	}
	info, _ = os.Stat(filepath.Dir(path))
	if info.Mode().Perm() != 0700 {
		t.Fatal("Config directory permissions changed")
	}
}

func TestCorruptionStaleWritesAndSymlinksAreNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s, _ := Load(path)
	s, err := Save(path, s)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(data, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(path, s); err == nil {
		t.Fatal("Overwrote external settings edit")
	}
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Accepted corrupt settings")
	}
	got, _ := os.ReadFile(path)
	if string(got) != "{broken" {
		t.Fatal("Corrupt settings were replaced")
	}
	link := filepath.Join(t.TempDir(), "settings.json")
	if err := os.Symlink(path, link); err != nil {
		t.Skip(err)
	}
	if _, err := Load(link); err == nil {
		t.Fatal("Read a symbolic link")
	}
	if _, err := Save(link, Defaults()); err == nil {
		t.Fatal("Replaced a symbolic link")
	}
}

func TestStateWriterFlushesLastSnapshotWithoutSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "native-state.json")
	w := NewStateWriter(path)
	results := []<-chan error{}
	for _, chat := range []string{"first", "last"} {
		results = append(results, w.Write(State{Workspace: "/notes", Workspaces: map[string]Navigation{"/notes": {ChatID: chat, Provider: "p", Model: "m"}}}))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for _, result := range results {
		if err := <-result; err != nil {
			t.Fatal(err)
		}
	}
	s, err := LoadState(path)
	if err != nil || s.Workspaces["/notes"].ChatID != "last" {
		t.Fatalf("Last snapshot not flushed: %+v %v", s, err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "api_key") || strings.Contains(string(data), "draft") {
		t.Fatal("Navigation contains sensitive state")
	}
	if err := <-w.Write(s); err == nil {
		t.Fatal("Accepted write after close")
	}
}

func TestSettingsExportOmitsCredentialsAndOpaqueFields(t *testing.T) {
	prefs := Defaults()
	prefs.BraveSearchKey = "secret-brave-key"
	prefs.Providers[0].APIKey = "secret-provider-key"
	prefs.Providers[0].Headers = map[string]string{"Authorization": "secret-header"}
	prefs.Providers[0].BaseURL = "https://user:secret-password@example.com/v1?token=secret-token"
	prefs.extra = map[string]json.RawMessage{"unknown": json.RawMessage(`"secret-unknown"`)}
	data, err := prefs.Export()
	if err != nil || strings.Contains(string(data), "secret-") {
		t.Fatalf("Expected credential-free export: %v", err)
	}
	var imported Settings
	if err := json.Unmarshal(data, &imported); err != nil || len(imported.Providers) != 1 ||
		imported.Providers[0].BaseURL != "https://example.com/v1" || prefs.Providers[0].APIKey == "" {
		t.Fatalf("Export lost the endpoint or changed the original: %v", err)
	}
}

func TestSettingsCanRemoveStoredBraveKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	prefs := Defaults()
	prefs.BraveSearchKey = "fixture-brave-key1234"
	if _, err := Save(path, prefs); err != nil {
		t.Fatal(err)
	}
	prefs, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	prefs.BraveSearchKey = ""
	if _, err := Save(path, prefs); err != nil {
		t.Fatal(err)
	}
	reopened, err := Load(path)
	if err != nil || reopened.BraveSearchKey != "" {
		t.Fatalf("Reload restored the removed key: %v", err)
	}
}

func TestProviderLegacyModelRemainsSelectable(t *testing.T) {
	var p Provider
	if err := json.Unmarshal([]byte(`{"models":[],"default_model":"legacy"}`), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Models) != 1 || p.Models[0] != "legacy" {
		t.Fatalf("Legacy model is unavailable: %v", p.Models)
	}
}

func TestConfigurableProviderEndpointsAreValidated(t *testing.T) {
	for _, kind := range []string{"anthropic", "gemini", "ollama", "openai", "openrouter", "openai_compatible"} {
		for _, base := range []string{"", "file:///tmp/provider", "https://user:secret@example.com", "https://example.com?token=secret", "https://example.com/#fragment"} {
			settings := Defaults()
			settings.Providers[0].Kind, settings.Providers[0].BaseURL = kind, base
			if err := settings.Validate(); err == nil {
				t.Fatalf("Accepted %s endpoint %q", kind, base)
			}
		}
	}
	for _, kind := range []string{"chatgpt", "antigravity"} {
		settings := Defaults()
		settings.Providers[0].Kind, settings.Providers[0].BaseURL = kind, ""
		if err := settings.Validate(); err != nil {
			t.Fatalf("Provider with a managed endpoint needs a user URL: %v", err)
		}
	}
}

func TestRememberWorkspacePreservesKnownLocations(t *testing.T) {
	settings := Defaults()
	settings.RememberWorkspace("/first")
	settings.RememberWorkspace("/second")
	settings.RememberWorkspace("/first")
	settings.RememberWorkspace("")
	if settings.WorkspaceRoot != "/first" || len(settings.WorkspaceRoots) != 2 {
		t.Fatalf("Workspace history diverged: %+v", settings)
	}
}

func TestClearedProviderOptionsStayClearedAfterSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	original := `{"providers":[{"id":"p","name":"Provider","kind":"openai","base_url":"https://example.test","models":["m"],"max_output_tokens":4096,"thinking_modes":["high"],"future_option":true}]}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Providers[0].MaxOutputTokens, s.Providers[0].ThinkingModes = 0, nil
	s = s.Clone()
	if _, err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if p := reloaded.Providers[0]; p.MaxOutputTokens != 0 || len(p.ThinkingModes) != 0 {
		t.Fatalf("Cleared provider options returned: %+v", p)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "max_output_tokens") || strings.Contains(string(data), "thinking_modes") || !strings.Contains(string(data), "future_option") {
		t.Fatalf("Unexpected saved provider fields: %s", data)
	}
}
