package desktop

import (
	"reflect"
	"time"

	"chatmark/internal/tasks"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type taskMonitor struct {
	store    *workspace.Store
	next     time.Time
	polling  bool
	previous map[string]string
	notice   *tasks.Entry
}

func (a *app) taskNotice(c *ui.Context) {
	m := &a.taskMonitor
	if m.store != a.store {
		return
	}
	if notice := m.notice; notice != nil {
		ui.Overlay(c, func() {
			t := c.Theme()
			ui.Row(c).Absolute().Bottom(18).Right(18).MaxWidth(450).Padding(8, 12).Gap(9).AlignItems(ui.Center).
				Background(t.Surface).Border(1, t.Border).Radius(9).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .18)).
				Children(func() {
					status := "New task result"
					if notice.UnreadFailed {
						status = "Task run failed"
					}
					ui.Text(c, notice.Task.Name+" · "+a.t(status)).SingleLine().MinWidth(0).Ellipsis("…")
					if a.actionButton(c, a.t("Open task"), "").Disabled(a.navigationBlocked()).Clicked() {
						a.openTasks()
						if a.tasksPage != nil {
							a.tasksPage.selectedKey = taskKey(notice.Path, notice.Task.ID)
							m.notice = nil
						}
					}
					if iconButton(c, a.t("Dismiss task notification"), iconClose).Clicked() {
						m.notice = nil
					}
				})
		})
	}
}

func (a *app) pollTasks(now time.Time) {
	store, page, active := a.store, a.tasksPage, a.file
	var catalogRevision uint64
	if page != nil {
		catalogRevision = page.loadRevision
	}
	m := &a.taskMonitor
	m.store, m.polling = store, true
	config := a.configPath
	go func() {
		entries, err := tasks.Catalog(store)
		var refreshed *workspace.File
		var rows []workspace.Entry
		if err == nil && active != nil && !active.IsProtected() && !active.IsDraft() && len(active.Document.Meta.Tasks) > 0 {
			if file, err := store.Read(active.Path); err == nil && file.Document.Meta.ID == active.Document.Meta.ID && !file.IsProtected() && !file.SameRevision(*active) {
				refreshed = &file
				rows, _ = store.ListAll()
			}
		}
		registration := tasks.SchedulerChecking
		if page != nil {
			registration = tasks.RegistrationState(config)
		}
		a.updateFromMonitor(func() bool {
			if a.store != store || m.store != store {
				return false
			}
			m.polling, m.next = false, now.Add(15*time.Second)
			if err != nil || a.busy() || a.recovery.path != "" {
				return false
			}
			oldNotice := m.notice
			next := make(map[string]string, len(entries))
			selected := a.tasksPage.selectedTask()
			for _, entry := range entries {
				key := taskKey(entry.Path, entry.Task.ID)
				next[key] = entry.UnreadRun
				if entry.Last != nil && entry.Last.FinishedAt == nil {
					m.next = now.Add(2 * time.Second)
				}
				if entry.UnreadRun != "" && entry.UnreadRun != m.previous[key] &&
					(selected == nil || taskKey(selected.Path, selected.Task.ID) != key) {
					m.notice = &entry
				}
			}
			m.previous = next
			if notice := m.notice; notice != nil && next[taskKey(notice.Path, notice.Task.ID)] == "" {
				m.notice = nil
			}
			changed := m.notice != oldNotice
			if refreshed != nil && a.file == active && a.editingID == "" && a.systemDraft == nil && !a.renaming && len(a.pending) == 0 {
				changed = true
				a.file = refreshed
				if len(rows) > 0 {
					a.setEntries(rows)
				}
			}
			if page == nil || page != a.tasksPage || page.loading || page.loadRevision != catalogRevision {
				return changed
			}
			old := page.selectedTask()
			sortTaskEntries(entries, a.state.TaskSort)
			if registration != page.registration || !reflect.DeepEqual(page.entries, entries) {
				page.entries, page.registration = entries, registration
				page.rememberSelectedTask()
				changed = true
			}
			selected = page.selectedTask()
			if taskHistoryChanged(old, selected) {
				a.loadTaskHistory()
			} else if page.history != nil && !page.history.loading && page.history.err == nil {
				a.markViewedTask()
			}
			return changed || a.busy()
		})
	}()
}

func taskHistoryChanged(old, current *tasks.Entry) bool {
	if old == nil || current == nil {
		return old != current
	}
	if old.Task.ID != current.Task.ID || old.Path != current.Path || (old.Err == nil) != (current.Err == nil) {
		return true
	}
	if old.Last == nil || current.Last == nil {
		return old.Last != current.Last
	}
	return old.Last.ID != current.Last.ID || old.Last.Status != current.Last.Status
}

func (a *app) markViewedTask() {
	page := a.tasksPage
	entry := page.selectedTask()
	if a.busy() || entry == nil || entry.UnreadRun == "" || page.history == nil || len(page.history.runs) == 0 {
		return
	}
	shown := page.history.selected
	if shown == "" {
		shown = page.history.runs[0].ID
	}
	if shown != entry.UnreadRun || entry.Last != nil && entry.Last.FinishedAt == nil {
		return
	}
	key := entry.Task.ID + ":" + entry.UnreadRun
	if page.seenAttempt == key {
		return
	}
	page.seenAttempt = key
	store, path, id, run := a.store, entry.Path, entry.Task.ID, entry.UnreadRun
	a.taskOperation(func() error { return tasks.MarkRead(store, path, id, run) }, nil)
}
