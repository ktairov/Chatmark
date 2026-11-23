package desktop

import (
	"context"
	"maps"
	"strings"
	"sync"
	"time"

	"chatmark/internal/provider"
	"chatmark/internal/settings"
)

type ollamaCatalog struct {
	connection provider.Config
	models     []provider.Model
}

func (catalog ollamaCatalog) matches(p settings.Provider) bool {
	return p.Kind == "ollama" && catalog.connection.BaseURL == p.BaseURL &&
		catalog.connection.APIKey == p.APIKey && maps.Equal(catalog.connection.Headers, p.Headers)
}

func (a *app) refreshOllamaCatalogs(now time.Time) {
	if a.ollamaDiscovery || !a.ollamaRefresh.IsZero() && now.Sub(a.ollamaRefresh) < 5*time.Second {
		return
	}
	var connections []provider.Config
	for _, p := range a.preferences.Providers {
		if p.Kind == "ollama" && strings.TrimSpace(p.BaseURL) != "" {
			connections = append(connections, connection(p))
		}
	}
	if len(connections) == 0 {
		return
	}
	a.ollamaDiscovery, a.ollamaRefresh = true, now
	go func() {
		var wg sync.WaitGroup
		results := make([]ollamaCatalog, len(connections))
		for i, cfg := range connections {
			wg.Go(func() {
				timeout := time.Duration(max(1, min(5, cfg.TimeoutSeconds))) * time.Second
				ctx, cancel := context.WithTimeout(context.Background(), timeout)
				defer cancel()
				models, err := provider.Models(ctx, cfg)
				if err == nil {
					results[i] = ollamaCatalog{cfg, models}
				}
			})
		}
		wg.Wait()
		available := make(map[string]ollamaCatalog)
		for _, catalog := range results {
			if catalog.connection.ID != "" {
				available[catalog.connection.ID] = catalog
			}
		}
		a.update(func() {
			a.ollamaDiscovery = false
			a.ollamaCatalogs = make(map[string]ollamaCatalog, len(available))
			for _, p := range a.preferences.Providers {
				if catalog, ok := available[p.ID]; ok && catalog.matches(p) {
					a.ollamaCatalogs[p.ID] = catalog
				}
			}
		})
	}()
}

func (a *app) settingsProviderCatalog(p settings.Provider) []provider.Model {
	if p.Kind != "ollama" {
		return a.catalogs[p.ID]
	}
	if catalog, ok := a.ollamaDraftCatalogs[p.ID]; ok && catalog.matches(p) {
		return catalog.models
	}
	if catalog, ok := a.ollamaCatalogs[p.ID]; ok && catalog.matches(p) {
		return catalog.models
	}
	return nil
}

func (a *app) rememberOllamaCatalog(catalog ollamaCatalog) {
	id := catalog.connection.ID
	if a.ollamaDraftCatalogs == nil {
		a.ollamaDraftCatalogs = make(map[string]ollamaCatalog)
	}
	a.ollamaDraftCatalogs[id] = catalog
	for _, p := range a.preferences.Providers {
		if p.ID == id && catalog.matches(p) {
			if a.ollamaCatalogs == nil {
				a.ollamaCatalogs = make(map[string]ollamaCatalog)
			}
			a.ollamaCatalogs[id] = catalog
			return
		}
	}
}
