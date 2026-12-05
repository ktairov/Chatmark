package desktop

import (
	"cmp"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"chatmark/internal/conversation"
	"chatmark/internal/tasks"
	"github.com/egoist/mygo/ui"
)

type taskHistory struct {
	key, title, selected string
	loading              bool
	err                  error
	runs                 []conversation.TaskRun
	results              map[string]conversation.Message
}

func (a *app) loadTaskHistory() {
	page := a.tasksPage
	if page == nil {
		return
	}
	entry := page.selectedTask()
	if entry == nil || entry.Err != nil {
		page.history = nil
		return
	}

	key := taskKey(entry.Path, entry.Task.ID)
	history := &taskHistory{key: key, loading: true}
	if page.history != nil && page.history.key == key &&
		(len(page.history.runs) == 0 || page.history.selected != page.history.runs[0].ID) {
		history.selected = page.history.selected
	}
	page.history = history
	store, path, taskID, last := a.store, entry.Path, entry.Task.ID, entry.Last
	go func() {
		file, err := store.Read(path)
		var runs []conversation.TaskRun
		results := map[string]conversation.Message{}
		if err == nil {
			runs, err = tasks.History(store, file.Document, taskID)
			if last != nil {
				i := slices.IndexFunc(runs, func(run conversation.TaskRun) bool { return run.ID == last.ID })
				if i < 0 {
					runs = append(runs, *last)
				} else if runs[i].FinishedAt == nil && last.FinishedAt != nil {
					runs[i] = *last
				}
			}
			slices.SortStableFunc(runs, func(a, b conversation.TaskRun) int {
				// Parse offsets and fractional seconds before comparing imported timestamps.
				left, _ := time.Parse(time.RFC3339Nano, a.StartedAt)
				right, _ := time.Parse(time.RFC3339Nano, b.StartedAt)
				return right.Compare(left)
			})
			for _, m := range file.Document.Messages {
				if m.Role == "assistant" && !hiddenMessage(m) {
					if m.TaskID == taskID {
						results[m.RunID] = m
					}
					// The original format identifies task results by their message ID.
					if run, ok := strings.CutPrefix(m.ID, "task-"+taskID+"-"); ok {
						if id, ok := strings.CutSuffix(run, "-assistant"); ok {
							results[id] = m
						}
					}
				}
			}
		}
		a.update(func() {
			if a.tasksPage != page || page.history != history {
				return
			}
			history.title = file.Document.Meta.Title
			history.runs, history.results, history.err, history.loading = runs, results, err, false
			if err == nil {
				a.markViewedTask()
			}
		})
	}()
}

func (a *app) taskDetails(c *ui.Context, entry tasks.Entry) {
	task, t := entry.Task, c.Theme()
	page := a.tasksPage
	history := page.history
	if history != nil && history.key != taskKey(entry.Path, task.ID) {
		history = nil
	}
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		a.taskFact(c, "Schedule", func() { ui.Text(c, a.taskScheduleLabel(task.Schedule)).Grow(1).MinWidth(0) })
		next := a.taskNextRun(entry)
		a.taskFact(c, "Next run", func() {
			ui.Row(c).Grow(1).MinWidth(0).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, next).MinWidth(0)
				if runtime.GOOS == "darwin" && entry.Task.Enabled && entry.Err == nil &&
					(page.registration == tasks.SchedulerMissing || page.registration == tasks.SchedulerLaunchFailed) &&
					(entry.Last == nil || entry.Last.FinishedAt != nil) {
					if a.actionButton(c, a.t(a.backgroundScheduleLabel()), "").Height(28).FontSize(12).Disabled(a.busy()).Clicked() {
						a.toggleBackgroundSchedule()
					}
				}
			})
		})
		a.taskFact(c, "Destination", func() {
			label := a.t("Open conversation")
			if history != nil {
				label = cmp.Or(history.title, label)
			}
			if a.actionButton(c, label, "").Height(32).Padding(0, 10).Radius(7).FontSize(14).MinWidth(0).
				Label(a.t("Open conversation")).Tooltip(entry.Path).Disabled(a.navigationBlocked() || entry.Path == "").Clicked() && !a.protectedDraftBlocksNavigation() {
				a.open(entry.Path)
			}
		})
	})
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		ui.Text(c, a.t("Instruction")).FontSize(14).Bold()
		ui.Text(c, task.Prompt).FillWidth()
		if entry.Err != nil {
			ui.Text(c, entry.Err.Error()).FillWidth().TextColor(t.Danger)
		}
	})
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		ui.Text(c, a.t("Run history")).FontSize(14).Bold()
		if entry.Err != nil {
			return
		}
		switch {
		case history == nil || history.loading:
			ui.Text(c, a.t("Loading runs…"))
		case history.err != nil:
			ui.Text(c, history.err.Error()).FillWidth().TextColor(t.Danger)
		case len(history.runs) == 0:
			ui.Text(c, a.t("No runs yet."))
		default:
			a.taskHistoryView(c, history)
		}
	})
}

func (a *app) taskScheduleLabel(schedule conversation.Schedule) string {
	if schedule.Frequency == "interval" && schedule.IntervalMinutes != nil {
		minutes := *schedule.IntervalMinutes
		plural := ""
		if minutes != 1 {
			plural = a.t("s")
		}
		return strings.NewReplacer("{value0}", fmt.Sprint(minutes), "{value1}", plural).
			Replace(a.t("Every {value0} minute{value1}"))
	}
	label := strings.NewReplacer("{value0}", a.t(schedule.Frequency), "{value1}", schedule.Time).
		Replace(a.t("{value0} at {value1} (local time)"))
	if schedule.Frequency == "weekly" {
		days := make([]string, 0, len(schedule.Days))
		for _, day := range schedule.Days {
			days = append(days, a.t(time.Weekday(day).String()))
		}
		label += " · " + strings.Join(days, ", ")
	}
	return label
}

func (a *app) taskFact(c *ui.Context, label string, contents func()) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.t(label)).Width(100).Shrink(0).FontSize(12).TextColor(a.chromeMuted(c))
		contents()
	})
}

func (a *app) taskHistoryView(c *ui.Context, history *taskHistory) {
	t := c.Theme()
	options := make([]string, 0, len(history.runs))
	labels := make(map[string]string, len(history.runs))
	for _, run := range history.runs {
		options = append(options, run.ID)
		labels[run.ID] = taskRunTime(run.StartedAt) + " · " + a.t(run.Status)
	}
	if _, ok := labels[history.selected]; !ok {
		history.selected = options[0]
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
		ui.Text(c, a.t("Run"))
		if namedSelect(c, a.t("Select run"), &history.selected, options, false, func(id string) string { return labels[id] }).
			Height(32).Width(310).Changed() {
			a.markViewedTask()
		}
	})
	i := slices.IndexFunc(history.runs, func(run conversation.TaskRun) bool { return run.ID == history.selected })
	run := history.runs[max(0, i)]
	progress := a.visibleTaskProgress(run)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		a.taskRunIcon(c, run.Status)
		start, err := time.Parse(time.RFC3339Nano, run.StartedAt)
		label := a.t(run.Status)
		if err == nil {
			end := c.Now()
			if run.FinishedAt != nil {
				end, _ = time.Parse(time.RFC3339Nano, *run.FinishedAt)
			} else {
				c.After(time.Second)
			}
			if !end.IsZero() {
				label = fmt.Sprint(int64(max(0, end.Sub(start).Round(time.Second)/time.Second))) + a.t("s")
				if run.FinishedAt != nil {
					label += strings.ReplaceAll(a.t(" · Finished {value0}"), "{value0}", taskRunTime(*run.FinishedAt))
				}
			}
		}
		ui.Text(c, label).FontSize(12).TextColor(a.chromeMuted(c))
	})
	if run.Error != nil {
		ui.Text(c, *run.Error).FillWidth().TextColor(t.Danger)
	}
	ui.Column(c).Key(run.ID).FillWidth().Gap(12).Margin(12, 0, 0).Children(func() {
		ui.Text(c, a.t("Result")).FontSize(14).Bold()
		result := history.results[run.ID]
		content := result.Content
		if progress != nil && progress.Content != "" && (run.FinishedAt == nil || content == "") {
			content = progress.Content
		}
		switch {
		case run.Status == "unchanged":
			ui.Text(c, a.t("No significant changes. No messages were added to the conversation.")).FillWidth()
		case content != "":
			a.configureMarkdown(c)
			card := ui.Column(c).FillWidth().MinWidth(0)
			card.Children(func() { a.messageMarkdown(c, card, content, run.FinishedAt == nil, &a.markdownOptions, 0) })
		default:
			label := "No response was saved for this run."
			switch run.Status {
			case "queued":
				label = "Waiting for the conversation to become available. No provider request has been sent."
			case "running":
				label = "Waiting for model output…"
			}
			ui.Text(c, a.t(label)).FillWidth()
		}
		label := "Response cost (USD)"
		if result.Error != "" || result.Interrupted {
			label = "Reported cost so far (USD)"
		}
		a.costLabel(c, result.Cost, label, 10)
		a.taskGenerationActivity(c, run, progress)
	})
}

func taskRunTime(value string) string {
	if date, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return date.Local().Format("1/2/2006, 3:04:05 PM")
	}
	return value
}
