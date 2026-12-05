package desktop

import (
	"errors"
	"slices"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"github.com/egoist/mygo/ui"
)

func (a *app) messageError(c *ui.Context, message conversation.Message) {
	n := a.describeProblem(provider.MessageError(message))
	n.operation, n.provider, n.model = "Generating response", a.providerLabel(message.Provider), message.Model
	pending := slices.ContainsFunc(a.pending, func(m conversation.Message) bool { return m.ID == message.ID })
	if pending {
		n.outcome = "The reply is kept in memory. It has not been saved to disk."
	} else if strings.TrimSpace(message.Content) != "" {
		n.outcome = "The partial response is saved."
	} else {
		n.outcome = "No response text was received."
	}
	sameProvider := message.Provider == "" || message.Provider == responseIdentity(a.config)
	sameModel := message.Model == "" || message.Model == a.config.Model
	if message.Role == "assistant" && !hiddenMessage(message) && message.Interrupted && sameProvider && sameModel {
		mode := "regenerate"
		n.action = "Retry response"
		if strings.TrimSpace(message.Content) != "" {
			mode, n.action = "continue", "Continue response"
		}
		n.canAct = func() bool {
			return !a.navigationBlocked() && a.file != nil && a.file.Document.ReadOnly == "" && provider.Supported(a.config.Kind) && strings.TrimSpace(a.config.Model) != ""
		}
		n.act = func() { a.generate(mode, message.ID) }
	}
	panel := ui.Column(c).Key("message-error:"+message.ID).AlignSelf(ui.Stretch).MinWidth(0).
		Margin(0, 14, 10).Padding(12).Gap(8).Radius(8).
		Border(1, c.Theme().Border.Mix(c.Theme().Warning, .45)).Background(c.Theme().Surface)
	panel.Children(func() { a.noticeContent(c, panel, n, nil) })
}

// Keep the same width when expanded. Diagnostic fields use a neutral reading
// color; only the warning icon and heading draw attention to the failure.
func (a *app) errorToasts(c *ui.Context) {
	t := c.Theme()
	width, _ := c.Size()
	ui.ToastViewportBase(c, func(viewport ui.Element, items []ui.Toast) {
		viewport.Padding(18).Gap(6)
		for _, item := range items {
			toast := ui.ToastBase(c, item)
			n, ok := item.Data.(errorNotice)
			if !ok {
				n = a.describeProblem(errors.New(item.Title))
			}
			ink := t.Warning
			if n.urgent {
				ink = t.Danger
			}
			if n.resolved != nil && n.resolved() {
				c.CloseToast(item.ID)
				continue
			}
			root := toast.Root.AlignSelf(ui.End).Width(min(float32(420), width-36)).Padding(12).Gap(8).Radius(10).
				Border(1, t.Border.Mix(ink, .55)).Background(t.Surface).
				Shadow(0, 12, 40, 0, ui.RGBA(0, 0, 0, .25))
			root.Children(func() { ui.Column(c).FillWidth().Gap(8).Children(func() { a.noticeContent(c, root, n, &toast) }) })
		}
	})
}

func (a *app) noticeContent(c *ui.Context, root ui.Element, n errorNotice, toast *ui.ToastParts) {
	t := c.Theme()
	fontSize := a.sidebarFontSize()
	ink := t.Warning
	if n.urgent {
		ink = t.Danger
	}
	expanded := ui.Local(root, "error-details", func() bool { return false })
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(8).Children(func() {
		ui.Icon(c, iconWarning).Size(16, 16).Margin(2, 0, 0).TextColor(ink)
		ui.Text(c, a.t(n.title)).Grow(1).MinWidth(0).FontSize(fontSize).FontWeight(600).FixedLineHeight(fontSize * 1.4).Selectable()
		if toast != nil {
			toast.CloseButton().Label(a.t("Dismiss error")).Size(24, 24).Shrink(0).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() { ui.Icon(c, iconClose).Size(15, 15).TextColor(t.TextMuted) })
		}
	})
	if n.reason != "" {
		ui.Text(c, a.t(n.reason)).FillWidth().FontSize(fontSize - 1).FixedLineHeight(fontSize * 1.4).TextColor(t.Text).Selectable()
	}
	if n.guidance != "" {
		ui.Text(c, a.t(n.guidance)).FillWidth().FontSize(fontSize - 1).FixedLineHeight(fontSize * 1.4).TextColor(t.TextMuted)
	}
	if n.action != "" || n.hasDetails() {
		ui.Row(c).FillWidth().Gap(12).Wrap().AlignItems(ui.Center).Children(func() {
			if n.action != "" {
				disabled := n.canAct != nil && !n.canAct()
				if ui.Button(c, a.t(n.action)).Disabled(disabled).FontSize(11).Clicked() && n.act != nil {
					n.act()
				}
			}
			if n.hasDetails() {
				label := "Details"
				if *expanded {
					label = "Less"
				}
				if ui.ButtonBase(c).Label(a.t(label)).Expanded(*expanded).Padding(4, 0).Children(func() {
					ui.Text(c, a.t(label)).FontSize(11).Underline().TextColor(t.TextMuted)
				}).Clicked() {
					*expanded = !*expanded
				}
			}
		})
	}
	if !*expanded || !n.hasDetails() {
		return
	}
	ui.Box(c).FillWidth().Height(1).Background(t.Border)
	_, height := c.Size()
	ui.Scroll(c).FillWidth().MaxHeight(min(height*.45, 280)).PaddingEnd(scrollbarGutter(c)).Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			for _, field := range n.fields() {
				ui.Text(c, a.t(field.label)+": "+a.noticeFieldValue(field)).FillWidth().FontSize(11).FixedLineHeight(16).TextColor(t.Text).Selectable()
			}
			if n.technical != "" {
				ui.Text(c, a.t("Technical details")).FontSize(11).FontWeight(600).TextColor(t.TextMuted)
				ui.Text(c, n.technical).FillWidth().Font("monospace").FontSize(11).FixedLineHeight(16).TextColor(t.Text).Selectable()
			}
		})
	})
	if ui.Button(c, a.t("Copy diagnostics")).FontSize(11).Clicked() {
		c.WriteClipboard(a.noticeDiagnostics(n))
		c.Announce(a.t("Copied"))
	}
}
