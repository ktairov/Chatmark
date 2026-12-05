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

func TestSystemPromptEditorSavesAndResizes(t *testing.T) {
	a, tt, queue := testApp(t)
	statePath := filepath.Join(t.TempDir(), "native-state.json")
	a.stateWriter = settings.NewStateWriter(statePath)
	defer a.stateWriter.Close()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	bounds := func(label string) ui.Rect {
		t.Helper()
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("Missing element %q", label)
		}
		return rect
	}
	const field = "Instructions applied to this conversation"
	const prompt = "Answer in Russian.\nUse short paragraphs."
	click("System prompt")
	initial, grip := bounds(field), bounds("Resize system prompt")
	x, y := grip.X+grip.W/2, grip.Y+grip.H/2
	tt.Press(x, y)
	tt.Move(x, y+45)
	tt.Move(x, y+90)
	tt.Release(x, y+90)
	height := bounds(field).H
	if height < initial.H+75 || a.state.SystemPromptHeight != height {
		t.Fatalf("System prompt did not resize: %v to %v", initial.H, height)
	}
	tt.Advance(300 * time.Millisecond)
	if err := a.stateWriter.Close(); err != nil {
		t.Fatal(err)
	}
	state, err := settings.LoadState(statePath)
	if err != nil || state.SystemPromptHeight != height {
		t.Fatalf("System prompt height was not persisted: %+v, %v", state, err)
	}
	reopened := ui.NewTester((&app{store: a.store, file: a.file, state: state, systemOpen: true}).view, 1120, 800)
	if restored, ok := reopened.Find(field); !ok || restored.H != height {
		t.Fatalf("System prompt height was not restored: %+v", restored)
	}
	a.stateWriter = nil
	click(field)
	tt.Type(prompt)
	click("Save system prompt")
	pump(t, tt, queue, func() bool { return !a.busy() })
	file, err := a.store.Read(a.file.Path)
	if err != nil || file.Document.System != prompt || a.systemDraft != nil {
		t.Fatalf("System prompt was not saved: %q, %v", file.Document.System, err)
	}

	click(field)
	tt.Type("Unsaved text")
	click("Cancel")
	if a.systemDraft != nil || a.file.Document.System != prompt {
		t.Fatal("Cancel changed the saved system prompt")
	}
	a.undoLast()
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file.Document.System != "" {
		t.Fatal("Undo did not restore the previous system prompt")
	}
}
