package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) openSettings() {
	if a.navigationBlocked() {
		return
	}
	a.busy = true
	path, fallback := a.configPath, a.preferences.Clone()
	go func() {
		prefs, err := fallback, error(nil)
		if path != "" {
			prefs, err = settings.Load(path)
		}
		a.update(func() {
			a.busy = false
			if err != nil {
				a.reportProblem(err.Error())
				return
			}
			if a.store != nil {
				prefs.WorkspaceRoot = a.store.Root
				if !slices.Contains(prefs.WorkspaceRoots, a.store.Root) {
					prefs.WorkspaceRoots = append(prefs.WorkspaceRoots, a.store.Root)
				}
			}
			a.settingsDraft, a.settingsOpen, a.settingsProvider, a.settingsError = &prefs, true, 0, ""
			a.settingsSection = "General"
			a.editProviderFields()
		})
	}()
}

func (a *app) editProviderFields() {
	if a.settingsDraft == nil || a.settingsProvider < 0 || a.settingsProvider >= len(a.settingsDraft.Providers) {
		a.settingsModels, a.settingsHeaders = "", "{}"
		return
	}
	p := a.settingsDraft.Providers[a.settingsProvider]
	a.settingsModels = strings.Join(p.Models, "\n")
	data, _ := json.MarshalIndent(p.Headers, "", "  ")
	if string(data) == "null" {
		data = []byte("{}")
	}
	a.settingsHeaders = string(data)
}

func (a *app) flushProviderFields() bool {
	if a.settingsDraft == nil || a.settingsProvider < 0 || a.settingsProvider >= len(a.settingsDraft.Providers) {
		return true
	}
	p := &a.settingsDraft.Providers[a.settingsProvider]
	var headers map[string]string
	if err := json.Unmarshal([]byte(a.settingsHeaders), &headers); err != nil {
		a.settingsError = "HTTP headers must be a JSON object of strings"
		return false
	}
	p.Headers = headers
	models := []string{}
	for _, line := range strings.Split(a.settingsModels, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !slices.Contains(models, line) {
			models = append(models, line)
		}
	}
	p.Models = models
	a.settingsError = ""
	return true
}

func (a *app) saveSettings() {
	if a.blocked() || a.catalogBusy || a.settingsDraft == nil || !a.flushProviderFields() {
		return
	}
	if a.configPath == "" {
		a.settingsError = "Settings path is unavailable"
		return
	}
	next, path := a.settingsDraft.Clone(), a.configPath
	if err := next.Validate(); err != nil {
		a.settingsError = err.Error()
		return
	}
	a.busy = true
	go func() {
		saved, err := settings.Save(path, next)
		a.update(func() {
			a.busy = false
			if err != nil {
				a.settingsError = err.Error()
				return
			}
			selectedID, selectedModel := a.config.ID, a.config.Model
			a.preferences, a.settingsOpen, a.settingsDraft = saved, false, nil
			a.catalogs = map[string][]provider.Model{}
			a.selectProvider(selectedID)
			if a.config.ID == selectedID {
				a.config.Model = selectedModel
			}
			a.persistSession()
			a.status = "Settings saved"
			a.syncLocale()
			if a.win != nil {
				a.menu()
			}
		})
	}()
}

func (a *app) fetchCatalog(draft bool) {
	if a.catalogBusy || a.busy {
		return
	}
	cfg := a.config
	if draft {
		if !a.flushProviderFields() || a.settingsDraft == nil || a.settingsProvider >= len(a.settingsDraft.Providers) {
			return
		}
		cfg = connection(a.settingsDraft.Providers[a.settingsProvider])
	}
	if !provider.Supported(cfg.Kind) {
		a.reportProblem("Model discovery for this provider is not yet ported")
		a.settingsError = a.status
		return
	}
	a.catalogBusy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		models, err := provider.Models(ctx, cfg)
		a.update(func() {
			a.catalogBusy = false
			if err != nil {
				if draft {
					a.settingsError = err.Error()
				} else {
					a.reportProblem(err.Error())
				}
				return
			}
			if a.catalogs == nil {
				a.catalogs = map[string][]provider.Model{}
			}
			a.catalogs[cfg.ID] = models
			a.status = "Model catalog updated"
		})
	}()
}

func (a *app) settingsView(c *ui.Context) {
	draft := a.settingsDraft
	if draft == nil {
		return
	}
	disabled := a.busy || a.catalogBusy
	close := func() { a.settingsOpen, a.settingsDraft = false, nil }
	a.dialog(c, a.t("Settings"), 820, 650, disabled, close, func() {
		ui.Row(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).Width(180).Shrink(0).FillHeight().Padding(14).Gap(5).Background(c.Theme().Surface).
				BorderEndWidth(1).BorderColor(c.Theme().Border).Children(func() {
				for _, item := range []struct {
					name string
					icon *ui.SVG
				}{
					{"General", iconWorkspace}, {"Language", iconLanguage}, {"Appearance", iconType}, {"Themes", iconPalette},
					{"Providers", assistantAvatar}, {"Tools", iconSettings}, {"Compact", summaryAvatar},
				} {
					t := c.Theme()
					selected := a.settingsSection == item.name
					button := ui.ButtonBase(c).Key("settings:"+item.name).Label(a.t(item.name)).
						FillWidth().Height(38).Padding(0, 10).Gap(8).Justify(ui.Start).AlignItems(ui.Center).Radius(7).Disabled(disabled)
					ink := t.TextMuted
					if selected {
						button.Background(t.Selection)
						ink = t.Accent
					} else if button.Hovered() {
						button.Background(t.SurfaceHover)
					}
					button.Children(func() {
						ui.Icon(c, item.icon).Size(17, 17).TextColor(ink)
						ui.Text(c, a.t(item.name)).FontSize(13).TextColor(ink).SingleLine()
					})
					if button.Clicked() {
						a.settingsSection = item.name
					}
				}
			})
			c.Key("settings-section:" + a.settingsSection)
			ui.Scroll(c).Grow(1).FillHeight().MinWidth(0).Children(func() {
				dialogBody(c, func() {
					ui.Text(c, a.t(a.settingsSection)).FontSize(18).FontWeight(650)
					if a.settingsError != "" {
						ui.Text(c, a.t(a.settingsError)).TextColor(c.Theme().Danger)
					}
					switch a.settingsSection {
					case "Language":
						a.settingsHint(c, "Choose the language used for menus, settings and controls.")
						a.settingsRow(c, "Interface language", "Conversation text and model instructions are not translated.", func() {
							c.Key("interface-language")
							namedSelect(c, a.t("Interface language"), &draft.Language, []string{"system", "en", "ru"}, disabled, func(value string) string {
								return a.t(map[string]string{"system": "System", "en": "English", "ru": "Русский"}[value])
							}).Width(150)
						})
					case "Appearance":
						a.appearanceSettings(c, draft, disabled)

					case "Themes":
						a.settingsHint(c, "Original Plainmark palettes for Day and Night modes.")
						ui.Divider(c)
						a.themeCards(c, a.t("Day theme"), "light", &draft.DayTheme, disabled)
						a.themeCards(c, a.t("Night theme"), "dark", &draft.NightTheme, disabled)

					case "Providers":
						a.providerSettings(c, draft, disabled)
					case "Tools":
						field(c, a.t("Brave Search API key"), &draft.BraveSearchKey, disabled, true)
					case "Compact":
						a.settingsHint(c, "Global prompt used for future context compaction.")
						ui.Divider(c)
						formLabel(c, a.t("Compact instructions"))
						c.Key("compact-instructions")
						textAreaControl(c, a.t("Compact instructions"), &draft.CompactPrompt, 220).Disabled(disabled)
					default:
						ui.Text(c, a.t("Workspace")).FontWeight(650)
						ui.Text(c, draft.WorkspaceRoot).TextColor(c.Theme().TextMuted)
						if a.actionButton(c, a.t("Manage workspaces"), "").AlignSelf(ui.Start).Disabled(disabled).Clicked() {
							close()
							a.workspaceManager = true
						}
					}
				})
			})
		})
		dialogFooter(c, func() {
			if a.actionButton(c, a.t("Cancel"), "").Disabled(disabled).Clicked() {
				close()
			}
			if a.actionButton(c, a.t("Save settings"), "primary").Disabled(disabled).Clicked() {
				a.saveSettings()
			}
		})
	})
}

func (a *app) providerSettings(c *ui.Context, draft *settings.Settings, disabled bool) {
	ui.Text(c, a.t("Default model for new conversations")).Bold()
	ui.Row(c).Gap(8).Children(func() {
		ids, labels := []string{}, []string{}
		selected := ""
		for _, p := range draft.Providers {
			ids = append(ids, p.ID)
			labels = append(labels, p.Name+" · "+p.ID)
			if p.ID == settings.Value(draft.DefaultProvider) {
				selected = labels[len(labels)-1]
			}
		}
		c.Key("default-provider")
		if formSelect(c, a.t("Default provider"), &selected, labels, disabled).Grow(1).Changed() {
			if i := slices.Index(labels, selected); i >= 0 {
				draft.DefaultProvider = settings.Ptr(ids[i])
				draft.DefaultModel = draft.Providers[i].DefaultModel
			}
		}
		model := settings.Value(draft.DefaultModel)
		c.Key("default-model")
		if textControl(c, a.t("Default model"), &model).Placeholder(a.t("Model ID")).Grow(1).Disabled(disabled).Changed() {
			draft.DefaultModel = settings.Ptr(model)
		}
	})
	ui.Text(c, a.t("Providers")).Bold()
	ui.Row(c).Gap(8).Children(func() {
		labels := []string{}
		for i, p := range draft.Providers {
			labels = append(labels, fmt.Sprintf("%d · %s", i+1, p.Name))
		}
		selected := ""
		if a.settingsProvider < len(labels) {
			selected = labels[a.settingsProvider]
		}
		c.Key("settings-provider")
		if formSelect(c, a.t("Provider connection"), &selected, labels, disabled).Grow(1).Changed() {
			if i := slices.Index(labels, selected); i >= 0 && a.flushProviderFields() {
				a.settingsProvider = i
				a.editProviderFields()
			}
		}
		if a.actionButton(c, a.t("Add provider"), "").AlignSelf(ui.Start).Disabled(disabled).Clicked() {
			if a.flushProviderFields() {
				p := settings.NewProvider()
				p.ID = conversation.ID()
				draft.Providers = append(draft.Providers, p)
				a.settingsProvider = len(draft.Providers) - 1
				a.editProviderFields()
			}
		}
	})
	if a.settingsProvider < len(draft.Providers) {
		p := &draft.Providers[a.settingsProvider]
		ui.Column(c).Key("provider-fields:" + p.ID).FillWidth().Gap(8).Children(func() {
			field(c, a.t("Provider name"), &p.Name, disabled, false)
			previousKind := p.Kind
			choice(c, a.t("Protocol"), &p.Kind, []string{"ollama", "openai", "openrouter", "openai_compatible", "anthropic", "gemini", "chatgpt"}, disabled, nil)
			if p.Kind != previousKind {
				bases := map[string]string{"ollama": "http://localhost:11434", "openai": "https://api.openai.com/v1", "openrouter": "https://openrouter.ai/api/v1", "anthropic": "https://api.anthropic.com/v1", "gemini": "https://generativelanguage.googleapis.com/v1beta", "chatgpt": "https://api.openai.com/v1"}
				if p.BaseURL == bases[previousKind] || p.BaseURL == "" {
					p.BaseURL = bases[p.Kind]
				}
			}
			field(c, a.t("Provider base URL"), &p.BaseURL, disabled, false)
			field(c, a.t("API key"), &p.APIKey, disabled, true)
			ui.Text(c, a.t("Keys are stored in settings.json with restricted file permissions.")).FontSize(12).TextColor(c.Theme().TextMuted)
			if !provider.Supported(p.Kind) {
				ui.Text(c, a.t("This provider's inference protocol is not yet ported")).TextColor(c.Theme().Warning)
			}
			model := settings.Value(p.DefaultModel)
			c.Key("provider-default")
			if textControl(c, a.t("Provider default model"), &model).Placeholder(a.t("Provider default model")).FillWidth().Disabled(disabled).Changed() {
				p.DefaultModel = settings.Ptr(model)
			}
			formLabel(c, a.t("Enabled models (one ID per line)"))
			c.Key("enabled-models")
			textAreaControl(c, a.t("Enabled models"), &a.settingsModels, 90).Disabled(disabled)
			if a.actionButton(c, a.t("Refresh model catalog"), "").AlignSelf(ui.Start).Disabled(disabled).Clicked() {
				a.fetchCatalog(true)
			}
			for _, model := range a.catalogs[p.ID] {
				if a.actionButton(c, model.Name+" · "+model.ID, "").Key(model.ID).FillWidth().Disabled(disabled).Clicked() {
					if a.flushProviderFields() && !slices.Contains(p.Models, model.ID) {
						p.Models = append(p.Models, model.ID)
						a.settingsModels = strings.Join(p.Models, "\n")
					}
				}
			}
			formLabel(c, a.t("HTTP headers (JSON)"))
			c.Key("provider-headers")
			textAreaControl(c, a.t("HTTP headers"), &a.settingsHeaders, 80).Disabled(disabled)
			if a.actionButton(c, a.t("Remove provider"), "danger").AlignSelf(ui.Start).Disabled(disabled).Clicked() {
				if settings.Value(draft.DefaultProvider) == p.ID {
					draft.DefaultProvider, draft.DefaultModel = nil, nil
				}
				draft.Providers = slices.Delete(draft.Providers, a.settingsProvider, a.settingsProvider+1)
				a.settingsProvider = 0
				a.editProviderFields()
			}
		})
	}
}

func (a *app) themeCards(c *ui.Context, title, mode string, selected *string, disabled bool) {
	t := c.Theme()
	ui.Text(c, title).FontWeight(650)
	ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
		for _, name := range settings.ThemeIDs {
			colors := palettes[name][mode]
			button := ui.ButtonBase(c).Key(mode+":"+name).Label(title+" · "+name).Width(124).Padding(8).Radius(7).
				Border(1, t.Border).Background(t.Surface).Disabled(disabled)
			if *selected == name {
				button.BorderColor(t.Accent).Background(t.Selection)
			}
			button.Children(func() {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Row(c).Gap(3).Children(func() {
						for _, key := range []string{"page", "control", "text", "accent", "heading"} {
							ui.Box(c).Size(17, 13).Radius(2).Background(ui.Hex(colors[key]))
						}
					})
					ui.Text(c, a.t(name)).FontSize(12).SingleLine()
				})
			})
			if button.Clicked() {
				*selected = name
			}
		}
	})
}

func (a *app) settingsHint(c *ui.Context, description string) {
	ui.Text(c, a.t(description)).FontSize(12).TextColor(c.Theme().TextMuted)
}

func (a *app) settingsRow(c *ui.Context, label, description string, controls func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(12, 0).
		BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, a.t(label)+":").FontSize(14).FontWeight(650)
			if description != "" {
				a.settingsHint(c, description)
			}
		})
		controls()
	})
}

func (a *app) appearanceSettings(c *ui.Context, draft *settings.Settings, disabled bool) {
	t := c.Theme()
	a.settingsHint(c, "Fonts and dimensions adapted from Plainmark.")
	a.settingsRow(c, "Color mode", "", func() {
		ui.Row(c).Padding(2).Radius(7).Border(1, t.Border).Background(t.Background).
			Role(ui.RoleRadioGroup).Label(a.t("Color mode")).Children(func() {
			for _, item := range []struct{ id, label string }{{"system", "System"}, {"light", "Day"}, {"dark", "Night"}} {
				selected := draft.ColorMode == item.id
				label := a.t(item.label)
				button := ui.ButtonBase(c).Key(item.id).Role(ui.RoleRadio).Label(label).Selected(selected).
					Height(30).Padding(0, 10).Radius(5).AlignItems(ui.Center).TextColor(t.TextMuted).Disabled(disabled)
				if selected {
					button.Background(t.Surface).TextColor(readableColor(t.Accent, t.Surface, t.Text)).
						Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, .13))
				} else if button.Hovered() {
					button.Background(t.SurfaceHover)
				}
				button.Children(func() { ui.Text(c, label).SingleLine() })
				if button.Clicked() {
					draft.ColorMode = item.id
				}
			}
		})
	})
	a.fontSettings(c, "Interface font", "Sidebar and controls", "Sidebar text size", &draft.UIFont, &draft.SidebarFontSize, 11, 21, disabled)
	a.fontSettings(c, "Reading font", "Messages and Markdown", "Reading text size", &draft.ReadingFont, &draft.ContentFontSize, 13, 26, disabled)

	ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(8, 0, 0).Children(func() {
		ui.Text(c, a.t("Reading width")).FontSize(14).FontWeight(650).Grow(1)
		ui.Text(c, fmt.Sprintf("%d %s", draft.ContentWidth, a.t("px"))).FontSize(12).TextColor(t.TextMuted)
	})
	width := float64(draft.ContentWidth)
	c.Key("reading-width")
	if ui.Slider(c, &width, 560, 1400).Step(20).Label(a.t("Reading width")).FillWidth().Disabled(disabled).Changed() {
		draft.ContentWidth = int(width)
	}
}

func (a *app) fontSettings(c *ui.Context, label, hint, sizeLabel string, font *string, size *int, low, high int, disabled bool) {
	fontNames := map[string]string{"system": "System", "humanist": "Humanist", "serif": "Serif", "mono": "Monospace"}
	a.settingsRow(c, label, hint, func() {
		ui.Row(c).Gap(8).Shrink(0).Children(func() {
			c.Key(label)
			namedSelect(c, a.t(label), font, []string{"system", "humanist", "serif", "mono"}, disabled, func(value string) string {
				if name, ok := fontNames[value]; ok {
					return a.t(name)
				}
				return value
			}).Width(136)
			sizes := make([]string, 0, high-low+1)
			for n := low; n <= high; n++ {
				sizes = append(sizes, strconv.Itoa(n))
			}
			value := strconv.Itoa(*size)
			c.Key(sizeLabel)
			if namedSelect(c, a.t(sizeLabel), &value, sizes, disabled, func(value string) string {
				return value + " " + a.t("px")
			}).Width(80).Changed() {
				*size, _ = strconv.Atoi(value)
			}
		})
	})
}

func (a *app) syncLocale() {
	if a.win == nil {
		return
	}
	language := a.preferences.Language
	if language == "system" {
		language = ""
	}
	if a.nativeLocale != language {
		mygo.App.SetLocale(language)
		a.nativeLocale = language
	}
}
