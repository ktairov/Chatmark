// Package provider adapts model APIs to Chatmark's streaming conversation and tool protocol.
package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"chatmark/internal/conversation"
)

type Config struct {
	ID, Kind, BaseURL, Model, APIKey string
	Headers                          map[string]string
	TimeoutSeconds                   uint64
	Thinking                         string
	ThinkingModes                    []string
	MaxOutputTokens                  uint64
	AuthDirectory                    string
}

func Supported(kind string) bool {
	switch kind {
	case "ollama", "openai", "openrouter", "openai_compatible", "anthropic", "gemini", "chatgpt", AntigravityKind:
		return true
	default:
		return false
	}
}

type Message struct {
	Role             string       `json:"role"`
	Content          string       `json:"content"`
	Images           []ImageInput `json:"-"`
	calls            []call
	toolID, toolName string
	providerParts    []json.RawMessage
}

type Usage struct {
	Input  *uint64
	Output *uint64
}

type Delta struct {
	Content, Reasoning string
	Usage              Usage
	Costs              Costs
	Status             string
	ClearStatus        bool
	TrimContent        int
}

// ApplyContent incorporates a chunk or removes trailing tool markup.
func (d Delta) ApplyContent(content string) string {
	return content[:max(0, len(content)-d.TrimContent)] + d.Content
}

// AppendContent accumulates deltas without copying the response on each append.
// Trimming starts a fresh buffer so previously published strings stay immutable.
func (d Delta) AppendContent(buffer *strings.Builder) {
	if d.TrimContent > 0 {
		prefix := buffer.String()[:max(0, buffer.Len()-d.TrimContent)]
		buffer.Reset()
		buffer.WriteString(prefix)
	}
	buffer.WriteString(d.Content)
}

func included(d conversation.Document, m conversation.Message) bool {
	// Legacy tool frames lack a reliable matching call ID. Keep them in
	// history; only live rounds send paired tool calls and results.
	return (m.State == "" || m.State == "active") && !slices.Contains(d.Context.Excluded, m.ID) &&
		m.Role != "note" && m.Role != "tool" && (d.Context.IncludeSummaries || m.Role != "summary")
}

// contextEntry keeps each wire message together with its source. Synthetic
// system messages have no source, so attachment ownership cannot depend on order.
type contextEntry struct {
	message Message
	source  conversation.Message
}

func Context(d conversation.Document) ([]Message, error) {
	entries, err := contextEntries(d)
	if err != nil {
		return nil, err
	}
	messages := make([]Message, 0, len(entries))
	for _, entry := range entries {
		messages = append(messages, entry.message)
	}
	return messages, nil
}

func contextEntries(d conversation.Document) ([]contextEntry, error) {
	if d.ReadOnly != "" {
		return nil, errors.New(d.ReadOnly)
	}
	var messages []contextEntry
	if d.Context.IncludeSystem && d.System != "" {
		messages = append(messages, contextEntry{message: Message{Role: "system", Content: d.System}})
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
		messages = append(messages, contextEntry{message: Message{Role: role, Content: m.Content}, source: m})
	}
	return messages, nil
}

func Stream(ctx context.Context, cfg Config, messages []Message, emit func(Delta)) error {
	var recovery streamRecovery
	_, _, err := recovery.turn(ctx, cfg, messages, nil, false, emit)
	recovery.publish(emit)
	return err
}

func streamRound(ctx context.Context, cfg Config, messages []Message, round *toolRound, emit func(Delta), reportCost func(float64)) error {
	if !Supported(cfg.Kind) {
		return errors.New("This provider is not supported")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return errors.New("Model is required")
	}
	switch cfg.Kind {
	case AntigravityKind:
		return errors.New("Antigravity requires an interactive ACP session")
	case "anthropic", "gemini", "chatgpt":
		return streamNative(ctx, cfg, messages, round, emit)
	}
	u, err := providerURL(cfg.BaseURL)
	if err != nil {
		return err
	}
	if cfg.Kind == "ollama" {
		u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/v1") + "/api/chat"
	} else {
		u.Path = strings.TrimRight(u.Path, "/") + "/chat/completions"
	}
	request := map[string]any{"model": cfg.Model, "messages": wireMessages(cfg.Kind, messages), "stream": true}
	if cfg.Kind == "ollama" {
		switch cfg.Thinking {
		case "on", "off":
			request["think"] = cfg.Thinking == "on"
		case "low", "medium", "high", "max":
			request["think"] = cfg.Thinking
		}
		if cfg.MaxOutputTokens > 0 {
			request["options"] = map[string]uint64{"num_predict": cfg.MaxOutputTokens}
		}
	} else if cfg.Kind == "openai" || cfg.Kind == "openrouter" {
		request["stream_options"] = map[string]bool{"include_usage": true}
		effort := cfg.Thinking
		if effort == "off" {
			effort = "none"
		}
		switch effort {
		case "none", "minimal", "low", "medium", "high", "xhigh", "max":
			if cfg.Kind == "openrouter" {
				request["reasoning"] = map[string]string{"effort": effort}
			} else {
				request["reasoning_effort"] = effort
			}
		}
	}
	if cfg.MaxOutputTokens > 0 && cfg.Kind != "ollama" {
		key := "max_tokens"
		if cfg.Kind == "openai" {
			key = "max_completion_tokens"
		}
		request[key] = cfg.MaxOutputTokens
	}
	if round != nil && len(round.definitions) > 0 {
		definitions := make([]any, 0, len(round.definitions))
		for _, tool := range round.definitions {
			definitions = append(definitions, map[string]any{"type": "function", "function": map[string]any{"name": tool.Name, "description": tool.Description, "parameters": tool.Parameters}})
		}
		request["tools"] = definitions
	}
	resp, err := streamRequest(ctx, cfg, u.String(), request)
	if err != nil {
		return err
	}
	defer resp.Close()
	finished := false
	consume := func(raw string) error {
		if raw == "[DONE]" {
			finished = true
			return nil
		}
		var event struct {
			Error       json.RawMessage `json:"error"`
			Done        bool            `json:"done"`
			DoneReason  string          `json:"done_reason"`
			PromptCount *uint64         `json:"prompt_eval_count"`
			OutputCount *uint64         `json:"eval_count"`
			Usage       struct {
				Input  *uint64         `json:"prompt_tokens"`
				Output *uint64         `json:"completion_tokens"`
				Cost   json.RawMessage `json:"cost"`
			} `json:"usage"`
			Message struct {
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
		if cfg.Kind == "openrouter" && len(event.Usage.Cost) > 0 {
			var cost *float64
			if json.Unmarshal(event.Usage.Cost, &cost) == nil && cost != nil && conversation.ValidCost(*cost) {
				reportCost(*cost)
			}
		}
		if len(event.Error) > 0 && string(event.Error) != "null" {
			var detail struct {
				Code json.RawMessage `json:"code"`
			}
			if json.Unmarshal(event.Error, &detail) == nil {
				code, _ := strconv.Atoi(strings.Trim(string(detail.Code), "\""))
				if transientStatus(code) {
					return interruptedStreamError{"Provider reported a temporary stream error"}
				}
			}
			return errors.New("Provider reported a stream error")
		}
		if cfg.Kind == "ollama" {
			emit(Delta{Content: event.Message.Content, Reasoning: event.Message.Thinking, Usage: Usage{event.PromptCount, event.OutputCount}})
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
		if event.Usage.Input != nil || event.Usage.Output != nil {
			emit(Delta{Usage: Usage{event.Usage.Input, event.Usage.Output}})
		}
		if len(event.Choices) > 0 {
			d := event.Choices[0].Delta
			if d.Reasoning == "" {
				d.Reasoning = d.OtherReasoning
			}
			emit(Delta{Content: d.Content, Reasoning: d.Reasoning})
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
	if cfg.Kind != "ollama" {
		return readSSE(resp, consume, &finished)
	}
	// Ollama streams NDJSON rather than SSE.
	scanner := bufio.NewScanner(resp)
	scanner.Buffer(make([]byte, 64<<10), maxStreamEventBytes)
	for scanner.Scan() {
		if line := scanner.Text(); strings.TrimSpace(line) != "" {
			if err := consume(line); err != nil {
				return err
			}
		}
		if finished {
			return nil
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}
