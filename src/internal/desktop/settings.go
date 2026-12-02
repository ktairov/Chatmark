package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) openSettings() { a.openSettingsSection("General") }

func (a *app) openSettingsSection(section string) {
	if a.recovery.path == "" && a.navigationBlocked() || a.recovery.path != "" && a.workspaceRecoveryBusy() {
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
			a.ollamaDraftCatalogs = nil
			a.settingsSection = section
			a.shortcutEditing, a.shortcutSearch = "", ""
			a.settingsResources, a.settingsNotice, a.settingsThemePreview = nil, "", ""
			a.settingsBraveInput, a.settingsBraveRemove = "", false
			a.providerEditorOpen, a.providerQuery, a.providerManualModel = false, "", ""
			a.editProviderFields()
		})
	}()
}

func (a *app) editProviderFields() {
	if a.settingsDraft == nil || a.settingsProvider < 0 || a.settingsProvider >= len(a.settingsDraft.Providers) {
		a.settingsHeaders, a.settingsOutputTokens = "{}", ""
		return
	}
	p := a.settingsDraft.Providers[a.settingsProvider]
	data, _ := json.MarshalIndent(p.Headers, "", "  ")
	if string(data) == "null" {
		data = []byte("{}")
	}
	a.settingsHeaders, a.settingsOutputTokens = string(data), ""
	if p.MaxOutputTokens != 0 {
		a.settingsOutputTokens = strconv.FormatUint(p.MaxOutputTokens, 10)
	}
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
	var maxTokens uint64
	if raw := strings.TrimSpace(a.settingsOutputTokens); raw != "" && p.Kind != "chatgpt" {
		value, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || value == 0 {
			a.settingsError = "Enter a positive whole number for maximum output tokens"
			return false
		}
		maxTokens = value
	}
	p.Headers, p.MaxOutputTokens = headers, maxTokens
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
	if a.settingsBraveRemove {
		next.BraveSearchKey = ""
	} else if key := strings.TrimSpace(a.settingsBraveInput); key != "" {
		next.BraveSearchKey = key
	}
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
			a.menuColorMode = ""
			a.catalogs = map[string][]provider.Model{}
			a.modelProfiles = nil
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

func (a *app) fetchSettingsCatalog() {
	if a.catalogBusy || a.busy || !a.flushProviderFields() || a.settingsDraft == nil || a.settingsProvider >= len(a.settingsDraft.Providers) {
		return
	}
	cfg := connection(a.settingsDraft.Providers[a.settingsProvider])
	if !provider.Supported(cfg.Kind) {
		a.reportProblem("Model discovery for this provider is not yet ported")
		a.settingsError = a.status
		return
	}
	if a.configPath != "" {
		cfg.AuthDirectory = filepath.Dir(a.configPath)
	}
	a.catalogBusy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		models, err := provider.Models(ctx, cfg)
		a.update(func() {
			a.catalogBusy = false
			if err != nil {
				a.settingsError = err.Error()
				return
			}
			if a.catalogs == nil {
				a.catalogs = map[string][]provider.Model{}
			}
			a.catalogs[cfg.ID] = models
			if cfg.Kind == "ollama" {
				a.rememberOllamaCatalog(ollamaCatalog{cfg, models})
			}
			if a.settingsDraft != nil {
				for i := range a.settingsDraft.Providers {
					p := &a.settingsDraft.Providers[i]
					if p.ID == cfg.ID {
						for _, model := range models {
							if slices.Contains(p.Models, model.ID) || settings.Value(p.DefaultModel) == model.ID {
								rememberModelName(p, model)
							}
						}
						break
					}
				}
			}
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
	a.dialog(c, a.t("Settings"), 1100, 850, disabled, close, func() {
		ui.Row(c).Grow(1).MinHeight(0).FillWidth().Background(c.Theme().Surface).Children(func() {
			ui.Scroll(c).Width(180).Shrink(0).FillHeight().Background(c.Theme().Surface).
				Children(func() {
					ui.Column(c).FillWidth().Padding(12).Gap(2).Children(func() {
						for _, item := range []struct {
							name string
							icon *ui.SVG
						}{
							{"General", iconFolderOpen}, {"Language", iconLanguage}, {"Appearance", iconType}, {"Keybindings", iconKeyboard},
							{"Themes", iconPalette}, {"Providers", assistantAvatar}, {"Skills", iconBook}, {"Tools", iconSettings},
							{"Memory", iconContext}, {"Compact", summaryAvatar},
						} {
							t := c.Theme()
							selected := a.settingsSection == item.name
							button := ui.ButtonBase(c).Key("settings:"+item.name).Label(a.t(item.name)).
								FillWidth().Height(34).Padding(0, 10).Gap(8).Justify(ui.Start).AlignItems(ui.Center).Radius(8).Disabled(disabled)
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
							if button.Clicked() && a.settingsSection != item.name {
								a.settingsSection, a.settingsError = item.name, ""
								a.loadSettingsResources(item.name)
							}
						}
					})
				})
			c.Key("settings-section:" + a.settingsSection)
			ui.Scroll(c).Grow(1).AlignSelf(ui.Stretch).MinWidth(0).Margin(workspaceInset, workspaceInset, workspaceInset, 0).
				Radius(10).Border(1, c.Theme().Border).Background(c.Theme().Background).Clip().Children(func() {
				padding := float32(20)
				if a.settingsSection == "Compact" || a.settingsSection == "Skills" {
					padding = 24
				}
				ui.Column(c).FillWidth().Padding(18, padding).Gap(10).Children(func() {
					if a.settingsSection == "Compact" {
						a.settingsSectionHeading(c, "Compact", "Global prompt used for future context compaction.", func() {
							if a.dialogActionButton(c, a.t("Restore default"), "").Height(36).FontSize(12).Padding(0, 10).Disabled(disabled).Clicked() {
								draft.CompactPrompt = settings.DefaultCompactPrompt
							}
						})
					} else if a.settingsSection == "Skills" {
						a.settingsSectionHeading(c, "Skills", "Copy a standard SKILL.md folder into this workspace, then refresh the list.", func() {
							a.resourceHeaderActions(c, disabled)
						})
					} else {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Text(c, a.t(a.settingsSection)).FontSize(18).FontWeight(650).Grow(1)
							switch a.settingsSection {
							case "Keybindings":
								if a.actionButton(c, a.t("Restore defaults"), "").FontSize(13).Disabled(disabled).Clicked() {
									a.resetShortcuts(draft)
								}
							case "Memory":
								a.resourceHeaderActions(c, disabled)
							case "Providers":
								if a.settingsAction(c, "Add provider", iconPlus, disabled).Clicked() {
									a.addSettingsProvider()
								}
							}
						})
					}
					if a.settingsError != "" {
						ui.Text(c, a.t(a.settingsError)).TextColor(c.Theme().Danger)
					}
					if a.settingsNotice != "" {
						a.settingsHint(c, a.settingsNotice)
					}
					switch a.settingsSection {
					case "Language":
						a.settingsHint(c, "Choose the language used for menus, settings and controls.")
						a.settingsRow(c, "Interface language", "Conversation text and model instructions are not translated.", func() {
							c.Key("interface-language")
							namedSelect(c, a.t("Interface language"), &draft.Language, []string{"system", "en", "ru"}, disabled, func(value string) string {
								return a.t(map[string]string{"system": "System", "en": "English", "ru": "Русский"}[value])
							}).Width(170)
						})
					case "Appearance":
						a.appearanceSettings(c, draft, disabled)

					case "Keybindings":
						a.shortcutSettings(c, disabled)
					case "Skills":
						a.skillSettings(c, disabled)
					case "Memory":
						a.resourceSettings(c, disabled)
					case "Themes":
						a.settingsHint(c, "Original Plainmark palettes for Day and Night modes.")
						ui.Divider(c)
						a.themeCards(c, a.t("Day theme"), "light", &draft.DayTheme, disabled)
						ui.Divider(c)
						a.themeCards(c, a.t("Night theme"), "dark", &draft.NightTheme, disabled)

					case "Providers":
						a.providerSettings(c, draft, disabled)
					case "Tools":
						a.toolsSettings(c, draft.BraveSearchKey, disabled)
					case "Compact":
						a.compactSettings(c, &draft.CompactPrompt, disabled)
					default:
						a.generalSettings(c, draft, disabled, close)
					}
				})
			})
		})
		dialogFooter(c, func() {
			if a.dialogActionButton(c, a.t("Cancel"), "").Disabled(disabled).Clicked() {
				close()
			}
			if a.dialogActionButton(c, a.t("Save settings"), "primary").Disabled(disabled).Clicked() {
				a.saveSettings()
			}
		})
	})
	if a.settingsOpen && a.providerEditorOpen {
		a.providerEditor(c, draft, disabled)
	}
}

func (a *app) themeCards(c *ui.Context, title, mode string, selected *string, disabled bool) {
	t := c.Theme()
	names := map[string]string{"solarized": "Solarized", "gruvbox": "Gruvbox", "catppuccin": "Catppuccin", "ayu": "Ayu", "nord": "Nord", "mariana": "Mariana"}
	ui.Text(c, title).FontSize(14).FontWeight(650).Margin(7, 0, 0)
	for i := 0; i < len(settings.ThemeIDs); i += 2 {
		ui.Row(c).FillWidth().Gap(9).Children(func() {
			for j := i; j < min(i+2, len(settings.ThemeIDs)); j++ {
				id := settings.ThemeIDs[j]
				name := names[id]
				colors := palettes[id][mode]
				active := *selected == id
				button := ui.ButtonBase(c).Key(mode+":"+id).Label(title+" · "+name).
					Grow(1).MinWidth(0).Height(48).Padding(0, 10).Radius(8).Gap(10).
					Border(1, t.Border).Background(a.paletteColor("code", t.Background)).AlignItems(ui.Center).
					Disabled(disabled)
				if active {
					button.Border(2, t.Accent)
				} else if button.Hovered() {
					button.Background(t.SurfaceHover)
				}
				button.Children(func() {
					ui.Row(c).Radius(4).Clip().Shrink(0).Children(func() {
						for _, key := range []string{"page", "control", "text", "accent"} {
							ui.Box(c).Size(17, 26).Background(ui.Hex(colors[key]))
						}
					})
					ui.Text(c, a.t(name)).FontSize(14).FontWeight(650).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					if active {
						ui.Icon(c, iconCheck).Size(14, 14).TextColor(t.Accent).Shrink(0)
					}
				})
				if button.Clicked() {
					*selected, a.settingsThemePreview = id, mode
				}
			}
		})
	}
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
	if a.actionButton(c, a.t("Reset appearance"), "").AlignSelf(ui.End).FontSize(13).Disabled(disabled).Clicked() {
		defaults := settings.Defaults()
		draft.ColorMode, draft.UIFont, draft.ReadingFont = defaults.ColorMode, defaults.UIFont, defaults.ReadingFont
		draft.SidebarFontSize, draft.ContentFontSize, draft.ContentWidth = defaults.SidebarFontSize, defaults.ContentFontSize, defaults.ContentWidth
		draft.DayTheme, draft.NightTheme = defaults.DayTheme, defaults.NightTheme
		a.settingsThemePreview = ""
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
