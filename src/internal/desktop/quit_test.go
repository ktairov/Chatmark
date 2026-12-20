package desktop

import (
	"testing"

	"chatmark/internal/conversation"
)

func TestWaitingToQuitOnlyAsksToDiscardActualChanges(t *testing.T) {
	a, tt, _ := testApp(t)
	a.ioBusy, a.quitPrompt = true, true
	tt.Frame()
	if !tt.HasText("Waiting for the current operation to finish…") || tt.HasText("Discard drafts and quit") {
		t.Fatal("The quit dialog offered to discard changes while waiting for I/O")
	}
	attempts := 0
	quit := func() { attempts++ }
	a.finishQuitIfReady(quit)
	if attempts != 0 {
		t.Fatal("Quit before I/O finished")
	}
	a.ioBusy = false
	message := conversation.NewMessage("user", "Saved message")
	a.file.Document.Messages = []conversation.Message{message}
	a.editingID, a.editDraft = message.ID, message.Content
	a.finishQuitIfReady(quit)
	if attempts != 1 || a.quitPrompt {
		t.Fatal("Finishing I/O with an unchanged editor should resume quitting")
	}

	a.quitPrompt, a.editDraft = true, "Edited message"
	a.finishQuitIfReady(quit)
	tt.Frame()
	if attempts != 1 || !tt.HasText("Discard unsaved changes before quitting?") {
		t.Fatal("Exit did not protect edited text")
	}
}

func TestQuitProtectsPendingBackgroundReply(t *testing.T) {
	a, tt, _ := testApp(t)
	a.quitPrompt = true
	reply := conversation.NewMessage("assistant", "Pending reply")
	a.generations = map[string]*chatGeneration{"other": {pending: &reply}}
	tt.Frame()
	a.finishQuitIfReady(func() { t.Fatal("Quit would lose a background reply") })
	if !tt.HasText("Save the reply kept in memory before quitting.") || tt.HasText("Discard drafts and quit") {
		t.Fatal("Pending background reply should be recovered instead of discarded")
	}
}
