package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeChatGPTEvent(w http.ResponseWriter, event any) {
	data, _ := json.Marshal(event)
	fmt.Fprintf(w, "data: %s\n\n", data)
	w.(http.Flusher).Flush()
}

func TestChatGPTActiveArticleOutlastsConfiguredTimeout(t *testing.T) {
	const chunks = 7
	text := strings.Repeat("λ", 1100)
	arguments := `{"title":"Draft","content":"` + strings.Repeat(text, chunks) + `"}`
	item := map[string]any{
		"type": "function_call", "name": "chatmark.create_article", "call_id": "article-1", "arguments": arguments,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeChatGPTEvent(w, map[string]any{"type": "response.output_item.added", "output_index": 0, "item": map[string]string{
			"type": "function_call", "name": "chatmark.create_article",
		}})
		ticker := time.NewTicker(180 * time.Millisecond)
		defer ticker.Stop()
		for i := range chunks {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
				delta := text
				if i == 0 {
					delta = `{"title":"Draft","content":"` + delta
				}
				if i == chunks-1 {
					delta += `"}`
				}
				writeChatGPTEvent(w, map[string]any{
					"type": "response.function_call_arguments.delta", "output_index": 0, "delta": delta,
				})
			}
		}
		writeChatGPTEvent(w, map[string]any{"type": "response.function_call_arguments.done", "output_index": 0})
		writeChatGPTEvent(w, map[string]any{
			"type": "response.completed", "response": map[string]any{"output": []any{item}},
		})
	}))
	defer server.Close()
	var statuses []string
	var clears int
	stream := nativeStream{
		round: &toolRound{definitions: []Tool{{Name: "create_article"}}, calls: map[int]call{}},
		emit: func(d Delta) {
			if d.ClearStatus {
				clears++
			}
			if d.Status != "" {
				statuses = append(statuses, d.Status)
			}
			if d.Content != "" || d.Reasoning != "" {
				t.Errorf("Tool arguments leaked into the response: %+v", d)
			}
		},
	}
	cfg := Config{Kind: "chatgpt", TimeoutSeconds: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := streamChatGPTResponse(ctx, cfg, server.URL, nil, &stream, streamTimeout(cfg, 0)); err != nil {
		t.Fatal(err)
	}
	final := fmt.Sprintf("%s · %d characters", PreparingArticle, len([]rune(arguments)))
	if len(statuses) != chunks+1 || statuses[0] != PreparingArticle || statuses[len(statuses)-1] != final || clears != 1 {
		t.Fatalf("Unexpected preparation updates: %v (%d clears)", statuses, clears)
	}
	if got := stream.round.calls[0]; !stream.done || !stream.round.terminal || len(stream.round.calls) != 1 ||
		got.ID != "article-1" || got.Name != "create_article" || got.Arguments != arguments {
		t.Fatalf("Unexpected completed call: %q %q", got.ID, got.Name)
	}
}

func TestChatGPTInactiveStreamTimesOutDuringHeartbeats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeChatGPTEvent(w, map[string]any{
			"type": "response.output_item.added", "output_index": 0, "item": map[string]string{
				"type": "function_call", "name": "lookup",
			},
		})
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
				fmt.Fprint(w, ": keepalive\n\ndata: {\"type\":\"response.in_progress\"}\n\n")
				w.(http.Flusher).Flush()
			}
		}
	}))
	defer server.Close()
	var statuses []string
	var clears int
	stream := nativeStream{
		round: &toolRound{definitions: []Tool{{Name: "lookup"}}, calls: map[int]call{}},
		emit: func(d Delta) {
			if d.ClearStatus {
				clears++
			}
			if d.Status != "" {
				statuses = append(statuses, d.Status)
			}
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := streamChatGPTResponse(ctx, Config{Kind: "chatgpt"}, server.URL, nil, &stream, 300*time.Millisecond)
	if !errors.Is(err, errChatGPTIdle) || !transientStreamError(err) {
		t.Fatalf("Expected a retryable inactivity timeout, got %v", err)
	}
	if !slices.Equal(statuses, []string{PreparingToolCall}) || clears != 1 || stream.done || len(stream.round.calls) != 0 {
		t.Fatalf("Stalled preparation did not clear: %v (%d clears), %+v", statuses, clears, stream.round.calls)
	}
}

func TestChatGPTStopCancelsPreparation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeChatGPTEvent(w, map[string]any{
			"type": "response.output_item.added", "output_index": 0, "item": map[string]string{
				"type": "function_call", "name": "create_article",
			},
		})
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	var cleared bool
	stream := nativeStream{emit: func(d Delta) {
		if d.Status == PreparingArticle {
			stop()
		}
		cleared = cleared || d.ClearStatus
	}}
	if err := streamChatGPTResponse(ctx, Config{Kind: "chatgpt"}, server.URL, nil, &stream, time.Second); !errors.Is(err, context.Canceled) || !cleared {
		t.Fatalf("Preparation did not stop and clear: %v, cleared %t", err, cleared)
	}
}
