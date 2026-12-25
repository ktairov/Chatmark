package provider

import (
	"slices"
	"testing"
)

func TestChatGPTThinkingUsesModelChoicesInResponses(t *testing.T) {
	standard := []string{"auto", "low", "medium", "high", "xhigh", "max"}
	withOff := []string{"auto", "off", "low", "medium", "high", "xhigh", "max"}
	for _, tc := range []struct {
		model, selection, effort string
		choices                  []string
	}{
		{"gpt-6.2-sol", "max", "max", standard},
		{"gpt-6.2-astra", "off", "", standard},
		{"gpt-6.3-astra", "high", "high", standard},
		{"gpt-6.1-terra", "off", "none", withOff},
		{"gpt-6-luna", "xhigh", "xhigh", withOff},
		{"gpt-6.2-sol-custom", "low", "", []string{"auto"}},
	} {
		t.Run(tc.model, func(t *testing.T) {
			cfg := Config{Kind: "chatgpt", Model: tc.model, ThinkingModes: []string{"auto"}}
			if choices := ThinkingChoices(cfg); !slices.Equal(choices, tc.choices) {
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
