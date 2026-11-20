package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type Model struct{ ID, Name string }

// Models fetches the catalog using saved connection credentials and headers.
// It never changes the user's enabled models or default selection.
func Models(ctx context.Context, cfg Config) ([]Model, error) {
	if !Supported(cfg.Kind) {
		return nil, errors.New("Model discovery for this provider is not yet ported")
	}
	u, err := url.Parse(strings.TrimRight(cfg.BaseURL, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("Invalid provider base URL")
	}
	if cfg.Kind == "ollama" {
		u.Path = strings.TrimSuffix(u.Path, "/v1") + "/api/tags"
	} else {
		u.Path += "/models"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	for key, value := range cfg.Headers {
		req.Header.Set(key, value)
	}
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Model catalog returned HTTP %d", resp.StatusCode)
	}
	const limit = 16 * 1024 * 1024
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errors.New("Model catalog is too large")
	}
	var payload struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, errors.New("Invalid model catalog JSON")
	}
	var models []Model
	seen := map[string]bool{}
	add := func(id, name string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		if name == "" {
			name = id
		}
		models = append(models, Model{id, name})
	}
	for _, m := range payload.Data {
		add(m.ID, m.Name)
	}
	for _, m := range payload.Models {
		if m.Model != "" {
			add(m.Model, m.Name)
		} else {
			add(m.Name, m.Name)
		}
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, nil
}
