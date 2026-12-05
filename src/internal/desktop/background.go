package desktop

import (
	"time"

	"github.com/egoist/mygo"
)

func (a *app) monitorBackground(stop <-chan struct{}) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-ticker.C:
			mygo.RunOnMain(func() {
				select {
				case <-stop:
				default:
					a.pollBackground(now)
				}
			})
		}
	}
}

func (a *app) pollBackground(now time.Time) {
	if a.store == nil || a.recovery.path != "" {
		return
	}
	if !now.Before(a.recovery.next) {
		a.checkWorkspace(now)
	}
	m := &a.taskMonitor
	if m.store != a.store {
		*m = taskMonitor{store: a.store}
	}
	if !m.polling && !now.Before(m.next) && !a.busy() {
		a.pollTasks(now)
	}
	a.pollTaskProgress(now)
}

// Keep timers and bookkeeping off the rendering path. Only a result that
// changes what the window shows should allocate a new frame.
func (a *app) updateFromMonitor(apply func() bool) {
	update := func() {
		if apply() {
			a.protectAfterUpdate()
			if a.win != nil {
				a.win.Invalidate()
			}
		}
	}
	if a.dispatch != nil {
		a.dispatch(update)
		return
	}
	mygo.RunOnMain(update)
}
