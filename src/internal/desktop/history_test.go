package desktop

import (
	"fmt"
	"strings"
	"testing"

	"chatmark/internal/conversation"
)

func TestLongHistoryRevealsDistantLinkAndReturnsToLatest(t *testing.T) {
	a, tt, queue := testApp(t)
	messages := make([]conversation.Message, 1200)
	for i := range messages {
		messages[i] = conversation.NewMessage("user", fmt.Sprintf("History row %04d", i))
	}
	messages[5].State = "excluded"
	file, err := a.store.Append(*a.file, messages...)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.Frame()
	if _, ok := tt.Find("History row 1199"); !ok {
		t.Fatal("Long history did not open at the latest message")
	}
	if _, ok := tt.Find("History row 0005"); ok {
		t.Fatal("The virtual list rendered an offscreen hidden message")
	}

	a.followLink("chatmark://conversation/" + file.Document.Meta.ID + "#" + messages[5].ID)
	pump(t, tt, queue, func() bool { return !a.busy })
	if _, ok := tt.Find("History row 0005"); !ok {
		t.Fatal("A link to a distant message did not reveal its row")
	}
	if _, ok := tt.Find("History row 1199"); ok {
		t.Fatal("The virtual list rendered the distant latest row")
	}
	live := conversation.NewMessage("assistant", "Live streamed reply")
	a.live = &live
	tt.Frame()
	if _, ok := tt.Find("History row 0005"); !ok {
		t.Fatal("A streaming reply pulled the history away from an older message")
	}
	if err := tt.Click("Jump to latest"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Live streamed reply"); !ok {
		t.Fatal("Jump to latest did not restore the end of the history")
	}
}

func TestNativeMarkdownCopiesCodeAndDisplaysTablesAndFormulas(t *testing.T) {
	a, tt, _ := testApp(t)
	code := "let words = r#\"\n```md\n# Nested sample\n```\n\"#;\n"
	content := "Inline formula $5x$.\n\n$$\n\\frac{x_i}{2}\n$$\n\n" +
		"| Header | Value |\n| --- | --- |\n| Example | <ul><li>First</li><li>**Second**</li></ul> |\n\n" +
		"```rust\n" + code + "```"
	file, err := a.store.Append(*a.file, conversation.NewMessage("assistant", content))
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.Frame()
	if a.mathRenderer == nil || a.markdownOptions.Math == nil || a.markdownOptions.InlineMath == nil {
		t.Fatal("Math renderer was not attached to conversation Markdown")
	}
	if _, ok := a.markdownOptions.InlineMath("5x", 18); !ok {
		t.Fatal("Numeric inline formula could not be rendered")
	}
	if box, ok := tt.Find(`\frac{x_i}{2}`); !ok || box.W <= 0 || box.H <= 0 {
		t.Fatal("Display math did not occupy a rectangle in the native view")
	}
	if _, ok := tt.Find("Header"); !ok && !strings.Contains(strings.Join(tt.Texts(), "\n"), "Header") {
		t.Fatal("Markdown table header was not rendered")
	}
	if err := tt.Click("Copy code"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != code {
		t.Fatalf("Clipboard changed the example: %q", tt.Clipboard())
	}
}
