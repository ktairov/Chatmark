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

type testTools struct{ calls int }

func (t *testTools) Definitions() []Tool {
	return []Tool{{"lookup", "Look up a value", json.RawMessage(`{"type":"object"}`)}}
}
func (t *testTools) Call(_ context.Context, name string, args json.RawMessage) (string, error) {
	t.calls++
	if name != "lookup" || string(args) != `{"query":"λ"}` {
		return "", fmt.Errorf("Unexpected invocation")
	}
	return `{"value":"result λ"}`, nil
}

func TestToolRoundReplaysResultsInEachProviderProtocol(t *testing.T) {
	for _, kind := range []string{"openai", "ollama"} {
		t.Run(kind, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Tools    []json.RawMessage
					Messages []map[string]json.RawMessage
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				if len(request.Tools) != 1 {
					t.Error("Definitions missing")
				}
				if requests.Add(1) == 1 {
					if kind == "ollama" {
						fmt.Fprintln(w, `{"message":{"tool_calls":[{"function":{"name":"lookup","arguments":{"query":"λ"}}}]},"done":false}`)
						fmt.Fprintln(w, `{"done":true}`)
					} else {
						fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_a\",\"function\":{\"name\":\"lookup\",\"arguments\":\"{\\\"query\\\":\"}}]}}]}\n\n")
						fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"\\\"λ\\\"}\"}}]}}]}\n\n")
						fmt.Fprint(w, "data: {\"choices\":[{\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
					}
					return
				}
				if len(request.Messages) != 3 {
					t.Errorf("Unexpected message count: %d", len(request.Messages))
					return
				}
				result := request.Messages[2]
				if string(result["role"]) != `"tool"` || !strings.Contains(string(result["content"]), "result λ") {
					t.Error("Result missing")
				}
				if kind == "ollama" {
					if string(result["tool_name"]) != `"lookup"` {
						t.Error("Tool name missing")
					}
					fmt.Fprintln(w, `{"message":{"content":"Final λ"},"done":true}`)
				} else {
					if string(result["tool_call_id"]) != `"call_a"` {
						t.Error("Call ID missing")
					}
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Final λ\"}}]}\n\ndata: [DONE]\n\n")
				}
			}))
			defer server.Close()
			runner := &testTools{}
			var result strings.Builder
			err := StreamWithTools(context.Background(), Config{Kind: kind, BaseURL: server.URL, Model: "fixture"}, []Message{{Role: "user", Content: "Question"}}, runner, nil, func(d Delta) { result.WriteString(d.Content) })
			if err != nil || result.String() != "Final λ" || runner.calls != 1 || requests.Load() != 2 {
				t.Fatalf("Tool loop did not finish: %q, %v, calls %d", result.String(), err, runner.calls)
			}
		})
	}
}

func TestIncompleteOrCancelledToolRoundDoesNotDispatch(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\",\"tool_calls\":[{\"index\":0,\"id\":\"call_a\",\"function\":{\"name\":\"lookup\",\"arguments\":\"{}\"}}]}}]}\n\n")
			if cancelled {
				fmt.Fprint(w, "data: {\"choices\":[{\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
			}
		}))
		runner := &testTools{}
		err := StreamWithTools(ctx, Config{Kind: "openai", BaseURL: server.URL, Model: "fixture"}, nil, runner, nil, func(d Delta) {
			if cancelled && d.Content != "" {
				cancel()
			}
		})
		cancel()
		server.Close()
		if err == nil || runner.calls != 0 {
			t.Fatalf("Executed an incomplete or cancelled call: %v, %d", err, runner.calls)
		}
	}
}
