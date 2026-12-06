package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/timestamps"
	"chatmark/internal/workspace"
)

type chatGeneration struct {
	file    workspace.File
	cancel  context.CancelFunc
	stop    context.CancelFunc
	live    *conversation.Message
	pending *conversation.Message
	status  string
}

var errResponseStopped = errors.New("response stopped by user")

// Only explicit Stop/Escape uses the user cancellation cause. Locking, shutdown,
// deadlines and workspace recovery keep their own cancellation semantics.
func (a *app) stopCurrentResponse() {
	if a.stopResponse != nil {
		a.stopResponse()
	} else if a.cancel != nil {
		a.cancel()
	}
}

// A checked-out chat can be switched during inference, after its outgoing
// message has been saved. Other write operations still use navigationBlocked.
func (a *app) chatNavigationBlocked() bool {
	return a.ioBusy || len(a.pending) > 0 || a.editingID != "" || a.systemDraft != nil || a.renaming ||
		a.settingsOpen || a.form != nil || a.password != nil || a.quitPrompt ||
		a.generating() && (a.file == nil || a.file.IsProtected())
}

func (a *app) detachGeneration() {
	if a.activeGeneration != nil {
		a.activeGeneration, a.live, a.cancel, a.stopResponse = nil, nil, nil, nil
	}
}

func (a *app) clearOpeningChat() {
	if a.openingChat != nil {
		key := a.openingChat.key
		if gen := a.generations[key]; gen != nil && gen.cancel == nil && gen.pending == nil {
			delete(a.generations, key)
		}
		a.openingChat = nil
	}
}

func (a *app) attachGeneration() {
	key := a.key()
	gen := a.generations[key]
	if gen == nil {
		return
	}
	if gen.cancel == nil {
		delete(a.generations, key)
		if gen.pending != nil {
			a.file = &gen.file
			a.pending = []conversation.Message{*gen.pending}
		} else if a.file != nil && a.file.Document.Meta.ID == gen.file.Document.Meta.ID &&
			timestamps.Compare(a.file.Document.Meta.UpdatedAt, gen.file.Document.Meta.UpdatedAt) < 0 {
			a.file = &gen.file
		}
		return
	}
	a.activeGeneration, a.live, a.cancel = gen, gen.live, gen.cancel
	a.status = gen.status
	a.stopResponse = gen.stop
}

func (a *app) cancelGenerations() {
	if a.taskRun != nil {
		a.taskRun.cancel()
	}
	if a.cancel != nil {
		a.cancel()
	}
	for _, gen := range a.generations {
		if gen.cancel != nil {
			gen.cancel()
		}
	}
}

// replaceChatEntry also removes the old path after a title or archive move.
func (a *app) replaceChatEntry(store *workspace.Store, oldPath string, entry workspace.Entry) {
	if store != a.store {
		return
	}
	if oldPath != entry.Path {
		a.entries = slices.DeleteFunc(a.entries, func(row workspace.Entry) bool { return row.Path == oldPath })
	}
	a.updateChatEntry(store, entry)
}

func (a *app) updateChatEntry(store *workspace.Store, entry workspace.Entry) {
	if store != a.store {
		return
	}
	a.invalidateSidebarSearch()
	store.ClearSearchCache()
	index := slices.IndexFunc(a.entries, func(row workspace.Entry) bool { return row.Path == entry.Path })
	if index < 0 {
		a.entries = append(a.entries, entry)
	} else {
		a.entries[index] = entry
	}
	slices.SortStableFunc(a.entries, func(first, second workspace.Entry) int {
		if first.Pinned != second.Pinned {
			if first.Pinned {
				return -1
			}
			return 1
		}
		if order := timestamps.Compare(second.Updated, first.Updated); order != 0 {
			return order
		}
		return strings.Compare(first.Path, second.Path)
	})
}

func (a *app) completeGeneration(store *workspace.Store, key string, gen *chatGeneration, final, saved workspace.File, reply conversation.Message, saveErr error) bool {
	active := a.activeGeneration == gen
	gen.cancel, gen.live, gen.stop = nil, nil, nil
	gen.file = final
	if saveErr != nil {
		gen.file, gen.pending = saved, &reply
	}
	if active {
		a.activeGeneration, a.live, a.cancel, a.stopResponse = nil, nil, nil, nil
		a.file = &gen.file
		if gen.pending != nil {
			a.pending = []conversation.Message{*gen.pending}
		}
	}
	if active || gen.pending == nil && (a.store != store || a.openingChat == nil || a.openingChat.key != key) {
		delete(a.generations, key)
	}
	return active
}

func generationKey(store *workspace.Store, path string) string {
	return filepath.Join(store.Root, path)
}
