package provider

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	maxToolCalls       = 25
	maxToolResultBytes = 120 << 10
)

type Tool struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

type ToolRunner interface {
	Definitions() []Tool
	Call(context.Context, string, json.RawMessage) (string, error)
}

type ToolStatus string

const (
	ToolStarted   ToolStatus = "started"
	ToolCompleted ToolStatus = "completed"
	ToolFailed    ToolStatus = "failed"
	ToolStopped   ToolStatus = "stopped"
)

type ToolActivity struct {
	Index     int
	Name      string
	Status    ToolStatus
	Arguments json.RawMessage // Only populated for ToolStarted.
	Summary   string
	Error     string
}

type call struct {
	ID        string
	Name      string
	Arguments string
}

type toolAction struct {
	name      string
	arguments [sha256.Size]byte
}

func actionKey(c call) toolAction {
	switch c.Name {
	case "create_article", "create_skill", "update_skill", "write_file", "delete_file", "write_memory", "delete_memory", "run_python":
		var arguments any
		decoder := json.NewDecoder(strings.NewReader(c.Arguments))
		decoder.UseNumber()
		if json.Valid([]byte(c.Arguments)) && decoder.Decode(&arguments) == nil {
			if canonical, err := json.Marshal(arguments); err == nil {
				return toolAction{c.Name, sha256.Sum256(canonical)}
			}
		}
		return toolAction{c.Name, sha256.Sum256([]byte(c.Arguments))}
	default:
		return toolAction{}
	}
}

type toolRound struct {
	definitions   []Tool
	calls         map[int]call
	terminal      bool
	providerParts []json.RawMessage
	request       []Message
}

type wireCall struct {
	Index    *int   `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

func (r *toolRound) accept(in []wireCall, ollama bool) error {
	if len(in) > maxToolCalls {
		return errors.New("Too many tool calls in one response")
	}
	for position, w := range in {
		index := position
		if ollama {
			// Native Ollama sends complete calls in successive chunks. Array
			// positions can repeat across chunks, so append in arrival order.
			index = len(r.calls)
		} else if w.Index != nil {
			index = *w.Index
		} else if len(r.calls) > 0 && len(in) == 1 && w.ID != "" {
			return errors.New("Provider omitted the tool call index")
		}
		if index < 0 || index >= maxToolCalls {
			return errors.New("Invalid tool call index")
		}
		next := r.calls[index]
		if w.ID != "" {
			if next.ID != "" && next.ID != w.ID {
				return errors.New("Conflicting tool call IDs")
			}
			next.ID = w.ID
		}
		raw := w.Function.Arguments
		if ollama {
			next.Name = w.Function.Name
			next.Arguments = string(raw)
		} else {
			next.Name += w.Function.Name
			if len(raw) > 0 && string(raw) != "null" {
				var fragment string
				if json.Unmarshal(raw, &fragment) != nil {
					return errors.New("Invalid tool argument fragment")
				}
				next.Arguments += fragment
			}
		}
		argumentLimit := 128 << 10
		if next.Name == "write_file" || next.Name == "create_article" {
			argumentLimit = 6 << 20
		}
		if len(next.Arguments) > argumentLimit || len(next.Name) > 128 || len(next.ID) > 256 {
			return errors.New("Tool call exceeds size limit")
		}
		r.calls[index] = next
	}
	total := 0
	for _, c := range r.calls {
		total += len(c.Arguments)
	}
	if total > 8<<20 {
		return errors.New("Tool round arguments exceed size limit")
	}
	return nil
}

// StreamWithTools executes only advertised calls after a complete provider
// round. Results are request-local and are never added to saved chat history.
func StreamWithTools(ctx context.Context, cfg Config, messages []Message, runner ToolRunner, activity func(ToolActivity), emit func(Delta)) error {
	definitions := runner.Definitions()
	if len(definitions) == 0 {
		return Stream(ctx, cfg, messages, emit)
	}
	messages = slices.Clone(messages)
	allowed := make(map[string]bool, len(definitions))
	for _, tool := range definitions {
		allowed[tool.Name] = true
	}
	callsUsed, resultBytes := 0, 0
	var recovery streamRecovery
	defer recovery.publish(emit)
	completedActions := map[toolAction]string{}
	for step := 0; step <= maxToolCalls; step++ {
		available := definitions
		if callsUsed >= maxToolCalls || resultBytes >= maxToolResultBytes {
			available = nil
			messages = append(messages, Message{Role: "system", Content: "The tool budget has been reached. Answer the user from the information already gathered and mention any relevant gaps."})
		}
		round, content, err := recovery.turn(ctx, cfg, messages, available, callsUsed > 0, emit)
		if err != nil {
			return err
		}
		if len(round.calls) == 0 {
			return nil
		}
		if !round.terminal {
			return errors.New("Provider did not finish its tool call round")
		}
		if round.definitions == nil {
			return errors.New("Tool call budget reached")
		}
		ordered := make([]call, 0, len(round.calls))
		seen := map[string]bool{}
		for i := 0; i < len(round.calls); i++ {
			c, ok := round.calls[i]
			if !ok || c.Name == "" {
				return errors.New("Incomplete tool call")
			}
			if c.ID == "" {
				if cfg.Kind != "ollama" {
					return errors.New("Missing tool call ID")
				}
				c.ID = fmt.Sprintf("call_%d_%d", step, i)
			}
			if seen[c.ID] {
				return errors.New("Duplicate tool call ID")
			}
			seen[c.ID] = true
			if c.Arguments == "" {
				c.Arguments = "{}"
			}
			if cfg.Kind == "ollama" && !json.Valid([]byte(c.Arguments)) {
				return errors.New("Invalid Ollama tool arguments")
			}
			ordered = append(ordered, c)
		}
		messages = append(round.request, Message{Role: "assistant", Content: content, calls: ordered, providerParts: round.providerParts})
		for _, c := range ordered {
			if err := ctx.Err(); err != nil {
				return err
			}
			key := actionKey(c)
			cached, found := completedActions[key]
			reuse := recovery.recovered && found
			report := activity != nil && !reuse && callsUsed < maxToolCalls && resultBytes < maxToolResultBytes
			if report {
				activity(ToolActivity{Index: callsUsed, Name: c.Name, Status: ToolStarted, Arguments: json.RawMessage(c.Arguments)})
			}
			result := ""
			var err error
			executed := false
			if callsUsed >= maxToolCalls || resultBytes >= maxToolResultBytes {
				err = errors.New("Tool call budget reached")
			} else if !allowed[c.Name] {
				err = errors.New("Tool is unavailable")
			} else if reuse {
				result = cached
			} else {
				result, err = runner.Call(ctx, c.Name, json.RawMessage(c.Arguments))
				executed = true
			}
			stopped := ctx.Err()
			if report {
				event := ToolActivity{Index: callsUsed, Name: c.Name, Status: ToolCompleted}
				switch {
				case stopped != nil:
					event.Status, event.Error = ToolStopped, "Tool call canceled"
				case err != nil:
					event.Status, event.Error = ToolFailed, ShortToolText(err.Error(), 400)
				case len(result) > 32<<10:
					event.Status, event.Error = ToolFailed, "Tool result exceeds size limit"
				case len(result) > maxToolResultBytes-resultBytes:
					event.Status, event.Error = ToolFailed, "Tool result exceeds remaining response budget"
				default:
					event.Summary = toolResultSummary(c.Name, result)
				}
				activity(event)
			}
			if stopped != nil {
				return stopped
			}
			if err != nil {
				value, _ := json.Marshal(map[string]string{"error": err.Error()})
				result = string(value)
			}
			if len(result) > 32<<10 {
				result = `{"error":"Tool result exceeds size limit"}`
			}
			// Failed calls may be retried after recovery. Keep successful actions
			// cached even when their response exceeds the display size limit.
			if executed && err == nil && key.name != "" {
				completedActions[key] = result
			}
			if len(result) > maxToolResultBytes-resultBytes {
				result = `{"error":"Tool result exceeds remaining response budget"}`
				resultBytes = maxToolResultBytes
			} else {
				resultBytes += len(result)
			}
			messages = append(messages, Message{Role: "tool", Content: result, toolID: c.ID, toolName: c.Name})
			callsUsed++
		}
	}
	return errors.New("Tool round budget reached")
}

func wireToolMessage(kind string, m Message) any {
	if m.Role == "tool" {
		if kind == "ollama" {
			return map[string]any{"role": "tool", "tool_name": m.toolName, "content": m.Content}
		}
		return map[string]any{"role": "tool", "tool_call_id": m.toolID, "content": m.Content}
	}
	calls := make([]any, 0, len(m.calls))
	for _, c := range m.calls {
		entry := map[string]any{"type": "function", "id": c.ID, "function": map[string]any{"name": c.Name, "arguments": c.Arguments}}
		if kind == "ollama" {
			entry = map[string]any{"function": map[string]any{"name": c.Name, "arguments": json.RawMessage(c.Arguments)}}
		}
		calls = append(calls, entry)
	}
	return map[string]any{"role": m.Role, "content": m.Content, "tool_calls": calls}
}
