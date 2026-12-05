package provider

import (
	"testing"

	"chatmark/internal/settings"
)

func TestConfigSnapshotOwnsMutableCollections(t *testing.T) {
	saved := settings.Provider{Headers: map[string]string{"X-Test": "original"}, ThinkingModes: []string{"high"}}
	config := ConfigFromProvider(saved)
	config.Headers["X-Test"], config.ThinkingModes[0] = "changed", "low"
	if saved.Headers["X-Test"] != "original" || saved.ThinkingModes[0] != "high" {
		t.Fatal("Request configuration changed saved provider settings")
	}
}

func TestEndpointsPreserveCustomPathsAndProtocolDefaults(t *testing.T) {
	for _, test := range []struct{ kind, base, suffix, want string }{
		{"anthropic", "https://example.com/", "/messages", "https://example.com/v1/messages"},
		{"gemini", "https://example.com/", "/models", "https://example.com/v1beta/models"},
		{"ollama", "https://example.com/proxy/v1/", "/api/chat", "https://example.com/proxy/api/chat"},
		{"openai", "https://example.com/proxy/v1/", "/chat/completions", "https://example.com/proxy/v1/chat/completions"},
		{"chatgpt", "https://example.com/backend-api/codex/", "/responses", "https://example.com/backend-api/codex/responses"},
	} {
		endpoint, err := (Config{Kind: test.kind, BaseURL: test.base}).Endpoint(test.suffix)
		if err != nil || endpoint.String() != test.want {
			t.Fatalf("Endpoint for %s: %v %v", test.kind, endpoint, err)
		}
	}
}
