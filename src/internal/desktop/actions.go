package desktop

import (
	"path/filepath"
	"slices"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/workspace"
)

func (a *app) key() string {
	if a.file == nil || a.store == nil {
		return ""
	}
	return filepath.Join(a.store.Root, a.file.Path)
}

func (a *app) displayedMessages() []conversation.Message {
	if a.file == nil {
		return nil
	}
	if a.live == nil && len(a.pending) == 0 {
		return a.file.Document.Messages
	}
	result := slices.Clone(a.file.Document.Messages)
	put := func(m conversation.Message) {
		for i := range result {
			if result[i].ID == m.ID {
				result[i] = m
				return
			}
		}
		result = append(result, m)
	}
	if a.live != nil {
		put(*a.live)
	}
	for _, m := range a.pending {
		put(m)
	}

	return result
}

func (a *app) mutate(change func(conversation.Document) (conversation.Document, error), done func()) {
	if a.blocked() || a.file == nil {
		return
	}
	a.ioBusy = true
	file, store, key := *a.file, a.store, a.key()
	go func() {
		saved := file
		var err error
		if file.IsDraft() {
			saved.Document, err = change(file.Document)
		} else {
			saved, err = store.Mutate(file, change)
		}
		var undo conversation.UndoChange
		if err == nil {
			undo = conversation.NewUndoChange(file.Document, saved.Document)
		}

		a.update(func() {
			a.ioBusy = false
			if err == nil {
				if a.undo == nil {
					a.undo = map[string]conversation.UndoChange{}
				}
				savedKey := generationKey(store, saved.Path)
				if key != savedKey {
					delete(a.undo, key)
					if draft, ok := a.drafts[key]; ok {
						a.drafts[savedKey] = draft
						delete(a.drafts, key)
					}
				}
				a.rememberUndo(savedKey, undo)
				a.file = &saved
				if !file.IsDraft() {
					a.replaceChatEntry(store, file.Path, saved.ListingEntry())
				}
				if done != nil {
					done()
				}
				if key != savedKey {
					a.persistSession()
				}
			}
			a.result("Changes saved", err)
		})
	}()
}

func (a *app) startRename() {
	if a.navigationBlocked() || a.file == nil || a.file.Document.Meta.Archived {
		return
	}
	a.titleDraft, a.renaming = a.file.Document.Meta.Title, true
}
func (a *app) saveTitle() {
	if !a.renaming {
		return
	}
	title := a.titleDraft
	if a.file != nil && a.file.Document.ReadOnly != "" {
		file := *a.file
		a.workspaceAction(func(s *workspace.Store) (string, error) {
			_, err := s.Organize(file, conversation.MetadataPatch{Title: &title})
			return "", err
		}, func() { a.renaming = false })
		return
	}
	a.mutate(func(d conversation.Document) (conversation.Document, error) { return d.Update(&title, nil) }, func() { a.renaming = false })
}
func (a *app) startEdit(m conversation.Message) {
	if a.navigationBlocked() || a.file == nil || a.file.Document.ReadOnly != "" {
		return
	}
	a.editingID, a.editDraft = m.ID, m.Content
}
func (a *app) saveEdit() {
	if a.editingID == "" {
		return
	}
	id, text := a.editingID, a.editDraft
	a.mutate(func(d conversation.Document) (conversation.Document, error) { return d.Edit(id, text) }, func() { a.editingID, a.editDraft = "", "" })
}
func (a *app) restoreHiddenMessages() {
	if a.navigationBlocked() || a.file == nil || !a.file.Document.HasRestorableMessages() {
		return
	}
	a.mutate(conversation.Document.RestoreHiddenMessages, nil)
}

func (a *app) undoLast() {
	if a.navigationBlocked() || a.file == nil {
		return
	}
	change, ok := a.undo[a.key()]
	if !ok {
		return
	}
	a.mutate(change.Apply, func() { delete(a.undo, a.key()) })
}

func responseIdentity(cfg provider.Config) string {
	if cfg.ID != "" {
		return cfg.ID
	}
	return cfg.Kind
}

func writeReply(mutate func(workspace.File, func(conversation.Document) (conversation.Document, error)) (workspace.File, error), file workspace.File, reply conversation.Message) (workspace.File, error) {
	for _, m := range file.Document.Messages {
		if m.ID == reply.ID {
			return mutate(file, func(d conversation.Document) (conversation.Document, error) {
				return d.Update(nil, map[string]conversation.Message{reply.ID: reply})
			})
		}
	}
	return mutate(file, func(d conversation.Document) (conversation.Document, error) {
		return d.Append(reply)
	})
}
