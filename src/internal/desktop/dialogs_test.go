package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestEscapeDismissesTagManagerAndQuitPrompt(t *testing.T) {
	for _, modal := range []string{"tags", "quit"} {
		t.Run(modal, func(t *testing.T) {
			a, tt, _ := testApp(t)
			if modal == "tags" {
				a.tagManager = true
			} else {
				a.quitPrompt = true
			}
			tt.Frame()
			tt.Key(0, ui.KeyEscape)
			if a.tagManager || a.quitPrompt {
				t.Fatal("Escape left the modal open")
			}
		})
	}
}
