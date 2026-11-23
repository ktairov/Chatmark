package desktop

import (
	"testing"

	"chatmark/internal/settings"
)

func TestCompactSettingsResizesAndRestoresPrompt(t *testing.T) {
	a, tt, queue := testApp(t)
	a.preferences.CompactPrompt = "Original prompt."
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	if err := tt.Click("Compact"); err != nil {
		t.Fatal(err)
	}
	editor, ok := tt.Find("Compact instructions")
	if !ok || editor.H != 168 {
		t.Fatalf("Unexpected Compact prompt bounds: %+v", editor)
	}
	x, y := editor.X+editor.W-8, editor.Y+editor.H-8
	tt.Press(x, y)
	tt.Move(x, y+64)
	tt.Release(x, y+64)
	if resized, _ := tt.Find("Compact instructions"); resized.H <= editor.H {
		t.Fatalf("Dragging the corner did not resize the prompt: %+v", resized)
	}
	if err := tt.Click("Restore default"); err != nil {
		t.Fatal(err)
	}
	if a.settingsDraft.CompactPrompt != settings.DefaultCompactPrompt {
		t.Fatal("The default prompt was not restored in the draft")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if a.settingsOpen || a.preferences.CompactPrompt != "Original prompt." {
		t.Fatal("Cancel did not preserve the saved prompt")
	}
}
