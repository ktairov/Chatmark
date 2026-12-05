package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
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
	client *http.Client
}

func (r responseBody) Close() error {
	err := r.ReadCloser.Close()
	r.client.CloseIdleConnections()
	return err
}

func streamRequest(ctx context.Context, cfg Config, endpoint string, payload any) (io.ReadCloser, error) {
	timeout := streamTimeout(cfg, 0)
	if cfg.Kind == "chatgpt" {
		// ChatGPT Plan sets an inactivity deadline on the request context.
		timeout = 0
	}
	client := providerClient(timeout)
	body, err := startStream(ctx, client, cfg, endpoint, payload)
	if err != nil {
		client.CloseIdleConnections()
		return nil, err
	}
	return responseBody{body, client}, nil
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
			delay := retryDelay(resp.Header.Get("Retry-After"), time.Now(), attempt)
			if attempt >= 2 || delay > 10*time.Second {
				return nil, HTTPError{Status: resp.StatusCode}
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		} else {
			// Provider error bodies may contain private request data.
			return nil, HTTPError{Status: resp.StatusCode}
		}
	}
}

func retryDelay(value string, now time.Time, attempt int) time.Duration {
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, date.Sub(now))
	}
	return time.Duration(attempt+1) * 300 * time.Millisecond
}
