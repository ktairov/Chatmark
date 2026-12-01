package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"chatmark/internal/conversation"
)

func TestConversationFilenameCollisionAndRename(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	draft, err := store.NewDraft("  ПРОГРАММА / Реформ  ", "")
	if err != nil {
		t.Fatal(err)
	}
	id := filenameID(draft.Document.Meta.ID)
	want := "программа_ре-or" + id[len(id)-5:] + ".md"
	if draft.Path != want {
		t.Fatalf("Unexpected draft name: got %q, want %q", draft.Path, want)
	}
	occupied := filepath.Join(store.Root, want)
	other, err := conversation.New("Existing file")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(occupied, []byte(other.Raw), 0600); err != nil {
		t.Fatal(err)
	}
	message := conversation.NewMessage("user", "Keep this message")
	file, err := store.Append(draft, message)
	if err != nil {
		t.Fatal(err)
	}
	if want := "программа_ре-or" + id[len(id)-6:] + ".md"; file.Path != want {
		t.Fatalf("Collision did not lengthen the suffix: got %q, want %q", file.Path, want)
	}
	if err := os.Chmod(filepath.Join(store.Root, file.Path), 0640); err != nil {
		t.Fatal(err)
	}
	title := "New title"
	renamed, err := store.Organize(file, conversation.MetadataPatch{Title: &title})
	if err != nil {
		t.Fatal(err)
	}
	if want := "new_title-or" + id[len(id)-5:] + ".md"; renamed.Path != want {
		t.Fatalf("Unexpected rename: got %q, want %q", renamed.Path, want)
	}
	if _, err := store.Read(file.Path); !os.IsNotExist(err) {
		t.Fatalf("Old chat path remained after rename: %v", err)
	}
	found, err := store.Find(file.Document.Meta.ID)
	if err != nil || found.Path != renamed.Path || len(found.Document.Messages) != 1 || found.Document.Messages[0].ID != message.ID {
		t.Fatalf("Rename lost the conversation identity or history: %+v, %v", found, err)
	}
	if info, err := os.Stat(filepath.Join(store.Root, renamed.Path)); err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("Rename changed file permissions: %v, %v", info, err)
	}
	if data, err := os.ReadFile(occupied); err != nil || string(data) != other.Raw {
		t.Fatalf("Filename collision overwrote the existing file: %q, %v", data, err)
	}
}
