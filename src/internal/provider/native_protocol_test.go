package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type nativeRunner struct{ calls int }

func (*nativeRunner) Definitions() []Tool {
	return []Tool{{Name: "lookup", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)}}
}

func (r *nativeRunner) Call(_ context.Context, name string, args json.RawMessage) (string, error) {
	r.calls++
	if name != "lookup" || string(args) != "{}" {
		return "", fmt.Errorf("unexpected tool call %q with %q", name, args)
	}
	return "result from lookup", nil
}

func TestNativeProviderStreamsToolsThinkingAndUsage(t *testing.T) {
	tests := []struct {
		kind, path, header, followup string
		first, second                []string
	}{
		{
			"anthropic", "/v1/messages", "x-api-key", "tool_use_id",
			[]string{
				`{"type":"message_start","message":{"usage":{"input_tokens":12,"output_tokens":1}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Checking"}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sample"}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"tool-1","name":"lookup","input":{}}}`,
				`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{}"}}`,
				`{"type":"content_block_stop","index":1}`,
				`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":3}}`,
				`{"type":"message_stop"}`,
			},
			[]string{
				`{"type":"message_start","message":{"usage":{"input_tokens":8}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Answer"}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}`,
				`{"type":"message_stop"}`,
			},
		},
		{
			"gemini", "/v1beta/models/example:streamGenerateContent", "x-goog-api-key", "functionResponse",
			[]string{
				`{"candidates":[{"content":{"parts":[{"text":"Checking","thought":true}]}}]}`,
				`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"lookup","args":{}},"thoughtSignature":"sample"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":12,"candidatesTokenCount":3}}`,
			},
			[]string{`{"candidates":[{"content":{"parts":[{"text":"Answer"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":8,"candidatesTokenCount":4}}`},
		},
	}
	for _, tc := range tests {
		t.Run(tc.kind, func(t *testing.T) {
			var attempts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempt := attempts.Add(1)
				if r.URL.Path != tc.path || r.Header.Get(tc.header) != "test-key" || r.Header.Get("Authorization") != "" {
					t.Errorf("Wrong %s path or auth headers: %s", tc.kind, r.URL.Path)
				}
				if tc.kind == "gemini" && r.URL.Query().Get("alt") != "sse" {
					t.Error("Gemini stream did not request SSE")
				}
				if attempt == 1 {
					w.Header().Set("Retry-After", "0")
					w.WriteHeader(http.StatusTooManyRequests)
					return
				}
				var body json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				events := tc.first
				if attempt == 3 {
					events = tc.second
					for _, field := range []string{tc.followup, "sample", "result from lookup"} {
						if !strings.Contains(string(body), field) {
							t.Errorf("Follow-up request did not preserve %q", field)
						}
					}
				}
				for _, event := range events {
					fmt.Fprintf(w, "data: %s\n\n", event)
				}
			}))
			defer srv.Close()
			runner := &nativeRunner{}
			cfg := Config{Kind: tc.kind, BaseURL: srv.URL, Model: "example", APIKey: "test-key", Thinking: "on"}
			var result, reasoning strings.Builder
			var usage Usage
			err := StreamWithTools(t.Context(), cfg, []Message{{Role: "user", Content: "Question"}}, runner, nil, func(delta Delta) {
				result.WriteString(delta.Content)
				reasoning.WriteString(delta.Reasoning)
				if delta.Usage.Input != nil {
					usage = delta.Usage
				}
			})
			if err != nil || runner.calls != 1 || attempts.Load() != 3 || result.String() != "Answer" || reasoning.String() != "Checking" {
				t.Fatalf("Unexpected model round: %v, %d calls, %q, %q", err, runner.calls, result.String(), reasoning.String())
			}
			if usage.Input == nil || usage.Output == nil || *usage.Input != 20 || *usage.Output != 7 {
				t.Fatal("Usage totals did not include both tool rounds")
			}
		})
	}
}

func TestChatGPTResponsesDecodesCompleteToolCall(t *testing.T) {
	var text string
	round := &toolRound{definitions: (&nativeRunner{}).Definitions(), calls: map[int]call{}}
	state := nativeStream{round: round, emit: func(d Delta) { text += d.Content }}
	sse := strings.NewReader("data: {\"type\":\"response.output_text.delta\",\"delta\":\"Checking\"}\n\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"output\":[{\"type\":\"function_call\",\"call_id\":\"call-1\",\"namespace\":\"chatmark\",\"name\":\"lookup\",\"arguments\":\"{}\"}],\"usage\":{\"input_tokens\":5,\"output_tokens\":3}}}\n\n")
	if err := readNativeSSE(sse, chatGPTEvents(&state, func() {}, func(string) {}), &state.done); err != nil {
		t.Fatal(err)
	}
	if text != "Checking" || !round.terminal || round.calls[0].ID != "call-1" || *state.usage.Output != 3 {
		t.Fatalf("Unexpected ChatGPT response: %+v, %q", round, text)
	}
	body := chatGPTBody(Config{Model: "gpt-5", Thinking: "low"}, []Message{
		{Role: "system", Content: "System instructions"},
		{Role: "assistant", providerParts: round.providerParts},
		{Role: "tool", toolID: "call-1", Content: "Tool result"},
	}, round.definitions)
	if body["store"] != false || body["instructions"] != "System instructions" || len(body["input"].([]any)) != 2 {
		t.Fatalf("Unexpected ChatGPT payload: %+v", body)
	}
}
