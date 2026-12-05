package conversation

import (
	"strings"
	"testing"
)

func BenchmarkAppendLongConversation(b *testing.B) {
	doc, err := New("Long conversation")
	if err != nil {
		b.Fatal(err)
	}
	messages := make([]Message, 128)
	for i := range messages {
		messages[i] = NewMessage("user", strings.Repeat("Message content λ\n", 1024))
	}
	doc, err = doc.Append(messages...)
	if err != nil {
		b.Fatal(err)
	}
	reply := NewMessage("assistant", "A short reply")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := doc.Append(reply); err != nil {
			b.Fatal(err)
		}
	}
}
