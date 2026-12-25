package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

type ModelProfile struct {
	ThinkingModes []string
	ContextLimit  uint64
}

func CanInspectModel(cfg Config) bool {
	return cfg.Model != "" && (cfg.Kind == "chatgpt" || cfg.Kind == "ollama" || cfg.Kind == "openrouter" &&
		cfg.Model != "openrouter/auto" && cfg.Model != "openrouter/free")
}

func InspectModel(ctx context.Context, cfg Config) (ModelProfile, error) {
	if !CanInspectModel(cfg) {
		return ModelProfile{}, nil
	}
	if cfg.Kind == "chatgpt" {
		models, err := Models(ctx, cfg)
		if err != nil {
			return ModelProfile{}, err
		}
		for _, model := range models {
			if model.ID == cfg.Model && model.Profile != nil {
				return *model.Profile, nil
			}
		}
		return ModelProfile{ThinkingModes: []string{}}, nil
	}
	u, err := providerURL(cfg.BaseURL)
	if err != nil {
		return ModelProfile{}, err
	}
	if cfg.Kind == "ollama" {
		u.Path = strings.TrimSuffix(u.Path, "/v1") + "/api/show"
		var payload struct {
			Thinking     struct{ Values []json.RawMessage }
			Capabilities []string
			Info         map[string]json.RawMessage `json:"model_info"`
		}
		body, _ := json.Marshal(map[string]string{"model": cfg.Model})
		if err := modelMetadata(ctx, cfg, http.MethodPost, u.String(), body, &payload); err != nil {
			return ModelProfile{}, err
		}
		var result ModelProfile
		if payload.Thinking.Values != nil || payload.Capabilities != nil && !slices.Contains(payload.Capabilities, "thinking") {
			result.ThinkingModes = []string{"auto"}
			for _, value := range payload.Thinking.Values {
				switch string(value) {
				case "false":
					result.ThinkingModes = appendMode(result.ThinkingModes, "off")
				case "true":
					result.ThinkingModes = appendMode(result.ThinkingModes, "on")
				default:
					var mode string
					if json.Unmarshal(value, &mode) == nil && slices.Contains([]string{"low", "medium", "high", "max"}, mode) {
						result.ThinkingModes = appendMode(result.ThinkingModes, mode)
					}
				}
			}
		}
		for name, value := range payload.Info {
			var limit uint64
			if strings.HasSuffix(name, ".context_length") && json.Unmarshal(value, &limit) == nil {
				result.ContextLimit = max(result.ContextLimit, limit)
			}
		}
		return result, nil
	}
	for segment := range strings.SplitSeq(cfg.Model, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return ModelProfile{}, errors.New("Invalid OpenRouter model ID")
		}
	}
	u.Path += "/model/" + cfg.Model
	type metadata struct {
		Reasoning *struct {
			Mandatory bool
			Efforts   json.RawMessage `json:"supported_efforts"`
		}
	}
	var payload struct {
		metadata
		Data *metadata
	}
	if err := modelMetadata(ctx, cfg, http.MethodGet, u.String(), nil, &payload); err != nil {
		return ModelProfile{}, err
	}
	info := payload.metadata
	if payload.Data != nil {
		info = *payload.Data
	}
	modes := []string{"auto"}
	if info.Reasoning == nil || len(info.Reasoning.Efforts) == 0 {
		return ModelProfile{ThinkingModes: modes}, nil
	}
	var efforts []string
	if err := json.Unmarshal(info.Reasoning.Efforts, &efforts); err != nil {
		return ModelProfile{}, errors.New("Invalid OpenRouter reasoning capabilities")
	}
	if !info.Reasoning.Mandatory {
		modes = append(modes, "off")
	}
	if efforts == nil {
		efforts = []string{"minimal", "low", "medium", "high", "xhigh", "max"}
	}
	for _, effort := range efforts {
		if slices.Contains([]string{"minimal", "low", "medium", "high", "xhigh", "max"}, effort) {
			modes = appendMode(modes, effort)
		}
	}
	return ModelProfile{ThinkingModes: modes}, nil
}

func OllamaAllocatedContext(ctx context.Context, cfg Config) (uint64, error) {
	u, err := providerURL(cfg.BaseURL)
	if err != nil {
		return 0, err
	}
	u.Path = strings.TrimSuffix(u.Path, "/v1") + "/api/ps"
	var payload struct {
		Models []struct {
			Name, Model string
			Context     uint64 `json:"context_length"`
		}
	}
	if err := modelMetadata(ctx, cfg, http.MethodGet, u.String(), nil, &payload); err != nil {
		return 0, err
	}
	for _, model := range payload.Models {
		if model.Name == cfg.Model || model.Name == "" && model.Model == cfg.Model {
			return model.Context, nil
		}
	}
	return 0, nil
}

func appendMode(modes []string, mode string) []string {
	if !slices.Contains(modes, mode) {
		return append(modes, mode)
	}
	return modes
}

func modelMetadata(ctx context.Context, cfg Config, method, endpoint string, body []byte, result any) error {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	providerHeaders(req, cfg)
	client := providerClient(4 * time.Second)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return HTTPError{Status: resp.StatusCode, Kind: "metadata"}
	}
	const limit = 8 << 20
	if data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1)); err == nil && len(data) <= limit {
		if json.Unmarshal(data, result) == nil {
			return nil
		}
	}
	return errors.New("Invalid model metadata")
}
