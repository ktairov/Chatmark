package provider

import (
	"maps"
	"net/url"
	"slices"
	"strings"

	"chatmark/internal/settings"
)

// ConfigFromProvider returns an independent snapshot for an interactive or
// scheduled request. Callers may safely specialize it without changing settings.
func ConfigFromProvider(p settings.Provider) Config {
	var modes []string
	if p.Kind != "chatgpt" {
		modes = slices.Clone(p.ThinkingModes)
	}
	return Config{ID: p.ID, Kind: p.Kind, BaseURL: p.BaseURL, APIKey: p.APIKey,
		Headers: maps.Clone(p.Headers), TimeoutSeconds: p.TimeoutSeconds,
		MaxOutputTokens: p.MaxOutputTokens, ThinkingModes: modes}
}

// Endpoint preserves custom base paths while applying protocol defaults.
func (cfg Config) Endpoint(suffix string) (*url.URL, error) {
	u, err := providerURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if cfg.Kind == "ollama" && strings.HasPrefix(suffix, "/api/") {
		u.Path = strings.TrimSuffix(u.Path, "/v1")
	} else if u.Path == "" {
		switch cfg.Kind {
		case "anthropic":
			u.Path = "/v1"
		case "gemini":
			u.Path = "/v1beta"
		}
	}
	u.Path += suffix
	return u, nil
}

// NormalizeEffort returns a wire effort for protocols sharing OpenAI's names.
// Other providers retain their own thinking/budget rules.
func NormalizeEffort(mode string) string {
	if mode == "off" {
		mode = "none"
	}
	switch mode {
	case "none", "minimal", "low", "medium", "high", "xhigh", "max":
		return mode
	}
	return ""
}
