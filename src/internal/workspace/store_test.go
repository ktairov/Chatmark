package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
)

func TestPersistReopenAndRejectStaleWrite(t *testing.T) {
	s, _ := Open(t.TempDir())
	f, err := s.Create("Привет")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(s.Root, f.Path), 0640); err != nil {
		t.Fatal(err)
	}
	next, err := s.Append(f, conversation.NewMessage("user", "Hello λ"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(f, conversation.NewMessage("user", "stale")); err == nil {
		t.Fatal("Accepted stale revision")
	}
	reopened, err := s.Read(next.Path)
	if err != nil || len(reopened.Document.Messages) != 1 || reopened.Document.Messages[0].Content != "Hello λ" {
		t.Fatalf("Reopen: %+v %v", reopened, err)
	}
	info, _ := os.Stat(filepath.Join(s.Root, f.Path))
	if info.Mode().Perm() != 0640 {
		t.Fatal("Permissions changed")
	}
	entries, err := s.ListMetadata()
	if err != nil || len(entries) != 1 {
		t.Fatalf("List: %v %v", entries, err)
	}
	for _, path := range []string{"../outside.md", "/tmp/outside.md"} {
		if _, err := s.Read(path); err == nil {
			t.Fatal("Accepted escaping path")
		}
	}
}

func TestSymlinksAndHiddenDirectories(t *testing.T) {
	s, _ := Open(t.TempDir())
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(s.Root, "link")); err != nil {
		t.Skip(err)
	}
	if _, err := s.Read("link/chat.md"); err == nil {
		t.Fatal("Followed symlink")
	}
	if err := os.MkdirAll(filepath.Join(s.Root, ".chatmark", "archive"), 0700); err != nil {
		t.Fatal(err)
	}
	f, _ := s.Create("Hidden")
	if err := os.Rename(filepath.Join(s.Root, f.Path), filepath.Join(s.Root, ".chatmark", "archive", f.Path)); err != nil {
		t.Fatal(err)
	}
	entries, err := s.ListMetadata()
	if err != nil || len(entries) != 0 {
		t.Fatalf("Listed hidden or symlinked chat: %v %v", entries, err)
	}
}

func TestListMetadataSkipsMessageBodies(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file, err := store.Create("Chat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Append(file, conversation.NewMessage("user", "Searchable message")); err != nil {
		t.Fatal(err)
	}
	broken, err := store.Create("Broken body")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.Root, broken.Path), []byte(broken.Document.Raw+"<!-- chatmark:message {invalid} -->\n"), 0600); err != nil {
		t.Fatal(err)
	}
	metadata, err := store.ListMetadata()
	if err != nil || len(metadata) != 2 {
		t.Fatalf("Expected both headers without loading either body: %+v, %v", metadata, err)
	}
	indexed, err := store.ListMetadata()
	if err != nil || len(indexed) != 2 {
		t.Fatalf("Expected metadata-only listing: %+v, %v", indexed, err)
	}
	match, err := store.Match(context.Background(), file.ListingEntry(), "searchable message")
	if err != nil || !match {
		t.Fatalf("Lazy search: %v, %v", match, err)
	}

}

func TestExternalChangeDoesNotLoseData(t *testing.T) {
	s, _ := Open(t.TempDir())
	f, _ := s.Create("Original")
	full := filepath.Join(s.Root, f.Path)
	external := strings.Replace(f.Document.Raw, "Original", "External", 1)
	if err := os.WriteFile(full, []byte(external), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(f, conversation.NewMessage("assistant", "Pending")); err == nil {
		t.Fatal("Overwrote external edit")
	}
	data, _ := os.ReadFile(full)
	if string(data) != external {
		t.Fatal("External data changed")
	}
}

func TestRevisionCheckUsesCanonicalDiskContent(t *testing.T) {
	store, _ := Open(t.TempDir())
	file, _ := store.Create("Original")
	replacement, _ := conversation.New("Replacement")
	file.Document = replacement
	saved, err := store.Append(file, conversation.NewMessage("user", "Append"))
	if err != nil || saved.Document.Meta.Title != "Original" {
		t.Fatalf("Revision check trusted replaced document: %+v %v", saved, err)
	}
}

func TestListingOrdersFractionalTimestampsByInstant(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, stamp := range []string{"2026-12-06T12:00:00.5Z", "2026-12-06T12:00:00.55Z"} {
		d, err := conversation.New(stamp)
		if err != nil {
			t.Fatal(err)
		}
		raw := strings.ReplaceAll(d.Raw, d.Meta.UpdatedAt, stamp)
		if err := os.WriteFile(filepath.Join(s.Root, d.Meta.ID+".md"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := s.ListMetadata()
	if err != nil || len(entries) != 2 || entries[0].Updated != "2026-12-06T12:00:00.55Z" {
		t.Fatalf("Incorrect descending listing: %+v, %v", entries, err)
	}
}
