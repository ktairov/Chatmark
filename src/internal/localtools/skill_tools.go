package localtools

import (
	"context"
	"errors"
	"strings"
)

type skillToolSummary struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Revision    string `json:"revision,omitempty"`
}

func (s *Session) skillTool(ctx context.Context, name string, a args) (any, error) {
	if s.DisableFiles {
		return nil, errors.New("Workspace files are unavailable")
	}
	switch name {
	case "list_skills":
		items, err := s.SkillCatalog(ctx)
		if err != nil {
			return nil, err
		}
		query := strings.ToLower(strings.TrimSpace(a.Query))
		matches := make([]skillToolSummary, 0, len(items))
		for _, item := range items {
			if item.Revision != "" && strings.Contains(strings.ToLower(item.ID+" "+item.Title+" "+item.Description), query) {
				matches = append(matches, skillToolSummary{ID: item.ID, Title: item.Title, Description: item.Description})
			}
		}
		return slicePage(matches, a, 15), nil
	case "read_skill":
		return s.ReadSkill(a.ID)
	case "create_skill", "update_skill":
		if !s.AllowChanges || s.Protected {
			return nil, errors.New("Skill changes were not authorized")
		}
		if a.Markdown == nil {
			return nil, errors.New("SKILL.md is required")
		}
		revision := ""
		if name == "update_skill" {
			revision = a.Revision
			if revision == "" {
				return nil, errors.New("Read the skill and provide its expected revision before updating")
			}
		}
		saved, err := s.SaveSkill(ctx, a.ID, *a.Markdown, revision)
		if err != nil {
			return nil, err
		}
		return skillToolSummary{ID: saved.ID, Title: saved.Title, Description: saved.Description, Revision: saved.Revision}, nil
	}
	return nil, errors.New("Tool is unavailable")
}
