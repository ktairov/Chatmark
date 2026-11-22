package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func geminiRequest(cfg Config, messages []Message, tools []Tool) (string, any, error) {
	u, err := providerURL(cfg.BaseURL)
	if err != nil {
		return "", nil, err
	}
	if u.Path == "" {
		u.Path = "/v1beta"
	}
	model := strings.TrimPrefix(cfg.Model, "models/")
	if model == "" || strings.ContainsAny(model, "/?#:%") {
		return "", nil, errors.New("Invalid Gemini model identifier")
	}
	u.Path += "/models/" + model + ":streamGenerateContent"
	u.RawQuery = "alt=sse"
	var system []map[string]string
	var turns []map[string]any
	appendParts := func(role string, parts []any) {
		if n := len(turns); n > 0 && turns[n-1]["role"] == role {
			turns[n-1]["parts"] = append(turns[n-1]["parts"].([]any), parts...)
		} else {
			turns = append(turns, map[string]any{"role": role, "parts": parts})
		}
	}
	for _, message := range messages {
		switch message.Role {
		case "system":
			system = append(system, map[string]string{"text": message.Content})
		case "tool":
			result := any(map[string]string{"result": message.Content})
			var object map[string]any
			if json.Unmarshal([]byte(message.Content), &object) == nil && object != nil {
				result = object
			}
			response := map[string]any{"name": message.toolName, "response": result}
			if !strings.HasPrefix(message.toolID, "chatmark-gemini-") {
				response["id"] = message.toolID
			}
			appendParts("user", []any{map[string]any{"functionResponse": response}})
		default:
			role := "user"
			if message.Role == "assistant" {
				role = "model"
			}
			var parts []any
			for _, raw := range message.providerParts {
				parts = append(parts, raw)
			}
			if len(parts) == 0 {
				for _, image := range message.Images {
					parts = append(parts, map[string]any{"inlineData": map[string]string{"mimeType": image.MIME, "data": image.Base64}})
				}
				if message.Content != "" || len(parts) == 0 {
					parts = append(parts, map[string]string{"text": message.Content})
				}
			}
			appendParts(role, parts)
		}
	}
	body := map[string]any{"contents": turns}
	if len(system) > 0 {
		body["systemInstruction"] = map[string]any{"parts": system}
	}
	config := map[string]any{}
	if cfg.MaxOutputTokens > 0 {
		config["maxOutputTokens"] = cfg.MaxOutputTokens
	}
	if cfg.Thinking != "" && cfg.Thinking != "auto" {
		thinking := map[string]any{"includeThoughts": cfg.Thinking != "off"}
		if strings.HasPrefix(model, "gemini-3") {
			switch cfg.Thinking {
			case "on", "high":
				thinking["thinkingLevel"] = "HIGH"
			case "low", "medium", "minimal":
				thinking["thinkingLevel"] = strings.ToUpper(cfg.Thinking)
			}
		} else {
			budgets := map[string]int{"off": 0, "minimal": 512, "low": 1024, "medium": 4096, "high": 8192}
			if budget, ok := budgets[cfg.Thinking]; ok {
				thinking["thinkingBudget"] = budget
			}
		}
		config["thinkingConfig"] = thinking
	}
	if len(config) > 0 {
		body["generationConfig"] = config
	}
	if len(tools) > 0 {
		definitions := make([]any, 0, len(tools))
		for _, tool := range tools {
			definitions = append(definitions, map[string]any{"name": tool.Name, "description": tool.Description, "parametersJsonSchema": tool.Parameters})
		}
		body["tools"] = []any{map[string]any{"functionDeclarations": definitions}}
	}
	return u.String(), body, nil
}

func geminiEvents(s *nativeStream) func(string) error {
	return func(raw string) error {
		var event struct {
			Error    json.RawMessage `json:"error"`
			Feedback struct {
				Reason string `json:"blockReason"`
			} `json:"promptFeedback"`
			Candidates []struct {
				Content struct {
					Parts []json.RawMessage `json:"parts"`
				} `json:"content"`
				Finish string `json:"finishReason"`
			} `json:"candidates"`
			Usage struct {
				Input    *uint64 `json:"promptTokenCount"`
				Output   *uint64 `json:"candidatesTokenCount"`
				Thoughts *uint64 `json:"thoughtsTokenCount"`
			} `json:"usageMetadata"`
		}
		if err := json.Unmarshal([]byte(raw), &event); err != nil {
			return err
		}
		if len(event.Error) > 0 && string(event.Error) != "null" {
			var detail struct{ Status string }
			if json.Unmarshal(event.Error, &detail) == nil {
				switch detail.Status {
				case "UNAVAILABLE", "RESOURCE_EXHAUSTED", "DEADLINE_EXCEEDED":
					return interruptedStreamError{"Gemini reported a temporary stream error"}
				}
			}
			return errors.New("Gemini rejected the request")
		}
		if event.Feedback.Reason != "" {
			return errors.New("Gemini rejected the request")
		}
		if event.Usage.Input != nil {
			s.usage.Input = event.Usage.Input
		}
		if event.Usage.Output != nil || event.Usage.Thoughts != nil {
			s.usage.Output = sumTokens(event.Usage.Output, event.Usage.Thoughts)
		}
		if len(event.Candidates) == 0 {
			return nil
		}
		candidate := event.Candidates[0]
		for _, payload := range candidate.Content.Parts {
			var part struct {
				Text    string `json:"text"`
				Thought bool   `json:"thought"`
				Call    *struct {
					ID   string          `json:"id"`
					Name string          `json:"name"`
					Args json.RawMessage `json:"args"`
				} `json:"functionCall"`
			}
			if err := json.Unmarshal(payload, &part); err != nil {
				return err
			}
			if part.Thought {
				s.emit(Delta{Reasoning: part.Text})
			} else if part.Text != "" {
				s.emit(Delta{Content: part.Text})
			}
			if part.Call != nil {
				id := part.Call.ID
				if id == "" && s.round != nil {
					id = fmt.Sprintf("chatmark-gemini-%d", len(s.round.calls))
				}
				args := part.Call.Args
				if len(args) == 0 {
					args = json.RawMessage("{}")
				}
				if err := s.addCall(id, part.Call.Name, args); err != nil {
					return err
				}
			}
			if s.round != nil && len(s.round.definitions) > 0 {
				s.preserve(payload)
			}
		}
		switch candidate.Finish {
		case "", "FINISH_REASON_UNSPECIFIED":
		case "STOP":
			s.finish()
		default:
			s.publishUsage()
			return errors.New("Gemini response was truncated or filtered")
		}
		return nil
	}
}
