package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
)

func TestLazySearchInvalidatesChangedFilesAndHonorsCancellation(t *testing.T) {
	store, _ := Open(t.TempDir())
	file, _ := store.Create("Public title")
	file, _ = store.Append(file, conversation.NewMessage("user", "First needle λ"))
	entry := file.ListingEntry()
	match, err := store.Match(context.Background(), entry, "NEEDLE λ")
	if err != nil || !match {
		t.Fatalf("Search: %v %v", match, err)
	}
	if len(store.searchCache.items) != 1 {
		t.Fatal("Missing cached search text")
	}
	raw := strings.Replace(file.Document.Raw, "First needle λ", "Other content λ", 1)
	if err := os.WriteFile(filepath.Join(store.Root, file.Path), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	match, err = store.Match(context.Background(), entry, "needle")
	if err != nil || match {
		t.Fatalf("Stale cached result: %v %v", match, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.Match(ctx, entry, "Other"); err != context.Canceled {
		t.Fatalf("Cancellation: %v", err)
	}
	store.ClearSearchCache()
	if store.searchCache.bytes != 0 || len(store.searchCache.items) != 0 {
		t.Fatal("Cache retained plaintext")
	}
}

func TestLazySearchCacheIsBounded(t *testing.T) {
	store, _ := Open(t.TempDir())
	doc, _ := conversation.New("Cache")
	doc, _ = doc.Append(conversation.NewMessage("user", strings.Repeat("x", 1<<20)))
	for i := range 12 {
		path := string(rune('a'+i)) + ".md"
		if err := os.WriteFile(filepath.Join(store.Root, path), []byte(doc.Raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Match(context.Background(), Entry{Path: path}, "missing"); err != nil {
			t.Fatal(err)
		}
		if store.searchCache.bytes > searchCacheBytes {
			t.Fatal("Exceeded cache budget")
		}
	}
	if len(store.searchCache.items) >= 12 {
		t.Fatal("Cache did not evict old entries")
	}
}
