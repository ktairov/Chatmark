package desktop

import (
	"path/filepath"
	"testing"
	"time"

	"chatmark/internal/conversation"
	"chatmark/internal/settings"
	"github.com/egoist/mygo/ui"
)

func TestChatEditorHeightsSurviveRestartAndFitSmallerWindow(t *testing.T) {
	a, tt, _ := testApp(t)
	dir := t.TempDir()
	t.Setenv("CHATMARK_CONFIG_DIR", dir)
	a.stateWriter = settings.NewStateWriter(filepath.Join(dir, "native-state.json"))
	defer a.stateWriter.Close()
	message := conversation.NewMessage("user", "Original message")
	file, err := a.store.Append(*a.file, message)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.SetSize(1120, 900)
	bounds := func(tt *ui.Tester, label string) ui.Rect {
		t.Helper()
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("Missing element %q", label)
		}
		return rect
	}
	drag := func(label string, delta float32) {
		t.Helper()
		rect := bounds(tt, label)
		x, y := rect.X+rect.W/2, rect.Y+rect.H/2
		tt.Press(x, y)
		tt.Move(x, y+delta/2)
		tt.Move(x, y+delta)
		tt.Release(x, y+delta)
	}
	base := bounds(tt, "Message")
	drag("Resize composer", -250)
	composer := bounds(tt, "Message")
	if composer.H < base.H+220 || a.state.ComposerHeight != composer.H {
		t.Fatalf("The composer did not resize: %+v -> %+v", base, composer)
	}
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	base = bounds(tt, "Edit message")
	drag("Resize message editor", 105)
	editor := bounds(tt, "Edit message")
	if editor.H < base.H+80 || a.state.MessageEditorHeight != editor.H || a.state.ComposerHeight != composer.H {
		t.Fatalf("The message editor did not resize independently: %+v -> %+v", base, editor)
	}
	tt.Advance(300 * time.Millisecond)
	if err := a.stateWriter.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := loadApp("")
	if err != nil || reopened.file == nil {
		t.Fatalf("Could not reopen the saved conversation: %v", err)
	}
	view := ui.NewTester(reopened.view, 1120, 900)
	if got := bounds(view, "Message"); got.H != composer.H {
		t.Fatalf("The composer height was not restored: %v -> %v", composer.H, got.H)
	}
	if err := view.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	if got := bounds(view, "Edit message"); got.H != editor.H {
		t.Fatalf("The message editor height was not restored: %v -> %v", editor.H, got.H)
	}
	view.SetSize(1120, 600)
	if got := bounds(view, "Message"); got.H > 270 || reopened.state.ComposerHeight != composer.H {
		t.Fatalf("The smaller window did not clamp the displayed height: %v", got.H)
	}
	view.SetSize(1120, 900)
	if got := bounds(view, "Message"); got.H != composer.H {
		t.Fatalf("Restoring the window lost the preferred composer height: %v", got.H)
	}
	if err := view.Click("Cancel edit"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := view.Click("Resize composer"); err != nil {
			t.Fatal(err)
		}
	}
	if got := bounds(view, "Message"); got.H != 63 || reopened.state.ComposerHeight != 0 {
		t.Fatal("Double-clicking the handle did not restore the default composer height")
	}
}
