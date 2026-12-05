package desktop

import (
	"reflect"
	"slices"
	"time"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/tasks"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const activeTaskProgressInterval = 450 * time.Millisecond

type taskLiveView struct {
	key      string
	next     time.Time
	polling  bool
	active   bool
	progress *tasks.TaskProgress
}

func (a *app) pollTaskProgress(now time.Time) {
	page := a.tasksPage
	entry := page.selectedTask()
	if a.store == nil || a.recovery.path != "" || entry == nil || entry.Err != nil || page.draft != nil {
		return
	}
	key := taskKey(entry.Path, entry.Task.ID)
	if page.live == nil || page.live.key != key {
		page.live = &taskLiveView{key: key}
	}
	view := page.live
	if view.polling || now.Before(view.next) {
		return
	}
	view.polling = true
	store, id := a.store, entry.Task.ID
	go func() {
		run, err := tasks.LiveRun(store, id)
		var preview *tasks.TaskProgress
		if err == nil && run != nil {
			preview, _ = tasks.ReadProgress(store, id, run.ID)
		}
		a.updateFromMonitor(func() bool {
			view.polling = false
			view.next = now.Add(time.Second)
			if a.store != store || a.tasksPage != page || page.live != view {
				return false
			}
			selected := page.selectedTask()
			if err != nil || selected == nil || taskKey(selected.Path, selected.Task.ID) != key {
				return false
			}
			if run == nil {
				if view.active && !a.busy() && !a.taskMonitor.polling {
					view.active = false
					a.pollTasks(now)
				}
				return false
			}
			// A final catalog update can arrive while the progress read is in flight.
			if selected.Last != nil && selected.Last.FinishedAt != nil && selected.Last.ID == run.ID {
				return false
			}
			view.active = true
			view.next = now.Add(activeTaskProgressInterval)
			if a.win != nil {
				time.AfterFunc(activeTaskProgressInterval, func() {
					mygo.RunOnMain(func() {
						if a.tasksPage == page && page.live == view {
							a.pollTaskProgress(time.Now())
						}
					})
				})
			}
			changed := !reflect.DeepEqual(selected.Last, run)
			if (preview != nil || view.progress != nil && view.progress.RunID != run.ID) && !reflect.DeepEqual(view.progress, preview) {
				view.progress = preview
				changed = true
			}
			if changed {
				selected.Last = run
			}
			if history := page.history; history != nil && history.key == key && !history.loading && history.err == nil {
				changed = history.addLiveRun(*run) || changed
			}
			return changed
		})
	}()
}

func (history *taskHistory) addLiveRun(run conversation.TaskRun) bool {
	if index := slices.IndexFunc(history.runs, func(existing conversation.TaskRun) bool { return existing.ID == run.ID }); index >= 0 {
		if reflect.DeepEqual(history.runs[index], run) {
			return false
		}
		history.runs[index] = run
		return true
	}
	followsLatest := history.selected == "" || len(history.runs) > 0 && history.selected == history.runs[0].ID
	history.runs = slices.Insert(history.runs, 0, run)
	if followsLatest {
		history.selected = run.ID
	}
	return true
}

func (a *app) visibleTaskProgress(run conversation.TaskRun) *tasks.TaskProgress {
	view := a.tasksPage.live
	if run.FinishedAt == nil && view != nil && view.progress != nil && view.progress.RunID == run.ID {
		return view.progress
	}
	return tasks.RecordedProgress(run)
}

func (a *app) taskGenerationActivity(c *ui.Context, run conversation.TaskRun, progress *tasks.TaskProgress) {
	running := run.FinishedAt == nil && run.Status == "running"
	var rows []toolActivityRow
	var status string
	thinking := false
	if progress != nil {
		status = progress.GenerationStatus
		thinking = progress.Reasoning != "" && progress.Content == ""
		for _, tool := range progress.Tools {
			row := displayToolActivity(provider.ToolActivity{
				Name: tool.Name, Status: tool.Status, Arguments: tool.Arguments,
				Summary: tool.Summary, Error: tool.Error,
			})
			if row.target == "" {
				target := tool.Target
				if tool.Name == "read_web_page" {
					target = provider.ToolPreviewURL(target)
				}
				row.target = provider.ShortToolText(target, 200)
			}
			rows = append(rows, row)
		}
	}
	a.toolActivityList(c, rows, running)
	if running {
		a.generationActivityRow(c, generationActivityLabel(rows, thinking, status))
	}
}
