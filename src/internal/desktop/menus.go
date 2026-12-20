package desktop

import (
	"slices"
	"time"

	"chatmark/internal/conversation"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func menuDivider(c *ui.Context) {
	ui.Box(c).Height(1).FillWidth().Margin(4, 5).Background(c.Theme().Border)
}

func menuRow(c *ui.Context, row ui.Element, label string, icon *ui.SVG, danger bool) ui.Element {
	t := c.Theme()
	ink, muted := t.Text, t.TextMuted
	if danger {
		ink, muted = t.Danger, t.Danger
	}
	return row.Label(label).Height(31).FillWidth().MinWidth(0).Padding(0, 9).Gap(9).
		Radius(6).FontSize(12).AlignItems(ui.Center).Justify(ui.Start).Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(15, 15).Shrink(0).TextColor(muted)
		}
		ui.Text(c, label).TextColor(ink).SingleLine().MinWidth(0).Ellipsis("…")
	})
}

func menuButton(c *ui.Context, label string, icon *ui.SVG, danger bool) ui.Element {
	button := ui.ButtonBase(c).Role(ui.RoleMenuItem)
	if button.Hovered() || button.FocusVisible() {
		button.Background(c.Theme().SurfaceHover)
	}
	return menuRow(c, button, label, icon, danger)
}

func (a *app) conversationMenu(c *ui.Context, anchor ui.Element) {
	ui.PopoverBase(c, anchor, &a.toolboxOpen, func(panel ui.Element) {
		popupSurface(c, panel)
		panel.AttachTo(anchor, ui.AnchorBottomRight, ui.AnchorTopRight).Margin(7, 0, 0, 0).Width(220).
			Role(ui.RoleMenu).Label(a.t("Conversation actions"))
		ui.Column(c).FillWidth().FocusGroup(ui.Vertical).Children(func() {
			a.conversationMenuItems(c)
		})
	})
}

func (a *app) conversationMenuItems(c *ui.Context) {
	file := *a.file
	meta, disabled := file.Document.Meta, a.navigationBlocked()
	action := func(label string, icon *ui.SVG, danger, unavailable bool, run func()) {
		blocked := disabled
		switch label {
		case "Move to Folder", "Pin", "Unpin", "Archive", "Restore", "Move to Trash…":
			blocked = a.organizationUnavailable() || a.form != nil
		}
		if menuButton(c, a.t(label), icon, danger).Disabled(blocked || unavailable).Clicked() {
			a.toolboxOpen = false
			run()
		}
	}
	password := func(label, operation string, icon *ui.SVG, unavailable bool) {
		action(label, icon, false, unavailable, func() { a.password = &passwordForm{operation: operation} })
	}
	action("Move to Folder", iconFolderOpen, false, meta.Archived, func() { a.beginChatForm("move-chat", file.Path) })
	pin, archive := "Pin", "Archive"
	if meta.Pinned {
		pin = "Unpin"
	}
	if meta.Archived {
		archive = "Restore"
	}
	action(pin, iconPin, false, meta.Archived, func() {
		a.changeMetadata(file, conversation.MetadataPatch{Pinned: conversation.Bool(!meta.Pinned)})
	})
	if !file.IsDraft() && !file.Document.ReadOnly {
		action("Clone conversation", iconCopy, false, false, a.cloneConversation)
	}
	if !file.IsProtected() && !meta.Archived && !file.Document.ReadOnly {
		action("Schedule task…", iconClock, false, false, a.scheduleCurrentConversation)
	}
	if slices.ContainsFunc(file.Document.Messages, hiddenMessage) {
		label := "Show hidden"
		if a.showHidden {
			label = "Hide hidden messages"
		}
		action(label, iconContext, false, false, func() { a.showHidden = !a.showHidden })
	}
	if file.Document.HasRestorableMessages() {
		action("Restore Hidden Messages", iconRefresh, false, file.Document.ReadOnly, a.restoreHiddenMessages)
	}
	menuDivider(c)
	action(archive, iconArchive, false, file.IsDraft(), func() {
		a.changeMetadata(file, conversation.MetadataPatch{Archived: conversation.Bool(!meta.Archived)})
	})
	switch {
	case file.IsUnlocked():
		action("Lock now", iconLock, false, a.hasDraft(), a.lockChat)
	case file.IsProtected():
		password("Unlock", "unlock", iconLock, false)
	default:
		password("Encrypt conversation…", "protect", iconLock, meta.Archived || len(meta.Tasks) > 0 || a.hasDraft())
	}
	menuDivider(c)
	action("Export Conversation…", iconImport, false, false, func() { a.exportChat(false) })
	if meta.ArticleSource != nil {
		action("Export article Markdown", iconImport, false, file.IsProtected(), func() { a.exportArticle(file.Path) })
	}
	if file.IsProtected() || a.canUndoCurrent() {
		menuDivider(c)
		if file.IsProtected() {
			password("Change Password…", "change", iconKey, meta.Archived || a.hasDraft())
		}
		if file.IsUnlocked() {
			password("Remove Encryption", "remove", iconLock, meta.Archived || a.hasDraft())
			password("Export decrypted copy", "export", iconImport, false)
		}
		if a.canUndoCurrent() {
			action("Undo change", iconRefresh, false, false, a.undoLast)
		}
	}
	menuDivider(c)
	deleteLabel := "Move to Trash…"
	if file.IsDraft() {
		deleteLabel = "Discard"
	}
	action(deleteLabel, iconTrash, true, false, func() { a.beginChatForm("trash-chat", file.Path) })
	menuDivider(c)
	label := a.t("Created") + " " + menuDate(meta.CreatedAt) + " " + a.t("· Updated") + " " + menuDate(meta.UpdatedAt)
	ui.Row(c).Height(20).FillWidth().Gap(4).AlignItems(ui.Center).Padding(0, 4, 0, 9).Children(func() {
		ui.Text(c, label).Tooltip(label).FontSize(10).TextColor(c.Theme().TextMuted).SingleLine().MinWidth(0).Grow(1).Ellipsis("…")
		if iconButton(c, a.t("Copy link"), iconLink).Size(18, 18).Disabled(disabled || file.IsDraft()).Clicked() {
			a.toolboxOpen = false
			mygo.Clipboard.WriteText("chatmark://conversation/" + meta.ID)
		}
	})
}

func menuDate(value string) string {
	if date, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return date.Local().Format("1/2/06")
	}
	return value
}
