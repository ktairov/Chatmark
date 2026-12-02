package desktop

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"chatmark/internal/settings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const mainWindowKey = "main"

// Keep native window dragging and handle double-clicks only in non-button regions.
func dragTitleBar(area ui.Element, onDoubleClick func()) {
	area.DragWindow().HandleInput(func(event ui.InputEvent) bool {
		if event.Kind != ui.InputPointerDown || event.Button != 0 || event.Clicks != 2 {
			return false
		}
		onDoubleClick()
		return true
	})
}

func (a *app) toggleWindowSize() {
	if a.win != nil && !a.win.IsFullScreen() {
		a.win.ToggleMaximize()
	}
}

type windowStateStore struct {
	path string
	last mygo.WindowState
}

func (s *windowStateStore) LoadWindowStates() (map[string]mygo.WindowState, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var states map[string]mygo.WindowState
	if err := json.Unmarshal(data, &states); err != nil {
		return nil, err
	}
	s.last = states[mainWindowKey]
	return states, nil
}

func (s *windowStateStore) SaveWindowStates(states map[string]mygo.WindowState) error {
	// MyGo captures geometry after a delay. Use the bounds observed before
	// an immediate minimize so a subsequent quit cannot roll them back.
	if s.last.Width > 0 && s.last.Height > 0 {
		states[mainWindowKey] = s.last
	}
	data, err := json.MarshalIndent(states, "", "  ")
	if err != nil {
		return err
	}
	return settings.AtomicWrite(s.path, append(data, '\n'))
}

func (s *windowStateStore) record(w *mygo.Window) {
	s.last.Maximized, s.last.FullScreen = w.IsMaximized(), w.IsFullScreen()
	if s.last.Maximized || s.last.FullScreen || w.IsMinimized() {
		return
	}
	if bounds := w.Bounds(); bounds.Width > 0 && bounds.Height > 0 {
		s.last.X, s.last.Y, s.last.Width, s.last.Height = bounds.X, bounds.Y, bounds.Width, bounds.Height
	}
}

func (s *windowStateStore) save(w *mygo.Window) error {
	s.record(w)
	if s.last.Width <= 0 || s.last.Height <= 0 {
		return nil
	}
	return s.SaveWindowStates(map[string]mygo.WindowState{mainWindowKey: s.last})
}

func (a *app) setupWindow() {
	state := &windowStateStore{path: filepath.Join(filepath.Dir(a.configPath), "native-window-state.json")}
	mygo.App.SetWindowStateStore(state)
	options := mygo.WindowOptions{
		Title: "Chatmark", Width: 1120, Height: 800,
		MinWidth: 800, MinHeight: 600, StateKey: mainWindowKey, Content: ui.View(a.view),
	}
	if runtime.GOOS == "darwin" {
		options.TitleBarStyle = mygo.TitleBarHidden
		options.TrafficLightPosition = &mygo.Point{X: 12, Y: 23}
	}
	a.win = mygo.NewWindow(options)
	record := func() { state.record(a.win) }
	a.win.OnFocus(func() { a.checkWorkspace(time.Now()) })
	record()
	a.win.OnMove(record)
	a.win.OnResize(record)
	a.win.OnEnterFullScreen(record)
	a.win.OnLeaveFullScreen(record)
	a.win.OnRestore(record)
	a.win.OnHide(a.lockHiddenProtectedView)
	a.win.OnMinimize(a.lockHiddenProtectedView)
	a.watchApplicationHide()
	mygo.Power.OnSuspend(a.lockHiddenProtectedView)
	mygo.Power.OnLockScreen(a.lockHiddenProtectedView)

	save := func() {
		if err := state.save(a.win); err != nil {
			a.reportProblem(err.Error())
		}
	}
	quitting := false
	a.win.OnClose(func(e *mygo.CloseEvent) {
		if quitting {
			return
		}
		e.PreventDefault()
		a.persistSession()
		save()
		if !a.canClose() {
			a.cancelGenerations()
		}
		a.lockHiddenProtectedView()
		a.win.Hide()
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if a.win.IsMinimized() {
			a.win.Restore()
		}
		if !hasVisibleWindows {
			a.win.Show()
		}
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if a.canClose() {
			quitting = true
			save()
			a.persistSession()
			return
		}
		e.PreventDefault()
		a.cancelGenerations()
		a.win.Show()
		if a.recovery.path != "" || len(a.pending) == 0 && a.pendingCompact == nil {
			a.quitPrompt = true
		}
	})
}
