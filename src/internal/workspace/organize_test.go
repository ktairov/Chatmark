package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
)

func TestMoveArchiveRestorePreservesMetadataAndBody(t *testing.T) {
	s, _ := Open(t.TempDir())
	if err := s.CreateFolder("Projects"); err != nil {
		t.Fatal(err)
	}
	f, _ := s.Create("Chat λ")
	f, _ = s.Append(f, conversation.NewMessage("user", "Visible λ"))
	f, err := s.Organize(f, conversation.MetadataPatch{Tags: &[]string{"Work", "work", " λ "}, Pinned: conversation.Bool(true)})
	if err != nil {
		t.Fatal(err)
	}
	f, err = s.Move(f, "Projects")
	if err != nil {
		t.Fatal(err)
	}
	if f.Document.Meta.Folder != "Projects" || filepath.Dir(f.Path) != "Projects" {
		t.Fatal("Move lost folder")
	}
	_, bodyBefore := splitDocument(t, f.Document.Raw)
	f, err = s.SetArchived(f, true)
	if err != nil {
		t.Fatal(err)
	}
	if !f.Document.Meta.Archived || f.Document.Meta.Pinned || !strings.HasPrefix(filepath.ToSlash(f.Path), ".chatmark/archive/") {
		t.Fatal("Archive state is invalid")
	}
	_, bodyAfter := splitDocument(t, f.Document.Raw)
	if bodyBefore != bodyAfter {
		t.Fatal("Archive rewrote message body")
	}
	all, err := s.ListAll()
	if err != nil || len(all) != 1 {
		t.Fatalf("Archive scan: %v", err)
	}
	active, _ := s.ListMetadata()
	if len(active) != 0 {
		t.Fatal("Archive is visible as active")
	}
	f, err = s.SetArchived(f, false)
	if err != nil {
		t.Fatal(err)
	}
	if f.Document.Meta.Archived || f.Document.Meta.Folder != "Projects" || len(f.Document.Meta.Tags) != 2 {
		t.Fatal("Restore lost metadata")
	}
}

func splitDocument(t *testing.T, raw string) (string, string) {
	t.Helper()
	at := strings.Index(raw[4:], "\n---\n") + 4
	if at < 4 {
		t.Fatal("Invalid document")
	}
	return raw[:at+5], raw[at+5:]
}

func TestFolderMovesRemapArchiveAndRejectUnsafeDestinations(t *testing.T) {
	s, _ := Open(t.TempDir())
	for _, path := range []string{"Projects", "Projects/Nested", "Target"} {
		if err := s.CreateFolder(path); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := s.Create("Active")
	a, _ = s.Move(a, "Projects/Nested")
	b, _ := s.Create("Archived")
	b, _ = s.Move(b, "Projects/Nested")
	b, _ = s.SetArchived(b, true)
	if err := s.MoveFolder("Projects", "Target/Projects"); err != nil {
		t.Fatal(err)
	}
	a, err := s.Find(a.Document.Meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, err = s.Find(b.Document.Meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	if a.Document.Meta.Folder != "Target/Projects/Nested" || b.Document.Meta.Folder != a.Document.Meta.Folder {
		t.Fatal("Folder move did not remap archived metadata")
	}
	if err := s.MoveFolder("Target", "Target/Projects/Child"); err == nil {
		t.Fatal("Moved folder into itself")
	}
	for _, path := range []string{"../outside", ".chatmark", "a/../b", "a\\b", "/tmp/outside"} {
		if err := s.CreateFolder(path); err == nil {
			t.Fatalf("Accepted %s", path)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(s.Root, "Link")); err == nil {
		if _, err := s.Move(a, "Link"); err == nil {
			t.Fatal("Followed destination symlink")
		}
	}
}

func TestEncryptedArchiveDisablesTasksWithoutChangingCiphertext(t *testing.T) {
	s, _ := Open(t.TempDir())
	f, _ := s.Create("Locked")
	raw := strings.Replace(f.Document.Raw, "encrypted: false", "encrypted: true\ntasks:\n  - id: task\n    enabled: true", 1) + "```chatmark-encrypted\nopaque ciphertext λ\n```\n"
	if err := os.WriteFile(filepath.Join(s.Root, f.Path), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	f, _ = s.Read(f.Path)
	_, body := splitDocument(t, raw)
	f, err := s.SetArchived(f, true)
	if err != nil {
		t.Fatal(err)
	}
	_, after := splitDocument(t, f.Document.Raw)
	if body != after || !strings.Contains(f.Document.Raw, "enabled: false") {
		t.Fatal("Archive changed ciphertext or left task enabled")
	}
	f, err = s.SetArchived(f, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(f, conversation.NewMessage("user", "blocked")); err == nil {
		t.Fatal("Unlocked encrypted body through metadata operation")
	}
}

func TestSearchOnlyUsesVisibleContentAndPublicTags(t *testing.T) {
	s, _ := Open(t.TempDir())
	f, _ := s.Create("Public title")
	m := conversation.NewMessage("user", "needle visible")
	m.Reasoning = "private-reasoning"
	hidden := conversation.NewMessage("assistant", "hidden-marker")
	hidden.State = "compacted"
	f, _ = s.Append(f, m, hidden)
	f, _ = s.Organize(f, conversation.MetadataPatch{Tags: &[]string{"Work"}})
	entries, _ := s.ListAll()
	e := entries[0]
	for _, q := range []string{"needle", "PUBLIC", "tag:work"} {
		if match, err := s.Match(context.Background(), e, q); err != nil || !match {
			t.Fatalf("Missing search result %s", q)
		}
	}
	for _, q := range []string{"hidden-marker", "private-reasoning", "tag:wor"} {
		if match, err := s.Match(context.Background(), e, q); err != nil || match {
			t.Fatalf("Leaked search result %s", q)
		}
	}
	e.Encrypted = true
	if Matches(e, "needle") || Matches(e, "Work") || !Matches(e, "tag:work") {
		t.Fatal("Encrypted search violated public metadata rules")
	}
}

func TestTrashIsRecoverableAndNeverTouchesLinkedAssets(t *testing.T) {
	s, _ := Open(t.TempDir())
	f, _ := s.Create("Trash")
	assets := filepath.Join(s.Root, ".chatmark", "assets", f.Document.Meta.ID)
	if err := os.Mkdir(assets, 0700); err != nil {
		t.Fatal(err)
	}
	trashRoot := t.TempDir()
	var moved []string
	trash := func(path string) error {
		moved = append(moved, path)
		return os.Rename(path, filepath.Join(trashRoot, filepath.Base(path)))
	}
	if err := s.Trash(f, trash); err != nil {
		t.Fatal(err)
	}
	if len(moved) != 2 {
		t.Fatal("Did not trash both owned resources")
	}
	if _, err := os.Stat(filepath.Join(trashRoot, filepath.Base(f.Path))); err != nil {
		t.Fatal("Trash did not preserve chat")
	}
}

func TestFolderTrashRemapsArchivesAndKeepsTheirAssets(t *testing.T) {
	s, _ := Open(t.TempDir())
	if err := s.CreateFolder("Project"); err != nil {
		t.Fatal(err)
	}
	a, _ := s.Create("Active")
	a, _ = s.Move(a, "Project")
	b, _ := s.Create("Archived")
	b, _ = s.Move(b, "Project")
	b, _ = s.SetArchived(b, true)
	for _, file := range []File{a, b} {
		if err := os.Mkdir(filepath.Join(s.Root, ".chatmark", "assets", file.Document.Meta.ID), 0700); err != nil {
			t.Fatal(err)
		}
	}
	trashRoot := t.TempDir()
	trash := func(path string) error { return os.Rename(path, filepath.Join(trashRoot, filepath.Base(path))) }
	if err := s.TrashFolder("Project", trash); err != nil {
		t.Fatal(err)
	}
	archived, err := s.Find(b.Document.Meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !archived.Document.Meta.Archived || archived.Document.Meta.Folder != "" {
		t.Fatal("Deleted folder left stale archive reference")
	}
	if _, err := os.Stat(filepath.Join(s.Root, ".chatmark", "assets", b.Document.Meta.ID)); err != nil {
		t.Fatal("Trashed assets of a retained archived chat")
	}
	if _, err := os.Stat(filepath.Join(trashRoot, a.Document.Meta.ID)); err != nil {
		t.Fatal("Did not trash assets of the deleted active chat")
	}
}

func TestGlobalTagRemovalIncludesLockedArchivesWithoutRewritingBodies(t *testing.T) {
	s, _ := Open(t.TempDir())
	f, _ := s.Create("Locked")
	f, _ = s.Organize(f, conversation.MetadataPatch{Tags: &[]string{"Work", "Keep"}})
	raw := strings.Replace(f.Document.Raw, "encrypted: false", "encrypted: true", 1) + "```chatmark-encrypted\nopaque bytes λ\n```\n"
	if err := os.WriteFile(filepath.Join(s.Root, f.Path), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	f, _ = s.Read(f.Path)
	f, _ = s.SetArchived(f, true)
	_, before := splitDocument(t, f.Document.Raw)
	if err := s.RemoveTag("wOrK"); err != nil {
		t.Fatal(err)
	}
	f, err := s.Find(f.Document.Meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, after := splitDocument(t, f.Document.Raw)
	if before != after || len(f.Document.Meta.Tags) != 1 || f.Document.Meta.Tags[0] != "Keep" {
		t.Fatal("Global tag removal changed encrypted body or wrong tags")
	}
}

func TestFindUsesPartialListingWithoutWeakeningBulkMutations(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateFolder("Source"); err != nil {
		t.Fatal(err)
	}
	f, err := s.Create("Healthy chat")
	if err != nil {
		t.Fatal(err)
	}
	f, err = s.Move(f, "Source")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Root, "broken.md"), []byte("---\ntitle: [broken\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	entries, scanErr := s.ListAll()
	if len(entries) != 1 || scanErr == nil {
		t.Fatalf("Expected partial listing: %v, %v", entries, scanErr)
	}
	found, err := s.Find(f.Document.Meta.ID)
	if err != nil || found.Path != f.Path {
		t.Fatalf("Unrelated corruption hid a healthy chat: %s, %v", found.Path, err)
	}
	if _, err := s.Find("missing"); err == nil || !strings.Contains(err.Error(), "broken.md") {
		t.Fatalf("Missing chat lost the scan diagnostic: %v", err)
	}
	if err := s.MoveFolder("Source", "Target"); err == nil {
		t.Fatal("Folder move ignored an incomplete workspace scan")
	}
	if err := s.RemoveTag("work"); err == nil {
		t.Fatal("Global tag removal ignored an incomplete workspace scan")
	}
	if _, err := s.Read(f.Path); err != nil {
		t.Fatal("Failed bulk operation changed the healthy file", err)
	}
	if err := os.WriteFile(filepath.Join(s.Root, "duplicate.md"), []byte(f.Document.Raw), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Find(f.Document.Meta.ID); err == nil || !strings.Contains(err.Error(), "Duplicate conversation ID") {
		t.Fatalf("Partial scan bypassed duplicate detection: %v", err)
	}
}
