package desktop

import (
	"fmt"
	"strings"
	"testing"

	"chatmark/internal/conversation"
)

func TestUndoBudgetEvictsOldChatsAndOversizedChanges(t *testing.T) {
	before, _ := conversation.New("Undo")
	message := conversation.NewMessage("assistant", "Before")
	before, _ = before.Append(message)
	changed := message
	changed.Content = "After"
	after, _ := before.Update(nil, map[string]conversation.Message{message.ID: changed})
	change := conversation.NewUndoChange(before, after)
	a := &app{}
	for i := range undoMaxChats + 3 {
		a.rememberUndo(fmt.Sprint(i), change)
	}
	if len(a.undo) != undoMaxChats {
		t.Fatalf("Undo count: %d", len(a.undo))
	}
	if _, exists := a.undo["0"]; exists {
		t.Fatal("Oldest undo was retained")
	}
	a.rememberUndo("3", change)
	a.rememberUndo("new", change)
	if _, exists := a.undo["3"]; !exists {
		t.Fatal("Recently updated undo was evicted")
	}
	for i := range 4 {
		changed.Content = strings.Repeat("m", 3<<20)
		after, _ = before.Update(nil, map[string]conversation.Message{message.ID: changed})
		a.rememberUndo(fmt.Sprintf("medium-%d", i), conversation.NewUndoChange(before, after))
	}
	total := 0
	for _, entry := range a.undo {
		total += entry.RetainedBytes()
	}
	if total > undoMaxBytes {
		t.Fatalf("Undo byte budget exceeded: %d", total)
	}

	changed.Content = strings.Repeat("x", undoMaxBytes+1)
	after, _ = before.Update(nil, map[string]conversation.Message{message.ID: changed})
	a.rememberUndo("large", conversation.NewUndoChange(before, after))
	if _, exists := a.undo["large"]; exists {
		t.Fatal("Oversized undo was retained")
	}
}
