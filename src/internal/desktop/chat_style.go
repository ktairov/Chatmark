package desktop

import (
	"chatmark/internal/conversation"

	"github.com/egoist/mygo/ui"
)

var (
	userAvatar      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7"><circle cx="12" cy="8" r="3.3"/><path d="M5 20v-1a5 5 0 0 1 5-5h4a5 5 0 0 1 5 5v1"/></svg>`))
	assistantAvatar = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"><path d="M12 2l2.5 7.5L22 12l-7.5 2.5L12 22l-2.5-7.5L2 12l7.5-2.5z"/></svg>`))
	summaryAvatar   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"><path d="M5 6h14M5 12h14M5 18h9"/></svg>`))
)

func displayFont(id string) string {
	switch id {
	case "humanist":
		return "Avenir Next"
	case "serif":
		return "Georgia"
	case "mono":
		return "monospace"
	default:
		return "system-ui"
	}
}

func (a *app) paletteColor(key string, fallback ui.Color) ui.Color {
	if color := a.palette[key]; color != "" {
		return ui.Hex(color)
	}
	return fallback
}

func quietButton(c *ui.Context, label string) ui.Element {
	button := ui.Button(c, label).BorderWidth(0).FontSize(12).Padding(4, 7)
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	} else {
		button.Background(ui.Color{})
	}
	return button
}

func tabButton(c *ui.Context, label string, active bool) ui.Element {
	button := quietButton(c, label)
	if active {
		button.TextColor(c.Theme().Text).BorderWidth(0, 0, 2).BorderColor(c.Theme().Accent)
	} else {
		button.TextColor(c.Theme().TextMuted)
	}
	return button
}

func (a *app) sidebarItem(c *ui.Context, key, label string, active, disabled bool) ui.Element {
	row := ui.ButtonBase(c).Key(key).Label(label).FillWidth().Height(34).Padding(0, 8).Radius(7).
		Justify(ui.Start).AlignItems(ui.Center).Disabled(disabled)
	if active {
		row.Background(a.paletteColor("selected", c.Theme().Selection))
	} else if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	return row.Children(func() { ui.Text(c, label).NoWrap().MinWidth(0).Clip() })
}

func primaryButton(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	button := ui.Button(c, label).Background(t.Accent).TextColor(t.AccentText).BorderWidth(0).FontWeight(650)
	if button.Hovered() {
		button.Background(t.AccentHover)
	}
	return button
}

func (a *app) settingsButton(c *ui.Context) {
	if quietButton(c, a.t("Settings")).Disabled(a.navigationBlocked()).Clicked() {
		a.openSettings()
	}
}

func (a *app) readingWidth() float32 {
	if a.preferences.ContentWidth == 0 {
		return 860
	}
	return float32(min(1400, max(560, a.preferences.ContentWidth)))
}

func (a *app) historyMessage(c *ui.Context, m conversation.Message, last bool) {
	t := c.Theme()
	icon, background, ink := assistantAvatar, a.paletteColor("selected", t.Surface), t.Text
	switch m.Role {
	case "user":
		icon, background, ink = userAvatar, t.Selection, t.Accent
	case "summary":
		icon, background, ink = summaryAvatar, t.Selection, a.paletteColor("heading", t.Warning)
	}
	ui.Row(c).FillWidth().MaxWidth(a.readingWidth()).AlignSelf(ui.Center).Gap(11).Padding(6, 2).
		Children(func() {
			ui.Column(c).Width(32).AlignItems(ui.Center).Gap(5).AlignSelf(ui.Stretch).Children(func() {
				ui.Row(c).Size(30, 30).Radius(9).Border(1, t.Border).Background(background).AlignItems(ui.Center).Justify(ui.Center).
					Children(func() { ui.Icon(c, icon).Size(16, 16).TextColor(ink) })
				if !last {
					ui.Column(c).Width(1).Grow(1).Background(t.Border)
				}
			})
			a.message(c, m)
		})
}

func (a *app) composer(c *ui.Context, key string) {
	t := c.Theme()
	disabled := a.navigationBlocked() || a.file.Document.ReadOnly != ""
	panel := ui.Column(c).FillWidth().MaxWidth(a.readingWidth()).AlignSelf(ui.Center).Gap(5).
		Padding(8, 10).Border(1, t.Border).Radius(13).Background(t.Surface).Shadow(0, 5, 20, 0, ui.RGBA(3, 8, 20, .1))
	if panel.FocusWithin() {
		panel.BorderColor(t.Accent.Mix(t.Border, .35))
	}
	panel.Children(func() {
		c.Key("composer:" + key)
		ui.TextArea(c, &a.draft).Label(a.t("Message")).Placeholder(a.t("Write a message… (Cmd/Ctrl+Enter to send)")).
			Height(75).FillWidth().Background(t.Surface).BorderWidth(0).Disabled(disabled)
		a.skillEditor(c)
		a.connection(c)
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(7).Children(func() {
			a.attachmentComposer(c)
			a.toolsControls(c)
			ui.Spacer(c)
			if a.cancel != nil {
				if primaryButton(c, a.t("Stop")).Clicked() {
					a.cancel()
				}
			} else if primaryButton(c, a.t("Send")).Disabled(disabled || !a.hasDraft()).Clicked() {
				a.send()
			}
		})
	})
}
