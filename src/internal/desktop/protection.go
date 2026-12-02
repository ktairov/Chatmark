package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"
)

type passwordForm struct{ operation, current, next, confirm, messageID string }

func (a *app) hasDraft() bool {
	return strings.TrimSpace(a.draft) != "" || len(a.pendingAttachments) > 0
}

func (a *app) lockedConversation(c *ui.Context) {
	t := c.Theme()
	muted := a.chromeMuted(c)
	ui.Row(c).FillWidth().Height(workspaceToolbarHeight).Shrink(0).Padding(0, 10).Gap(6).AlignItems(ui.Center).
		BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
		a.sidebarToggle(c)
		ui.Text(c, a.file.Document.Meta.Title).FontSize(14).Bold().Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		glyph := iconMoon
		if t.Dark {
			glyph = iconSun
		}
		if a.composerIcon(c, a.t("Toggle Day/Night Mode"), glyph, 17, false, false).Background(ui.Transparent).Clicked() {
			a.toggleMenuTheme()
		}
	})
	ui.Column(c).Grow(1).FillWidth().MinHeight(0).Justify(ui.Center).AlignItems(ui.Center).Padding(0, 20).Children(func() {
		ui.Icon(c, iconLockKeyhole).Size(42, 42).TextColor(muted)
		ui.Text(c, a.t("Conversation is locked")).FontSize(20).Bold().TextAlign(ui.Center).Margin(11, 0, 24)
		ui.Text(c, a.t("Enter the password to view its messages.")).
			MaxWidth(400).FontSize(14).LineHeight(1.5).TextAlign(ui.Center).TextColor(muted).Margin(0, 0, 13)
		label := a.t("Unlock conversation")
		button := ui.ButtonBase(c).Label(label).Height(38).Padding(0, 14).Gap(4).Radius(8).
			Background(sendAccent(t.Accent)).TextColor(ui.Hex("#ffffff")).AlignItems(ui.Center).
			Disabled(a.navigationBlocked())
		button.Children(func() {
			ui.Icon(c, iconUnlockKeyhole).Size(15, 15)
			ui.Text(c, label).FontSize(14).SingleLine()
		})
		if button.Clicked() {
			a.password = &passwordForm{operation: "unlock"}
		}
	})
}

func (a *app) lockChat() {
	if a.file == nil || a.hasDraft() {
		return
	}
	f, s := *a.file, a.store
	a.busy = true
	go func() {
		disk, err := s.Read(f.Path)
		a.update(func() {
			a.busy = false
			if err == nil {
				a.clearProtectedView()
				a.file = &disk
			}
			a.result("Conversation locked", err)
		})
	}()
}

func (a *app) clearProtectedView() {
	if a.file != nil {
		delete(a.toolActivities, a.file.Document.Meta.ID)
	}
	if a.file != nil && a.file.IsUnlocked() {
		delete(a.drafts, a.key())
		delete(a.undo, a.key())
		a.draft = ""
		a.editDraft = ""
		a.pendingAttachments = nil
		a.assetPreview = nil
	}
}

func (a *app) passwordView(c *ui.Context) {
	f := a.password
	if f == nil {
		return
	}
	title, action, pending := "Change password", "Save", ""
	switch f.operation {
	case "unlock":
		title, action, pending = "Unlock conversation", "Unlock", "Unlocking…"
	case "protect":
		title, action, pending = "Encrypt conversation", "Encrypt", "Encrypting…"
	case "remove":
		title, action = "Remove password", "Remove encryption"
	case "export":
		title, action = "Export decrypted copy", "Confirm"
	case "branch":
		title, action, pending = "Create branch", "Create branch", "Creating…"
	case "clone":
		title, action, pending = "Clone conversation", "Clone", "Creating…"
	}
	cancel := func() { a.password = nil }
	a.dialog(c, a.t(title), 460, 0, a.busy, cancel, func() {
		dialogBody(c, func() {
			if a.status == "Passwords must match and cannot be empty" {
				ui.Text(c, a.t(a.status)).TextColor(c.Theme().Danger)
			}
			if f.operation == "export" {
				ui.Text(c, a.t("The exported Markdown and copied attachments will be readable without a password."))
			} else {
				if f.operation != "protect" && f.operation != "branch" && f.operation != "clone" {
					a.formInput(c, "current-password", a.t("Current password"), &f.current).Password().Disabled(a.busy)
				}
				if f.operation == "protect" || f.operation == "change" || f.operation == "branch" || f.operation == "clone" {
					a.formInput(c, "new-password", a.t("New password"), &f.next).Password().Disabled(a.busy)
					a.formInput(c, "confirm-password", a.t("Confirm password"), &f.confirm).Password().Disabled(a.busy)
				}
			}
		})
		dialogFooter(c, func() {
			if a.dialogActionButton(c, a.t("Cancel"), "").Disabled(a.busy).Clicked() {
				cancel()
			}
			label := action
			if a.busy && pending != "" {
				label = pending
			}
			if a.dialogActionButton(c, a.t(label), "primary").Disabled(a.busy).Clicked() {
				a.applyPassword()
			}
		})
	})
}

func (a *app) applyPassword() {
	if a.password == nil || a.blocked() || a.file == nil {
		return
	}
	f := *a.password
	if f.operation == "export" {
		a.password = nil
		a.exportChat(true)
		return
	}
	if (f.operation == "protect" || f.operation == "change" || f.operation == "branch" || f.operation == "clone") && (f.next == "" || f.next != f.confirm) {
		a.status = "Passwords must match and cannot be empty"
		return
	}
	if f.operation == "branch" {
		a.createBranch(f.messageID, f.next)
		return
	}
	if f.operation == "clone" {
		a.createClone(f.next)
		return
	}
	if f.operation != "unlock" && f.operation != "protect" {
		a.password = nil
	}
	file, s := *a.file, a.store
	if f.operation == "unlock" {
		a.protectHidden, a.cleanProtected = false, false
	}
	a.busy = true
	go func() {
		var next workspace.File
		var err error
		switch f.operation {
		case "unlock":
			next, err = s.Unlock(file, f.current)
		case "protect":
			next, err = s.Protect(file, f.next)
		case "change":
			next, err = s.ChangePassword(file, f.current, f.next)
		case "remove":
			next, err = s.RemoveProtection(file, f.current)
		}
		entries, listErr := s.ListAll()
		a.update(func() {
			a.busy = false
			if err == nil {
				a.password = nil
				if !next.IsUnlocked() {
					a.clearProtectedView()
				}
				delete(a.undo, a.key())
				delete(a.drafts, a.key())
				a.assetPreview = nil
				a.file = &next
				a.entries = entries
			}
			a.result("Protection updated", errors.Join(err, listErr))
		})
	}()
}

func (a *app) importChat() {
	if a.navigationBlocked() || a.store == nil {
		return
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Filters: []mygo.FileFilter{{Name: "Chatmark Markdown", Extensions: []string{"md"}}}})
	if err != nil {
		a.reportProblem(err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	if a.file != nil && a.file.IsUnlocked() && a.hasDraft() {
		a.reportProblem("Send or clear the protected draft first")
		return
	}
	a.workspaceAction(func(s *workspace.Store) (string, error) {
		f, err := s.Import(paths[0])
		return f.Document.Meta.ID, err
	}, func() { a.selectedMessages = nil; a.query = ""; a.tagFilter = "" })
}

func (a *app) exportChat(decrypted bool) {
	if a.navigationBlocked() || a.file == nil {
		return
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Directory: true, CreateDirectories: true, Title: a.t("Export conversation")})
	if err != nil {
		a.reportProblem(err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	a.busy = true
	f, s := *a.file, a.store
	go func() {
		path, err := s.Export(f, paths[0], decrypted)
		a.update(func() { a.busy = false; a.result(path, err) })
	}()
}

func (a *app) chooseAttachment(open func(mygo.OpenDialogOptions) ([]string, error)) {
	if a.navigationBlocked() || a.file == nil || a.file.Document.ReadOnly != "" || a.file.Document.Meta.Archived {
		return
	}
	store, key, opening := a.store, a.key(), a.openingChat
	paths, err := open(mygo.OpenDialogOptions{
		Parent: a.win, Message: a.t("Attach a file"), CreateDirectories: true,
	})
	if a.store != store || a.key() != key || a.openingChat != opening || a.navigationBlocked() {
		return
	}
	if err != nil {
		a.reportProblem(err.Error())
		return
	}
	if len(paths) != 1 {
		return
	}
	a.busy = true
	go func() {
		attachment, err := workspace.PrepareAttachment(paths[0])
		a.update(func() {
			a.busy = false
			if err != nil {
				a.reportProblem(err.Error())
				return
			}
			a.addPendingAttachment(attachment)
		})
	}()
}

func (a *app) pasteClipboardImage(data []byte) {
	if len(data) == 0 || a.navigationBlocked() || a.recovery.path != "" || a.file == nil || a.file.Document.ReadOnly != "" {
		return
	}
	attachment, err := workspace.PrepareClipboardImage(a.t("Pasted image")+".png", data)
	if err != nil {
		a.reportProblem(err.Error())
		return
	}
	a.addPendingAttachment(attachment)
}

func (a *app) addPendingAttachment(attachment workspace.PreparedAttachment) {
	remaining := workspace.MaxMessageAttachmentBytes
	for _, pending := range a.pendingAttachments {
		remaining -= pending.Size()
	}
	if attachment.Size() > remaining {
		a.reportProblem("Attachments exceed 32 MiB per message")
		return
	}
	a.pendingAttachments = append(a.pendingAttachments, attachment)
}

func (a *app) attachmentComposer(c *ui.Context, disabled bool) {
	if a.composerIcon(c, a.t("Attach a copy"), iconAttach, 16, false, disabled).Clicked() {
		a.chooseAttachment(mygo.Dialog.Open)
	}
}

func (a *app) pendingAttachmentChips(c *ui.Context, disabled bool) {
	if len(a.pendingAttachments) == 0 {
		return
	}
	t := c.Theme()
	ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(6).Padding(5, 4, 0).Children(func() {
		for index, attachment := range a.pendingAttachments {
			c.Key(index)
			ui.Row(c).AlignItems(ui.Center).Gap(4).Padding(1, 5).Radius(10).
				Border(1, t.Border).Background(t.Surface).Children(func() {
				name := attachment.Name()
				ui.Text(c, attachment.Kind()+": "+name).FontSize(11).MaxWidth(200).SingleLine().Ellipsis("…").Tooltip(name)
				if iconButton(c, a.t("Remove attachment")+" · "+name, iconClose).Size(16, 16).Disabled(disabled).Clicked() {
					a.pendingAttachments = slices.Delete(slices.Clone(a.pendingAttachments), index, index+1)
				}
			})
		}
	})
}

func (a *app) messageAttachments(c *ui.Context, m conversation.Message) {
	for _, raw := range m.Attachments {
		var attachment workspace.Attachment
		if err := json.Unmarshal(raw, &attachment); err != nil {
			continue
		}
		c.Key("attachment:" + attachment.ID)
		if attachment.Kind == "conversation" || attachment.Kind == "message" {
			a.messageReference(c, attachment)
			continue
		}
		ui.Row(c).Wrap().Gap(6).Children(func() {
			ui.Text(c, attachment.Name)
			if attachment.Kind == "image" && a.actionButton(c, a.t("Preview image"), "").Disabled(a.navigationBlocked()).Clicked() {
				a.readAttachment(attachment, true)
			}
			if a.actionButton(c, a.t("Save attachment"), "").Disabled(a.navigationBlocked()).Clicked() {
				a.readAttachment(attachment, false)
			}
		})
		if a.assetPreview != nil && attachment.ID == a.previewID {
			ui.Image(c, a.assetPreview).Fit(ui.Contain).Height(240).FillWidth()
			if a.actionButton(c, a.t("Close preview"), "").Clicked() {
				a.assetPreview = nil
			}
		}
	}
}

func (a *app) messageReference(c *ui.Context, attachment workspace.Attachment) {
	chatID, messageID, err := attachment.ReferenceTarget()
	t := c.Theme()
	button := ui.ButtonBase(c).Label(attachment.Name).Tooltip(attachment.Name).Padding(2, 7).
		Border(1, t.Border).Radius(10).AlignSelf(ui.Start).Disabled(err != nil || a.navigationBlocked())
	button.Children(func() {
		text := ui.Text(c, attachment.Name).FontSize(11).TextColor(t.Accent).SingleLine().Ellipsis("…")
		if button.Hovered() {
			text.Underline()
		}
	})
	if button.Clicked() && !a.protectedDraftBlocksNavigation() {
		a.openLinkTarget(conversationLink{ID: chatID, Message: messageID})
	}
}

func (a *app) readAttachment(attachment workspace.Attachment, preview bool) {
	destination := ""
	if !preview {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, DefaultPath: filepath.Base(attachment.Name)})
		if err != nil {
			a.reportProblem(err.Error())
			return
		}
		if path == "" {
			return
		}
		destination = path
	}
	file, s := *a.file, a.store
	a.busy = true
	go func() {
		data, err := s.ReadAttachment(file, attachment)
		defer clear(data)
		var imageSource ui.ImageSource
		if err == nil {
			if preview {
				info, _, configErr := image.DecodeConfig(bytes.NewReader(data))
				if configErr != nil || info.Width <= 0 || info.Height <= 0 || int64(info.Width)*int64(info.Height) > 24_000_000 {
					err = errors.New("Unsupported image or image is too large")
				} else {
					imageSource, err = ui.DecodeImage(data)
				}
			} else {
				out, createErr := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				err = createErr
				if err == nil {
					_, err = out.Write(data)
					err = errors.Join(err, out.Close())
					if err != nil {
						err = errors.Join(err, os.Remove(destination))
					}
				}
			}
		}
		a.update(func() {
			a.busy = false
			if err == nil && preview {
				a.assetPreview, a.previewID = imageSource, attachment.ID
			}
			a.result("Attachment ready", err)
		})
	}()
}

func (a *app) protectedDraftBlocksNavigation() bool {
	if a.file != nil && a.file.IsUnlocked() && a.hasDraft() {
		a.reportProblem("Send or clear the protected draft first")
		return true
	}
	return false
}
