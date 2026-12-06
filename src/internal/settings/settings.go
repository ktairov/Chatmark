// Package settings preserves the original Rust settings schema and fields that
// the native client does not own. Native navigation is stored separately.
package settings

import (
	"chatmark/internal/fileops"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

type Provider struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Kind           string            `json:"kind"`
	BaseURL        string            `json:"base_url"`
	APIKey         string            `json:"api_key"`
	Models         []string          `json:"models"`
	ModelNames     map[string]string `json:"model_names"`
	Headers        map[string]string `json:"headers"`
	ThinkingModes  []string          `json:"thinking_modes,omitempty"`
	TimeoutSeconds uint64            `json:"timeout_seconds"`
	Local          bool              `json:"local"`
	extra          map[string]json.RawMessage

	MaxOutputTokens uint64 `json:"max_output_tokens,omitempty"`
}

type Settings struct {
	Keybindings     map[string]string `json:"keybindings"`
	Language        string            `json:"language"`
	WorkspaceRoot   string            `json:"workspace_root"`
	WorkspaceRoots  []string          `json:"workspace_roots"`
	DefaultProvider *string           `json:"default_provider"`
	DefaultModel    *string           `json:"default_model"`
	Providers       []Provider        `json:"providers"`
	UIFont          string            `json:"ui_font"`
	ReadingFont     string            `json:"reading_font"`
	SidebarFontSize int               `json:"sidebar_font_size"`
	ContentFontSize int               `json:"content_font_size"`
	ContentWidth    int               `json:"content_width"`
	ColorMode       string            `json:"color_mode"`
	DayTheme        string            `json:"day_theme"`
	NightTheme      string            `json:"night_theme"`
	BraveSearchKey  string            `json:"brave_search_key,omitempty"`
	extra           map[string]json.RawMessage
	revision        [32]byte
}

func defaults() Settings {
	return Settings{Language: "system", ColorMode: "system", UIFont: "system", ReadingFont: "system", SidebarFontSize: 13, ContentFontSize: 16, ContentWidth: 860, DayTheme: "ayu", NightTheme: "mariana", WorkspaceRoots: []string{}, Providers: []Provider{NewProvider()}}
}
func Defaults() Settings { return defaults() }
func NewProvider() Provider {
	return Provider{ID: "ollama", Name: "Ollama", Kind: "ollama", BaseURL: "http://localhost:11434", Models: []string{}, Headers: map[string]string{}, TimeoutSeconds: 120, Local: true}
}
func Value(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
func Ptr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func merge(extra map[string]json.RawMessage, value any) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	fields := map[string]json.RawMessage{}
	for key, value := range extra {
		fields[key] = value
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	return json.Marshal(fields)
}
func (p Provider) MarshalJSON() ([]byte, error) {
	type plain Provider
	if p.Models == nil {
		p.Models = []string{}
	}
	if p.Headers == nil {
		p.Headers = map[string]string{}
	}
	if p.ModelNames == nil {
		p.ModelNames = map[string]string{}
	}
	return merge(p.extra, plain(p))
}
func (p *Provider) UnmarshalJSON(data []byte) error {
	type plain Provider
	next := plain{TimeoutSeconds: 120}
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	*p = Provider(next)
	if err := json.Unmarshal(data, &p.extra); err != nil {
		return err
	}
	// Older settings could use a provider preference as the only model entry.
	if len(p.Models) == 0 {
		var legacy string
		if raw := p.extra["default_model"]; json.Unmarshal(raw, &legacy) == nil && legacy != "" {
			p.Models = []string{legacy}
		}
	}
	delete(p.extra, "default_model")
	// Typed optional fields own clearing as well as nonzero values.
	delete(p.extra, "max_output_tokens")
	delete(p.extra, "thinking_modes")
	return nil
}
func (s Settings) MarshalJSON() ([]byte, error) {
	type plain Settings
	if s.Keybindings == nil {
		s.Keybindings = map[string]string{}
	}
	if s.Providers == nil {
		s.Providers = []Provider{}
	}
	if s.WorkspaceRoots == nil {
		s.WorkspaceRoots = []string{}
	}
	return merge(s.extra, plain(s))
}
func (s *Settings) UnmarshalJSON(data []byte) error {
	type plain Settings
	next := plain(defaults())
	next.Providers = []Provider{}
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	*s = Settings(next)
	if err := json.Unmarshal(data, &s.extra); err != nil {
		return err
	}
	// The typed field owns this value, including when clearing it omits it.
	delete(s.extra, "brave_search_key")
	return nil
}
func (s Settings) Clone() Settings {
	data, _ := json.Marshal(s)
	var next Settings
	_ = json.Unmarshal(data, &next)
	next.revision = s.revision
	return next
}

func ConfigPath() (string, error) {
	if path := os.Getenv("CHATMARK_CONFIG_DIR"); path != "" {
		return filepath.Join(path, "settings.json"), nil
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "com.chatmark.desktop", "settings.json"), nil
}

func rejectLink(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return errors.New("Settings files cannot be symbolic links")
	}
	if !info.Mode().IsRegular() {
		return errors.New("Expected a regular settings file")
	}
	return nil
}
func Load(path string) (Settings, error) {
	s := defaults()
	if err := rejectLink(path); err != nil {
		return s, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, errors.New("Settings JSON is invalid; the file has not been changed")
	}
	s.revision = sha256.Sum256(data)
	return s, nil
}

var writeMu sync.Mutex

func Save(path string, s Settings) (Settings, error) {
	writeMu.Lock()
	defer writeMu.Unlock()
	if err := s.Validate(); err != nil {
		return s, err
	}
	if err := rejectLink(path); err != nil {
		return s, err
	}
	current, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return s, err
	}
	var revision [32]byte
	if err == nil {
		revision = sha256.Sum256(current)
	}
	if revision != s.revision {
		return s, errors.New("Settings changed on disk. Reopen Settings before saving")
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return s, err
	}
	data = append(data, '\n')
	if err := AtomicWrite(path, data); err != nil {
		return s, err
	}
	s.revision = sha256.Sum256(data)
	return s, nil
}

var ThemeIDs = []string{"solarized", "gruvbox", "catppuccin", "ayu", "nord", "mariana"}

// RememberWorkspace updates the legacy settings fields together. Native state
// separately records navigation; desktop workspace options are a derived cache.
func (s *Settings) RememberWorkspace(root string) {
	if root == "" {
		return
	}
	s.WorkspaceRoot = root
	if !slices.Contains(s.WorkspaceRoots, root) {
		s.WorkspaceRoots = append(s.WorkspaceRoots, root)
	}
}

func (s Settings) Validate() error {
	if !slices.Contains([]string{"system", "en", "ru"}, s.Language) {
		return errors.New("Unsupported interface language")
	}
	if !slices.Contains([]string{"system", "light", "dark"}, s.ColorMode) {
		return errors.New("Unsupported appearance")
	}
	if !slices.Contains(ThemeIDs, s.DayTheme) || !slices.Contains(ThemeIDs, s.NightTheme) {
		return errors.New("Unknown theme")
	}
	ids := map[string]bool{}
	for _, p := range s.Providers {
		if p.ID == "" || ids[p.ID] || strings.TrimSpace(p.Name) == "" {
			return errors.New("Providers need unique IDs and nonempty names")
		}
		ids[p.ID] = true
		if slices.Contains([]string{"ollama", "openai", "openrouter", "openai_compatible", "anthropic", "gemini"}, p.Kind) {
			u, err := url.Parse(p.BaseURL)
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return errors.New("Provider base URL must be an HTTP(S) endpoint without credentials, query or fragment")
			}
		}
	}
	if value := Value(s.DefaultProvider); value != "" && !ids[value] {
		return errors.New("Default provider is missing")
	}
	return nil
}

func AtomicWrite(path string, data []byte) error {
	if err := rejectLink(path); err != nil {
		return err
	}
	directory := filepath.Dir(path)
	if err := fileops.MkdirAll(directory, 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(directory); err != nil {
		return err
	} else if info.Mode()&os.ModeSymlink != 0 {
		return errors.New("Settings directory cannot be a symbolic link")
	}
	before, err := os.Lstat(directory)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	after, err := root.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		return errors.New("Settings directory changed on disk")
	}
	if runtime.GOOS != "windows" {
		dir, err := root.Open(".")
		if err != nil {
			return err
		}
		err = dir.Chmod(0700)
		dir.Close()
		if err != nil {
			return err
		}
	}
	if err := rejectLink(path); err != nil {
		return err
	}
	return fileops.Write(root, filepath.Base(path), data, 0600, false)
}

// Export copies portable settings without stored credentials or opaque fields.
func (s Settings) Export() ([]byte, error) {
	s.extra = nil
	s.BraveSearchKey = ""
	s.Providers = slices.Clone(s.Providers)
	for i := range s.Providers {
		p := &s.Providers[i]
		p.APIKey, p.Headers, p.extra = "", nil, nil
		if endpoint, err := url.Parse(p.BaseURL); err == nil && endpoint.Host != "" {
			endpoint.User, endpoint.RawQuery, endpoint.Fragment, endpoint.RawFragment = nil, "", "", ""
			p.BaseURL = endpoint.String()
		} else {
			p.BaseURL = ""
		}
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
