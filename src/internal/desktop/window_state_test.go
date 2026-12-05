package desktop

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestTitleBarDoubleClickOnlyResizesFromTheTitle(t *testing.T) {
	var resizes, actions int
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).FillWidth().Height(44).Children(func() {
			area := ui.Row(c).Grow(1).FillHeight().AlignItems(ui.Center)
			dragTitleBar(area, func() { resizes++ })
			area.Children(func() { ui.Text(c, "Conversation") })
			if ui.Button(c, "Settings").Width(100).FillHeight().Clicked() {
				actions++
			}
		})
	}, 600, 400)
	tt.Frame()
	tt.ClickAt(250, 22)
	if resizes != 0 {
		t.Fatal("A single click resized the window")
	}
	tt.Advance(100 * time.Millisecond)
	tt.ClickAt(250, 22)
	if resizes != 1 {
		t.Fatalf("Double-click on the title resized the window %d times", resizes)
	}
	tt.ClickAt(550, 22)
	tt.Advance(100 * time.Millisecond)
	tt.ClickAt(550, 22)
	if resizes != 1 || actions != 2 {
		t.Fatalf("Button clicks resized the window or missed the button: resizes=%d, actions=%d", resizes, actions)
	}
}

func TestWorkspaceToolbarClearsNativeWindowControls(t *testing.T) {
	a, tt, queue := testApp(t)
	a.sidebarWidth = minSidebarWidth
	tt.SetSize(800, 600)
	bar := ui.TitleBar{Height: 58, Left: 72, Right: 80}
	tt.SetTitleBar(bar)
	check := func(label string, edge float32) {
		t.Helper()
		rect, ok := tt.Find(label)
		if !ok || rect.X < edge || rect.Y >= bar.Height {
			t.Fatalf("%s is outside the usable title bar: %+v", label, rect)
		}
	}
	check("Settings", bar.Left)
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if !a.settingsOpen {
		t.Fatal("The toolbar did not deliver the click to Settings")
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("Hide sidebar"); err != nil {
		t.Fatal(err)
	}
	check("Show sidebar", bar.Left)
	context, ok := tt.Find("Context")
	if !ok || context.X+context.W > 800-bar.Right {
		t.Fatalf("Context overlaps the right window controls: %+v", context)
	}
	tt.SetTitleBar(ui.TitleBar{})
	withoutControls, ok := tt.Find("Show sidebar")
	if !ok || withoutControls.X >= bar.Left {
		t.Fatalf("The toolbar reserved space for hidden window controls: %+v", withoutControls)
	}
}

func TestWindowStateStoreKeepsRecentlyObservedBounds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window-state.json")
	observed := mygo.WindowState{X: 405, Y: 158, Width: 1024, Height: 744, FullScreen: true}
	store := &windowStateStore{path: path, last: observed}
	cached := mygo.WindowState{X: 772, Y: 181, Width: 1016, Height: 742, FullScreen: true}
	if err := store.SaveWindowStates(map[string]mygo.WindowState{mainWindowKey: cached}); err != nil {
		t.Fatal(err)
	}
	reopened := &windowStateStore{path: path}
	states, err := reopened.LoadWindowStates()
	if err != nil {
		t.Fatal(err)
	}
	if got := states[mainWindowKey]; got != observed {
		t.Fatalf("Restored window state %+v, want %+v", got, observed)
	}
}
