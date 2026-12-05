package desktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceRecoveryKeepsDraftAndUnsavedEdit(t *testing.T) {
	a, tt, queue := testApp(t)
	a.draft, a.editingID, a.editDraft = "Draft to keep", "message", "Unsaved edit"
	root, moved := a.store.Root, a.store.Root+"-moved"
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	defer os.Rename(moved, root)
	a.checkWorkspace(time.Now())
	pump(t, tt, queue, func() bool { return a.recovery.path == root })
	if !tt.HasText("Workspace unavailable") || !recoveryHasText(a, "Unsaved edit") || !recoveryHasText(a, "Draft to keep") {
		t.Fatal("The unavailable workspace did not retain the unsaved inputs")
	}
	if err := os.Rename(moved, root); err != nil {
		t.Fatal(err)
	}
	original := a.file.Document.Raw
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return a.recovery.path == "" && !a.busy() })
	if a.draft != "Draft to keep" || a.file.Document.Raw != original || !recoveryHasText(a, "Unsaved edit") {
		t.Fatal("Retry altered saved content or dropped recovered text")
	}
}

func TestWorkspaceDisappearanceDuringReplyKeepsPartialWithoutWriting(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Partial report\"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = server.URL
	a.draft = "Report"
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	defer a.cancelGenerations()
	pump(t, tt, queue, func() bool { return a.live != nil && a.live.Content == "Partial report" })
	root, moved := a.store.Root, a.store.Root+"-moved"
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	defer os.Rename(moved, root)
	previous := a.file.Document.Raw
	a.checkWorkspace(time.Now())
	pump(t, tt, queue, func() bool { return a.recovery.path == root && !a.workspaceRecoveryBusy() })
	if !recoveryHasText(a, "Partial report") {
		t.Fatal("Unable to recover the partial reply")
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("A worker recreated the missing workspace: %v", err)
	}
	if err := os.Rename(moved, root); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return a.recovery.path == "" && !a.busy() })
	if !recoveryHasText(a, "Partial report") || a.file.Document.Raw != previous || strings.Contains(a.file.Document.Raw, "Partial report") {
		t.Fatal("Retry lost the partial reply or wrote it to the conversation")
	}
}

func recoveryHasText(a *app, value string) bool {
	for _, item := range a.recovery.items {
		if item.content == value {
			return true
		}
	}
	return false
}
