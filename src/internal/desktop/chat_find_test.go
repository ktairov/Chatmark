package desktop

import (
	"regexp"
	"strings"
	"testing"

	"chatmark/internal/conversation"
	"github.com/egoist/mygo/ui"
)

func TestFindInChatShortcutsAndNavigation(t *testing.T) {
	a, tt, _ := testApp(t)
	first := conversation.NewMessage("user", "**Искомое** слово и ещё одно искомое слово")
	hidden := conversation.NewMessage("assistant", "искомое слово")
	hidden.State = "excluded"
	last := conversation.NewMessage("assistant", "Код:\n\n```text\nискомое слово\n```")
	a.file.Document.Messages = []conversation.Message{first, hidden, last}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type("искомое слово")
	tt.Frame()
	if !a.find.open || a.find.total != 3 || a.find.activeID != first.ID || a.query != "" {
		t.Fatalf("Unexpected find state: open %v, matches %d, query %q, sidebar %q", a.find.open, a.find.total, a.find.query, a.query)
	}
	for i := 1; i <= 3; i++ {
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if a.find.current != i%3 {
			t.Fatalf("Next match %d: got %d", i, a.find.current)
		}
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Frame()
	if a.find.activeID != last.ID {
		t.Fatal("Previous did not reach the fenced code match")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.find.open || len(a.find.rows) != 0 {
		t.Fatal("Escape retained the search")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Type("workspace query")
	if a.query != "workspace query" || a.find.open {
		t.Fatal("Cmd+K did not focus the workspace search")
	}
}

func TestFindInRenderedMarkdown(t *testing.T) {
	source := "**One** [word](https://only-in-destination.test)\n\n| key |\n| --- |\n| one word |"
	row := findRow{source: source, hits: findMarkdown(source, regexp.MustCompile("(?i)one word"))}
	if len(row.hits) != 2 || !strings.Contains(row.highlight(0), "**<mark><u>One</u></mark>**") ||
		!strings.Contains(row.highlight(1), "| <mark><u>one word</u></mark> |") {
		t.Fatalf("Unexpected highlights: %s", row.marked)
	}
	if len(findMarkdown(source, regexp.MustCompile("destination"))) != 0 {
		t.Fatal("Matched a hidden link destination")
	}
}

func TestFindRevealsOffscreenMessages(t *testing.T) {
	a, tt, _ := testApp(t)
	for i := range 70 {
		body := "Filler"
		if i == 2 || i == 66 {
			body = "Needle"
		}
		a.file.Document.Messages = append(a.file.Document.Messages, conversation.NewMessage("user", body))
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type("needle")
	check := func(want int) {
		t.Helper()
		for range 3 {
			tt.Frame()
		}
		first, last := a.historyList.Visible()
		if want < first || want > last || a.find.activeID != a.file.Document.Messages[want].ID {
			t.Fatalf("Expected row %d in viewport %d..%d", want, first, last)
		}
	}
	check(2)
	tt.Key(0, ui.KeyEnter)
	check(66)
	other, err := a.store.Create("Other chat")
	if err != nil {
		t.Fatal(err)
	}
	a.file = &other
	tt.Frame()
	if a.find.open || len(a.find.rows) != 0 {
		t.Fatal("Previous chat retained find state")
	}
}
