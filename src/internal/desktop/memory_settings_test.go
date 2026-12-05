package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
	"github.com/egoist/mygo/ui"
)

func TestMemorySettingsEditsWithRevisionAndOpensSource(t *testing.T) {
	a, tt, queue := testApp(t)
	source := conversation.NewMessage("user", "Source fact")
	file, err := a.store.Append(*a.file, source)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	a.entries, err = a.store.ListAll()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(a.store.Root, ".chatmark", "memory")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	id := conversation.ID()
	path := filepath.Join(dir, id+".md")
	raw := fmt.Sprintf("---\nid: %s\ntitle: Saved fact\ntags: [original]\nscope: conversation\nconversation_id: %s\nsource:\n  conversation_id: %s\n  message_id: %s\ncustom: retained\n---\n\nOriginal fact\n",
		id, file.Document.Meta.ID, file.Document.Meta.ID, source.ID)
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	open := func() {
		t.Helper()
		a.openSettings()
		pump(t, tt, queue, func() bool { return a.settingsOpen && !a.busy() })
		click("Memory")
		pump(t, tt, queue, func() bool { return a.settingsResources != nil && !a.settingsResources.loading })
	}
	open()
	click("Edit memory")
	click("Memory content")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("My draft fact")
	if err := os.WriteFile(path, []byte(strings.Replace(raw, "Original fact", "External change", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	click("Save memory")
	pump(t, tt, queue, func() bool { return !a.settingsResources.loading })
	view := a.settingsResources
	if view.memoryEdit == nil || view.memoryEdit.item.Content != "My draft fact" || !strings.Contains(a.settingsError, "Memory changed") {
		t.Fatalf("Conflict did not preserve the draft: %s", a.settingsError)
	}
	click("Cancel edit")
	click("Refresh")
	pump(t, tt, queue, func() bool { return !view.loading })
	click("Edit memory")
	click("Memory content")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Updated fact")
	click("Save memory")
	pump(t, tt, queue, func() bool { return !view.loading })
	saved, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(saved), "Updated fact") || !strings.Contains(string(saved), "custom: retained") {
		t.Fatalf("Save did not preserve the entry metadata: %s / %v", saved, err)
	}
	click("Open source conversation")
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.settingsOpen || a.file.Document.Meta.ID != file.Document.Meta.ID || !a.showHidden {
		t.Fatal("Source navigation did not open the linked message")
	}
	open()
	click("Delete memory")
	if a.settingsResources.memoryDelete == nil {
		t.Fatal("Delete did not open confirmation")
	}
	click("Delete permanently")
	pump(t, tt, queue, func() bool { return !a.settingsResources.loading })
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Confirmed deletion did not remove the saved entry: %v, %s, %v", err, a.settingsError, tt.Texts())
	}
}

func TestRestoreHiddenMessagesKeepsCompactedAndContextStates(t *testing.T) {
	a, tt, queue := testApp(t)
	deleted := conversation.NewMessage("user", "Deleted question")
	excluded := conversation.NewMessage("assistant", "Previous answer")
	compacted := conversation.NewMessage("user", "Compacted source")
	active := conversation.NewMessage("assistant", "Manually excluded from context")
	deleted.State, excluded.State, compacted.State = "deleted", "excluded", "compacted"
	file, err := a.store.Append(*a.file, deleted, excluded, compacted, active)
	if err == nil {
		file, err = a.store.Mutate(file, func(d conversation.Document) (conversation.Document, error) { return d.ToggleContext(active.ID) })
	}
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.Frame()
	for _, label := range []string{"Conversation actions", "Restore Hidden Messages"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	doc := a.file.Document
	if doc.Messages[0].State != "active" || doc.Messages[1].State != "active" || doc.Messages[2].State != "compacted" ||
		len(doc.Context.Excluded) != 1 || doc.Context.Excluded[0] != active.ID {
		t.Fatalf("Unexpected restored messages: %+v / %+v", doc.Messages, doc.Context)
	}
}
