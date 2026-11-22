package provider

import (
	"encoding/json"
	"errors"
	"strings"
)

func anthropicRequest(cfg Config, messages []Message, tools []Tool) (string, any, error) {
	u, err := providerURL(cfg.BaseURL)
	if err != nil {
		return "", nil, err
	}
	if u.Path == "" {
		u.Path = "/v1"
	}
	u.Path += "/messages"
	var system []string
	var turns []map[string]any
	appendParts := func(role string, parts []any) {
		if n := len(turns); n > 0 && turns[n-1]["role"] == role {
			turns[n-1]["content"] = append(turns[n-1]["content"].([]any), parts...)
		} else {
			turns = append(turns, map[string]any{"role": role, "content": parts})
		}
	}
	for _, message := range messages {
		switch message.Role {
		case "system":
			system = append(system, message.Content)
		case "tool":
			appendParts("user", []any{map[string]any{"type": "tool_result", "tool_use_id": message.toolID, "content": message.Content}})
		default:
			var parts []any
			for _, raw := range message.providerParts {
				parts = append(parts, raw)
			}
			if len(parts) == 0 {
				for _, image := range message.Images {
					parts = append(parts, map[string]any{"type": "image", "source": map[string]string{"type": "base64", "media_type": image.MIME, "data": image.Base64}})
				}
				if message.Content != "" || len(parts) == 0 {
					parts = append(parts, map[string]string{"type": "text", "text": message.Content})
				}
			}
			appendParts(message.Role, parts)
		}
	}
	maxTokens := cfg.MaxOutputTokens
	if maxTokens == 0 {
		maxTokens = 4096
	}
	body := map[string]any{"model": cfg.Model, "max_tokens": maxTokens, "messages": turns, "stream": true}
	if len(system) > 0 {
		body["system"] = strings.Join(system, "\n\n")
	}
	budget := map[string]uint64{"on": 2048, "low": 1024, "medium": 2048, "high": 8192}[cfg.Thinking]
	if maxTokens > 1024 && budget > 0 {
		body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": min(budget, maxTokens-1)}
	} else if cfg.Thinking == "adaptive" {
		body["thinking"] = map[string]string{"type": "adaptive"}
	}
	if len(tools) > 0 {
		definitions := make([]any, 0, len(tools))
		for _, tool := range tools {
			definitions = append(definitions, map[string]any{"name": tool.Name, "description": tool.Description, "input_schema": tool.Parameters})
		}
		body["tools"] = definitions
	}
	return u.String(), body, nil
}

type anthropicUsage struct {
	Input  *uint64 `json:"input_tokens"`
	Output *uint64 `json:"output_tokens"`
}

func anthropicEvents(s *nativeStream) func(string) error {
	type block struct {
		data      map[string]json.RawMessage
		input     strings.Builder
		text      strings.Builder
		thought   strings.Builder
		signature strings.Builder
	}
	blocks := map[int]*block{}
	return func(raw string) error {
		var event struct {
			Type    string                     `json:"type"`
			Index   int                        `json:"index"`
			Error   struct{ Type string }      `json:"error"`
			Block   map[string]json.RawMessage `json:"content_block"`
			Message struct {
				Usage anthropicUsage `json:"usage"`
			} `json:"message"`
			Usage anthropicUsage `json:"usage"`
			Delta struct {
				Type, Text, Thinking, Signature string
				Input                           string `json:"partial_json"`
				Stop                            string `json:"stop_reason"`
			} `json:"delta"`
		}
		if err := json.Unmarshal([]byte(raw), &event); err != nil {
			return err
		}
		switch event.Type {
		case "error":
			switch event.Error.Type {
			case "overloaded_error", "api_error", "rate_limit_error":
				return interruptedStreamError{"Anthropic reported a temporary stream error"}
			}
			return errors.New("Anthropic reported a stream error")
		case "message_start":
			s.usage = Usage{event.Message.Usage.Input, event.Message.Usage.Output}
		case "content_block_start":
			if event.Index < 0 || event.Index > 256 || blocks[event.Index] != nil || event.Block == nil {
				return errors.New("Invalid Anthropic content block")
			}
			blocks[event.Index] = &block{data: event.Block}
		case "content_block_delta":
			current := blocks[event.Index]
			if current == nil {
				return errors.New("Missing Anthropic content block")
			}
			switch event.Delta.Type {
			case "text_delta":
				current.text.WriteString(event.Delta.Text)
				s.emit(Delta{Content: event.Delta.Text})
			case "thinking_delta":
				current.thought.WriteString(event.Delta.Thinking)
				s.emit(Delta{Reasoning: event.Delta.Thinking})
			case "signature_delta":
				current.signature.WriteString(event.Delta.Signature)
			case "input_json_delta":
				if current.input.Len()+len(event.Delta.Input) > 6<<20 {
					return errors.New("Anthropic tool arguments exceed the size limit")
				}
				current.input.WriteString(event.Delta.Input)
			}
		case "content_block_stop":
			current := blocks[event.Index]
			if current == nil {
				return errors.New("Missing Anthropic content block")
			}
			if jsonText(current.data["type"]) == "tool_use" {
				if current.input.Len() > 0 {
					current.data["input"] = json.RawMessage(current.input.String())
				}
				input := current.data["input"]
				if !json.Valid(input) {
					return errors.New("Invalid Anthropic tool arguments")
				}
				if err := s.addCall(jsonText(current.data["id"]), jsonText(current.data["name"]), input); err != nil {
					return err
				}
			}
			if s.round != nil && len(s.round.definitions) > 0 {
				appendJSONText(current.data, "text", current.text.String())
				appendJSONText(current.data, "thinking", current.thought.String())
				appendJSONText(current.data, "signature", current.signature.String())
				part, err := json.Marshal(current.data)
				if err != nil {
					return err
				}
				s.preserve(part)
			}
			delete(blocks, event.Index)
		case "message_delta":
			if event.Usage.Output != nil {
				s.usage.Output = event.Usage.Output
			}
			if event.Usage.Input != nil {
				s.usage.Input = event.Usage.Input
			}
			if event.Delta.Stop == "max_tokens" || event.Delta.Stop == "refusal" {
				s.publishUsage()
				return errors.New("Anthropic response was truncated or refused")
			}
		case "message_stop":
			if len(blocks) != 0 {
				return errors.New("Anthropic stopped with unfinished content blocks")
			}
			s.finish()
		}
		return nil
	}
}

func jsonText(raw json.RawMessage) string {
	var text string
	_ = json.Unmarshal(raw, &text)
	return text
}

func appendJSONText(fields map[string]json.RawMessage, field, fragment string) {
	if fragment != "" {
		fields[field], _ = json.Marshal(jsonText(fields[field]) + fragment)
	}
}
