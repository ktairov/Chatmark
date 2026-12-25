package provider

import (
	"slices"
	"testing"

	"chatmark/internal/settings"
)

func TestChatGPTThinkingUsesCatalogChoicesInResponses(t *testing.T) {
	for _, tc := range []struct {
		name, selection, effort string
		modes                   []string
	}{
		{"new-model", "max", "max", []string{"low", "max"}},
		{"no-off", "off", "", []string{"low", "high"}},
		{"supports-off", "off", "none", []string{"off", "high"}},
		{"auto", "auto", "", []string{"low", "high"}},
		{"missing-catalog", "low", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := ConfigFromProvider(settings.Provider{Kind: "chatgpt", ThinkingModes: []string{"medium"}})
			cfg.Model = tc.name
			if cfg.ThinkingModes != nil {
				t.Fatal("Saved provider-level modes should not replace the ChatGPT catalog")
			}
			cfg.ThinkingModes = tc.modes
			if choices := ThinkingChoices(cfg); !slices.Equal(choices, append([]string{"auto"}, tc.modes...)) {
				t.Fatalf("Unexpected reasoning choices: %v", choices)
			}
			cfg.Thinking = ThinkingMode(cfg, tc.selection)
			body := chatGPTBody(cfg, nil, nil)
			reasoning, exists := body["reasoning"].(map[string]string)
			if tc.effort == "" {
				if _, exists := body["reasoning"]; exists {
					t.Fatalf("Auto should omit reasoning: %v", body)
				}
			} else if !exists || reasoning["effort"] != tc.effort {
				t.Fatalf("Expected reasoning effort %q, got %v", tc.effort, reasoning)
			}
		})
	}
}
