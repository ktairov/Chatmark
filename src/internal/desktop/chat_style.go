package desktop

import (
	"slices"
	"strings"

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
	if a.file.Document.Meta.Archived {
		return
	}
	disabled := a.navigationBlocked() || a.file.Document.ReadOnly != ""
	ui.Column(c).FillWidth().MaxWidth(a.readingWidth()).AlignSelf(ui.Center).Padding(0, 2, 0, 45).Gap(5).Children(func() {
		panel := ui.Column(c).FillWidth().Gap(2).Padding(7, 8).Radius(13).Border(1, t.Border).
			Background(t.Surface).Shadow(0, 8, 30, 0, ui.RGBA(3, 8, 20, .11))
		if panel.FocusWithin() {
			panel.BorderColor(t.Accent)
		}
		panel.Children(func() {
			c.Key("composer:" + key)
			ui.TextAreaBase(c, &a.draft).Label(a.t("Message")).Placeholder(a.t("Message the model…")).
				Height(63).Padding(6, 6).FillWidth().Disabled(disabled)
			a.skillEditor(c)
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(4).Children(func() {
				a.attachmentComposer(c)
				a.toolsControls(c)
				label := a.config.Model
				for _, p := range a.preferences.Providers {
					if p.ID == a.config.ID {
						label = p.Name + " · " + label
						break
					}
				}
				if label == "" {
					label = a.t("Model")
				}
				model := quietButton(c, label+"  ⌄").Label(a.t("Model")).MaxWidth(250).Disabled(disabled)
				if model.Clicked() {
					a.modelOpen = !a.modelOpen
				}
				chromePopover(c, model, &a.modelOpen, func() {
					ui.Column(c).Width(380).Padding(10).Children(func() { a.connection(c) })
				})
				ui.Spacer(c)
				if a.cancel != nil {
					if iconButton(c, a.t("Stop"), iconStop).Background(t.Accent).Clicked() {
						a.cancel()
					}
				} else {
					inactive := disabled || !a.hasDraft()
					background, ink := t.Accent, t.AccentText
					if inactive {
						background, ink = a.paletteColor("code", t.Surface), t.TextMuted
					}
					button := ui.ButtonBase(c).Label(a.t("Send")).Height(32).Padding(0, 9).Gap(5).Radius(8).Border(1, t.Border).
						Background(background).AlignItems(ui.Center).Disabled(inactive)
					button.Children(func() {
						ui.Icon(c, iconSend).Size(15, 15).TextColor(ink)
						ui.Text(c, a.t("Send")).FontSize(12).FontWeight(650).TextColor(ink)
					})
					if button.Clicked() {
						a.send()
					}
				}
			})
		})
		ui.Text(c, a.t("⌘ Enter to send")).TextAlign(ui.Center).FillWidth().TextColor(t.TextMuted).FontSize(10)
	})
}

func (a *app) sidebarToggle(c *ui.Context) {
	label := "Hide sidebar"
	if a.sidebarHidden {
		label = "Show sidebar"
	}
	if iconButton(c, a.t(label), iconSidebar).Border(1, c.Theme().Border).Clicked() {
		a.sidebarHidden = !a.sidebarHidden
	}
}

func (a *app) chatHeader(c *ui.Context) {
	t := c.Theme()
	file := *a.file
	ui.Row(c).FillWidth().Height(54).AlignItems(ui.Center).BorderWidth(0, 0, 1).BorderColor(t.Border).Gap(6).Children(func() {
		a.sidebarToggle(c)
		ui.Text(c, file.Document.Meta.Title).FontWeight(650).FontSize(14).Grow(1).MinWidth(0).SingleLine()
		for _, tag := range file.Document.Meta.Tags {
			ui.Text(c, tag).FontSize(11).Padding(2, 6).Radius(8).Background(t.Surface).TextColor(t.TextMuted).SingleLine()
		}
		if file.IsProtected() {
			if file.IsUnlocked() {
				if quietButton(c, a.t("Lock")).Disabled(a.navigationBlocked() || a.hasDraft()).Clicked() {
					a.lockChat()
				}
			} else if quietButton(c, a.t("Unlock")).Disabled(a.navigationBlocked()).Clicked() {
				a.password = &passwordForm{operation: "unlock"}
			}
		}
		if iconButton(c, a.t("Rename"), iconEdit).Disabled(a.navigationBlocked() || file.Document.Meta.Archived).Clicked() {
			a.startRename()
		}
		if iconButton(c, a.t("Edit Tags"), iconTag).Disabled(a.navigationBlocked()).Clicked() {
			a.beginChatForm("tags", file.Path)
		}
		more := iconButton(c, a.t("Conversation actions"), iconMore)
		if more.Clicked() {
			a.toolboxOpen = !a.toolboxOpen
		}
		chromePopover(c, more, &a.toolboxOpen, func() {
			ui.Column(c).Width(330).Gap(8).Padding(8).Children(func() {
				a.chatOrganization(c)
				a.protectView(c)
				if quietButton(c, a.t("Undo change")).Disabled(!a.canUndoCurrent() || a.navigationBlocked()).Clicked() {
					a.undoLast()
					a.toolboxOpen = false
				}
			})
		})
		context := ui.ButtonBase(c).Label(a.t("Context")).Height(32).Padding(0, 8).Gap(5).Radius(8).
			AlignItems(ui.Center).Border(1, t.Border).Background(t.Surface)
		context.Children(func() {
			ui.Icon(c, iconContext).Size(15, 15).TextColor(t.TextMuted)
			ui.Text(c, a.t("Context")).FontSize(12)
		})
		if context.Clicked() {
			a.contextOpen = !a.contextOpen
		}
		width, _ := c.Size()
		if width < 1020 {
			chromePopover(c, context, &a.contextOpen, func() {
				ui.Column(c).Width(310).Padding(10).Gap(8).Children(func() { a.contextToolbar(c) })
			})
		}
		if a.sidebarHidden {
			a.settingsButton(c)
		}
	})
}

func (a *app) canUndoCurrent() bool {
	_, ok := a.undo[a.key()]
	return ok
}

func (a *app) contextPanel(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(280).Shrink(0).FillHeight().BorderStartWidth(1).BorderColor(t.Border).
		Background(t.Surface).Children(func() {
		ui.Row(c).FillWidth().Height(52).Padding(0, 12).AlignItems(ui.Center).BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
			ui.Text(c, a.t("Context")).FontWeight(650).Grow(1)
			if iconButton(c, a.t("Close"), iconClose).Clicked() {
				a.contextOpen = false
			}
		})
		ui.Column(c).FillWidth().Padding(10).Gap(7).Children(func() { a.contextToolbar(c) })
		rows := make([]conversation.Message, 0, len(a.file.Document.Messages))
		for _, m := range a.file.Document.Messages {
			if !hiddenMessage(m) && m.Content != "" {
				rows = append(rows, m)
			}
		}
		excluded := a.file.Document.Context.Excluded
		ui.List(c, nil, len(rows)).Grow(1).FillWidth().MinHeight(0).Padding(8).Gap(6).
			ItemKey(func(i int) any { return rows[i].ID }).Rows(func(row ui.ListRow) {
			c, m := row.Context, rows[row.Index]
			snippet, count := m.Content, 0
			for i := range m.Content {
				if count == 140 {
					snippet = m.Content[:i] + "…"
					break
				}
				count++
			}
			item := ui.ButtonBase(c).Label(a.t("Go to message")).FillWidth().Padding(8).Radius(7).Border(1, t.Border).
				Background(t.Background).Justify(ui.Start)
			if slices.Contains(excluded, m.ID) {
				item.Opacity(.6)
			}
			item.Children(func() {
				ui.Column(c).MinWidth(0).FillWidth().Gap(4).Children(func() {
					ui.Text(c, a.t(strings.ToUpper(m.Role))).FontSize(10).TextColor(t.TextMuted)
					ui.Text(c, snippet).FontSize(12)
				})
			})
			if item.Clicked() {
				a.revealMessage = m.ID
			}
		})
	})
}

func (a *app) systemDisclosure(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().MaxWidth(a.readingWidth()).AlignSelf(ui.Center).AlignItems(ui.Center).MinHeight(30).Children(func() {
		label := "› "
		if a.systemOpen {
			label = "⌄ "
		}
		if quietButton(c, label+a.t("System prompt")).Label(a.t("System prompt")).TextColor(t.TextMuted).Clicked() {
			a.systemOpen = !a.systemOpen
		}
	})
	if a.systemOpen {
		text := a.file.Document.System
		if text == "" {
			text = a.t("No system prompt")
		}
		ui.Text(c, text).Selectable().FillWidth().MaxWidth(a.readingWidth()).AlignSelf(ui.Center).Padding(10).
			Radius(8).Border(1, t.Border).Background(t.Surface).FontSize(13)
	}
}

func (a *app) renameDialog(c *ui.Context) {
	dismiss := func() { a.renaming = false }
	a.dialog(c, a.t("Rename conversation"), 460, 0, a.busy, dismiss, func() {
		dialogBody(c, func() {
			if a.formInput(c, "rename", a.t("Conversation title"), &a.titleDraft).Disabled(a.busy).Submitted() {
				a.saveTitle()
			}
		})
		dialogFooter(c, func() {
			if a.actionButton(c, a.t("Cancel rename"), "").Disabled(a.busy).Clicked() {
				dismiss()
			}
			if a.actionButton(c, a.t("Save title"), "primary").Disabled(a.busy).Clicked() {
				a.saveTitle()
			}
		})
	})
}
