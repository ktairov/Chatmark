package desktop

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"
	"weak"

	"chatmark/internal/conversation"
	"github.com/egoist/mygo/ui"
)

func TestProtectionControlsHideAndRestoreBody(t *testing.T) {
	a, tt, q := testApp(t)
	file, err := a.store.Append(*a.file, conversation.NewMessage("user", "Private message"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := a.store.Protect(file, "fixture password")
	if err != nil {
		t.Fatal(err)
	}
	a.file = &f
	tt.Frame()
	if !tt.HasText("Conversation is locked") || !tt.HasText("Enter the password to view its messages.") {
		t.Fatal("The protected conversation did not show the locked screen")
	}
	if _, found := tt.Find("Message"); found {
		t.Fatal("The composer is still visible while the conversation is locked")
	}
	if err = tt.Click("Unlock conversation"); err != nil {
		t.Fatal(err)
	}
	if err = tt.Click("Current password"); err != nil {
		t.Fatal(err)
	}
	tt.Type("fixture password")
	if !tt.HasText("Unlock conversation") || !tt.HasText("Unlock") {
		t.Fatal("The unlock dialog is missing its title or action")
	}
	unlock, found := tt.Find("Unlock")
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyEnter)
	if pending, ok := tt.Find("Unlock"); !found || !a.busy() || !ok || pending != unlock {
		t.Fatal("The unlock confirmation changed during the operation")
	}
	pump(t, tt, q, func() bool { return !a.busy() })
	if !a.file.IsUnlocked() || !tt.HasText("Private message") || len(a.historyRowIDs) != 1 {
		t.Fatal("Unlock did not restore the message to the history list", a.status)
	}
	if err = tt.Click("Lock"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, q, func() bool { return !a.busy() })
	if a.file.IsUnlocked() || !a.file.Document.ReadOnly {
		t.Fatal("Conversation remained unlocked")
	}
	if len(a.historyRowIDs) != 0 {
		t.Fatal("Manual lock retained the history row IDs")
	}
}

func TestHidingAnUnlockedChatDropsDraftAndPreventsLateUnlock(t *testing.T) {
	a, tt, queue := testApp(t)
	file, err := a.store.Append(*a.file, conversation.NewMessage("user", "Private message"))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := a.store.Protect(file, "fixture password")
	if err != nil {
		t.Fatal(err)
	}
	unlocked, err := a.store.Unlock(sealed, "fixture password")
	if err != nil {
		t.Fatal(err)
	}
	a.file = &unlocked
	tt.Frame()
	if len(a.historyRowIDs) != 1 || a.historyRowIDs[0] != file.Document.Messages[0].ID || !tt.HasText("Private message") {
		t.Fatal("The unlocked history did not display the private message")
	}
	a.draft, a.editDraft, a.editingID = "Private draft", "Private edit", "message"
	a.recovery.items = map[string]recoveryText{"ordinary": {content: "Ordinary recovery text"}}
	a.captureWorkspaceText()
	a.lockHiddenProtectedView()
	if len(a.historyRowIDs) != 0 {
		t.Fatal("Hiding the window retained the history row IDs before the next frame")
	}
	tt.Frame()
	if !a.file.Document.Meta.Encrypted || a.file.IsUnlocked() || len(a.file.Document.Messages) != 0 ||
		a.draft != "" || a.editDraft != "" || len(a.recovery.items) != 1 || !tt.HasText("Conversation is locked") || tt.HasText("Private message") {
		t.Fatalf("Protected view or recovery text remained visible: %v", tt.Texts())
	}

	a.password = &passwordForm{operation: "unlock", current: "fixture password"}
	a.applyPassword()
	a.lockHiddenProtectedView()
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file.IsUnlocked() || a.password != nil || tt.HasText("Private message") {
		t.Fatal("An unlock completed after the hide event and exposed the conversation")
	}
	a.password = &passwordForm{operation: "unlock", current: "fixture password"}
	a.applyPassword()
	pump(t, tt, queue, func() bool { return !a.busy() })
	if !a.file.IsUnlocked() || !tt.HasText("Private message") {
		t.Fatal("Explicitly unlocking the conversation after restoring it failed")
	}
}

func TestHidingProtectedGenerationSavesPartialReplyAndKeepsViewLocked(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Private partial reply\"}}]}\n\n")
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
		close(stopped)
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	sealed, err := a.store.Protect(*a.file, "fixture password")
	if err != nil {
		t.Fatal(err)
	}
	unlocked, err := a.store.Unlock(sealed, "fixture password")
	if err != nil {
		t.Fatal(err)
	}
	a.file = &unlocked
	a.config.BaseURL = server.URL
	a.draft = "Private request"
	a.generate("send", "")
	defer a.cancelGenerations()
	pump(t, tt, queue, func() bool { return a.live != nil && a.live.Content == "Private partial reply" })
	select {
	case <-started:
	default:
		t.Fatal("The mock provider did not begin streaming")
	}
	a.lockHiddenProtectedView()
	tt.Frame()
	if a.file.IsUnlocked() || a.live != nil || tt.HasText("Private partial reply") {
		t.Fatal("Hiding the window did not immediately hide the protected reply")
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("The request continued after the protected window was hidden")
	}
	if a.file.IsUnlocked() || a.live != nil || len(a.pending) != 0 || len(a.generations) != 0 {
		t.Fatal("The completed background save exposed protected text")
	}
	disk, err := a.store.Read(sealed.Path)
	if err != nil || !disk.IsProtected() {
		t.Fatalf("The partial reply was not saved as encrypted data: %v", err)
	}
	view, err := a.store.Unlock(*a.file, "fixture password")
	if err != nil {
		t.Fatal(err)
	}
	if messages := view.Document.Messages; len(messages) != 2 || !messages[1].Interrupted || messages[1].Content != "Private partial reply" {
		t.Fatalf("Unexpected messages in the encrypted save: %+v", messages)
	}
}

func TestHidingAnOrdinaryChatKeepsItsDraftAndGeneration(t *testing.T) {
	a, _, _ := testApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.cancel = cancel
	a.draft = "Ordinary draft"
	a.lockHiddenProtectedView()
	if a.draft != "Ordinary draft" || ctx.Err() != nil {
		t.Fatal("The privacy lock modified an unprotected conversation")
	}
}

func TestLockReleasesDecryptedHistoryAndEstimate(t *testing.T) {
	a, tt, _ := testApp(t)
	file, err := a.store.Append(*a.file, conversation.NewMessage("user", "Private content"))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := a.store.Protect(file, "fixture password")
	if err != nil {
		t.Fatal(err)
	}
	unlocked, err := a.store.Unlock(sealed, "fixture password")
	if err != nil {
		t.Fatal(err)
	}
	a.file = &unlocked
	tt.Frame()
	a.contextEstimate()
	message := weak.Make(&unlocked.Document.Messages[0])
	a.lockHiddenProtectedView()
	for range 4 {
		tt.Frame()
	}
	runtime.GC()
	if message.Value() != nil {
		t.Fatal("Locked history retained a decrypted message")
	}
	runtime.KeepAlive(tt)
	runtime.KeepAlive(a)
}

func TestFreshPasswordFormDoesNotReusePreviousValidation(t *testing.T) {
	a, tt, _ := testApp(t)
	a.password = &passwordForm{operation: "protect", next: "one", confirm: "two"}
	a.applyPassword()
	tt.Frame()
	if !tt.HasText("Passwords must match and cannot be empty") {
		t.Fatal("Validation error was not shown")
	}
	a.password = &passwordForm{operation: "protect"}
	tt.Frame()
	if tt.HasText("Passwords must match and cannot be empty") {
		t.Fatal("New form inherited another form's error")
	}
}
