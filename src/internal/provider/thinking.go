package provider

import (
	"slices"
	"strings"
)

// ThinkingChoices uses explicitly configured modes for custom endpoints and
// conservative defaults for the native protocols.
func ThinkingChoices(cfg Config) []string {
	choices := []string{"auto"}
	if cfg.Kind == "chatgpt" {
		return append(choices, chatGPTThinkingModes(cfg.Model)...)
	}
	if len(cfg.ThinkingModes) > 0 {
		for _, mode := range cfg.ThinkingModes {
			switch mode {
			case "off", "on", "adaptive", "none", "minimal", "low", "medium", "high", "xhigh", "max":
				if !slices.Contains(choices, mode) {
					choices = append(choices, mode)
				}
			}
		}
		return choices
	}
	model := strings.ToLower(cfg.Model)
	switch cfg.Kind {
	case "anthropic":
		if strings.Contains(model, "4-6") || strings.Contains(model, "4-7") {
			return append(choices, "off", "adaptive")
		}
		return append(choices, "off", "on")
	case "gemini":
		switch {
		case strings.Contains(model, "gemini-3") && strings.Contains(model, "flash"):
			return append(choices, "minimal", "low", "medium", "high")
		case strings.Contains(model, "gemini-3"):
			return append(choices, "low", "high")
		case strings.Contains(model, "2.5") && strings.Contains(model, "flash"):
			return append(choices, "off", "low", "medium", "high")
		case strings.Contains(model, "2.5"):
			return append(choices, "low", "medium", "high")
		}
	case "openai", "openrouter":
		if strings.HasPrefix(model, "gpt-5") || strings.HasPrefix(model, "o3") || strings.HasPrefix(model, "o4") {
			return append(choices, "low", "medium", "high")
		}
	case "ollama":
		if strings.Contains(model, "gpt-oss") {
			return append(choices, "low", "medium", "high")
		}
		if strings.Contains(model, "qwen3") || strings.Contains(model, "deepseek-r1") {
			return append(choices, "off", "on")
		}
	}
	return choices
}

// ChatGPT Plan uses model-specific efforts. Unknown model IDs use the provider default.
func chatGPTThinkingModes(model string) []string {
	switch model {
	case "gpt-5.4", "gpt-5.4-mini", "gpt-5.4-nano", "gpt-5.5":
		return []string{"off", "low", "medium", "high", "xhigh"}
	// https://developers.openai.com/api/docs/guides/deployment-checklist
	case "gpt-6-astra", "gpt-6.1-sol", "gpt-6.2-astra", "gpt-6.2-sol", "gpt-6.3-astra":
		return []string{"low", "medium", "high", "xhigh", "max"}
	case "gpt-6-sol", "gpt-6-luna", "gpt-6.1-terra":
		return []string{"off", "low", "medium", "high", "xhigh", "max"}
	}
	return nil
}

func ThinkingMode(cfg Config, mode string) string {
	if slices.Contains(ThinkingChoices(cfg), mode) {
		return mode
	}
	return "auto"
}
