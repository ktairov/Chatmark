package desktop

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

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
