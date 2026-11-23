package desktop

import (
	"cmp"
	"context"
	"slices"

	"chatmark/internal/localtools"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"github.com/egoist/mygo/ui"
)

func (a *app) editTaskDraft(draft *taskDraft) {
	a.tasksPage.draft = draft
	draft.skillsLoading = true
	root := a.store.Root
	go func() {
		var skills []localtools.CatalogItem
		session, err := localtools.Open(root, "")
		if err == nil {
			defer session.Close()
			skills, err = session.SkillCatalog(context.Background())
		}
		a.update(func() {
			draft.skillsLoading, draft.skills, draft.skillsError = false, skills, err
		})
	}()
}

func taskModels(p settings.Provider) []string {
	if len(p.Models) == 0 && settings.Value(p.DefaultModel) != "" {
		return []string{*p.DefaultModel}
	}
	return p.Models
}

func (a *app) taskModel(choice modelChoice) (provider.Config, bool) {
	for _, p := range a.preferences.Providers {
		if p.ID == choice.provider && provider.Supported(p.Kind) && slices.Contains(taskModels(p), choice.model) {
			cfg := connection(p)
			cfg.Model = choice.model
			return cfg, true
		}
	}
	return provider.Config{}, false
}

func (a *app) taskExecutionIssue(draft *taskDraft) string {
	task := draft.task
	cfg, configured := a.taskModel(modelChoice{task.ProviderID, task.Model})
	if !configured {
		return "Choose a configured model before saving."
	}
	if profile := a.modelProfiles[modelKey(cfg)]; profile != nil && profile.loading {
		return "Checking model capabilities…"
	}
	mode := cmp.Or(settings.Value(task.ThinkingMode), "auto")
	if !slices.Contains(provider.ThinkingChoices(a.discoveredThinking(cfg)), mode) {
		return "Choose a supported Thinking mode before saving."
	}
	if len(task.SkillIDs) > 0 && draft.skillsLoading {
		return "Loading skills…"
	}
	for _, id := range task.SkillIDs {
		if !slices.ContainsFunc(draft.skills, func(skill localtools.CatalogItem) bool { return skill.ID == id && skill.Content != "" }) {
			return "Remove unavailable skills before saving."
		}
	}
	return ""
}

func (a *app) taskExecution(c *ui.Context, draft *taskDraft, disabled bool) {
	task := &draft.task
	current := modelChoice{task.ProviderID, task.Model}
	var options []modelChoice
	labels := map[modelChoice]string{}
	for _, p := range a.preferences.Providers {
		if provider.Supported(p.Kind) {
			for _, id := range taskModels(p) {
				option := modelChoice{p.ID, id}
				if _, seen := labels[option]; id != "" && !seen {
					options = append(options, option)
					labels[option] = p.Name + " · " + a.catalogModelName(p, id)
				}
			}
		}
	}
	ui.Column(c).FillWidth().Padding(12).Gap(10).Radius(8).Border(1, c.Theme().Border).Children(func() {
		ui.Text(c, a.t("Execution")).FontWeight(650)
		formLabel(c, a.t("Model"))
		c.Key("task-model")
		if valueSelect(c, a.t("Task model"), &current, options, disabled, func(option modelChoice) string {
			if label, ok := labels[option]; ok {
				return label
			}
			if option.model != "" {
				return option.model + " " + a.t("(not configured)")
			}
			return a.t("Choose model")
		}).FillWidth().Changed() {
			task.ProviderID, task.Model = current.provider, current.model
			task.ThinkingMode, draft.errorText = settings.Ptr("auto"), ""
		}
		cfg, configured := a.taskModel(current)
		mode := cmp.Or(settings.Value(task.ThinkingMode), "auto")
		var modes []string
		if configured {
			a.inspectModel(cfg, false, false)
			modes = provider.ThinkingChoices(a.discoveredThinking(cfg))
		}
		formLabel(c, a.t("Thinking"))
		c.Key("task-thinking")
		if namedSelect(c, a.t("Task thinking mode"), &mode, modes, disabled, a.thinkingLabel).FillWidth().Changed() {
			task.ThinkingMode, draft.errorText = settings.Ptr(mode), ""
		}
		if issue := a.taskExecutionIssue(draft); issue != "" {
			ui.Text(c, a.t(issue)).FontSize(12).TextColor(c.Theme().TextMuted).FillWidth()
		}
		tools := task.FilesEnabled || task.WebEnabled
		if ui.Checkbox(c, &tools, a.t("Tools: workspace files, Python and web")).Disabled(disabled).Changed() {
			task.FilesEnabled, task.WebEnabled = tools, tools
		}
		if task.WebEnabled && a.preferences.BraveSearchKey == "" {
			ui.Text(c, a.t("Web search is unavailable without a Brave Search API key. File tools, Python and reading web pages remain available.")).
				FontSize(12).TextColor(c.Theme().TextMuted).FillWidth()
		}
		a.taskSkillChoices(c, draft, disabled)
	})
}

func (a *app) taskSkillChoices(c *ui.Context, draft *taskDraft, disabled bool) {
	ui.Text(c, a.t("Skills")).FontWeight(650)
	if draft.skillsLoading {
		ui.Text(c, a.t("Loading skills…")).FontSize(12)
		return
	}
	if draft.skillsError != nil {
		ui.Text(c, a.t(draft.skillsError.Error())).FontSize(12).TextColor(c.Theme().Danger).FillWidth()
	} else if len(draft.skills) == 0 && len(draft.task.SkillIDs) == 0 {
		ui.Text(c, a.t("No workspace skills.")).FontSize(12).TextColor(c.Theme().TextMuted)
	}
	for _, skill := range draft.skills {
		c.Key(skill.ID)
		ids := draft.task.SkillIDs
		selected := slices.Contains(ids, skill.ID)
		label := skill.Title
		if skill.Content == "" {
			label += a.t(" (unavailable)")
		}
		if ui.Checkbox(c, &selected, label).Disabled(disabled || skill.Content == "").Tooltip(skill.Description).Changed() {
			if selected {
				draft.task.SkillIDs = append(slices.Clone(ids), skill.ID)
			} else {
				draft.task.SkillIDs = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == skill.ID })
			}
			draft.errorText = ""
		}
	}
	for _, id := range draft.task.SkillIDs {
		if slices.ContainsFunc(draft.skills, func(skill localtools.CatalogItem) bool { return skill.ID == id && skill.Content != "" }) {
			continue
		}
		ui.Row(c).Key("missing:" + id).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.t("Unavailable skill:")+" "+id).Grow(1).MinWidth(0).FontSize(12).TextColor(c.Theme().Danger)
			button := a.dialogActionButton(c, a.t("Remove"), "").Label(a.t("Remove") + " · " + id).Disabled(disabled)
			if button.Clicked() {
				draft.task.SkillIDs = slices.DeleteFunc(slices.Clone(draft.task.SkillIDs), func(value string) bool { return value == id })
				draft.errorText = ""
			}
		})
	}
}
