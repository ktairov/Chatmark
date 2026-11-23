package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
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
	if cfg.Kind == "chatgpt" {
		if err := authorizeChatGPT(ctx, &cfg); err != nil {
			return nil, err
		}
	}
	u, err := providerURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	switch cfg.Kind {
	case "ollama":
		u.Path = strings.TrimSuffix(u.Path, "/v1") + "/api/tags"
	default:
		if u.Path == "" && cfg.Kind == "gemini" {
			u.Path = "/v1beta"
		} else if u.Path == "" && cfg.Kind == "anthropic" {
			u.Path = "/v1"
		}
		u.Path += "/models"
	}
	client := providerClient(30 * time.Second)
	defer client.CloseIdleConnections()
	if cfg.Kind == "chatgpt" {
		return readChatGPTCatalog(ctx, client, cfg, u.String())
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
	cursors := map[string]bool{}
	for page := 0; page < 20; page++ {
		payload, err := readModelPage[modelPage](ctx, client, cfg, u.String())
		if err != nil {
			return nil, err
		}
		for _, m := range payload.Data {
			if m.DisplayName != "" {
				m.Name = m.DisplayName
			}
			add(m.ID, m.Name)
		}
		for _, m := range payload.Models {
			if cfg.Kind == "gemini" {
				if slices.Contains(m.Methods, "generateContent") {
					add(strings.TrimPrefix(m.Name, "models/"), m.DisplayName)
				}
				continue
			}
			if m.Model != "" {
				add(m.Model, m.Name)
			} else {
				add(m.Name, m.Name)
			}
		}
		key, next := "", ""
		if cfg.Kind == "gemini" {
			key, next = "pageToken", payload.NextPage
		} else if cfg.Kind == "anthropic" && payload.HasMore {
			key, next = "after_id", payload.LastID
			if next == "" && len(payload.Data) > 0 {
				next = payload.Data[len(payload.Data)-1].ID
			}
		}
		if next == "" {
			slices.SortFunc(models, func(a, b Model) int { return strings.Compare(a.ID, b.ID) })
			return models, nil
		}
		if cursors[next] {
			return nil, errors.New("Provider repeated a model catalog page")
		}
		cursors[next] = true
		query := u.Query()
		query.Set(key, next)
		u.RawQuery = query.Encode()
	}
	return nil, errors.New("Provider model catalog exceeds the page limit")
}

type modelPage struct {
	Data []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
	} `json:"data"`
	Models []struct {
		Name        string   `json:"name"`
		Model       string   `json:"model"`
		DisplayName string   `json:"displayName"`
		Methods     []string `json:"supportedGenerationMethods"`
	} `json:"models"`
	NextPage string `json:"nextPageToken"`
	HasMore  bool   `json:"has_more"`
	LastID   string `json:"last_id"`
}

func readChatGPTCatalog(ctx context.Context, client *http.Client, cfg Config, endpoint string) ([]Model, error) {
	type catalog struct {
		Models []json.RawMessage `json:"models"`
	}
	payload, err := readModelPage[catalog](ctx, client, cfg, endpoint)
	if err != nil {
		return nil, err
	}
	if payload.Models == nil {
		return nil, errors.New("ChatGPT returned an invalid model catalog.")
	}
	models := make([]Model, 0, len(payload.Models))
	seen := make(map[string]bool, len(payload.Models))
	for _, raw := range payload.Models {
		var item struct {
			Slug        string `json:"slug"`
			DisplayName any    `json:"display_name"`
			Visibility  string `json:"visibility"`
		}
		if err := json.Unmarshal(raw, &item); err != nil || item.Visibility != "list" {
			continue
		}
		id := strings.TrimSpace(item.Slug)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		name, _ := item.DisplayName.(string)
		if name = strings.TrimSpace(name); name == "" {
			name = id
		}
		models = append(models, Model{ID: id, Name: name})
	}
	return models, nil
}

func readModelPage[T any](ctx context.Context, client *http.Client, cfg Config, endpoint string) (T, error) {
	var payload T
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return payload, err
	}
	providerHeaders(req, cfg)
	resp, err := client.Do(req)
	if err != nil {
		return payload, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return payload, fmt.Errorf("Model catalog returned HTTP %d", resp.StatusCode)
	}
	const limit = 16 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return payload, err
	}
	if len(data) > limit {
		return payload, errors.New("Model catalog is too large")
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return payload, errors.New("Invalid model catalog JSON")
	}
	return payload, nil
}
