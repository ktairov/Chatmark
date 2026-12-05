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

type providerHTTPError struct{ Status int }

func (e providerHTTPError) Error() string {
	return fmt.Sprintf("Provider returned HTTP %d", e.Status)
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
		switch resp.StatusCode {
		case 429, 502, 503, 504, 529:
			delay := retryDelay(resp.Header.Get("Retry-After"), time.Now(), attempt)
			if attempt >= 2 || delay > 10*time.Second {
				return nil, providerHTTPError{resp.StatusCode}
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		default:
			// Provider error bodies may contain private request data.
			return nil, providerHTTPError{resp.StatusCode}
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
