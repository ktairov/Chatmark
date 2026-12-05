package provider

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStreamingRequestMatchesJSON(t *testing.T) {
	text := strings.Repeat("Unicode λ🙂 \\ \" \n <>&\u2028\u2029", 4096) + string([]byte{0xff})
	payload := map[string]any{"text": text, "parts": []any{nil, true, 123, json.Number("1e99"), json.Number(""), json.RawMessage(`{"tool":"<>&"}`), map[string]string{"key": "value"}}, "image": joinedString{"data:image/png;base64,", strings.Repeat("abcd", 65536)}}
	expected, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	body := requestBody(payload)
	defer body.Close()
	actual, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	if string(actual) != string(expected) {
		t.Fatal("Streaming JSON differs from encoding/json")
	}
}

func TestStreamingRequestRetriesReplayTheWholeBody(t *testing.T) {
	var attempts atomic.Int32
	payload := map[string]string{"content": strings.Repeat("Retry λ", 16384)}
	expected, _ := json.Marshal(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != string(expected) {
			t.Errorf("Incomplete request: %v", err)
		}
		if attempts.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(503)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	response, err := streamRequest(ctx, Config{}, server.URL, payload)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Close()
	data, err := io.ReadAll(response)
	if err != nil || string(data) != "ok" || attempts.Load() != 2 {
		t.Fatalf("Replay: %q, %v, attempts=%d", data, err, attempts.Load())
	}
}

func TestStreamingRequestCloseUnblocksWriter(t *testing.T) {
	body := requestBody(map[string]string{"large": strings.Repeat("x", 1<<20)})
	if err := body.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := body.Read(make([]byte, 1)); err != io.ErrClosedPipe {
		t.Fatalf("Closed pipe: %v", err)
	}
}

func BenchmarkStreamingRequest(b *testing.B) {
	payload := map[string]string{"image": strings.Repeat("abcd", 1<<20)}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		body := requestBody(payload)
		if _, err := io.Copy(io.Discard, body); err != nil {
			b.Fatal(err)
		}
		body.Close()
	}
}

// Keep the former whole-payload strategy as a benchmark baseline only.
func BenchmarkBufferedRequest(b *testing.B) {
	payload := map[string]string{"image": strings.Repeat("abcd", 1<<20)}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := json.Marshal(payload); err != nil {
			b.Fatal(err)
		}
	}
}

type requestCustom string

func (s *requestCustom) MarshalJSON() ([]byte, error) { return json.Marshal("custom:" + string(*s)) }

func TestStreamingRequestPreservesPointerMarshalersAndErrors(t *testing.T) {
	value := requestCustom("value")
	var absent *requestCustom
	payload := []any{&value, absent}
	expected, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	body := requestBody(payload)
	actual, err := io.ReadAll(body)
	body.Close()
	if err != nil || string(actual) != string(expected) {
		t.Fatalf("Custom marshaler: %q %v", actual, err)
	}
	body = requestBody(map[string]any{"invalid": math.NaN()})
	defer body.Close()
	if _, err := io.ReadAll(body); err == nil {
		t.Fatal("Serialization failure was lost")
	}
}
