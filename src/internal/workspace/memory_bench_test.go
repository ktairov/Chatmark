package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
)

// BenchmarkListAll models a sidebar with 24 chats containing 256 KiB each.
func BenchmarkListAll(b *testing.B) {
	store, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	doc, err := conversation.New("Memory benchmark")
	if err != nil {
		b.Fatal(err)
	}
	doc, err = doc.Append(conversation.NewMessage("user", strings.Repeat("Searchable text λ\n", 16384)))
	if err != nil {
		b.Fatal(err)
	}
	for i := range 24 {
		if err := os.WriteFile(filepath.Join(store.Root, string(rune('a'+i))+".md"), []byte(doc.Raw), 0600); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := store.ListAll(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRevisionCheck(b *testing.B) {
	store, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	file, err := store.Create("Revision benchmark")
	if err != nil {
		b.Fatal(err)
	}
	file, err = store.Append(file, conversation.NewMessage("user", strings.Repeat("Content λ\n", 131072)))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := store.check(file); err != nil {
			b.Fatal(err)
		}
	}
}
