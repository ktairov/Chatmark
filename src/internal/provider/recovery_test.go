package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func sendRecoveryFrame(w http.ResponseWriter, data string) {
	fmt.Fprintf(w, "data: %s\n\n", data)
}

func TestRecoveryResumesAndPreservesCharges(t *testing.T) {
	const partial = "Intro. Evidence from the first source: "
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch attempts.Add(1) {
		case 1:
			sendRecoveryFrame(w, fmt.Sprintf(`{"choices":[{"delta":{"content":%q}}]}`, partial))
			sendRecoveryFrame(w, `{"usage":{"cost":0.001,"completion_tokens":10}}`)
		case 2:
			var request struct{ Messages []Message }
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) != 3 ||
				request.Messages[1].Role != "assistant" || request.Messages[1].Content != partial ||
				!strings.Contains(request.Messages[2].Content, "Continue exactly") {
				t.Errorf("Recovery request did not preserve its prefix: %+v, %v", request, err)
			}
			sendRecoveryFrame(w, `{"choices":[{"delta":{"content":"Evidence from the "}}]}`)
			sendRecoveryFrame(w, `{"choices":[{"delta":{"content":"first source: verified."}}]}`)
			sendRecoveryFrame(w, `{"usage":{"cost":0.002,"completion_tokens":8}}`)
			sendRecoveryFrame(w, "[DONE]")
		default:
			t.Error("Unexpected additional request")
		}
	}))
	defer server.Close()
	var contentBuffer strings.Builder
	var content, status string
	var costs Costs
	var usage Usage
	err := Stream(context.Background(), Config{Kind: "openrouter", BaseURL: server.URL, Model: "test"},
		[]Message{{Role: "user", Content: "Give the evidence"}}, func(d Delta) {
			d.AppendContent(&contentBuffer)
			content = contentBuffer.String()
			if d.Status != "" {
				status = d.Status
			}
			if d.Costs.Reported != nil {
				costs = d.Costs
			}
			if d.Usage.Output != nil {
				usage = d.Usage
			}
		})
	if err != nil || content != partial+"verified." || status != RestoringConnection || attempts.Load() != 2 ||
		!equalTestCost(costs.Total, new(0.003)) || usage.Output == nil || *usage.Output != 18 {
		t.Fatalf("Unexpected recovery: %q / %q, %v, attempts %d, usage %+v, charges %+v", content, status, err, attempts.Load(), usage, costs)
	}
}

func TestStopDuringRecoveryKeepsPartialAndSkipsRetry(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		sendRecoveryFrame(w, `{"choices":[{"delta":{"content":"Partial answer"}}]}`)
		sendRecoveryFrame(w, `{"usage":{"cost":0.002}}`)
		sendRecoveryFrame(w, `{"error":{"code":503}}`)
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var contentBuffer strings.Builder
	var content string
	var costs Costs
	err := Stream(ctx, Config{Kind: "openrouter", BaseURL: server.URL, Model: "test"}, nil, func(d Delta) {
		d.AppendContent(&contentBuffer)
		content = contentBuffer.String()
		if d.Status == RestoringConnection {
			cancel()
		}
		if d.Costs.Reported != nil {
			costs = d.Costs
		}
	})
	if !errors.Is(err, context.Canceled) || content != "Partial answer" || attempts.Load() != 1 || !equalTestCost(costs.Reported, new(0.002)) {
		t.Fatalf("Stop failed: %q, %v, attempts %d, charges %+v", content, err, attempts.Load(), costs)
	}
}

type recoveryTool struct{ calls int }

func (*recoveryTool) Definitions() []Tool {
	return []Tool{{Name: "write_file", Description: "Test tool", Parameters: json.RawMessage(`{"type":"object"}`)}}
}

func (r *recoveryTool) Call(context.Context, string, json.RawMessage) (string, error) {
	r.calls++
	return "Recorded tool result", nil
}

func TestRecoveryKeepsToolResultsAndNeverReexecutesTheSameWrite(t *testing.T) {
	for _, failure := range []string{"disconnect", "markup"} {
		t.Run(failure, func(t *testing.T) {
			var attempts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct{ Messages []map[string]any }
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				switch attempts.Add(1) {
				case 1:
					sendRecoveryFrame(w, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"once","function":{"name":"write_file","arguments":"{\"path\":\"a\",\"content\":\"test\"}"}}]},"finish_reason":"tool_calls"}]}`)
				case 2:
					sendRecoveryFrame(w, `{"choices":[{"delta":{"content":"Saved the file. "}}]}`)
					sendRecoveryFrame(w, `{"usage":{"cost":0.001}}`)
					if failure == "disconnect" {
						return
					}
					sendRecoveryFrame(w, `{"choices":[{"delta":{"content":"<｜DS"}}]}`)
					sendRecoveryFrame(w, `{"choices":[{"delta":{"content":"ML｜tool_calls>leaked text"}}]}`)
				case 3:
					last := request.Messages[len(request.Messages)-1]["content"].(string)
					if !strings.Contains(last, "Continue exactly") || !strings.Contains(fmt.Sprint(request.Messages), "Recorded tool result") {
						t.Error("Recovery lost its previous tool result or partial answer")
					}
					if failure == "markup" && (!strings.Contains(last, "printed tool-call markup") || strings.Contains(fmt.Sprint(request.Messages), "leaked text")) {
						t.Error("The format correction did not discard protocol text")
					}
					sendRecoveryFrame(w, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"repeat","function":{"name":"write_file","arguments":"{\"content\": \"test\", \"path\":\"a\"}"}}]},"finish_reason":"tool_calls"}]}`)
				case 4:
					last := request.Messages[len(request.Messages)-1]
					if last["tool_call_id"] != "repeat" || last["content"] != "Recorded tool result" {
						t.Errorf("Recovery did not reuse the completed tool result: %v", last)
					}
					sendRecoveryFrame(w, `{"choices":[{"delta":{"content":"Report complete."}}]}`)
				default:
					t.Error("Unexpected additional request")
				}
				if attempts.Load() != 2 {
					sendRecoveryFrame(w, `{"usage":{"cost":0.001}}`)
				}
				sendRecoveryFrame(w, "[DONE]")
			}))
			defer server.Close()
			runner := &recoveryTool{}
			var contentBuffer strings.Builder
			var content string
			var costs Costs
			err := StreamWithTools(context.Background(), Config{Kind: "openrouter", BaseURL: server.URL, Model: "test"},
				[]Message{{Role: "user", Content: "Save a report"}}, runner, nil, func(d Delta) {
					d.AppendContent(&contentBuffer)
					content = contentBuffer.String()
					if d.Costs.Reported != nil {
						costs = d.Costs
					}
				})
			if err != nil || attempts.Load() != 4 || runner.calls != 1 || content != "Saved the file. Report complete." ||
				!equalTestCost(costs.Total, new(0.004)) {
				t.Fatalf("Tool recovery: %q, %v, attempts %d, side effects %d, charges %+v", content, err, attempts.Load(), runner.calls, costs)
			}
		})
	}
}

func TestLeakedToolMarkupIgnoresCodeExamples(t *testing.T) {
	const examples = "Use `<tool_call>` or ``</tool_calls>`` in docs.\n```xml\n<｜DSML｜tool_calls>\n```\n<div>Text</div>\n"
	if got := leakedToolMarkup(examples); got != -1 {
		t.Fatalf("Code example detected as markup at byte %d", got)
	}
	if got := leakedToolMarkup(examples + "< | DSML | invoke name=\"read_file\">"); got != len(examples) {
		t.Fatalf("Unexpected markup offset %d", got)
	}
}

func TestRepeatedMarkupFinishesFromExistingResultsWithToolsDisabled(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch attempts.Add(1) {
		case 1:
			sendRecoveryFrame(w, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"once","function":{"name":"write_file","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
		case 2, 3:
			sendRecoveryFrame(w, `{"choices":[{"delta":{"content":"<tool_call>instead of a report"}}]}`)
		case 4:
			var request struct {
				Messages []Message
				Tools    []json.RawMessage
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Tools) != 0 ||
				!strings.Contains(fmt.Sprint(request.Messages), "Recorded tool result") {
				t.Errorf("Final request lost its result or offered tools: %+v, %v", request, err)
			}
			sendRecoveryFrame(w, `{"choices":[{"delta":{"content":"The final report."}}]}`)
		default:
			t.Error("Unexpected additional request")
		}
		sendRecoveryFrame(w, "[DONE]")
	}))
	defer server.Close()
	runner := &recoveryTool{}
	var contentBuffer strings.Builder
	var content, status string
	err := StreamWithTools(context.Background(), Config{Kind: "openai", BaseURL: server.URL, Model: "test"}, nil, runner, nil, func(d Delta) {
		d.AppendContent(&contentBuffer)
		content = contentBuffer.String()
		if d.Status != "" {
			status = d.Status
		}
	})
	if err != nil || content != "The final report." || status != FinishingFromTools || runner.calls != 1 || attempts.Load() != 4 {
		t.Fatalf("Final answer recovery: %q / %q, %v, requests %d, writes %d", content, status, err, attempts.Load(), runner.calls)
	}
}

type transientRecoveryTool struct{ calls int }

func (*transientRecoveryTool) Definitions() []Tool {
	return (&recoveryTool{}).Definitions()
}

func (r *transientRecoveryTool) Call(context.Context, string, json.RawMessage) (string, error) {
	r.calls++
	if r.calls == 1 {
		return "", errors.New("Temporary disk failure")
	}
	return "Saved successfully", nil
}

func TestRecoveryRetriesFailedMutationAndCachesItsSuccess(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Messages []map[string]any }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		switch attempt := attempts.Add(1); attempt {
		case 1, 3, 5:
			sendRecoveryFrame(w, fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call-%d","function":{"name":"write_file","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`, attempt))
		case 2:
			last := request.Messages[len(request.Messages)-1]
			if !strings.Contains(fmt.Sprint(last["content"]), "Temporary disk failure") {
				t.Errorf("Initial failure was not sent to the model: %v", last)
			}
			return // Disconnect before completion to trigger recovery.
		case 4, 6:
			last := request.Messages[len(request.Messages)-1]
			if last["content"] != "Saved successfully" {
				t.Errorf("Expected a successful result after retry: %v", last)
			}
			if attempt == 4 {
				return // Recover again and replay the now-successful action.
			}
			sendRecoveryFrame(w, `{"choices":[{"delta":{"content":"Done"}}]}`)
		default:
			t.Error("Unexpected extra request")
		}
		sendRecoveryFrame(w, "[DONE]")
	}))
	defer server.Close()
	runner := &transientRecoveryTool{}
	err := StreamWithTools(context.Background(), Config{Kind: "openai", BaseURL: server.URL, Model: "test"}, nil, runner, nil, func(Delta) {})
	if err != nil || runner.calls != 2 || attempts.Load() != 6 {
		t.Fatalf("Failed mutation was not retried safely: err=%v, executions=%d, requests=%d", err, runner.calls, attempts.Load())
	}
}
