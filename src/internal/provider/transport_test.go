package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStreamIdleDeadlineIgnoresHeartbeatsAndPartialFrames(t *testing.T) {
	for _, frame := range []string{"", ": keepalive\n\n", "data: {\"type\":\"ping\"}\n\n", "data: {\"choices\":", "data: {\"choices\":[{\"delta\":{}}]}\n\n"} {
		t.Run(fmt.Sprintf("frame=%q", frame), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				ticker := time.NewTicker(20 * time.Millisecond)
				defer ticker.Stop()
				for {
					select {
					case <-r.Context().Done():
						return
					case <-ticker.C:
						fmt.Fprint(w, frame)
						w.(http.Flusher).Flush()
					}
				}
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			body, err := streamRequestWithInactivity(ctx, Config{}, server.URL, nil, 150*time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			defer body.Close()
			done := false
			err = readSSE(body, withStreamProgress(body, func(string) error { return nil }), &done)
			if !errors.Is(err, errStreamIdle) || !transientStreamError(err) {
				t.Fatalf("Expected retryable idle timeout, got %v", err)
			}
		})
	}
}

func TestStreamProgressExtendsIdleDeadline(t *testing.T) {
	for _, frame := range []string{
		`{"choices":[{"delta":{"reasoning_content":"thinking"}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"fragment"}}]}}]}`,
		`{"message":{"thinking":"thinking"},"done":false}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"fragment"}}`,
		`{"candidates":[{"content":{"parts":[{"text":"thinking","thought":true}]}}]}`,
	} {
		t.Run(frame, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ticker := time.NewTicker(40 * time.Millisecond)
				defer ticker.Stop()
				for range 8 {
					select {
					case <-r.Context().Done():
						return
					case <-ticker.C:
						fmt.Fprintf(w, "data: %s\n\n", frame)
						w.(http.Flusher).Flush()
					}
				}
				fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			body, err := streamRequestWithInactivity(ctx, Config{}, server.URL, nil, 200*time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			defer body.Close()
			done, events := false, 0
			err = readSSE(body, withStreamProgress(body, func(raw string) error {
				if raw == "[DONE]" {
					done = true
					return nil
				}
				if !json.Valid([]byte(raw)) {
					t.Fatal("Invalid test frame")
				}
				events++
				return nil
			}), &done)
			if err != nil || events != 8 || !done {
				t.Fatalf("Active stream interrupted: events=%d, done=%v, err=%v", events, done, err)
			}
		})
	}
}

func TestStreamStopPreservesCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	body, err := streamRequestWithInactivity(ctx, Config{}, server.URL, nil, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	cancel()
	_, err = body.Read(make([]byte, 1))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Expected user cancellation, got %v", err)
	}
}
