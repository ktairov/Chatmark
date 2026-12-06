package fileops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDirectorySyncReportsFailuresAndPersistsNestedCreation(t *testing.T) {
	base := t.TempDir()
	if err := SyncDir(filepath.Join(base, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Missing directory error was hidden: %v", err)
	}
	target := filepath.Join(base, "one", "two")
	if err := MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := SyncRootParent(root, filepath.Join("one", "two", "file")); err != nil {
		t.Fatal(err)
	}
	if err := MkdirAll(filepath.Join(target, "..", "two"), 0700); err != nil {
		t.Fatal("Existing directory must remain usable", err)
	}
}
