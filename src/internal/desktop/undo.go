package desktop

import (
	"slices"

	"chatmark/internal/conversation"
)

const undoMaxChats = 16
const undoMaxBytes = 8 << 20

// Keep one undo per recently changed chat, subject to a shared byte budget.
func (a *app) rememberUndo(key string, change conversation.UndoChange) {
	if a.undo == nil {
		a.undo = map[string]conversation.UndoChange{}
	}
	delete(a.undo, key)
	a.undoOrder = slices.DeleteFunc(a.undoOrder, func(value string) bool { _, exists := a.undo[value]; return value == key || !exists })
	if change.RetainedBytes() > undoMaxBytes {
		return
	}
	a.undo[key] = change
	a.undoOrder = append(a.undoOrder, key)
	total := 0
	for _, entry := range a.undo {
		total += entry.RetainedBytes()
	}
	for len(a.undo) > undoMaxChats || total > undoMaxBytes {
		oldest := a.undoOrder[0]
		total -= a.undo[oldest].RetainedBytes()
		delete(a.undo, oldest)
		a.undoOrder = a.undoOrder[1:]
	}
}
