package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"chatmark/internal/conversation"
)

func TestAppendContentPreservesPublishedTextAcrossTrims(t *testing.T) {
	var buffer strings.Builder
	buffer.WriteString("Earlier reply. ")
	Delta{Content: "Answer λ"}.AppendContent(&buffer)
	preview := buffer.String()
	Delta{Content: " <tool>"}.AppendContent(&buffer)
	withMarkup := buffer.String()
	Delta{TrimContent: len(" <tool>"), Content: "."}.AppendContent(&buffer)
	trimmed := buffer.String()
	Delta{TrimContent: buffer.Len() + 1, Content: "Replacement"}.AppendContent(&buffer)
	if preview != "Earlier reply. Answer λ" || withMarkup != "Earlier reply. Answer λ <tool>" ||
		trimmed != "Earlier reply. Answer λ." || buffer.String() != "Replacement" {
		t.Fatalf("Unexpected stream snapshots: %q, %q, %q; current text: %q", preview, withMarkup, trimmed, buffer.String())
	}
}

func TestProtocols(t *testing.T) {
	for _, kind := range []string{"openai", "ollama"} {
		t.Run(kind, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				wantPath := "/v1/chat/completions"
				if kind == "ollama" {
					wantPath = "/api/chat"
				}
				if r.URL.Path != wantPath || r.Header.Get("Authorization") != "Bearer test-key" {
					t.Errorf("Request: %s %s", r.URL.Path, r.Header.Get("Authorization"))
				}
				var payload struct {
					Model    string    `json:"model"`
					Messages []Message `json:"messages"`
					Stream   bool      `json:"stream"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Model != "test" || !payload.Stream || len(payload.Messages) != 1 || payload.Messages[0].Content != "Привет" {
					t.Errorf("Payload: %+v %v", payload, err)
				}
				if kind == "ollama" {
					fmt.Fprint(w, "{\"message\":{\"thinking\":\"λ\"}}\n{\"message\":{\"content\":\"Привет\"}}\n{\"done\":true}\n")
				} else {
					fmt.Fprint(w, ": keepalive\n\ndata: {\"choices\":[{\"delta\":{\"reasoning_content\":\"λ\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"Привет\"}}]}\n\ndata: [DONE]\n\n")
				}
			}))
			defer s.Close()
			var content, reasoning string
			err := Stream(context.Background(), Config{Kind: kind, BaseURL: s.URL + "/v1", Model: "test", APIKey: "test-key"}, []Message{{Role: "user", Content: "Привет"}}, func(d Delta) { content += d.Content; reasoning += d.Reasoning })
			if err != nil || content != "Привет" || reasoning != "λ" {
				t.Fatalf("%q %q %v", content, reasoning, err)
			}
		})
	}
}

func TestTruncatedErrorAndCancellation(t *testing.T) {
	for _, stream := range []string{"data: {\"choices\":[]}\n\n", "data: {bad}\n\n", "data: {\"error\":{\"message\":\"secret\"}}\n\n"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, stream) }))
		err := Stream(context.Background(), Config{Kind: "openai", BaseURL: s.URL, Model: "test"}, nil, func(Delta) {})
		s.Close()
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("Expected sanitized error: %v", err)
		}
		if strings.Contains(stream, "choices") && !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatal(err)
		}
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := Stream(ctx, Config{Kind: "openai", BaseURL: s.URL, Model: "test"}, nil, func(Delta) {}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Cancellation: %v", err)
	}
}

func TestContextHonorsExclusionsAndSummaries(t *testing.T) {
	d, _ := conversation.New("Test")
	d.System = "Instructions"
	d.Messages = []conversation.Message{conversation.NewMessage("user", "Keep"), conversation.NewMessage("note", "Private"), conversation.NewMessage("assistant", "Excluded"), conversation.NewMessage("summary", "Summary")}
	d.Context.Excluded = []string{d.Messages[2].ID}
	messages, err := Context(d)
	if err != nil || len(messages) != 3 || messages[2].Role != "system" {
		t.Fatalf("Context: %v %v", messages, err)
	}
	d.Context.IncludeSummaries = false
	d.Context.IncludeSystem = false
	messages, _ = Context(d)
	if len(messages) != 1 || messages[0].Content != "Keep" {
		t.Fatal(messages)
	}
	d.ReadOnly = "Locked"
	if _, err := Context(d); err == nil {
		t.Fatal("Sent locked document")
	}
}
