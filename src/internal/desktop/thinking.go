package desktop

import (
	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (a *app) thinkingPicker(c *ui.Context, disabled bool) {
	cfg := a.config
	profile := a.inspectModel(cfg, false, false)
	modes := provider.ThinkingChoices(a.discoveredThinking(cfg))
	mode := a.file.Document.Meta.ThinkingMode
	mode = provider.ThinkingMode(a.discoveredThinking(cfg), mode)
	disabled = disabled || cfg.Model == "" || (len(modes) == 1 && modes[0] == mode)
	c.Key("composer-thinking")
	picker := ui.SelectBase(c, &mode)
	t := c.Theme()
	ink := a.paletteColor("textSecondary", t.Text)
	button := picker.Trigger.Label(a.t("Thinking mode")).Height(28).Gap(6).Padding(0, 7).Shrink(0).
		AlignItems(ui.Center).Radius(6).Background(a.paletteColor("code", t.Surface)).Disabled(disabled)
	if profile != nil && profile.loading {
		button.Tooltip(a.t("Checking model thinking modes…"))
	} else if profile != nil && profile.unavailable {
		button.Tooltip(a.t("Could not verify this model's thinking modes"))
	}
	if disabled {
		ink = a.chromeMuted(c)
		button.Opacity(.65)
	}
	button.Children(func() {
		ui.Text(c, a.t("Thinking:")+" "+a.thinkingLabel(mode)).FontSize(11).TextColor(ink).SingleLine()
		ui.Icon(c, iconChevronUp).Size(13, 13).TextColor(ink)
	})
	picker.Popup(func(panel ui.Element) {
		popupSurface(c, panel)
		panel.AttachTo(button, ui.AnchorTopLeft, ui.AnchorBottomLeft).Margin(0).Top(-8).
			Width(160).Padding(6).Radius(10).Shadow(0, 14, 42, 0, ui.RGBA(0, 0, 0, .2)).
			Label(a.t("Thinking modes"))
		for _, option := range modes {
			label := a.thinkingLabel(option)
			row := picker.Item(option).Label(label).FillWidth().Height(29).Radius(6).
				Padding(0, 8).Gap(8).AlignItems(ui.Center)
			if row.Hovered() || (row.Highlighted() && button.FocusVisible()) {
				row.Background(t.SurfaceHover)
			}
			optionInk := t.Text
			if option == mode {
				optionInk = t.Accent
			}
			row.Children(func() {
				ui.Text(c, label).FontSize(12).TextColor(optionInk).SingleLine()
				if option == mode {
					ui.Icon(c, iconCheck).Size(13, 13).TextColor(optionInk)
				}
			})
		}
	})
	if button.Changed() {
		if a.file.IsDraft() {
			doc, err := a.file.Document.WithThinkingMode(mode)
			if err != nil {
				a.reportProblem(err.Error())
				return
			}
			a.file.Document = doc
		} else {
			a.mutate(func(d conversation.Document) (conversation.Document, error) { return d.WithThinkingMode(mode) }, nil)
		}
	}
}

func (a *app) messageThinking(c *ui.Context, m conversation.Message, streaming bool) {
	if m.Reasoning == "" {
		return
	}
	open, chosen := a.thinking[m.ID]
	if !chosen {
		open = streaming
	}
	t := c.Theme()
	ink := a.chromeMuted(c)
	const railBorder, railPadding = 2, 10
	block := ui.Column(c).Key("reasoning").FillWidth().MinWidth(0).
		Margin(4, 0, 0).Padding(0, 0, 0, railPadding).BorderStartWidth(railBorder).
		BorderColor(a.paletteColor("border", t.Border))
	block.Children(func() {
		label, arrow := a.t("Thinking"), iconChevronRight
		if streaming && m.Content == "" {
			label = a.t("Thinking…")
		}
		if open {
			arrow = iconChevronDown
		}
		button := ui.ButtonBase(c).Label(label).Expanded(open).AlignSelf(ui.Start).
			Height(17).AlignItems(ui.Center).Gap(5)
		button.Children(func() {
			ui.Icon(c, arrow).Size(13, 13).TextColor(ink)
			ui.Text(c, label).FontSize(11).FontWeight(650).TextColor(ink)
		})
		if button.Clicked() {
			if a.thinking == nil {
				a.thinking = map[string]bool{}
			}
			a.thinking[m.ID] = !open
		}
		if open {
			options := ui.Local(block, "markdown", func() markdown.Options { return markdown.Options{} })
			theme := *a.markdownOptions.Theme
			theme.FontSize *= .82
			theme.LineHeight, theme.Text = 1.55, ink
			options.Theme, options.OnLink, options.Reveal = &theme, a.followLink, &immediateMarkdown
			if a.mathRenderer != nil {
				a.mathRenderer.Configure(options, ink, theme.FontSize*1.16)
			}
			const contentStart, contentEnd = 18, 8
			ui.Column(c).FillWidth().MinWidth(0).Padding(8, contentEnd, 7, contentStart).Opacity(.78).Children(func() {
				width := a.chatMessageWidth(c) - (railBorder + railPadding + contentStart + contentEnd)
				a.messageMarkdown(c, block, m.Reasoning, streaming, options, width)
			})
		}
	})
}

func (a *app) thinkingLabel(mode string) string {
	labels := map[string]string{
		"auto": "Auto", "off": "Off", "none": "Off", "on": "On", "adaptive": "Adaptive",
		"minimal": "Minimal", "low": "Low", "medium": "Medium", "high": "High", "xhigh": "Extra high", "max": "Maximum",
	}
	if label, ok := labels[mode]; ok {
		return a.t(label)
	}
	return mode
}
