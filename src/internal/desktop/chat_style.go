package desktop

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"chatmark/internal/conversation"
	"github.com/egoist/mygo"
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
		return "Avenir Next, Avenir, Segoe UI, sans-serif"
	case "serif":
		return "Charter, Iowan Old Style, Georgia, serif"
	case "mono":
		return "monospace"
	default:
		return "Inter, system-ui"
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

const (
	chatColumnPadding      = 16
	historyRowPadding      = 2
	historyAvatarWidth     = 32
	historyAvatarGap       = 11
	contextPanelWidth      = 310
	contextPanelBreakpoint = 850
)

func (a *app) chatMessageWidth(c *ui.Context) float32 {
	window, _ := c.Size()
	width := a.conversationPaneWidth(window) - 2*(chatColumnPadding+scrollbarGutter(c))
	if a.contextOpen && a.contextPanelDocked(window) {
		width -= contextPanelWidth
	}
	return min(width, a.readingWidth()) - (2*historyRowPadding + historyAvatarWidth + historyAvatarGap)
}

func (a *app) contextPanelDocked(window float32) bool {
	return window > contextPanelBreakpoint && a.conversationPaneWidth(window) >= minConversationPaneWidth+contextPanelWidth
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
	ui.Row(c).FillWidth().MaxWidth(a.readingWidth()).AlignSelf(ui.Center).Gap(historyAvatarGap).Padding(6, historyRowPadding).
		Radius(10).Background(compactBackground(t, a.selectedMessages[m.ID])).Children(func() {
		ui.Column(c).Width(historyAvatarWidth).AlignItems(ui.Center).Gap(5).AlignSelf(ui.Stretch).Children(func() {
			ui.Row(c).Size(30, 30).Radius(10).Background(background).AlignItems(ui.Center).Justify(ui.Center).
				Children(func() { ui.Icon(c, icon).Size(16, 16).TextColor(ink) })
			if !last {
				ui.Column(c).Width(1).Grow(1).Background(t.Border)
			}
		})
		a.message(c, m)
	})
}

func (a *app) inlineMessageEditor(c *ui.Context) {
	t := c.Theme()
	reading := a.markdownOptions.Theme
	line := reading.FontSize * 1.55
	_, height := c.Size()
	disabled := a.blocked()
	ui.Column(c).Key("edit").FillWidth().MinWidth(0).Margin(3, 0, 0).Gap(7).Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Children(func() {
			input := ui.TextAreaBase(c, &a.editDraft).Label(a.t("Edit message")).AutoFocus().FocusRing(false).
				FillWidth().MinWidth(0).MinHeight(minChatEditorHeight).
				Font(reading.Font).FontSize(reading.FontSize).FixedLineHeight(line).TextColor(t.Text).
				Padding(11, 12, 9).PaddingEnd(22).Radius(9).Border(1, t.Accent).Background(a.paletteColor("code", t.Surface)).
				Shadow(0, 0, 0, 2, t.Accent.Alpha(.12)).Disabled(disabled)
			if a.state.MessageEditorHeight > 0 {
				input.Height(chatEditorHeight(c, a.state.MessageEditorHeight, minChatEditorHeight))
			} else {
				input.Lines(1, max(1, int(height/line)))
			}
			a.chatEditorGrip(c, input, &a.state.MessageEditorHeight, false, disabled)
		})
		ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.t("Markdown · ⌘ Enter to save")).FontSize(10).TextColor(a.chromeMuted(c)).
				Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			if a.dialogActionButton(c, a.t("Cancel"), "").Label(a.t("Cancel edit")).Height(27).
				FontSize(11).Padding(0, 10).Radius(7).Disabled(disabled).Clicked() {
				a.editingID, a.editDraft = "", ""
			}
			label := "Save"
			if a.busy {
				label = "Saving…"
			}
			if a.dialogActionButton(c, a.t(label), "primary").Label(a.t("Save edit")).Height(27).
				FontSize(11).Padding(0, 11).Disabled(disabled).Clicked() {
				a.saveEdit()
			}
		})
	})
}

func (a *app) messageFooter(c *ui.Context, card ui.Element, m conversation.Message, streaming bool) {
	ui.Row(c).Key("message-footer").FillWidth().MinHeight(25).Gap(10).AlignItems(ui.End).Children(func() {
		if streaming {
			a.generationActivity(c, m)
		} else {
			a.messageActions(c, card, m)
		}
		if (m.Role == "assistant" || m.Role == "summary") && m.TokensPerSecond != nil {
			hint := a.t("Generation speed")
			if m.OutputTokens != nil && !streaming {
				hint = strings.ReplaceAll(a.t("{value0} generated tokens"), "{value0}", a.contextTokenLabel(*m.OutputTokens))
			}
			label := fmt.Sprintf("%.1f %s", *m.TokensPerSecond, a.t("tok/s"))
			ui.Text(c, label).FontSize(10).TextColor(a.chromeMuted(c)).SingleLine().Shrink(0).
				Padding(4, 0).Tooltip(hint)
		}
	})
}

func (a *app) messageActions(c *ui.Context, card ui.Element, m conversation.Message) {
	actions := ui.Row(c).Grow(1).MinWidth(0).Wrap().AlignItems(ui.Center).Gap(3)
	if !card.Hovered() && !card.FocusWithin() && !a.selectedMessages[m.ID] {
		actions.Opacity(0)
	}
	actions.Children(func() {
		if a.messageAction(c, a.t("Copy"), iconCopy).Key("copy:" + m.ID).Clicked() {
			mygo.Clipboard.WriteText(m.Content)
		}
		if a.busy || a.file.Document.ReadOnly != "" || a.file.Document.Meta.Archived || hiddenMessage(m) {
			return
		}
		disabled := a.navigationBlocked()
		a.messageCompactAction(c, m, disabled)
		if m.Role == "summary" && len(m.SourceIDs) > 0 {
			if a.messageAction(c, a.t("Restore range"), iconRotateCCW).Disabled(disabled).Clicked() {
				a.restoreSummary(m.ID)
			}
		}
		if m.Role == "assistant" {
			if m.Interrupted && a.messageAction(c, a.t("Continue"), iconSendOnly).Disabled(disabled).Clicked() {
				a.generate("continue", m.ID)
			}
			if a.messageAction(c, a.t("Regenerate"), iconRotateCCW).Disabled(disabled).Clicked() {
				a.generate("regenerate", m.ID)
			}
		}
		if a.messageAction(c, a.t("Edit"), iconEdit).Disabled(disabled).Clicked() {
			a.startEdit(m)
		}
		if a.messageAction(c, a.t("Branch"), iconBranch).Disabled(disabled).Clicked() {
			a.branchAt(m.ID)
		}
		if a.messageAction(c, a.t("Clone"), iconCopy).Disabled(disabled || a.file.IsDraft()).Clicked() {
			a.cloneConversation()
		}
		if a.messageAction(c, a.t("Delete"), iconTrash).Disabled(disabled).Clicked() {
			a.mutate(func(d conversation.Document) (conversation.Document, error) {
				return d.DeleteMessage(m.ID)
			}, func() { a.selectedMessages = nil })
		}
	})
}

func (a *app) messageAction(c *ui.Context, label string, glyph *ui.SVG) ui.Element {
	t := c.Theme()
	ink := a.chromeMuted(c)
	button := ui.ButtonBase(c).Label(label).Height(25).Padding(4, 6).Gap(4).Radius(5).AlignItems(ui.Center)
	if button.Hovered() {
		button.Background(t.SurfaceHover)
		ink = t.Text
	}
	return button.Children(func() {
		ui.Icon(c, glyph).Size(12, 17).Shrink(0).TextColor(ink)
		ui.Text(c, label).FontSize(10).SingleLine().TextColor(ink)
	})
}

func compactBackground(t *ui.Theme, selected bool) ui.Color {
	if selected {
		return t.Selection
	}
	return ui.Transparent
}

func (a *app) composer(c *ui.Context, key string) {
	t := c.Theme()
	if a.file.Document.Meta.Archived {
		return
	}
	disabled := a.navigationBlocked() || a.file.Document.ReadOnly != ""
	ids := a.compactIDs()
	ui.Column(c).FillWidth().MaxWidth(a.readingWidth()).AlignSelf(ui.Center).Padding(0, 4, 0, 49).Gap(5).Children(func() {
		panel := ui.Column(c).FillWidth().Gap(3).Padding(8, 9).Radius(12).Border(1, t.Border).
			Background(t.Surface)
		if panel.FocusWithin() {
			panel.BorderColor(t.Accent)
		}
		panel.Children(func() {
			if len(ids) > 0 {
				a.compactComposer(c, ids, disabled)
				return
			}
			a.skillChips(c, disabled)
			a.pendingAttachmentChips(c, disabled)
			c.Key("composer:" + key)
			input := a.composerInput(c, disabled)
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(4).Children(func() {
				a.attachmentComposer(c, disabled)
				a.referencePicker(c, input, disabled)
				a.skillPicker(c, disabled)
				a.toolsControls(c, disabled)
				a.modelPicker(c, disabled)
				a.thinkingPicker(c, disabled)
				ui.Spacer(c)
				a.sendControls(c, disabled)
			})
			a.chatEditorGrip(c, input, &a.state.ComposerHeight, true, disabled)
		})
		hint := ""
		if len(ids) == 1 {
			hint = a.t("Select the last message to compact a range")
		} else if len(ids) >= 2 {
			hint = a.t("⌘ Enter to run the selected action")
		} else if a.toolsEnabled() {
			hint = a.t("Tools enabled · Results may be sent to the selected model")
		} else if binding := a.configuredShortcut(composerSubmit); binding != "" {
			hint = strings.ReplaceAll(a.t("{value0} to run the selected action"), "{value0}", displayShortcut(binding))
		}
		ui.Text(c, hint).TextAlign(ui.Center).FillWidth().TextColor(t.TextMuted).FontSize(10).Margin(0, 0, 7)
	})
}

func (a *app) compactComposer(c *ui.Context, ids []string, disabled bool) {
	t := c.Theme()
	detail := a.t("Choose the other end of the range")
	if len(ids) > 1 {
		chars := 0
		for _, m := range a.file.Document.Messages {
			if a.selectedMessages[m.ID] {
				chars += utf8.RuneCountInString(m.Content)
			}
		}
		detail = fmt.Sprintf("%d %s · ~%d %s", len(ids), a.t("messages"), (chars+3)/4, a.t("tokens"))
	}
	ui.Column(c).FillWidth().Height(62).Padding(9, 6).Gap(4).Justify(ui.Center).Children(func() {
		ui.Text(c, a.t("Compact")).FontSize(13).FontWeight(650)
		ui.Text(c, detail).FontSize(12).TextColor(t.TextMuted)
	})
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		a.modelPicker(c, disabled)
		ui.Spacer(c)
		if a.cancel != nil {
			if a.composerAction(c, a.t("Stop"), iconStop, true).Clicked() {
				a.cancel()
			}
			return
		}
		if a.composerAction(c, a.t("Cancel"), nil, false).Disabled(disabled).Clicked() {
			a.selectedMessages = nil
		}
		active := !disabled && len(ids) > 1
		if a.composerAction(c, a.t("Compact"), iconSparkles, active).Label(a.t("Compact selected")).Disabled(!active).Clicked() {
			a.compactSelected()
		}
	})
}

func (a *app) sidebarToggle(c *ui.Context) {
	label, glyph := "Hide sidebar", iconSidebarClose
	if a.sidebarHidden {
		label, glyph = "Show sidebar", iconSidebarOpen
	}
	if a.headerControl(c, a.t(label), glyph, false).Expanded(!a.sidebarHidden).Clicked() {
		a.sidebarHidden = !a.sidebarHidden
	}
}

func (a *app) chatHeader(c *ui.Context) {
	t := c.Theme()
	file := *a.file
	ui.Row(c).FillWidth().Height(workspaceToolbarHeight).Padding(0, 10).AlignItems(ui.Center).
		BorderWidth(0, 0, 1).BorderColor(t.Border).Gap(3).Children(func() {
		a.sidebarToggle(c)
		ui.Text(c, file.Document.Meta.Title).FontWeight(650).FontSize(14).Margin(0, 10).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		for _, tag := range file.Document.Meta.Tags {
			ui.Text(c, tag).FontSize(11).Padding(2, 6).Radius(8).Background(t.Surface).TextColor(t.TextMuted).SingleLine()
		}
		if file.IsUnlocked() && quietButton(c, a.t("Lock")).Disabled(a.navigationBlocked() || a.hasDraft()).Clicked() {
			a.lockChat()
		}
		if iconButton(c, a.t("Rename"), iconEdit).Disabled(a.navigationBlocked() || file.Document.Meta.Archived).Clicked() {
			a.startRename()
		}
		if iconButton(c, a.t("Edit Tags"), iconTag).Disabled(a.navigationBlocked()).Clicked() {
			a.beginChatForm("tags", file.Path)
		}
		more := iconButton(c, a.t("Conversation actions"), iconMore)
		if more.Clicked() || more.Shortcut(0, ui.KeyDown) {
			a.toolboxOpen = !a.toolboxOpen
		}
		a.conversationMenu(c, more)
		context := ui.ButtonBase(c).Label(a.t("Context")).Expanded(a.contextOpen).Height(29).Padding(0, 8).Gap(5).Radius(8).
			AlignItems(ui.Center)
		if a.contextOpen || context.Hovered() {
			context.Background(t.SurfaceHover)
		}
		context.Children(func() {
			ui.Icon(c, iconContext).Size(15, 15).TextColor(t.TextMuted)
			ui.Text(c, a.t("Context")).FontSize(12)
			ui.Text(c, a.contextTokenLabel(a.contextEstimate())+" "+a.t("est.")).FontSize(11).TextColor(t.TextMuted)
		})
		if context.Clicked() {
			a.contextOpen = !a.contextOpen
		}
	})
}

func (a *app) canUndoCurrent() bool {
	_, ok := a.undo[a.key()]
	return ok
}

func (a *app) systemDisclosure(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().MaxWidth(a.readingWidth()).AlignSelf(ui.Center).Padding(4, 3, 0).Children(func() {
		a.articleSourceView(c)
		a.branchSourceView(c)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			arrow := iconChevronRight
			if a.systemOpen {
				arrow = iconChevronDown
			}
			button := ui.ButtonBase(c).Label(a.t("System prompt")).Expanded(a.systemOpen).Height(28).
				AlignSelf(ui.Start).AlignItems(ui.Center).Gap(6).Padding(0, 0).Radius(6)
			button.Children(func() {
				ui.Icon(c, arrow).Size(16, 16).TextColor(t.TextMuted)
				ui.Text(c, a.t("System prompt")).FontSize(12).TextColor(t.TextMuted)
			})
			if button.Clicked() {
				a.systemOpen = !a.systemOpen
			}
			ui.Spacer(c)
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				a.costLabel(c, recordedConversationCost(a.file.Document.Messages), "Recorded conversation cost (USD)", 12)
				glyph := iconMoon
				if t.Dark {
					glyph = iconSun
				}
				if a.composerIcon(c, a.t("Toggle Day/Night Mode"), glyph, 17, false, false).Background(ui.Transparent).Clicked() {
					a.toggleMenuTheme()
				}
			})
		})
		if a.systemOpen {
			prompt := a.file.Document.System
			c.Key("conversation-system-prompt")
			textAreaControl(c, a.t("Instructions applied to this conversation"), &prompt, 76).
				Placeholder(a.t("Instructions applied to this conversation")).ReadOnly(true).
				BorderColor(t.Border).FontSize(13).Radius(9).Margin(6, 0, 0)
		}
	})
}

func (a *app) conversationSourceLink(c *ui.Context, label, tip, href string) {
	ink := a.chromeMuted(c)
	button := ui.ButtonBase(c).Label(label).Tooltip(tip).AlignSelf(ui.Start).AlignItems(ui.Center).
		Height(27).Gap(4).MinWidth(0).Disabled(a.navigationBlocked())
	if button.Hovered() {
		ink = c.Theme().Accent
	}
	button.Children(func() {
		ui.Icon(c, iconBranch).Size(17, 17).Shrink(0).TextColor(ink)
		ui.Text(c, label).FontSize(12).TextColor(ink).SingleLine().MinWidth(0).Ellipsis("…")
	})
	if button.Clicked() {
		a.followLink(href)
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
		a.renameConversationFooter(c, dismiss, a.saveTitle)
	})
}

func (a *app) renameConversationFooter(c *ui.Context, dismiss, submit func()) {
	dialogFooter(c, func() {
		if a.dialogActionButton(c, a.t("Cancel"), "").Disabled(a.busy).Clicked() {
			dismiss()
		}
		label := "Confirm"
		if a.busy {
			label = "Saving…"
		}
		if a.dialogActionButton(c, a.t(label), "primary").Disabled(a.busy).Clicked() {
			submit()
		}
	})
}
