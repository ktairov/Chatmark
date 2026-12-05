package desktop

import (
	"fmt"
	"strings"
	"testing"

	"chatmark/internal/conversation"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestMarkdownTableWrapsToItsMeasuredViewport(t *testing.T) {
	const content = "| Семейство | Производитель | Применение | Пример |\n| --- | --- | --- | --- |\n" +
		"| **Микроконтроллеры общего назначения** | Texas Instruments | Встраиваемые устройства и датчики | Контроллер домашней автоматики |"
	width := float32(430)
	options := markdown.Options{Theme: &markdown.Theme{FontSize: 20}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(width).Children(func() {
			tableAwareMarkdown(c, content, false, &options, 900)
		})
	}, 920, 680)
	check := func() ui.Rect {
		t.Helper()
		tt.Frame()
		tt.Frame()
		first, ok := tt.Find("Семейство")
		if !ok || first.H <= 0 {
			t.Fatalf("The first column is clipped: %+v", first)
		}
		last, ok := tt.Find("Пример")
		if !ok || last.H <= 0 || last.X+last.W >= width {
			t.Fatalf("The last column is clipped: %+v", last)
		}
		tt.Scroll(first.X+4, first.Y+4, 500, 0)
		if scrolled, _ := tt.Find("Семейство"); scrolled.X != first.X {
			t.Fatalf("A fitted table scrolls horizontally: %+v -> %+v", first, scrolled)
		}
		return last
	}
	narrow := check()
	width = 610
	if wide := check(); wide.X <= narrow.X {
		t.Fatalf("Columns did not expand with their viewport: %+v -> %+v", narrow, wide)
	}
	width = 240
	tt.Frame()
	tt.Frame()
	first, ok := tt.Find("Семейство")
	if !ok || first.H <= 0 {
		t.Fatal("The table is missing in the narrow viewport")
	}
	tt.Scroll(first.X+4, first.Y+4, 500, 0)
	if after, _ := tt.Find("Семейство"); after.X >= first.X {
		t.Fatal("A table that cannot fit must remain scrollable")
	}
}

func TestMarkdownOrderedListMarkersStayOnOneLine(t *testing.T) {
	a, tt, _ := testApp(t)
	a.preferences.ContentFontSize = 22
	reply := conversation.NewMessage("assistant", "8. Archives\n9. Compression\n")
	a.live = &reply
	tt.Frame()
	reply.Content += "10. Permissions\n11. Monitoring\n\n---\n\n" +
		"98) Parent\n\n    99. Nested first\n    100. Nested second\n99) Another parent\n100) Last parent"
	tt.Frame()
	for _, item := range []struct{ marker, label string }{
		{"9.", "Compression"}, {"10.", "Permissions"}, {"11.", "Monitoring"},
		{"99.", "Nested first"}, {"100.", "Nested second"}, {"100)", "Last parent"},
	} {
		marker, markerOK := tt.Find(item.marker)
		label, labelOK := tt.Find(item.label)
		if !markerOK || !labelOK || marker.H == 0 || marker.H != label.H || marker.Y != label.Y || marker.X+marker.W >= label.X {
			t.Errorf("%s must stay on one line beside %q: %+v, %+v", item.marker, item.label, marker, label)
		}
	}
}

func TestMarkdownTablesUseAvailableMessageWidth(t *testing.T) {
	a, _, _ := testApp(t)
	a.sidebarHidden = true
	a.preferences.ContentWidth = 1200
	long := strings.Repeat("Independent management preserves time for long-term decisions. ", 4)
	content := "| Company | Governance |\n| --- | --- |\n| **Example** | " + long + " |\n\n"
	content += "| Error | Example | Recovery |\n| --- | --- | --- |\n| Missing context | " + long + " | " + long + " |"
	file, err := a.store.Append(*a.file, conversation.NewMessage("assistant", content))
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt := ui.NewTester(a.view, 1280, 960)
	tt.Frame()
	check := func(label string) ui.Rect {
		t.Helper()
		bounds, ok := tt.Find(label)
		if !ok || bounds.W <= 0 || bounds.X+bounds.W > 1280 {
			t.Fatalf("Column %q is clipped: %+v", label, bounds)
		}
		return bounds
	}
	if width := check("Governance").W; width < 700 {
		t.Fatalf("The description column used only %.0f pixels", width)
	}
	check("Recovery")
	a.preferences.ContentWidth = 620
	tt.Frame()
	if right := check("Recovery"); right.X+right.W > 960 || right.W < 150 {
		t.Fatalf("The table did not refit the narrower reading width: %+v", right)
	}
}

func TestStreamingTableKeepsColumnsVisibleAsRowsArrive(t *testing.T) {
	a, tt, _ := testApp(t)
	a.sidebarHidden = true
	a.preferences.ContentWidth = 900
	long := strings.Repeat("The portfolio remains diversified across several industries. ", 3)
	reply := conversation.NewMessage("assistant", "| Error | Example | Recovery |\n| --- | --- | --- |\n| A | Brief | "+long+" |\n")
	a.live = &reply
	tt.Frame()
	wide, ok := tt.Find("Recovery")
	if !ok || wide.W < 600 {
		t.Fatalf("The long column did not expand while streaming: %+v", wide)
	}
	reply.Content += "| B | " + long + " | " + long + " |\n"
	tt.Frame()
	narrow, ok := tt.Find("Recovery")
	if !ok || narrow.W <= 0 || narrow.W >= wide.W || narrow.X+narrow.W > 1010 {
		t.Fatalf("The last column did not refit as a new row arrived: %+v -> %+v", wide, narrow)
	}
}

func TestStreamingTableRefitsAtTheSameViewportWidth(t *testing.T) {
	a, _, _ := testApp(t)
	a.sidebarHidden = true
	a.preferences.ContentWidth, a.preferences.ContentFontSize = 1200, 20
	description := strings.Repeat("Микроконтроллеры популярны в обучении и домашних проектах. ", 4)
	reply := conversation.NewMessage("assistant", "| Семейство | Производитель | Особенности и применение |\n| --- | --- | --- |\n"+
		"| **AVR** | Microchip | "+description+" |\n")
	a.live = &reply
	tt := ui.NewTester(a.view, 1527, 1010)
	tt.Frame()
	reply.Content += "| **NXP LPC и i.MX RT** | Nordic Semiconductor | " + description + " |\n"
	tt.Frame()
	label := "Производитель"
	before, ok := tt.Find(label)
	if !ok || before.H == 0 {
		t.Fatal("The streamed table header is missing")
	}
	tt.Scroll(before.X+5, before.Y+5, 500, 0)
	if after, _ := tt.Find(label); after.X != before.X {
		t.Fatalf("Later rows left the old, scrollable column widths in place: %+v -> %+v", before, after)
	}
}

func TestLongHistoryRevealsDistantLinkAndScrollsToLatest(t *testing.T) {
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
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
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
	if tt.HasText("Jump to latest") {
		t.Fatal("The history shows a jump button")
	}
	tt.Scroll(620, 300, 0, 1e6)
	if _, ok := tt.Find("Live streamed reply"); !ok {
		t.Fatal("Scrolling did not reach the last message")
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

func TestMessageCopyHighlightsLikeRegenerate(t *testing.T) {
	a, tt, _ := testApp(t)
	const content = "Copy the original **Markdown**."
	file, err := a.store.Append(*a.file, conversation.NewMessage("assistant", content))
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.Frame()
	button, ok := tt.Find("Copy")
	if !ok {
		t.Fatal("Missing message Copy button")
	}
	regenerate, ok := tt.Find("Regenerate")
	if !ok {
		t.Fatal("Missing Regenerate button")
	}
	tt.Move(button.X+button.W/2, button.Y-1)
	x, y := int(button.X+6), int(button.Y+4)
	idle := tt.Image().RGBAAt(x, y)
	tt.Move(regenerate.X+regenerate.W/2, regenerate.Y+regenerate.H/2)
	hover := tt.Image().RGBAAt(int(regenerate.X+6), int(regenerate.Y+4))
	tt.Move(button.X+button.W/2, button.Y+button.H/2)
	if actual := tt.Image().RGBAAt(x, y); actual == idle || actual != hover {
		t.Fatalf("Copy hover color %v, idle %v, Regenerate hover %v", actual, idle, hover)
	}
	if err := tt.Click("Copy"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != content {
		t.Fatalf("Unexpected message clipboard content: %q", tt.Clipboard())
	}
	if announcements := tt.Announcements(); len(announcements) == 0 || announcements[len(announcements)-1] != "Copied" {
		t.Fatalf("Missing copy confirmation announcement: %v", announcements)
	}
	tt.Move(button.X+button.W/2, button.Y-1)
	if actual := tt.Image().RGBAAt(x, y); actual != idle {
		t.Fatalf("Copy hover did not clear when the pointer left: got %v, want %v", actual, idle)
	}
}

func TestChatShowsErrorsWithoutAStatusBar(t *testing.T) {
	a, tt, _ := testApp(t)
	a.status = "Receiving response…"
	tt.Frame()
	if tt.HasText(a.status) {
		t.Fatal("Routine status appeared in the conversation")
	}
	a.reportProblem("Workspace is unavailable")
	tt.Frame()
	if !tt.HasText("Workspace is unavailable") {
		t.Fatal("An operation error was not shown")
	}
}
