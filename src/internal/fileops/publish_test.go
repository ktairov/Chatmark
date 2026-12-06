package fileops

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPublicationCannotFollowReplacedParentOutsideRoot(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.Mkdir("folder", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "target"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	staged, err := Stage(root, filepath.Join("folder", "target"), []byte("new"), 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Rename("folder", "original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "folder")); err != nil {
		t.Skip("Symlinks unavailable", err)
	}
	for _, exclusive := range []bool{false, true} {
		if err := Publish(root, staged, filepath.Join("folder", "target"), exclusive); err == nil {
			t.Fatal("Publication escaped through a replaced parent")
		}
	}
	data, err := os.ReadFile(filepath.Join(outside, "target"))
	if err != nil || string(data) != "keep" {
		t.Fatalf("Outside file changed: %q, %v", data, err)
	}
}

func TestExclusivePublicationPreservesExistingFile(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := Write(root, "file", []byte("first"), 0600, true); err != nil {
		t.Fatal(err)
	}
	if err := Write(root, "file", []byte("second"), 0600, true); !os.IsExist(err) {
		t.Fatalf("Exclusive publication did not reject collision: %v", err)
	}
	data, err := root.ReadFile("file")
	if err != nil || string(data) != "first" {
		t.Fatalf("Existing file changed: %q, %v", data, err)
	}
}

func TestReplacementReportsPublicationBeforeDurabilityFailure(t *testing.T) {
	base := t.TempDir()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	temporary, err := Stage(root, "file", []byte("new"), 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0300); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(base, 0700)
	if dir, err := root.Open("."); err == nil {
		dir.Close()
		t.Skip("Directory read permissions are not enforced")
	}
	err = Publish(root, temporary, "file", false)
	if !Published(err) {
		t.Fatalf("Post-publication failure was not classified: %v", err)
	}
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	data, err := root.ReadFile("file")
	if err != nil || string(data) != "new" {
		t.Fatalf("Unexpected published content: %q, %v", data, err)
	}
}
