package provider

import (
	"context"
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
}

type call struct {
	ID        string
	Name      string
	Arguments string
}

type toolRound struct {
	definitions   []Tool
	calls         map[int]call
	terminal      bool
	providerParts []json.RawMessage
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
		if w.Index != nil {
			index = *w.Index
		} else if !ollama && len(r.calls) > 0 && len(in) == 1 && w.ID != "" {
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
			if w.Function.Name != "" && next.Name != "" {
				return errors.New("Duplicate Ollama tool call index")
			}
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
	var totalUsage Usage
	var costs requestCosts
	defer func() {
		if summary := costs.summary(); summary.Reported != nil {
			emit(Delta{Costs: summary})
		}
	}()
	for step := 0; step <= maxToolCalls; step++ {
		round := &toolRound{definitions: definitions, calls: map[int]call{}}
		if callsUsed >= maxToolCalls || resultBytes >= maxToolResultBytes {
			round.definitions = nil
			messages = append(messages, Message{Role: "system", Content: "The tool budget has been reached. Answer the user from the information already gathered and mention any relevant gaps."})
		}
		var content strings.Builder
		var roundUsage Usage
		var roundCost *float64
		err := streamRound(ctx, cfg, messages, round, func(d Delta) {
			content.WriteString(d.Content)
			if d.Usage.Input != nil {
				roundUsage.Input = d.Usage.Input
			}
			if d.Usage.Output != nil {
				roundUsage.Output = d.Usage.Output
			}
			if d.Content != "" || d.Reasoning != "" {
				d.Usage = Usage{}
				emit(d)
			}
		}, func(cost float64) { roundCost = &cost })
		costs.add(roundCost)
		totalUsage = mergeUsage(totalUsage, roundUsage)
		if totalUsage.Input != nil || totalUsage.Output != nil {
			emit(Delta{Usage: totalUsage})
		}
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
		messages = append(messages, Message{Role: "assistant", Content: content.String(), calls: ordered, providerParts: round.providerParts})
		for _, c := range ordered {
			if err := ctx.Err(); err != nil {
				return err
			}
			report := activity != nil && callsUsed < maxToolCalls && resultBytes < maxToolResultBytes
			if report {
				activity(ToolActivity{Index: callsUsed, Name: c.Name, Status: ToolStarted, Arguments: json.RawMessage(c.Arguments)})
			}
			result := ""
			var err error
			if callsUsed >= maxToolCalls || resultBytes >= maxToolResultBytes {
				err = errors.New("Tool call budget reached")
			} else if !allowed[c.Name] {
				err = errors.New("Tool is unavailable")
			} else {
				result, err = runner.Call(ctx, c.Name, json.RawMessage(c.Arguments))
			}
			stopped := ctx.Err()
			if report {
				status := ToolCompleted
				if stopped != nil {
					status = ToolStopped
				} else if err != nil || len(result) > 32<<10 || len(result) > maxToolResultBytes-resultBytes {
					status = ToolFailed
				}
				activity(ToolActivity{Index: callsUsed, Name: c.Name, Status: status})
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
