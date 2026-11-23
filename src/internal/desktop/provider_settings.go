package desktop

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"github.com/egoist/mygo/ui"
)

var providerTypes = map[string]string{
	"ollama": "Ollama", "openai": "OpenAI", "openrouter": "OpenRouter", "openai_compatible": "OpenAI-compatible",
	"anthropic": "Anthropic Claude", "gemini": "Google Gemini", "chatgpt": "ChatGPT Plan",
}

func (a *app) addSettingsProvider() {
	if !a.flushProviderFields() {
		return
	}
	p := settings.NewProvider()
	p.ID = conversation.ID()
	a.settingsDraft.Providers = append(a.settingsDraft.Providers, p)
	a.settingsProvider = len(a.settingsDraft.Providers) - 1
	a.editProviderFields()
	a.providerQuery, a.providerManualModel = "", ""
	a.providerEditorOpen, a.providerAdvanced = true, false
}

func (a *app) providerSettings(c *ui.Context, draft *settings.Settings, disabled bool) {
	t := c.Theme()
	a.settingsHint(c, "Add a connection, then choose only the models you use.")
	a.settingsRow(c, "Default model for new conversations", "", func() {
		a.defaultModelSettings(c, draft, disabled)
	})
	ui.Row(c).FillWidth().MinHeight(310).Radius(9).Border(1, t.Border).Clip().Children(func() {
		ui.Column(c).Width(178).Shrink(0).AlignSelf(ui.Stretch).Padding(7).Gap(4).Background(t.Surface).
			BorderEndWidth(1).BorderColor(t.Border).Children(func() {
			for index, p := range draft.Providers {
				row := ui.ButtonBase(c).Key(p.ID).Label(p.Name).FillWidth().Height(49).Padding(7).
					Gap(5).Radius(6).AlignItems(ui.Center).Justify(ui.Start).Disabled(disabled)
				if index == a.settingsProvider || row.Hovered() {
					row.Background(t.Selection)
				}
				row.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, p.Name).FontSize(12).FontWeight(650).SingleLine().Ellipsis("…")
						ui.Text(c, fmt.Sprintf("%s · %d %s", providerTypes[p.Kind], len(p.Models), a.t("selected"))).
							FontSize(10).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
					})
					ui.Icon(c, iconChevronRight).Size(13, 13).Shrink(0).TextColor(t.TextMuted)
				})
				if row.Clicked() && index != a.settingsProvider && a.flushProviderFields() {
					a.settingsProvider = index
					a.providerQuery, a.providerManualModel = "", ""
					a.editProviderFields()
				}
			}
			if len(draft.Providers) == 0 {
				a.settingsHint(c, "No providers yet. Add one to get started.")
			}
		})
		if a.settingsProvider < len(draft.Providers) {
			p := &draft.Providers[a.settingsProvider]
			c.Key(p.ID)
			ui.Column(c).Grow(1).MinWidth(0).Padding(13).Gap(8).Children(func() {
				a.providerDetails(c, draft, p, disabled)
			})
		}
	})
}

func (a *app) defaultModelSettings(c *ui.Context, draft *settings.Settings, disabled bool) {
	choices := []string{""}
	labels := map[string]string{"": a.t("Choose when starting a chat")}
	var current string
	for _, p := range draft.Providers {
		models := p.Models
		if id := settings.Value(draft.DefaultModel); p.ID == settings.Value(draft.DefaultProvider) && id != "" && !slices.Contains(models, id) {
			models = append(slices.Clone(models), id)
		}
		for _, model := range models {
			id := p.ID + "\x00" + model
			choices = append(choices, id)
			labels[id] = modelDisplayName(p, model) + " · " + p.Name
			if p.ID == settings.Value(draft.DefaultProvider) && model == settings.Value(draft.DefaultModel) {
				current = id
			}
		}
	}
	width, _ := c.Size()
	c.Key("default-model-choice")
	if namedSelect(c, a.t("Default model"), &current, choices, disabled, func(id string) string { return labels[id] }).Width(min(470, max(210, width-550))).Changed() {
		id, model, _ := strings.Cut(current, "\x00")
		draft.DefaultProvider, draft.DefaultModel = settings.Ptr(id), settings.Ptr(model)
	}
}

func (a *app) providerDetails(c *ui.Context, draft *settings.Settings, p *settings.Provider, disabled bool) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(7).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, p.Name).FontSize(14).FontWeight(650)
			ui.Text(c, p.BaseURL).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…").Tooltip(p.BaseURL)
		})
		if a.actionButton(c, a.t("Configure"), "").Height(32).FontSize(13).Disabled(disabled).Clicked() {
			a.providerEditorOpen, a.providerAdvanced = true, false
		}
	})
	if p.Kind == "chatgpt" {
		a.chatGPTAccount(c, p.ID, disabled)
	}
	if !provider.Supported(p.Kind) {
		ui.Text(c, a.t("This provider's inference protocol is not yet ported")).FontSize(12).TextColor(t.Warning)
	}
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		c.Key("model-search")
		textControl(c, a.t("Search models"), &a.providerQuery).Placeholder(a.t("Search available models…")).Grow(1).MinWidth(0).Disabled(disabled)
		if iconButton(c, a.t("Refresh model catalog"), iconRefresh).Disabled(disabled || p.BaseURL == "" || !provider.Supported(p.Kind)).Clicked() {
			a.fetchSettingsCatalog()
		}
	})
	discovered := a.settingsProviderCatalog(*p)
	models := providerSettingsModels(*p, discovered)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf("%d %s", len(p.Models), a.t("selected"))).Grow(1).FontSize(11).TextColor(t.TextMuted)
		if len(discovered) == 0 && quietButton(c, a.t("Load catalog")).Disabled(disabled || p.BaseURL == "" || !provider.Supported(p.Kind)).Clicked() {
			a.fetchSettingsCatalog()
		}
	})
	const rowHeight, rowGap, listPadding = 32, 3, 4
	query := strings.ToLower(a.providerQuery)
	hasModels := len(models) > 0
	matches := slices.DeleteFunc(models, func(model provider.Model) bool {
		return !strings.Contains(strings.ToLower(model.Name+" "+model.ID), query)
	})
	_, height := c.Size()
	viewportHeight := min(218, max(140, height*.24))
	catalog := ui.Scroll(c).FillWidth().Height(viewportHeight).BorderWidth(1, 0, 1).BorderColor(t.Border)
	totalHeight := len(matches)*(rowHeight+rowGap) - rowGap + 2*listPadding + 2
	if float32(totalHeight) > viewportHeight {
		catalog.PaddingEnd(scrollbarGutter(c))
	}
	catalog.Children(func() {
		ui.Column(c).FillWidth().Padding(listPadding, 0).Gap(rowGap).Children(func() {
			for _, model := range matches {
				selected := slices.Contains(p.Models, model.ID)
				c.Key(model.ID)
				ui.Row(c).Height(rowHeight).FillWidth().AlignItems(ui.Center).Padding(0, 5).BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
					if ui.Checkbox(c, &selected, model.Name).Grow(1).FontSize(12).Disabled(disabled).Changed() {
						a.toggleProviderModel(draft, p, model, selected)
					}
					if selected {
						ui.Icon(c, iconCheck).Size(13, 13).TextColor(t.Accent)
					}
				})
			}
			if len(matches) == 0 {
				message := "No models match this search."
				if !hasModels {
					message = "Load the catalog to choose models from this provider."
				}
				a.settingsHint(c, message)
			}
		})
	})
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		c.Key("manual-model")
		textControl(c, a.t("Model ID"), &a.providerManualModel).Placeholder(a.t("Or enter a model ID manually")).Grow(1).MinWidth(0).Disabled(disabled)
		model := strings.TrimSpace(a.providerManualModel)
		if a.actionButton(c, a.t("Add"), "").Height(36).FontSize(13).Disabled(disabled || model == "").Clicked() {
			a.toggleProviderModel(draft, p, provider.Model{ID: model}, true)
			a.providerManualModel = ""
		}
	})
	if len(p.Models) > 0 {
		current := settings.Value(p.DefaultModel)
		c.Key("preferred-model")
		formLabel(c, a.t("Preferred model for this provider"))
		if namedSelect(c, a.t("Provider default model"), &current, append([]string{""}, p.Models...), disabled, func(id string) string {
			if id == "" {
				return a.t("No preference")
			}
			return modelDisplayName(*p, id)
		}).FillWidth().Changed() {
			p.DefaultModel = settings.Ptr(current)
		}
		a.contextOverrides(c, p, disabled)
	}
}

func providerSettingsModels(p settings.Provider, catalog []provider.Model) []provider.Model {
	models := make([]provider.Model, 0, len(catalog)+len(p.Models))
	seen := make(map[string]bool, cap(models))
	for _, model := range catalog {
		if model.Name == "" || model.Name == model.ID {
			model.Name = modelDisplayName(p, model.ID)
		}
		models = append(models, model)
		seen[model.ID] = true
	}
	for _, id := range p.Models {
		if !seen[id] {
			models = append(models, provider.Model{ID: id, Name: modelDisplayName(p, id)})
			seen[id] = true
		}
	}
	if p.Kind != "chatgpt" {
		slices.SortFunc(models, func(left, right provider.Model) int {
			return strings.Compare(strings.ToLower(left.Name), strings.ToLower(right.Name))
		})
	}
	return models
}

func (a *app) contextOverrides(c *ui.Context, p *settings.Provider, disabled bool) {
	button := quietButton(c, a.t("Context window overrides")).Expanded(a.contextOverridesOpen).Disabled(disabled)
	if button.Clicked() {
		a.contextOverridesOpen = !a.contextOverridesOpen
	}
	if !a.contextOverridesOpen {
		return
	}
	a.settingsHint(c, "Optional fallback when the provider does not report its allocated context. Tokens, not characters.")
	for _, model := range p.Models {
		c.Key("context:" + model)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, model).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(model)
			value := ""
			if limit := p.ContextWindows[model]; limit > 0 {
				value = strconv.FormatUint(limit, 10)
			}
			label := strings.ReplaceAll(a.t("Context window for {value0}"), "{value0}", model)
			if textControl(c, label, &value).Width(105).Placeholder(a.t("Unknown")).Disabled(disabled).Changed() {
				if limit, err := strconv.ParseUint(strings.TrimSpace(value), 10, 53); err == nil && limit > 0 {
					if p.ContextWindows == nil {
						p.ContextWindows = map[string]uint64{}
					}
					p.ContextWindows[model] = limit
				} else {
					delete(p.ContextWindows, model)
				}
			}
		})
	}
}

func (a *app) toggleProviderModel(draft *settings.Settings, p *settings.Provider, entry provider.Model, selected bool) {
	model := entry.ID
	if selected {
		if !slices.Contains(p.Models, model) {
			p.Models = append(p.Models, model)
		}
		rememberModelName(p, entry)
	} else {
		delete(p.ModelNames, model)
		p.Models = slices.DeleteFunc(p.Models, func(id string) bool { return id == model })
		if settings.Value(p.DefaultModel) == model {
			p.DefaultModel = nil
		}
		if settings.Value(draft.DefaultProvider) == p.ID && settings.Value(draft.DefaultModel) == model {
			draft.DefaultProvider, draft.DefaultModel = nil, nil
		}
	}
}

func rememberModelName(p *settings.Provider, model provider.Model) {
	name := strings.TrimSpace(model.Name)
	if name == "" || name == model.ID {
		return
	}
	if p.ModelNames == nil {
		p.ModelNames = map[string]string{}
	}
	p.ModelNames[model.ID] = name
}

func (a *app) providerEditor(c *ui.Context, draft *settings.Settings, disabled bool) {
	if a.settingsProvider >= len(draft.Providers) {
		return
	}
	p := &draft.Providers[a.settingsProvider]
	close := func() {
		if a.flushProviderFields() {
			a.providerEditorOpen = false
		}
	}
	a.dialog(c, a.t("Configure provider"), 500, 0, disabled, close, func() {
		ui.Scroll(c).FillWidth().MaxHeight(420).Children(func() {
			dialogBody(c, func() {
				previousKind := p.Kind
				choice(c, a.t("Provider type"), &p.Kind, []string{"ollama", "openai", "openrouter", "openai_compatible", "anthropic", "gemini", "chatgpt"}, disabled,
					func(id string) string { return providerTypes[id] })
				if p.Kind != previousKind {
					bases := map[string]string{"ollama": "http://localhost:11434", "openai": "https://api.openai.com/v1", "openrouter": "https://openrouter.ai/api/v1", "anthropic": "https://api.anthropic.com/v1", "gemini": "https://generativelanguage.googleapis.com/v1beta", "chatgpt": "https://api.openai.com/v1"}
					if p.BaseURL == bases[previousKind] || p.BaseURL == "" {
						p.BaseURL = bases[p.Kind]
					}
					p.Local = p.Kind == "ollama"
					p.ModelNames = nil
					delete(a.catalogs, p.ID)
				}
				field(c, a.t("Connection name"), &p.Name, disabled, false)
				field(c, a.t("Base URL"), &p.BaseURL, disabled || p.Kind == "chatgpt", false)
				if p.Kind != "ollama" && p.Kind != "chatgpt" {
					field(c, a.t("API key"), &p.APIKey, disabled, true)
				}
				ui.Divider(c)
				icon := iconChevronRight
				if a.providerAdvanced {
					icon = iconChevronDown
				}
				if a.settingsAction(c, "Advanced settings", icon, disabled).AlignSelf(ui.Start).Expanded(a.providerAdvanced).Clicked() {
					a.providerAdvanced = !a.providerAdvanced
				}
				if a.providerAdvanced {
					if p.Kind == "ollama" {
						field(c, a.t("API key"), &p.APIKey, disabled, true)
					}
					if p.Kind != "chatgpt" {
						label := a.t("Maximum output tokens")
						formLabel(c, label)
						c.Key("provider-output-limit")
						textControl(c, label, &a.settingsOutputTokens).Placeholder(a.t("Provider default")).FillWidth().Disabled(disabled)
						formLabel(c, a.t("HTTP headers (JSON)"))
						c.Key("provider-headers")
						textAreaControl(c, a.t("HTTP headers"), &a.settingsHeaders, 85).Disabled(disabled)
						ui.Checkbox(c, &p.Local, a.t("Local connection")).Disabled(disabled)
					}
				}
				if a.settingsError != "" {
					ui.Text(c, a.t(a.settingsError)).TextColor(c.Theme().Danger)
				}
			})
		})
		dialogFooter(c, func() {
			remove := ui.ButtonBase(c).Label(a.t("Remove provider")).Padding(5).Gap(5).
				AlignItems(ui.Center).Justify(ui.Center).FontSize(11).TextColor(c.Theme().Danger).Disabled(disabled)
			remove.Children(func() {
				ui.Icon(c, iconTrash).Size(14, 14)
				ui.Text(c, a.t("Remove provider")).SingleLine()
			})
			if remove.Clicked() {
				if settings.Value(draft.DefaultProvider) == p.ID {
					draft.DefaultProvider, draft.DefaultModel = nil, nil
				}
				delete(a.catalogs, p.ID)
				draft.Providers = slices.Delete(draft.Providers, a.settingsProvider, a.settingsProvider+1)
				a.settingsProvider, a.providerEditorOpen = 0, false
				a.editProviderFields()
			}
			ui.Spacer(c)
			if a.dialogActionButton(c, a.t("Done"), "primary").Disabled(disabled).Clicked() {
				close()
			}
		})
	})
}
