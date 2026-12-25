package desktop

import (
	"context"
	"path/filepath"
	"time"

	"chatmark/internal/provider"
)

type modelProfileKey struct{ id, kind, base, model string }

type modelProfileView struct {
	profile                                                     provider.ModelProfile
	expires, contextExpires                                     time.Time
	loading, unavailable, checkingAllocation, refreshAfterReply bool
	allocated                                                   uint64
}

func modelKey(cfg provider.Config) modelProfileKey {
	return modelProfileKey{cfg.ID, cfg.Kind, cfg.BaseURL, cfg.Model}
}

func (a *app) inspectModel(cfg provider.Config, allocation, force bool) *modelProfileView {
	if cfg.ID == "" || (cfg.BaseURL == "" && cfg.Kind != "chatgpt") || !provider.CanInspectModel(cfg) || a.win == nil && a.dispatch == nil {
		return nil
	}
	key, now := modelKey(cfg), time.Now()
	if a.modelProfiles == nil {
		a.modelProfiles = map[modelProfileKey]*modelProfileView{}
	}
	entry := a.modelProfiles[key]
	if entry == nil {
		entry = &modelProfileView{}
		a.modelProfiles[key] = entry
	}
	if !entry.loading && (force || !now.Before(entry.expires)) {
		entry.loading = true
		if cfg.Kind == "chatgpt" && a.configPath != "" {
			cfg.AuthDirectory = filepath.Dir(a.configPath)
		}
		go func() {
			profile, err := provider.InspectModel(context.Background(), cfg)
			a.update(func() {
				entry.loading, entry.unavailable = false, err != nil
				entry.expires = time.Now().Add(5 * time.Minute)
				if err == nil {
					entry.profile = profile
				} else {
					entry.expires = time.Now().Add(30 * time.Second)
				}
			})
		}()
	}
	if allocation && cfg.Kind == "ollama" {
		if a.live != nil {
			entry.refreshAfterReply = true
		} else if entry.refreshAfterReply {
			entry.refreshAfterReply = false
			entry.contextExpires = time.Time{}
		}
		if !entry.checkingAllocation && (force || !now.Before(entry.contextExpires)) {
			entry.checkingAllocation = true
			go func() {
				size, err := provider.OllamaAllocatedContext(context.Background(), cfg)
				a.update(func() {
					entry.checkingAllocation = false
					entry.contextExpires = time.Now().Add(30 * time.Second)
					entry.allocated = 0
					if err == nil {
						entry.allocated = size
					}
				})
			}()
		}
	}
	return entry
}

func (a *app) discoveredThinking(cfg provider.Config) provider.Config {
	if entry := a.modelProfiles[modelKey(cfg)]; entry != nil && entry.profile.ThinkingModes != nil {
		cfg.ThinkingModes = entry.profile.ThinkingModes
	}
	return cfg
}
