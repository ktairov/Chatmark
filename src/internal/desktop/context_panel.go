package desktop

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"chatmark/internal/conversation"
	"chatmark/internal/settings"
	"github.com/egoist/mygo/ui"
)

func (a *app) toggleContextMessage(id string) {
	a.mutate(func(d conversation.Document) (conversation.Document, error) { return d.ToggleContext(id) }, nil)
}

func (a *app) contextEstimate() uint64 {
	// The active file is replaced when persisted messages or their context change.
	if a.contextEstimateFile == a.file {
		return a.contextEstimateTokens
	}
	doc := a.file.Document
	count := 0
	if doc.Context.IncludeSystem {
		count = utf16Length(doc.System)
	}
	for _, m := range doc.Messages {
		if hiddenMessage(m) || m.Role == "note" || m.Role == "tool" || slices.Contains(doc.Context.Excluded, m.ID) || (!doc.Context.IncludeSummaries && m.Role == "summary") {
			continue
		}
		count += utf16Length(m.Content)
	}
	a.contextEstimateFile = a.file
	a.contextEstimateTokens = uint64((count + 3) / 4)
	return a.contextEstimateTokens
}

func utf16Length(value string) int {
	count := 0
	for _, r := range value {
		count++
		if r > 0xffff {
			count++
		}
	}
	return count
}

func (a *app) contextTokenLabel(count uint64) string {
	label := strconv.FormatUint(count, 10)
	separator := ","
	language := a.preferences.Language
	if language == "system" {
		language = a.resolvedLanguage
	}
	if strings.HasPrefix(language, "ru") {
		separator = "\u00a0"
	}
	for i := len(label) - 3; i > 0; i -= 3 {
		label = label[:i] + separator + label[i:]
	}
	return label
}

func (a *app) contextPanel(c *ui.Context) {
	t := c.Theme()
	doc := a.file.Document
	disabled := a.navigationBlocked() || doc.ReadOnly != ""
	ui.Column(c).Width(contextPanelWidth).Shrink(0).FillHeight().BorderStartWidth(1).BorderColor(t.Border).
		Background(t.Surface).Children(func() {
		ui.Row(c).FillWidth().Height(62).Shrink(0).Padding(0, 14).AlignItems(ui.Center).
			BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Text(c, a.t("Model context")).FontSize(14).FontWeight(650)
				ui.Text(c, a.t("Preview and exclusions")).FontSize(10).TextColor(a.chromeMuted(c))
			})
			if iconButton(c, a.t("Close context"), iconClose).Clicked() {
				a.contextOpen = false
			}
		})
		a.contextUsage(c)
		ui.Row(c).FillWidth().Shrink(0).Height(41).Padding(0, 17).Gap(16).AlignItems(ui.Center).
			BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
			includeSystem := doc.Context.IncludeSystem
			if a.contextOption(c, "System prompt", &includeSystem).Disabled(disabled).Changed() {
				a.mutate(func(d conversation.Document) (conversation.Document, error) {
					next := d.Context
					next.IncludeSystem = includeSystem
					return d.WithContext(next)
				}, nil)
			}
			includeSummaries := doc.Context.IncludeSummaries
			if a.contextOption(c, "Summaries", &includeSummaries).Disabled(disabled).Changed() {
				a.mutate(func(d conversation.Document) (conversation.Document, error) {
					next := d.Context
					next.IncludeSummaries = includeSummaries
					return d.WithContext(next)
				}, nil)
			}
		})
		if a.pendingCompact != nil || doc.Meta.ParentID != nil {
			ui.Column(c).FillWidth().Padding(8, 14).Gap(6).Children(func() { a.contextRecovery(c) })
		}
		a.contextItems(c, doc, disabled)
	})
}

func (a *app) contextUsage(c *ui.Context) {
	t := c.Theme()
	estimate := a.contextEstimate()
	cfg := a.config
	limit := uint64(0)
	if i := slices.IndexFunc(a.preferences.Providers, func(p settings.Provider) bool {
		return p.ID == cfg.ID
	}); i >= 0 {
		limit = a.preferences.Providers[i].ContextWindows[cfg.Model]
	}
	source, label := "unknown", a.contextTokenLabel(estimate)
	if limit > 0 {
		source = "manual setting"
	}
	var profile *modelProfileView
	if cfg.Kind == "ollama" {
		profile = a.inspectModel(cfg, true, false)
		if profile != nil && profile.allocated > 0 {
			limit, source = profile.allocated, "allocated by Ollama"
		}
	}
	if limit > 0 {
		label += " / " + a.contextTokenLabel(limit)
	}
	ui.Row(c).FillWidth().Shrink(0).Padding(14).AlignItems(ui.Center).
		BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
		ui.Text(c, a.t("Estimated context")).FontSize(12).TextColor(a.chromeMuted(c))
		ui.Spacer(c)
		ui.Text(c, label).FontSize(12).FontWeight(650)
	})
	ui.Column(c).FillWidth().Padding(0, 14, 10).Gap(10).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			window := strings.ReplaceAll(a.t("Context window: {value0}"), "{value0}", a.t(source))
			if profile != nil && profile.checkingAllocation {
				window = a.t("Checking Ollama…")
			}
			ui.Text(c, window).FontSize(11).TextColor(a.chromeMuted(c)).Grow(1).MinWidth(0)
			if profile != nil && iconButton(c, a.t("Refresh context"), iconRefresh).Size(24, 24).
				Disabled(profile.loading || profile.checkingAllocation).Clicked() {
				a.inspectModel(cfg, true, true)
			}
		})
		ratio := float64(0)
		if limit == 0 {
			ui.Text(c, a.t("Set a context window for this model to see how much of it the conversation uses.")).
				FillWidth().FontSize(11).LineHeight(1.45).TextColor(a.chromeMuted(c))
		} else {
			ratio = float64(estimate) / float64(limit)
			ui.Progress(c, min(1, ratio)).FillWidth().Height(3).Margin(2, 0, 1)
		}
		if profile != nil && profile.profile.ContextLimit > 0 {
			ui.Text(c, a.t("Model capability: up to")+" "+a.contextTokenLabel(profile.profile.ContextLimit)+" "+a.t("tokens")).
				FillWidth().FontSize(11).TextColor(a.chromeMuted(c))
		}
		if ratio > .8 {
			ui.Text(c, a.t("Context is nearing the available window. Select an older continuous range and run Compact.")).
				FillWidth().Padding(8).Radius(7).FontSize(11).TextColor(t.Warning).Background(a.paletteColor("gold-soft", t.Background))
		}
	})
}

func (a *app) contextItems(c *ui.Context, doc conversation.Document, disabled bool) {
	rows := make([]*conversation.Message, 0, len(doc.Messages)+1)
	if doc.Context.IncludeSystem && doc.System != "" {
		rows = append(rows, nil)
	}
	for i := range doc.Messages {
		m := &doc.Messages[i]
		if !hiddenMessage(*m) && m.Role != "note" && m.Role != "tool" {
			rows = append(rows, m)
		}
	}
	c.Key("context-items:" + a.key())
	ui.List(c, nil, len(rows)).Grow(1).FillWidth().MinHeight(0).Padding(14).Gap(6).
		ItemKey(func(i int) any {
			if rows[i] == nil {
				return 0
			}
			return rows[i].ID
		}).Rows(func(row ui.ListRow) {
		c, m := row.Context, rows[row.Index]
		if m != nil {
			a.contextMessage(c, *m, slices.Contains(doc.Context.Excluded, m.ID), disabled)
			return
		}
		t := c.Theme()
		ui.Column(c).FillWidth().Padding(13, 9, 9).Radius(8).Border(1, t.Border).Background(t.Surface).
			Children(func() { a.contextPreview(c, a.t("System"), doc.System, false) })
	})
}

func (a *app) contextMessage(c *ui.Context, m conversation.Message, excluded, disabled bool) {
	t := c.Theme()
	state, action := "included", "Exclude from context"
	if excluded {
		state, action = "excluded", "Include in context"
	}
	snippet := m.Content
	units := 0
	for i, r := range m.Content {
		units++
		if r > 0xffff {
			units++
		}
		if units > 180 {
			snippet = m.Content[:i]
			break
		}
	}
	title := capitalize(a.t(m.Role)) + " · " + capitalize(a.t(state))
	item := ui.ButtonBase(c).Key(m.ID).Label(title+" — "+snippet).Tooltip(a.t(action)).
		Role(ui.RoleCheckBox).Checked(!excluded).Disabled(disabled).FillWidth().Padding(13, 9, 9).Radius(8).
		Border(1, t.Border).Background(t.Surface).Justify(ui.Start)
	if excluded {
		item.Opacity(.42)
	}
	item.Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Children(func() { a.contextPreview(c, title, snippet, excluded) })
	})
	if item.Clicked() {
		a.toggleContextMessage(m.ID)
	}
}

func (a *app) contextPreview(c *ui.Context, title, content string, excluded bool) {
	header := ui.Text(c, title).FontSize(10).FontWeight(700).TextColor(a.chromeMuted(c))
	text := ui.Text(c, content).FillWidth().Margin(5, 0).FontSize(11).LineHeight(1.45).MaxLines(4)
	if excluded {
		header.Strikethrough()
		text.Strikethrough()
	}
}

func capitalize(label string) string {
	if label == "" {
		return label
	}
	first, width := utf8.DecodeRuneInString(label)
	return string(unicode.ToUpper(first)) + label[width:]
}

func (a *app) contextOption(c *ui.Context, label string, checked *bool) ui.Element {
	t := c.Theme()
	return ui.CheckboxBase(c, checked).Label(a.t(label)).AlignItems(ui.Center).Gap(7).Children(func() {
		box := ui.Row(c).Size(13, 13).Radius(3).AlignItems(ui.Center).Justify(ui.Center).
			Background(t.Background).Border(1, a.chromeMuted(c))
		if *checked {
			box.Border(0, ui.Transparent).Background(t.Accent).Children(func() {
				ui.Icon(c, iconCheck).Size(11, 11).TextColor(t.AccentText)
			})
		}
		ui.Text(c, a.t(label)).FontSize(10).TextColor(a.chromeMuted(c))
	})
}
