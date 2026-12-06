package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func publicationAssets() []assetFile {
	return []assetFile{
		{name: "a.txt", read: func() ([]byte, error) { return []byte("first"), nil }},
		{name: "b.txt", read: func() ([]byte, error) { return []byte("second"), nil }},
	}
}

func TestAssetPublicationResumesPartialDirectoryAndRollbackPreservesExistingFiles(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.Mkdir("assets", 0700); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(filepath.Join("assets", "a.txt"), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(filepath.Join("assets", "older-export.txt"), []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	cleanup, err := publishAssets(root, "assets", publicationAssets())
	if err != nil {
		t.Fatal("Partial crash residue blocked retry", err)
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	data, err := root.ReadFile(filepath.Join("assets", "a.txt"))
	if err != nil || string(data) != "first" {
		t.Fatalf("Rollback deleted a reused asset: %q, %v", data, err)
	}
	if data, err := root.ReadFile(filepath.Join("assets", "older-export.txt")); err != nil || string(data) != "preserve" {
		t.Fatal("Rollback changed an unrelated file")
	}
	if _, err := root.Stat(filepath.Join("assets", "b.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Rollback retained a newly created asset: %v", err)
	}
	if _, err := publishAssets(root, "assets", publicationAssets()); err != nil {
		t.Fatal("Retry after rollback failed", err)
	}
	cleanup, err = publishAssets(root, "assets", publicationAssets())
	if err != nil {
		t.Fatal("Matching complete directory blocked retry", err)
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat(filepath.Join("assets", "b.txt")); err != nil {
		t.Fatal("Rollback of a reused directory deleted existing content", err)
	}
}

func TestAssetPublicationPreservesConflictsAndExternalEdits(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.Mkdir("assets", 0700); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(filepath.Join("assets", "a.txt"), []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := publishAssets(root, "assets", publicationAssets()); err == nil {
		t.Fatal("Conflicting asset was silently replaced")
	}
	data, _ := root.ReadFile(filepath.Join("assets", "a.txt"))
	if string(data) != "unrelated" {
		t.Fatal("Conflict deleted preexisting content")
	}
	cleanup, err := publishAssets(root, "new", publicationAssets())
	if err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(filepath.Join("new", "a.txt"), []byte("external change"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := cleanup(); err == nil {
		t.Fatal("Rollback did not report the externally changed file")
	}
	data, _ = root.ReadFile(filepath.Join("new", "a.txt"))
	if string(data) != "external change" {
		t.Fatal("Rollback destroyed an external edit")
	}
}

func TestRepeatedExportAndImportWithOrphanAssets(t *testing.T) {
	source, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file, err := source.Create("Portable")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := source.assetDir(file.Document.Meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	exports := t.TempDir()
	first, err := source.Export(file, exports, false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := source.Export(file, exports, false)
	if err != nil || first == second {
		t.Fatalf("Repeated export failed to reuse assets: %s, %v", second, err)
	}
	destination, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	orphan, err := destination.assetDir(file.Document.Meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(orphan, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := destination.Import(first); err != nil {
		t.Fatal("Empty orphan directory blocked import", err)
	}
}
