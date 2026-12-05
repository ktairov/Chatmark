package desktop

import (
	"slices"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"github.com/egoist/mygo/ui"
)

const composerActionRadius = 9

func (a *app) latestReplyTarget() *conversation.Message {
	if a.file == nil {
		return nil
	}
	messages := a.file.Document.Messages
	for i := len(messages) - 1; i >= 0; i-- {
		m := &messages[i]
		if (m.Role == "user" || m.Role == "assistant") && !hiddenMessage(*m) && !slices.Contains(a.file.Document.Context.Excluded, m.ID) {
			return m
		}
	}
	return nil
}

func (a *app) sendMode() string {
	if a.sendAction == "" {
		return "send"
	}
	return a.sendAction
}

func (a *app) activateSendAction() {
	if a.file == nil || a.navigationBlocked() {
		return
	}
	switch a.sendMode() {
	case "send-only":
		a.generate("send-only", "")
	case "continue":
		if message := a.latestReplyTarget(); message != nil {
			mode := "continue"
			if message.Role == "user" {
				mode = "reply"
			}
			a.generate(mode, message.ID)
		}
	default:
		a.send()
	}
}

func (a *app) sendControls(c *ui.Context, disabled bool) {
	t := c.Theme()
	if a.cancel != nil {
		if a.composerAction(c, a.t("Stop"), iconStop, true).Clicked() {
			a.stopCurrentResponse()
		}
		return
	}
	mode := a.sendMode()
	target := a.latestReplyTarget()
	canGenerate := provider.Supported(a.config.Kind) && strings.TrimSpace(a.config.Model) != ""
	inactive := disabled
	label, glyph := "Send", iconSparkles
	switch mode {
	case "send-only":
		label, glyph = "Add to chat", iconSendOnly
		inactive = inactive || !a.hasDraft()
	case "continue":
		label, glyph = "Continue reply", iconRefresh
		inactive = inactive || !canGenerate || target == nil
		if target != nil && target.Role == "user" {
			glyph = iconSparkles
		}
	default:
		inactive = inactive || !a.hasDraft() || !canGenerate
	}

	background, ink := sendAccent(t.Accent), ui.Hex("#ffffff")
	divider := background.Mix(ink, .25)
	if inactive {
		background, ink, divider = a.paletteColor("code", t.Surface), t.Text, t.Border
	}
	group := ui.Row(c).Height(32).Shrink(0).Radius(composerActionRadius).Background(background).AlignItems(ui.Stretch)
	if inactive {
		group.Border(1, t.Border)
	}
	group.Children(func() {
		primary := ui.ButtonBase(c).Label(a.t(label)).Padding(0, 10).Gap(6).AlignItems(ui.Center).Disabled(inactive)
		primary.Children(func() {
			ui.Icon(c, glyph).Size(14, 14).TextColor(ink)
			ui.Text(c, a.t(label)).FontSize(12).FontWeight(650).TextColor(ink).SingleLine()
		})
		if primary.Clicked() {
			a.activateSendAction()
		}

		c.Key("composer-send-option")
		picker := ui.SelectBase(c, &mode)
		trigger := picker.Trigger.Label(a.t("Send options")).Tooltip(a.t("Send options")).
			Width(24).AlignItems(ui.Center).Justify(ui.Center).
			Radius(0, composerActionRadius, composerActionRadius, 0).
			BorderStartWidth(1).BorderColor(divider).Disabled(disabled)
		if trigger.Hovered() {
			trigger.Background(background.Mix(ink, .08))
		}
		trigger.Children(func() { ui.Icon(c, iconChevronUp).Size(13, 13).TextColor(ink) })
		picker.Popup(func(panel ui.Element) {
			popupSurface(c, panel)
			panel.AttachTo(trigger, ui.AnchorTopRight, ui.AnchorBottomRight).Margin(0).Top(-8).
				Width(280).Radius(10).Label(a.t("Send options"))
			hint := "Extend the latest model response"
			if target != nil && target.Role == "user" {
				hint = "Generate a reply to the last message"
			}
			for _, option := range []struct{ id, label, hint string }{
				{"send", "Send", "Send the message and get a response"},
				{"send-only", "Add to chat", "Save the message without running the model"},
				{"continue", "Continue reply", hint},
			} {
				row := picker.Item(option.id).Label(a.t(option.label)).FillWidth().Height(47).
					Padding(0, 10).Gap(8).AlignItems(ui.Center).Radius(7)
				if row.Hovered() || row.Highlighted() && trigger.FocusVisible() {
					row.Background(t.SurfaceHover)
				}
				row.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, a.t(option.label)).FontSize(12).FontWeight(650)
						ui.Text(c, a.t(option.hint)).FontSize(10).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
					})
					if mode == option.id {
						ui.Icon(c, iconCheck).Size(14, 14).Shrink(0).TextColor(t.Accent)
					}
				})
			}
		})
		if trigger.Changed() {
			a.sendAction = mode
		}
	})
}

func (a *app) composerAction(c *ui.Context, label string, glyph *ui.SVG, active bool) ui.Element {
	t := c.Theme()
	background, ink := a.paletteColor("code", t.Surface), t.Text
	if active {
		background, ink = sendAccent(t.Accent), ui.Hex("#ffffff")
	}
	button := ui.ButtonBase(c).Label(label).Height(32).Padding(0, 10).Gap(6).AlignItems(ui.Center).
		Radius(composerActionRadius).Background(background)
	if !active {
		button.Border(1, t.Border)
	}
	return button.Children(func() {
		if glyph != nil {
			ui.Icon(c, glyph).Size(14, 14).TextColor(ink)
		}
		ui.Text(c, label).FontSize(12).FontWeight(650).TextColor(ink).SingleLine()
	})
}

func sendAccent(accent ui.Color) ui.Color {
	if luminance(accent) <= 1.05/4.5-.05 {
		return accent
	}
	black := ui.Hex("#000000")
	low, high := float32(0), float32(1)
	for range 12 {
		middle := (low + high) / 2
		if luminance(accent.Mix(black, middle)) <= 1.05/4.5-.05 {
			high = middle
		} else {
			low = middle
		}
	}
	return accent.Mix(black, high)
}
