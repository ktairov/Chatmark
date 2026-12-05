package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"chatmark/internal/chatgptauth"
	"chatmark/internal/settings"
)

const chatGPTBase = "https://api.openai.com/v1"

func authorizeChatGPT(ctx context.Context, cfg *Config) error {
	root := cfg.AuthDirectory
	if root == "" {
		path, err := settings.ConfigPath()
		if err != nil {
			return err
		}
		root = filepath.Dir(path)
	}
	token, err := chatgptauth.AccessToken(ctx, root, cfg.ID)
	if err != nil {
		return err
	}
	cfg.APIKey, cfg.BaseURL = token, chatGPTBase
	return nil
}

func chatGPTBody(cfg Config, messages []Message, tools []Tool) map[string]any {
	var input []any
	var instructions []string
	for _, m := range messages {
		switch m.Role {
		case "system":
			instructions = append(instructions, m.Content)
		case "tool":
			input = append(input, map[string]string{"type": "function_call_output", "call_id": m.toolID, "output": m.Content})
		default:
			if len(m.providerParts) > 0 {
				for _, part := range m.providerParts {
					input = append(input, part)
				}
			} else if m.Role == "user" && len(m.Images) > 0 {
				parts := []any{}
				if m.Content != "" {
					parts = append(parts, map[string]string{"type": "input_text", "text": m.Content})
				}
				for _, image := range m.Images {
					parts = append(parts, map[string]any{"type": "input_image", "image_url": joinedString{"data:", image.MIME, ";base64,", image.Base64}, "detail": "auto"})
				}
				input = append(input, map[string]any{"role": m.Role, "content": parts})
			} else if m.Content != "" {
				input = append(input, map[string]string{"role": m.Role, "content": m.Content})
			}
		}
	}
	body := map[string]any{"model": cfg.Model, "input": input, "store": false, "stream": true}
	if len(instructions) > 0 {
		body["instructions"] = strings.Join(instructions, "\n\n")
	}
	effort := cfg.Thinking
	if effort == "off" {
		effort = "none"
	}
	switch effort {
	case "none", "minimal", "low", "medium", "high", "xhigh", "max":
		body["reasoning"] = map[string]string{"effort": effort}
	}
	if len(tools) > 0 {
		definitions := make([]any, 0, len(tools))
		for _, tool := range tools {
			definitions = append(definitions, map[string]any{"type": "function", "name": tool.Name, "description": tool.Description, "parameters": tool.Parameters, "strict": false})
		}
		body["tools"] = []any{map[string]any{"type": "namespace", "name": "chatmark", "description": "Local Chatmark tools", "tools": definitions}}
	}
	return body
}

const (
	PreparingArticle  = "Preparing article…"
	PreparingToolCall = "Preparing tool call…"
)

type chatGPTToolProgress struct {
	label                string
	characters, reported int
}

func chatGPTEvents(s *nativeStream, markProgress func(), setStatus func(string)) func(string) error {
	var completed []json.RawMessage
	var emitted bool
	preparations := map[uint64]*chatGPTToolProgress{}
	return func(raw string) error {
		if raw == "[DONE]" {
			return nil
		}
		var event struct {
			Type, Delta string
			Item        json.RawMessage
			OutputIndex *uint64 `json:"output_index"`
			Response    struct {
				Output []json.RawMessage
				Usage  struct {
					Input  *uint64 `json:"input_tokens"`
					Output *uint64 `json:"output_tokens"`
				}
				Error struct{ Code string }
			}
			Code string
		}
		if err := json.Unmarshal([]byte(raw), &event); err != nil {
			return err
		}
		switch event.Type {
		case "response.output_item.added":
			markProgress()
			var item struct{ Type, Name string }
			if len(event.Item) > 0 && json.Unmarshal(event.Item, &item) != nil {
				return errors.New("Invalid ChatGPT output item")
			}
			if item.Type == "function_call" {
				if event.OutputIndex == nil {
					return errors.New("Missing ChatGPT output item index")
				}
				label := PreparingToolCall
				if strings.TrimPrefix(item.Name, "chatmark.") == "create_article" {
					label = PreparingArticle
				}
				if len(preparations) < maxToolCalls || preparations[*event.OutputIndex] != nil {
					preparations[*event.OutputIndex] = &chatGPTToolProgress{label: label}
					setStatus(label)
				}
			}
		case "response.function_call_arguments.delta", "response.function_call_arguments.done":
			if event.OutputIndex == nil {
				return errors.New("Missing ChatGPT tool argument index")
			}
			done := event.Type == "response.function_call_arguments.done"
			if !done && event.Delta == "" {
				break
			}
			markProgress()
			index := *event.OutputIndex
			progress := preparations[index]
			if progress == nil && !done && len(preparations) < maxToolCalls {
				progress = &chatGPTToolProgress{label: PreparingToolCall}
				preparations[index] = progress
			}
			if progress != nil {
				progress.characters += utf8.RuneCountInString(event.Delta)
				if progress.characters > progress.reported &&
					(done || progress.reported == 0 || progress.characters-progress.reported >= 1024) {
					progress.reported = progress.characters
					setStatus(fmt.Sprintf("%s · %d characters", progress.label, progress.characters))
				}
			}
		case "response.output_text.delta", "response.refusal.delta":
			if event.Delta != "" {
				markProgress()
				setStatus("")
				emitted = true
				s.emit(Delta{Content: event.Delta})
			}
		case "response.reasoning_text.delta", "response.reasoning_summary_text.delta":
			if event.Delta != "" {
				markProgress()
				setStatus("")
				s.emit(Delta{Reasoning: event.Delta})
			}
		case "response.output_item.done":
			if len(event.Item) > 0 {
				markProgress()
				completed = append(completed, event.Item)
			}
		case "error", "response.failed", "response.incomplete":
			usage := Usage{event.Response.Usage.Input, event.Response.Usage.Output}
			if usage.Input != nil || usage.Output != nil {
				s.emit(Delta{Usage: usage})
			}
			switch event.Code + event.Response.Error.Code {
			case "subscription_sharing_usage_limit_exceeded":
				return errors.New("ChatGPT plan usage limit reached")
			case "subscription_sharing_usage_unavailable":
				return errors.New("ChatGPT plan usage is unavailable for this connection")
			case "server_error", "rate_limit_exceeded", "overloaded":
				return interruptedStreamError{"ChatGPT reported a temporary stream error"}
			}
			return errors.New("ChatGPT did not complete the response")
		case "response.completed":
			markProgress()
			setStatus("")
			if event.Response.Output != nil {
				completed = event.Response.Output
			}
			for _, output := range completed {
				var item struct {
					Type, Name, Namespace, Arguments string
					ID                               string `json:"call_id"`
					Content                          []struct{ Text, Refusal string }
				}
				if err := json.Unmarshal(output, &item); err != nil {
					return err
				}
				switch item.Type {
				case "message":
					if !emitted {
						for _, part := range item.Content {
							s.emit(Delta{Content: part.Text + part.Refusal})
						}
					}
				case "function_call":
					name := strings.TrimPrefix(item.Name, "chatmark.")
					if item.ID == "" || name == "" || strings.Contains(name, ".") || item.Namespace != "" && item.Namespace != "chatmark" || !json.Valid([]byte(item.Arguments)) {
						return errors.New("Invalid ChatGPT tool call")
					}
					if err := s.addCall(item.ID, name, json.RawMessage(item.Arguments)); err != nil {
						return err
					}
				case "reasoning":
				default:
					return errors.New("ChatGPT returned an unsupported output item")
				}
				if s.round != nil && len(s.round.definitions) > 0 {
					s.preserve(output)
				}
			}
			s.usage = Usage{event.Response.Usage.Input, event.Response.Usage.Output}
			s.finish()
		}
		return nil
	}
}
