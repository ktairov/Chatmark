package desktop

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
)

type chatGeneration struct {
	file    workspace.File
	cancel  context.CancelFunc
	live    *conversation.Message
	pending *conversation.Message
	status  string
}

// A checked-out chat can be switched during inference, after its outgoing
// message has been saved. Other write operations still use navigationBlocked.
func (a *app) chatNavigationBlocked() bool {
	if a.activeGeneration == nil {
		return a.navigationBlocked()
	}
	return a.file == nil || a.file.IsProtected() || a.editingID != "" || a.renaming ||
		a.settingsOpen || a.form != nil || a.password != nil || a.quitPrompt
}

func (a *app) detachGeneration() {
	if a.activeGeneration != nil {
		a.activeGeneration, a.live, a.cancel = nil, nil, nil
		a.busy = false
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
			a.file.Document.Meta.UpdatedAt < gen.file.Document.Meta.UpdatedAt {
			a.file = &gen.file
		}
		return
	}
	a.activeGeneration, a.live, a.cancel, a.busy = gen, gen.live, gen.cancel, true
	a.status = gen.status
}

func (a *app) cancelGenerations() {
	if a.cancel != nil {
		a.cancel()
	}
	for _, gen := range a.generations {
		if gen.cancel != nil {
			gen.cancel()
		}
	}
}

func (a *app) generationEntries(store *workspace.Store, path string, rows []workspace.Entry, listErr error) {
	if store != a.store || listErr != nil && len(rows) == 0 {
		return
	}
	// Lists from independent writes can finish in either order. Updating this
	// conversation and adding any new entries keeps another reply's newer row.
	indices := make(map[string]int, len(a.entries))
	for i, entry := range a.entries {
		indices[entry.Path] = i
	}
	for _, row := range rows {
		if i, ok := indices[row.Path]; !ok {
			a.entries = append(a.entries, row)
		} else if row.Path == path || row.Updated > a.entries[i].Updated {
			a.entries[i] = row
		}
	}
	slices.SortStableFunc(a.entries, func(first, second workspace.Entry) int {
		return strings.Compare(second.Updated, first.Updated)
	})
}

func (a *app) completeGeneration(store *workspace.Store, key string, gen *chatGeneration, final, saved workspace.File, reply conversation.Message, saveErr error) bool {
	active := a.activeGeneration == gen
	gen.cancel, gen.live = nil, nil
	gen.file = final
	if saveErr != nil {
		gen.file, gen.pending = saved, &reply
	}
	if active {
		a.activeGeneration, a.live, a.cancel, a.busy = nil, nil, nil, false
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
