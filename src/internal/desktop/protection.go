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
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"
)

type passwordForm struct{ operation, current, next, confirm, messageID string }

func (a *app) protectView(c *ui.Context) {
	f := *a.file
	ui.Row(c).Wrap().Gap(3).Children(func() {
		button := func(label, operation string, disabled bool) {
			if quietButton(c, a.t(label)).Disabled(disabled || a.navigationBlocked()).Clicked() {
				a.toolboxOpen = false
				a.password = &passwordForm{operation: operation}
			}
		}
		switch {
		case f.IsUnlocked():
			if quietButton(c, a.t("Lock")).Disabled(a.navigationBlocked() || a.hasDraft()).Clicked() {
				a.toolboxOpen = false
				a.lockChat()
			}
			button("Change password", "change", f.Document.Meta.Archived || a.hasDraft())
			button("Remove password", "remove", f.Document.Meta.Archived || a.hasDraft())
		case f.IsProtected():
			button("Unlock", "unlock", false)
			button("Change password", "change", f.Document.Meta.Archived || a.hasDraft())
		default:
			button("Set password", "protect", f.Document.Meta.Archived || len(f.Document.Meta.Tasks) > 0 || a.hasDraft())
		}
		if quietButton(c, a.t("Export conversation")).Disabled(a.navigationBlocked()).Clicked() {
			a.toolboxOpen = false
			a.exportChat(false)
		}
		if f.IsUnlocked() && quietButton(c, a.t("Export decrypted copy")).Disabled(a.navigationBlocked()).Clicked() {
			a.toolboxOpen = false
			a.password = &passwordForm{operation: "export"}
		}
	})
}

func (a *app) hasDraft() bool { return strings.TrimSpace(a.draft) != "" || len(a.attachmentPaths) > 0 }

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
	if a.file != nil && a.file.IsUnlocked() {
		delete(a.drafts, a.key())
		delete(a.undo, a.key())
		a.draft = ""
		a.editDraft = ""
		a.attachmentPaths = nil
		a.assetPreview = nil
	}
}

func (a *app) passwordView(c *ui.Context) {
	f := a.password
	if f == nil {
		return
	}
	title := map[string]string{"unlock": "Unlock", "protect": "Set password", "change": "Change password", "remove": "Remove password", "export": "Export decrypted copy", "branch": "Password for the branch"}[f.operation]
	cancel := func() { a.password = nil }
	a.dialog(c, a.t(title), 460, 0, a.busy, cancel, func() {
		dialogBody(c, func() {
			if a.status == "Passwords must match and cannot be empty" {
				ui.Text(c, a.t(a.status)).TextColor(c.Theme().Danger)
			}
			if f.operation == "export" {
				ui.Text(c, a.t("The exported Markdown and copied attachments will be readable without a password."))
			} else {
				if f.operation != "protect" && f.operation != "branch" {
					a.formInput(c, "current-password", a.t("Current password"), &f.current).Password().Disabled(a.busy)
				}
				if f.operation == "protect" || f.operation == "change" || f.operation == "branch" {
					a.formInput(c, "new-password", a.t("New password"), &f.next).Password().Disabled(a.busy)
					a.formInput(c, "confirm-password", a.t("Confirm password"), &f.confirm).Password().Disabled(a.busy)
				}
			}
		})
		dialogFooter(c, func() {
			if a.actionButton(c, a.t("Cancel"), "").Disabled(a.busy).Clicked() {
				cancel()
			}
			if a.actionButton(c, a.t("Apply"), "primary").Disabled(a.busy).Clicked() {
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
	if (f.operation == "protect" || f.operation == "change" || f.operation == "branch") && (f.next == "" || f.next != f.confirm) {
		a.status = "Passwords must match and cannot be empty"
		return
	}
	a.password = nil
	if f.operation == "branch" {
		a.createBranch(f.messageID, f.next)
		return
	}
	file, s := *a.file, a.store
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

func (a *app) chooseAttachments() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Multiple: true, Title: a.t("Attach files")})
	if err != nil {
		a.reportProblem(err.Error())
		return
	}
	a.attachmentPaths = append(a.attachmentPaths, paths...)
}

func (a *app) attachmentComposer(c *ui.Context) {
	if a.file.Document.ReadOnly != "" {
		return
	}
	ui.Row(c).Wrap().Gap(5).Children(func() {
		if iconButton(c, a.t("Attach files"), iconAttach).Disabled(a.navigationBlocked()).Clicked() {
			a.chooseAttachments()
		}
		if len(a.attachmentPaths) == 0 {
			return
		}
		ui.Checkbox(c, &a.linkAttachments, a.t("Link files without copying")).Disabled(a.navigationBlocked())
		names := make([]string, 0, len(a.attachmentPaths))
		for _, path := range a.attachmentPaths {
			names = append(names, filepath.Base(path))
		}
		ui.Text(c, strings.Join(names, ", ")).TextColor(c.Theme().TextMuted)
		if quietButton(c, a.t("Clear attachments")).Disabled(a.navigationBlocked()).Clicked() {
			a.attachmentPaths = nil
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
