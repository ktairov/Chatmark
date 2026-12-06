package workspace

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAssetListingLoadsContentsOnlyWhenNeeded(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "asset.txt")
	if err := os.WriteFile(path, []byte("before"), 0600); err != nil {
		t.Fatal(err)
	}
	assets, err := assetFiles(dir)
	if err != nil || len(assets) != 1 {
		t.Fatalf("List: %v %v", assets, err)
	}
	if err := os.WriteFile(path, []byte("after"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := assets[0].read()
	if err != nil || string(data) != "after" {
		t.Fatalf("Eager asset read: %q %v", data, err)
	}
}

func TestPublishAssetsClearsEachBufferAndCleansUpFailures(t *testing.T) {
	var previous []byte
	assets := make([]assetFile, 3)
	for i := range assets {
		assets[i] = assetFile{name: string(rune('a' + i)), read: func() ([]byte, error) {
			if len(previous) > 0 && !bytes.Equal(previous, make([]byte, len(previous))) {
				t.Fatal("Previous asset buffer was retained without clearing")
			}
			previous = bytes.Repeat([]byte("x"), 1024)
			return previous, nil
		}}
	}
	base := t.TempDir()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	dir := filepath.Join(base, "published")
	cleanup, err := publishAssets(root, "published", assets)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if !bytes.Equal(previous, make([]byte, len(previous))) {
		t.Fatal("Last buffer was not cleared")
	}
	for _, asset := range assets {
		data, err := os.ReadFile(filepath.Join(dir, asset.name))
		if err != nil || len(data) != 1024 || data[0] != 'x' {
			t.Fatalf("Published asset: %v", err)
		}
	}
	failed := filepath.Join(base, "failed")
	assets[1].read = func() ([]byte, error) { return nil, errors.New("Read failed") }
	if _, err := publishAssets(root, "failed", assets); err == nil {
		t.Fatal("Accepted failed asset read")
	}
	if _, err := os.Stat(failed); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Partial assets were not removed: %v", err)
	}
}
