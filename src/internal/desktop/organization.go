package desktop

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type organizationForm struct {
	operation, path, value string
	errorText              string
	file                   *workspace.File
}
type fileDrag struct {
	Path   string
	Folder bool
}

func folderFor(path string) string {
	folder := filepath.ToSlash(filepath.Dir(path))
	if folder == "." {
		return ""
	}
	return folder
}

func (a *app) canOrganizeWorkspace() bool {
	if len(a.generations) > 0 {
		a.reportProblem("Finish or stop active replies before organizing the workspace.")
		return false
	}
	return !a.protectedDraftBlocksNavigation() && !a.blocked() && a.systemDraft == nil && a.store != nil
}

func (a *app) workspaceAction(work func(*workspace.Store) (string, error), done func()) {
	if !a.canOrganizeWorkspace() {
		return
	}
	a.keepDraft()
	previous := a.file
	store, oldEntries, id := a.store, slices.Clone(a.entries), ""
	if a.file != nil {
		id = a.file.Document.Meta.ID
	}
	removeDrafts := a.form != nil && strings.HasPrefix(a.form.operation, "trash")
	a.ioBusy = true
	go func() {
		focus, err := work(store)
		if focus != "" {
			id = focus
		}
		entries, listErr := store.ListAll()
		folders, folderErr := store.Folders()
		var selected *workspace.File
		if focus == "" && previous != nil && previous.IsDraft() {
			selected = previous
		} else if id != "" {
			for _, entry := range entries {
				if entry.ID == id {
					f, readErr := store.Read(entry.Path)
					if readErr != nil {
						err = errors.Join(err, readErr)
					} else {
						selected = &f
					}
					break
				}
			}
		}
		a.update(func() {
			a.ioBusy = false
			for _, old := range oldEntries {
				oldKey := filepath.Join(store.Root, old.Path)
				i := slices.IndexFunc(entries, func(e workspace.Entry) bool { return e.ID == old.ID })
				if i >= 0 && entries[i].Path != old.Path {
					newKey := filepath.Join(store.Root, entries[i].Path)
					if draft, ok := a.drafts[oldKey]; ok {
						a.drafts[newKey] = draft
						delete(a.drafts, oldKey)
					}
					if change, ok := a.undo[oldKey]; ok {
						delete(a.undo, oldKey)
						a.rememberUndo(newKey, change)
					}
				} else if i < 0 && removeDrafts {
					delete(a.drafts, oldKey)
					delete(a.undo, oldKey)
				}
			}
			a.folders, a.file = folders, selected
			a.setEntries(entries)
			a.assetPreview = nil
			a.restoreDraft()
			if selected != nil {
				a.showArchive = selected.Document.Meta.Archived
				if !a.showArchive {
					a.activeFolder = folderFor(selected.Path)
				}
			}
			if !slices.Contains(folders, a.activeFolder) {
				a.activeFolder = ""
			}
			if err != nil && a.form != nil {
				a.form.errorText = err.Error()
			}
			if err == nil {
				a.form = nil
				if done != nil {
					done()
				}
			}
			a.rememberWorkspace()
			a.result("Changes saved", errors.Join(err, listErr, folderErr))
		})
	}()
}

// chatAction updates just the saved chat; bulk workspace operations still reload metadata.
func (a *app) chatAction(file workspace.File, work func(*workspace.Store) (workspace.File, error), done func()) {
	if !a.canOrganizeWorkspace() {
		return
	}
	a.keepDraft()
	store := a.store
	a.ioBusy = true
	go func() {
		saved, err := work(store)
		a.update(func() {
			a.ioBusy = false
			if a.store != store {
				return
			}
			if err != nil {
				if a.form != nil {
					a.form.errorText = err.Error()
				}
				a.result("Changes saved", err)
				return
			}
			oldKey, newKey := generationKey(store, file.Path), generationKey(store, saved.Path)
			if oldKey != newKey {
				if draft, ok := a.drafts[oldKey]; ok {
					a.drafts[newKey] = draft
					delete(a.drafts, oldKey)
				}
				if undo, ok := a.undo[oldKey]; ok {
					delete(a.undo, oldKey)
					a.rememberUndo(newKey, undo)
				}
			}
			a.replaceChatEntry(store, file.Path, saved.ListingEntry())
			if a.file != nil && a.file.Document.Meta.ID == saved.Document.Meta.ID {
				a.file = &saved
				a.assetPreview = nil
				a.restoreDraft()
				a.showArchive = saved.Document.Meta.Archived
				if !a.showArchive {
					a.activeFolder = folderFor(saved.Path)
				}
			}
			a.form = nil
			if done != nil {
				done()
			}
			a.rememberWorkspace()
			a.result("Changes saved", nil)
		})
	}()
}

func (a *app) changeMetadata(file workspace.File, p conversation.MetadataPatch) {
	a.toolboxOpen = false
	a.chatAction(file, func(s *workspace.Store) (workspace.File, error) { return s.Organize(file, p) }, nil)
}

func (a *app) beginFolderForm(operation, path string) {
	if a.navigationBlocked() {
		return
	}
	value := ""
	if operation == "rename-folder" {
		value = filepath.Base(path)
	}
	a.form = &organizationForm{operation: operation, path: path, value: value}
}
func (a *app) beginChatForm(operation, path string) {
	a.toolboxOpen = false
	if a.navigationBlocked() || a.store == nil {
		return
	}
	if a.file != nil && a.file.IsDraft() && a.file.Path == path {
		a.setChatForm(operation, *a.file)
		return
	}
	s, origin, page := a.store, a.key(), a.tasksPage
	withBusy(a, func() bool { return a.key() == origin && a.tasksPage == page }, func() (workspace.File, error) {
		return s.Read(path)
	}, func(file workspace.File, err error) {
		if err != nil {
			a.reportError("Opening conversation form", err)
			return
		}
		a.setChatForm(operation, file)
	})
}

func (a *app) setChatForm(operation string, file workspace.File) {
	value := ""
	switch operation {
	case "tags":
		value = strings.Join(file.Document.Meta.Tags, ", ")
	case "rename-chat":
		value = file.Document.Meta.Title
	case "move-chat":
		value = folderFor(file.Path)
	case "trash-chat":
		if file.IsDraft() {
			operation = "discard-draft"
		}
	}
	a.form = &organizationForm{operation: operation, path: file.Path, value: value, file: &file}
}

func (a *app) applyOrganizationForm() {
	if a.form == nil || a.blocked() {
		return
	}
	f := *a.form
	if f.operation == "new-folder" {
		a.createWorkspaceFolder(a.form)
		return
	}
	if f.operation == "discard-draft" {
		delete(a.drafts, a.key())
		a.form, a.file = nil, nil
		a.draft, a.pendingAttachments = "", nil
		a.status = "Draft discarded"
		return
	}
	if f.file != nil {
		var patch conversation.MetadataPatch
		switch f.operation {
		case "rename-chat":
			patch.Title = &f.value
		case "move-chat":
			patch.Folder = &f.value
		case "tags":
			tags := strings.Split(f.value, ",")
			patch.Tags = &tags
		}
		if patch.Title != nil || patch.Folder != nil || patch.Tags != nil {
			a.chatAction(*f.file, func(s *workspace.Store) (workspace.File, error) { return s.Organize(*f.file, patch) }, nil)
			return
		}
	}

	trash := a.trash
	if trash == nil {
		trash = func(path string) error { return mygo.Shell.TrashItem(path) }
	}
	a.workspaceAction(func(s *workspace.Store) (string, error) {
		var err error
		switch f.operation {
		case "rename-folder":
			if strings.ContainsAny(f.value, "/\\") || strings.TrimSpace(f.value) == "" {
				return "", errors.New("Invalid folder name")
			}
			err = s.MoveFolder(f.path, filepath.ToSlash(filepath.Join(filepath.Dir(f.path), f.value)))
		case "move-folder":
			err = s.MoveFolder(f.path, filepath.ToSlash(filepath.Join(f.value, filepath.Base(f.path))))
		case "trash-folder":
			err = s.TrashFolder(f.path, trash)
		case "rename-chat":
			_, err = s.Organize(*f.file, conversation.MetadataPatch{Title: &f.value})
		case "move-chat":
			_, err = s.Move(*f.file, f.value)
		case "tags":
			tags := strings.Split(f.value, ",")
			_, err = s.Organize(*f.file, conversation.MetadataPatch{Tags: &tags})
		case "trash-chat":
			err = s.Trash(*f.file, trash)
		case "delete-tag":
			err = s.RemoveTag(f.value)
		}
		return "", err
	}, nil)
}

func (a *app) createWorkspaceFolder(form *organizationForm) {
	if !a.canOrganizeWorkspace() {
		return
	}
	name := strings.TrimSpace(form.value)
	if name == "" || strings.ContainsAny(name, "/\\") || workspace.ValidateFolder(name) != nil {
		form.errorText = "Invalid folder name"
		return
	}
	path := filepath.ToSlash(filepath.Join(form.path, name))
	store := a.store
	form.errorText = ""
	withBusy(a, func() bool { return a.form == form }, func() (struct{}, error) {
		return struct{}{}, store.CreateFolder(path)
	}, func(_ struct{}, err error) {
		if err != nil {
			form.errorText = err.Error()
			return
		}
		if index, exists := slices.BinarySearch(a.folders, path); !exists {
			a.folders = slices.Insert(a.folders, index, path)
		}
		a.form = nil
		a.result("Changes saved", nil)
	})
}

func (a *app) newFolderDialog(c *ui.Context, form *organizationForm) {
	dismiss := func() { a.form = nil }
	submit := false
	a.dialog(c, a.t("New folder"), 460, 0, a.busy(), dismiss, func() {
		dialogBody(c, func() {
			if form.errorText != "" {
				ui.Text(c, a.t(form.errorText)).TextColor(c.Theme().Danger)
			}
			submit = a.formInput(c, "folder-name", a.t("Folder name"), &form.value).AutoFocus().ReadOnly(a.busy()).Submitted()
		})
		dialogFooter(c, func() {
			if a.dialogActionButton(c, a.t("Cancel"), "").Disabled(a.busy()).Clicked() {
				dismiss()
			}
			if a.dialogActionButton(c, a.t("Confirm"), "primary").Disabled(strings.TrimSpace(form.value) == "").Clicked() {
				submit = true
			}
		})
	})
	if submit && a.form == form && !a.blocked() && strings.TrimSpace(form.value) != "" {
		previousError := form.errorText
		a.applyOrganizationForm()
		if form.errorText != previousError {
			c.Invalidate()
		}
	}
}

func (a *app) organizationFormView(c *ui.Context) {
	f := a.form
	if f.operation == "new-folder" {
		a.newFolderDialog(c, f)
		return
	}
	label := map[string]string{"rename-folder": "Rename folder", "move-folder": "Move folder", "trash-folder": "Move folder to Trash", "rename-chat": "Rename conversation", "move-chat": "Move conversation", "tags": "Tags (comma separated)", "trash-chat": "Move conversation to Trash", "delete-tag": "Delete tag everywhere", "discard-draft": "Discard conversation?"}[f.operation]
	cancel := func() { a.form = nil }
	a.dialog(c, a.t(label), 460, 0, a.busy(), cancel, func() {
		dialogBody(c, func() {
			if f.errorText != "" {
				ui.Text(c, a.t(f.errorText)).TextColor(c.Theme().Danger)
			}
			if f.operation == "discard-draft" {
				ui.Text(c, a.t("This unsaved conversation will be discarded."))
			} else if strings.HasPrefix(f.operation, "trash") {
				ui.Text(c, a.t("This moves the selected files to the system Trash."))
			} else if f.operation == "delete-tag" {
				ui.Text(c, f.value).FontWeight(650)
				ui.Text(c, a.t("Deleting a tag removes it from every conversation in this workspace."))
			} else if f.operation == "move-chat" || f.operation == "move-folder" {
				options := append([]string{a.t("Workspace root")}, a.folders...)
				selected := f.value
				if selected == "" {
					selected = a.t("Workspace root")
				}
				label := a.t("Destination folder")
				formLabel(c, label)
				c.Key("destination")
				if formSelect(c, label, &selected, options, a.busy()).FillWidth().Changed() {
					if selected == a.t("Workspace root") {
						f.value = ""
					} else {
						f.value = selected
					}
				}
			} else if f.operation == "rename-chat" {
				a.formInput(c, "rename-chat", a.t("Conversation title"), &f.value).Disabled(a.busy())
			} else {
				c.Key("organization-input")
				a.formInput(c, "organization-value", a.t("Folder name or tags"), &f.value).Disabled(a.busy())
			}
		})
		if f.operation == "rename-chat" {
			a.renameConversationFooter(c, cancel, a.applyOrganizationForm)
			return
		}
		apply, destructive := "Apply", false
		switch {
		case f.operation == "rename-folder" || f.operation == "move-chat":
			apply = "Confirm"
		case f.operation == "tags":
			apply = "Save"
		case f.operation == "discard-draft":
			apply, destructive = "Discard", true
		case strings.HasPrefix(f.operation, "trash"):
			apply, destructive = "Move to Trash", true
		case f.operation == "delete-tag":
			apply, destructive = "Delete", true
		}
		if destructive {
			a.destructiveDialogFooter(c, a.t(apply), a.busy(), a.busy(), cancel, a.applyOrganizationForm)
			return
		}
		dialogFooter(c, func() {
			if a.dialogActionButton(c, a.t("Cancel"), "").Disabled(a.busy()).Clicked() {
				cancel()
			}
			if a.dialogActionButton(c, a.t(apply), "primary").Disabled(a.busy()).Clicked() {
				a.applyOrganizationForm()
			}
		})
	})
}

func (a *app) dropFolder(row ui.Element, folder string, accent ui.Color) {
	if _, over := ui.DragOver[fileDrag](row); over {
		row.Border(1, accent)
	}
	if drag, ok := ui.Drop[fileDrag](row); ok && !a.navigationBlocked() {
		a.workspaceAction(func(s *workspace.Store) (string, error) {
			if drag.Folder {
				return "", s.MoveFolder(drag.Path, filepath.ToSlash(filepath.Join(folder, filepath.Base(drag.Path))))
			}
			file, err := s.Read(drag.Path)
			if err != nil {
				return "", err
			}
			_, err = s.Move(file, folder)
			return "", err
		}, nil)
	}
}
