package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"chatmark/internal/conversation"
)

func providerURL(base string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, errors.New("Base URL must be an HTTP(S) endpoint without credentials, query or fragment")
	}
	return u, nil
}

func providerHeaders(req *http.Request, cfg Config) {
	if cfg.Kind != "chatgpt" {
		for key, value := range cfg.Headers {
			req.Header.Set(key, value)
		}
	}
	switch cfg.Kind {
	case "anthropic":
		if req.Header.Get("anthropic-version") == "" {
			req.Header.Set("anthropic-version", "2023-06-01")
		}
		if cfg.APIKey != "" {
			req.Header.Set("x-api-key", cfg.APIKey)
		}
	case "gemini":
		if cfg.APIKey != "" {
			req.Header.Set("x-goog-api-key", cfg.APIKey)
		}
	default:
		if cfg.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
		}
	}
}

func providerClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport:     &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 45 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       timeout,
	}
}

// HTTPError reports a provider HTTP status without retaining response bodies,
// which may contain private request data. Kind identifies the failed operation.
type HTTPError struct {
	Status int
	Kind   string
}

func (e HTTPError) Error() string {
	label := "Provider"
	switch e.Kind {
	case "catalog":
		label = "Model catalog"
	case "metadata":
		label = "Model metadata"
	}
	return fmt.Sprintf("%s returned HTTP %d", label, e.Status)
}

// SetMessageError preserves HTTP classification alongside the display text.
func SetMessageError(message *conversation.Message, err error) {
	message.Error, message.HTTPStatus, message.HTTPKind = err.Error(), 0, ""
	var status HTTPError
	if errors.As(err, &status) {
		message.HTTPStatus, message.HTTPKind = status.Status, status.Kind
	}
}

// MessageError restores typed diagnostics. The exact legacy spelling is only
// decoded here, at the boundary for conversations saved before typed errors.
func MessageError(message conversation.Message) error {
	if message.HTTPStatus != 0 {
		return HTTPError{Status: message.HTTPStatus, Kind: message.HTTPKind}
	}
	if value, ok := strings.CutPrefix(message.Error, "Provider returned HTTP "); ok && len(value) == 3 {
		if code, err := strconv.Atoi(value); err == nil && code >= 100 && code <= 599 {
			return HTTPError{Status: code}
		}
	}
	return errors.New(message.Error)
}

func transientStatus(code int) bool {
	switch code {
	case 429, 502, 503, 504, 529:
		return true
	}
	return false
}

type responseBody struct {
	io.ReadCloser
	client     *http.Client
	ctx        context.Context
	cancel     context.CancelCauseFunc
	mu         sync.Mutex
	timer      *time.Timer
	deadline   time.Time
	inactivity time.Duration
}

var errStreamIdle = interruptedStreamError{"Provider stream stopped making progress before completion."}

func (r *responseBody) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if cause := context.Cause(r.ctx); cause != nil {
		return n, cause
	}
	return n, err
}

func (r *responseBody) progress() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deadline = time.Now().Add(r.inactivity)
}

func (r *responseBody) Close() error {
	r.mu.Lock()
	if r.timer != nil {
		r.timer.Stop()
	}
	r.cancel(nil)
	r.mu.Unlock()
	err := r.ReadCloser.Close()
	r.client.CloseIdleConnections()
	return err
}

func streamRequest(ctx context.Context, cfg Config, endpoint string, payload any) (io.ReadCloser, error) {
	return streamRequestWithInactivity(ctx, cfg, endpoint, payload, streamTimeout(cfg, 120*time.Second))
}

func streamRequestWithInactivity(ctx context.Context, cfg Config, endpoint string, payload any, inactivity time.Duration) (io.ReadCloser, error) {
	request, cancel := context.WithCancelCause(ctx)
	timeout := streamTimeout(cfg, 0)
	if cfg.Kind == "chatgpt" {
		// ChatGPT Plan sets an inactivity deadline on the request context.
		timeout = 0
	}
	client := providerClient(timeout)
	body, err := startStream(request, client, cfg, endpoint, payload)
	if err != nil {
		cancel(nil)
		client.CloseIdleConnections()
		return nil, err
	}
	response := &responseBody{ReadCloser: body, client: client, ctx: request, cancel: cancel, inactivity: inactivity}
	if cfg.Kind != "chatgpt" {
		response.progress()
		response.mu.Lock()
		response.timer = time.AfterFunc(inactivity, func() {
			response.mu.Lock()
			defer response.mu.Unlock()
			if request.Err() != nil {
				return
			}
			if remaining := time.Until(response.deadline); remaining > 0 {
				response.timer.Reset(remaining)
			} else {
				cancel(errStreamIdle)
			}
		})
		response.mu.Unlock()
	}
	return response, nil
}

// Only complete, decoded protocol progress extends the idle window. Comments,
// ping events and incomplete frames cannot keep a stalled response alive.
func withStreamProgress(body io.Reader, consume func(string) error) func(string) error {
	return func(raw string) error {
		if err := consume(raw); err != nil {
			return err
		}
		if response, ok := body.(*responseBody); ok && streamEventMadeProgress(raw) {
			response.progress()
		}
		return nil
	}
}

func streamEventMadeProgress(raw string) bool {
	if raw == "[DONE]" {
		return true
	}
	type delta struct {
		Content        string            `json:"content"`
		Role           string            `json:"role"`
		Reasoning      string            `json:"reasoning"`
		OtherReasoning string            `json:"reasoning_content"`
		Thinking       string            `json:"thinking"`
		Calls          []json.RawMessage `json:"tool_calls"`
	}
	var event struct {
		Type    string `json:"type"`
		Choices []struct {
			Delta  delta   `json:"delta"`
			Finish *string `json:"finish_reason"`
		} `json:"choices"`
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text      string           `json:"text"`
					Call      *json.RawMessage `json:"functionCall"`
					Signature string           `json:"thoughtSignature"`
				} `json:"parts"`
			} `json:"content"`
			Finish string `json:"finishReason"`
		} `json:"candidates"`
		Message delta `json:"message"`
		Done    bool  `json:"done"`
		Delta   struct {
			Text, Thinking, Signature string
			Input                     string `json:"partial_json"`
			Stop                      string `json:"stop_reason"`
		} `json:"delta"`
	}
	if json.Unmarshal([]byte(raw), &event) != nil {
		return false
	}
	hasDelta := func(d delta) bool {
		return d.Content != "" || d.Role != "" || d.Reasoning != "" || d.OtherReasoning != "" || d.Thinking != "" || len(d.Calls) > 0
	}
	if event.Done || hasDelta(event.Message) {
		return true
	}
	for _, choice := range event.Choices {
		if hasDelta(choice.Delta) || choice.Finish != nil {
			return true
		}
	}
	for _, candidate := range event.Candidates {
		if candidate.Finish != "" && candidate.Finish != "FINISH_REASON_UNSPECIFIED" {
			return true
		}
		for _, part := range candidate.Content.Parts {
			if part.Text != "" || part.Call != nil || part.Signature != "" {
				return true
			}
		}
	}
	switch event.Type {
	case "message_start", "content_block_start", "content_block_stop", "message_stop":
		return true
	case "content_block_delta", "message_delta":
		return event.Delta.Text != "" || event.Delta.Thinking != "" || event.Delta.Signature != "" || event.Delta.Input != "" || event.Delta.Stop != ""
	}
	return false
}

func streamTimeout(cfg Config, fallback time.Duration) time.Duration {
	if cfg.TimeoutSeconds > 0 && cfg.TimeoutSeconds <= 86400 {
		return time.Duration(cfg.TimeoutSeconds) * time.Second
	}
	return fallback
}

func startStream(ctx context.Context, client *http.Client, cfg Config, endpoint string, payload any) (io.ReadCloser, error) {
	for attempt := 0; ; attempt++ {
		body := requestBody(payload)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
		if err != nil {
			body.Close()
			return nil, err
		}
		req.GetBody = func() (io.ReadCloser, error) { return requestBody(payload), nil }
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		providerHeaders(req, cfg)
		resp, err := client.Do(req)
		_ = body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp.Body, nil
		}
		_ = resp.Body.Close()
		if transientStatus(resp.StatusCode) {
			allowed, err := httpRetryPolicy.wait(ctx, resp.Header.Get("Retry-After"), attempt)
			if err != nil {
				return nil, err
			}
			if !allowed {
				return nil, HTTPError{Status: resp.StatusCode}
			}
		} else {
			// Provider error bodies may contain private request data.
			return nil, HTTPError{Status: resp.StatusCode}
		}
	}
}
