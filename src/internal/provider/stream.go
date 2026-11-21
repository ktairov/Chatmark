// Package provider implements the first native migration slice: text streaming
// through Ollama and OpenAI-compatible chat completions, without tools.
package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"chatmark/internal/conversation"
)

type Config struct {
	ID, Kind, BaseURL, Model, APIKey string
	Headers                          map[string]string
	TimeoutSeconds                   uint64
}

func Supported(kind string) bool {
	return kind == "ollama" || kind == "openai" || kind == "openrouter" || kind == "openai_compatible"
}

type Message struct {
	Role             string       `json:"role"`
	Content          string       `json:"content"`
	Images           []ImageInput `json:"-"`
	calls            []call
	toolID, toolName string
}
type Delta struct{ Content, Reasoning string }

func included(d conversation.Document, m conversation.Message) bool {
	return (m.State == "" || m.State == "active") && !slices.Contains(d.Context.Excluded, m.ID) && m.Role != "note" && (d.Context.IncludeSummaries || m.Role != "summary")
}

func Context(d conversation.Document) ([]Message, error) {
	if d.ReadOnly != "" {
		return nil, errors.New(d.ReadOnly)
	}
	var messages []Message
	if d.Context.IncludeSystem && d.System != "" {
		messages = append(messages, Message{Role: "system", Content: d.System})
	}
	for _, m := range d.Messages {
		if !included(d, m) {
			continue
		}
		role := m.Role
		if role == "summary" {
			role = "system"
		}
		if role != "system" && role != "user" && role != "assistant" {
			return nil, fmt.Errorf("Unsupported context role %q", role)
		}
		messages = append(messages, Message{Role: role, Content: m.Content})
	}
	return messages, nil
}

func Stream(ctx context.Context, cfg Config, messages []Message, emit func(Delta)) error {
	return streamRound(ctx, cfg, messages, nil, emit)
}

func streamRound(ctx context.Context, cfg Config, messages []Message, round *toolRound, emit func(Delta)) error {
	if !Supported(cfg.Kind) {
		return errors.New("This provider's inference protocol is not yet ported")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return errors.New("Model is required")
	}
	u, err := url.Parse(strings.TrimRight(cfg.BaseURL, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return errors.New("Base URL must be an HTTP(S) endpoint without credentials, query or fragment")
	}
	if cfg.Kind == "ollama" {
		u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/v1") + "/api/chat"
	} else {
		u.Path = strings.TrimRight(u.Path, "/") + "/chat/completions"
	}
	request := map[string]any{"model": cfg.Model, "messages": wireMessages(cfg.Kind, messages), "stream": true}
	if round != nil && len(round.definitions) > 0 {
		definitions := make([]any, 0, len(round.definitions))
		for _, tool := range round.definitions {
			definitions = append(definitions, map[string]any{"type": "function", "function": map[string]any{"name": tool.Name, "description": tool.Description, "parameters": tool.Parameters}})
		}
		request["tools"] = definitions
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for key, value := range cfg.Headers {
		req.Header.Set(key, value)
	}
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	// Redirects must not replay prompts or credentials to a different endpoint.
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 45 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if cfg.TimeoutSeconds > 0 && cfg.TimeoutSeconds <= 86400 {
		client.Timeout = time.Duration(cfg.TimeoutSeconds) * time.Second
	}
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Do not echo provider bodies: they may contain credentials or prompts.
		return fmt.Errorf("Provider returned HTTP %d", resp.StatusCode)
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	var data []string
	finished := false
	consume := func(raw string) error {
		if raw == "[DONE]" {
			finished = true
			return nil
		}
		var event struct {
			Error      json.RawMessage `json:"error"`
			Done       bool            `json:"done"`
			DoneReason string          `json:"done_reason"`
			Message    struct {
				Content  string     `json:"content"`
				Thinking string     `json:"thinking"`
				Calls    []wireCall `json:"tool_calls"`
			} `json:"message"`
			Choices []struct {
				Delta struct {
					Content        string     `json:"content"`
					Reasoning      string     `json:"reasoning_content"`
					OtherReasoning string     `json:"reasoning"`
					Calls          []wireCall `json:"tool_calls"`
				} `json:"delta"`
				Finish *string `json:"finish_reason"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(raw), &event); err != nil {
			return fmt.Errorf("Malformed provider event: %w", err)
		}
		if len(event.Error) > 0 && string(event.Error) != "null" {
			return errors.New("Provider reported a stream error")
		}
		if cfg.Kind == "ollama" {
			emit(Delta{event.Message.Content, event.Message.Thinking})
			if len(event.Message.Calls) > 0 {
				if round == nil || len(round.definitions) == 0 {
					return errors.New("Provider requested unavailable tools")
				}
				if err := round.accept(event.Message.Calls, true); err != nil {
					return err
				}
			}
			if event.Done && round != nil {
				round.terminal = true
			}
			if event.Done && event.DoneReason == "length" {
				return errors.New("Provider stopped at the output limit")
			}
			finished = event.Done
			return nil
		}
		if len(event.Choices) > 0 {
			d := event.Choices[0].Delta
			if d.Reasoning == "" {
				d.Reasoning = d.OtherReasoning
			}
			emit(Delta{d.Content, d.Reasoning})
			if len(d.Calls) > 0 {
				if round == nil || len(round.definitions) == 0 {
					return errors.New("Provider requested unavailable tools")
				}
				if err := round.accept(d.Calls, false); err != nil {
					return err
				}
			}
			if reason := event.Choices[0].Finish; reason != nil && *reason == "tool_calls" {
				if round == nil || len(round.calls) == 0 {
					return errors.New("Provider ended without complete tool calls")
				}
				round.terminal = true
			}
			if reason := event.Choices[0].Finish; reason != nil && (*reason == "length" || *reason == "content_filter") {
				return errors.New("Provider response was truncated or filtered")
			}
		}
		return nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		if cfg.Kind == "ollama" {
			if strings.TrimSpace(line) != "" {
				if err := consume(line); err != nil {
					return err
				}
			}
		} else if line == "" {
			if len(data) > 0 {
				if err := consume(strings.Join(data, "\n")); err != nil {
					return err
				}
				data = nil
			}
		} else if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
		if finished {
			return nil
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if len(data) > 0 {
		if err := consume(strings.Join(data, "\n")); err != nil {
			return err
		}
	}
	if finished {
		return nil
	}
	return io.ErrUnexpectedEOF
}
