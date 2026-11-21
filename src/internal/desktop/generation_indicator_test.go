package desktop

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestGenerationIndicatorAnimatesWithoutRebuildingView(t *testing.T) {
	builds := 0
	active := true
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		if active {
			generationIndicator(c, "Response in progress", 16, 2)
		}
	}, 48, 48)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	before := bytes.Clone(tt.Image().Pix)
	beforeBuilds := builds
	tt.Advance(200 * time.Millisecond)
	if bytes.Equal(before, tt.Image().Pix) {
		t.Fatal("The indicator did not rotate while waiting for a response")
	}
	if builds != beforeBuilds {
		t.Fatal("The indicator rebuilt the view to animate")
	}

	active = false
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("The indicator kept scheduling frames after it was removed")
	}
}
