package localtools

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
)

type CatalogItem struct {
	ID, Title, Description, Content, Scope string
	Tags                                   []string
	Revision, SourceChat, SourceMessage    string
	Owner, CreatedAt, UpdatedAt            string
}

func catalogMemory(item memoryEntry) CatalogItem {
	return CatalogItem{ID: item.ID, Title: item.Title, Scope: item.Scope, Tags: item.Tags, Content: item.Content,
		Revision: item.Revision, SourceChat: item.Source.ConversationID, SourceMessage: item.Source.MessageID,
		Owner: item.ConversationID, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt}
}

func (s *Session) savedMemory(id string) (memoryEntry, error) {
	return s.readMemory(id, func(entry memoryEntry) bool {
		return entry.Scope == "workspace" && entry.ConversationID == "" ||
			entry.Scope == "conversation" && memoryID.MatchString(entry.ConversationID)
	})
}

// UpdateSavedMemory is invoked by the local settings editor.
func (s *Session) UpdateSavedMemory(ctx context.Context, item CatalogItem) (CatalogItem, error) {
	saved, err := s.mutateMemory(ctx, args{ID: item.ID, Revision: item.Revision, Title: item.Title, Tags: item.Tags, Content: &item.Content}, false, true)
	return catalogMemory(saved), err
}

// DeleteSavedMemory removes the exact revision selected in local settings.
func (s *Session) DeleteSavedMemory(ctx context.Context, item CatalogItem) error {
	_, err := s.mutateMemory(ctx, args{ID: item.ID, Revision: item.Revision}, true, true)
	return err
}

func (s *Session) SkillCatalog(ctx context.Context) ([]CatalogItem, error) {
	entries, err := s.directoryEntries(skillBase)
	if err != nil {
		return nil, err
	}
	if len(entries) > 2000 {
		return nil, errors.New("Skill catalog is too large")
	}
	var items []CatalogItem
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.IsDir() {
			continue
		}
		item, body, err := s.skill(entry.Name())
		if err == nil {
			items = append(items, CatalogItem{ID: item.ID, Title: item.Name, Description: item.Description, Content: body})
		} else {
			items = append(items, CatalogItem{ID: entry.Name(), Title: entry.Name(), Description: err.Error()})
		}
	}
	return items, nil
}

// MemoryCatalog is for local settings. Model tools still filter by the current conversation.
func (s *Session) MemoryCatalog(ctx context.Context) ([]CatalogItem, error) {
	entries, err := s.directoryEntries(memoryBase)
	if err != nil {
		return nil, err
	}
	if len(entries) > 2000 {
		return nil, errors.New("Memory catalog is too large")
	}
	var items []CatalogItem
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		item, err := s.savedMemory(strings.TrimSuffix(entry.Name(), ".md"))
		if err == nil {
			items = append(items, catalogMemory(item))
		}
	}
	return items, nil
}

const skillConfigPath = skillBase + "/config.json"

type skillConfig struct {
	DefaultIDs []string `json:"default_skill_ids"`
}

func (s *Session) DefaultSkills() ([]string, error) {
	if _, err := s.root.Lstat(skillConfigPath); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	text, err := s.text(skillConfigPath, 4096)
	if err != nil {
		return nil, err
	}
	var config skillConfig
	if err := json.Unmarshal([]byte(text), &config); err != nil {
		return nil, err
	}
	if len(config.DefaultIDs) > 8 {
		return nil, errors.New("Choose at most 8 default skills.")
	}
	return config.DefaultIDs, nil
}

func (s *Session) SaveDefaultSkills(ctx context.Context, ids []string) error {
	if len(ids) > 8 {
		return errors.New("Choose at most 8 default skills.")
	}
	if ids == nil {
		ids = []string{}
	}
	data, err := json.MarshalIndent(skillConfig{DefaultIDs: ids}, "", "  ")
	if err != nil {
		return err
	}
	return s.atomicText(ctx, skillConfigPath, string(data)+"\n", false)
}
