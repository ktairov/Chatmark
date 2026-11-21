package desktop

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"chatmark/internal/tasks"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type taskPage struct {
	focusTask  string
	entries    []tasks.Entry
	registered bool
	draft      *taskDraft
	remove     *tasks.Entry
	running    bool
}
type taskDraft struct {
	file      workspace.File
	task      conversation.Task
	interval  string
	errorText string
	skills    string
}

func (a *app) openTasks() {
	if a.store == nil || a.navigationBlocked() {
		return
	}
	a.tasksPage = &taskPage{}
	a.refreshTasks()
}

func (a *app) refreshTasks() {
	a.taskOperation(func() error { return nil }, nil)
}

func (a *app) taskOperation(work func() error, done func()) {
	if a.tasksPage == nil || a.busy {
		return
	}
	page, store := a.tasksPage, a.store
	active, activeID := "", ""
	if a.file != nil {
		active, activeID = a.file.Path, a.file.Document.Meta.ID
	}
	a.busy = true
	go func() {
		failure := work()
		entries, err := tasks.Catalog(store)
		chats, listErr := store.ListAll()
		registered := tasks.Registered()
		var refreshed *workspace.File
		if active != "" {
			if file, err := store.Read(active); err == nil && file.Document.Meta.ID == activeID && !file.IsProtected() {
				refreshed = &file
			}
		}
		a.update(func() {
			a.busy, a.cancel, page.running = false, nil, false
			page.entries, page.registered = entries, registered
			if listErr == nil || len(chats) > 0 {
				a.entries = chats
			}
			if refreshed != nil && a.store == store && a.file != nil && a.file.Path == active {
				a.file = refreshed
			}
			if failure == nil && done != nil {
				done()
			}
			switch {
			case failure != nil:
				a.status = failure.Error()
				if page.draft != nil {
					page.draft.errorText = a.status
				}
			case err != nil:
				a.status = err.Error()
			default:
				a.status = "Scheduled tasks"
			}
		})
	}()
}

func (a *app) taskDraftFor(entry *tasks.Entry) {
	if entry == nil {
		if a.file == nil || a.file.IsProtected() || a.file.Document.ReadOnly != "" {
			return
		}
		task := conversation.Task{Name: a.file.Document.Meta.Title, ProviderID: a.config.ID, Model: a.config.Model,
			Enabled: true, ResultMode: "report", SkillIDs: slices.Clone(a.file.Document.Context.Skills), Schedule: conversation.Schedule{Frequency: "daily", Time: "09:00"}}
		if len(a.preferences.Providers) > 0 && !slices.ContainsFunc(a.preferences.Providers, func(p settings.Provider) bool { return p.ID == task.ProviderID }) {
			p := a.preferences.Providers[0]
			task.ProviderID, task.Model = p.ID, settings.Value(p.DefaultModel)
		}
		a.tasksPage.draft = &taskDraft{file: *a.file, task: task, interval: "60", skills: strings.Join(task.SkillIDs, ", ")}
		return
	}
	file, err := a.store.Read(entry.Path)
	if err != nil {
		a.status = err.Error()
		return
	}
	for _, current := range tasks.ForDocument(file.Document) {
		if current.Task.ID == entry.Task.ID {
			if current.Task.ResultMode == "" {
				current.Task.ResultMode = "report"
			}
			draft := &taskDraft{file: file, task: current.Task, interval: "60", skills: strings.Join(current.Task.SkillIDs, ", ")}
			if value := current.Task.Schedule.IntervalMinutes; value != nil {
				draft.interval = strconv.Itoa(*value)
			}
			a.tasksPage.draft = draft
			return
		}
	}
	a.status = "Task not found"
}

func (a *app) saveTaskDraft() {
	draft, store, page := a.tasksPage.draft, a.store, a.tasksPage
	task := draft.task
	task.SkillIDs = nil
	for raw := range strings.SplitSeq(draft.skills, ",") {
		if id := strings.TrimSpace(raw); id != "" && !slices.Contains(task.SkillIDs, id) {
			task.SkillIDs = append(task.SkillIDs, id)
		}
	}
	task.Schedule.IntervalMinutes = nil
	if task.Schedule.Frequency == "interval" {
		value, err := strconv.Atoi(strings.TrimSpace(draft.interval))
		if err != nil {
			draft.errorText = "Choose a whole-minute interval from 1 to 525600"
			return
		}
		task.Schedule.IntervalMinutes = &value
		task.Schedule.Days = nil
	}
	a.taskOperation(func() error {
		_, err := tasks.Save(store, draft.file, task)
		return err
	}, func() { page.draft = nil })
}

func (a *app) updateTask(entry tasks.Entry, remove bool) {
	store, page := a.store, a.tasksPage
	a.taskOperation(func() error {
		file, err := store.Read(entry.Path)
		if err != nil {
			return err
		}
		for _, current := range tasks.ForDocument(file.Document) {
			if current.Task.ID != entry.Task.ID {
				continue
			}
			if remove {
				_, err = tasks.Remove(store, file, current.Task.ID)
			} else {
				current.Task.Enabled = !current.Task.Enabled
				_, err = tasks.Save(store, file, current.Task)
			}
			return err
		}
		return fmt.Errorf("Task %q no longer exists", entry.Task.Name)
	}, func() { page.remove = nil })
}

func (a *app) runTask(entry tasks.Entry) {
	store, path := a.store, a.configPath
	ctx, cancel := context.WithCancel(context.Background())
	a.tasksPage.running, a.cancel = true, cancel
	a.status = "Running scheduled task…"
	a.taskOperation(func() error {
		defer cancel()
		prefs, err := settings.Load(path)
		if err != nil {
			return err
		}
		result, err := tasks.Run(ctx, store, prefs, entry.Task.ID, time.Time{})
		if err != nil {
			return err
		}
		if result.Error != nil {
			return fmt.Errorf("%s", *result.Error)
		}
		return nil
	}, nil)
}

func (a *app) taskPageView(c *ui.Context) {
	page := a.tasksPage
	ui.Row(c).Gap(8).Wrap().FillWidth().Children(func() {
		ui.Text(c, a.t("Scheduled tasks")).FontSize(20).Bold().Grow(1)
		if page.running && ui.Button(c, a.t("Stop")).Clicked() && a.cancel != nil {
			a.cancel()
		}
		if ui.Button(c, a.t("Refresh")).Disabled(a.busy).Clicked() {
			a.refreshTasks()
		}
		if ui.Button(c, a.t("Close")).Disabled(a.busy).Clicked() {
			a.tasksPage = nil
		}
	})
	if a.tasksPage == nil {
		return
	}
	ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(2).Gap(10).Children(func() {
			if runtime.GOOS == "darwin" {
				label := "Enable background scheduling"
				if page.registered {
					label = "Disable background scheduling"
				}
				if ui.Button(c, a.t(label)).Disabled(a.busy).Clicked() {
					enable, path := !page.registered, a.configPath
					a.taskOperation(func() error { return tasks.SetRegistration(path, enable) }, nil)
				}
			}
			if ui.Button(c, a.t("Schedule current conversation")).Disabled(a.busy || a.file == nil || a.file.Document.ReadOnly != "" || a.file.IsProtected()).Clicked() {
				a.taskDraftFor(nil)
			}
			if len(page.entries) == 0 && !a.busy {
				ui.Text(c, a.t("No scheduled tasks"))
			}
			for _, entry := range page.entries {
				a.taskRow(c, entry)
			}
		})
	})
	ui.Text(c, a.translatedStatus()).TextColor(c.Theme().TextMuted).FillWidth()
}

func (a *app) taskRow(c *ui.Context, entry tasks.Entry) {
	task := entry.Task
	c.Key("task:" + entry.Path + ":" + task.ID)
	card := ui.Column(c).FillWidth().Padding(8).Gap(4).Background(c.Theme().Surface)
	if a.tasksPage.focusTask == task.ID {
		card.ScrollIntoView()
		a.tasksPage.focusTask = ""
	}
	card.Children(func() {
		ui.Text(c, task.Name).Bold()
		ui.Text(c, entry.Path).TextColor(c.Theme().TextMuted)
		if entry.Err != nil {
			ui.Text(c, entry.Err.Error()).TextColor(c.Theme().Warning)
		} else if task.Enabled {
			if next := tasks.Slot(task.Schedule, time.Now(), true); !next.IsZero() {
				ui.Text(c, a.t("Next run")+" · "+next.Format("2006-01-02 15:04 MST")).TextColor(c.Theme().TextMuted)
			}
		} else {
			ui.Text(c, a.t("Paused")).TextColor(c.Theme().TextMuted)
		}
		if last := entry.Last; last != nil {
			when := last.StartedAt
			if date, err := time.Parse(time.RFC3339Nano, when); err == nil {
				when = date.Local().Format("2006-01-02 15:04 MST")
			}
			ui.Text(c, a.t("Last run")+" · "+when+" · "+a.t(last.Status))
			if last.Error != nil {
				ui.Text(c, *last.Error).TextColor(c.Theme().Warning)
			}
		}

		ui.Row(c).Gap(6).Wrap().Children(func() {
			running := entry.Last != nil && entry.Last.FinishedAt == nil
			if running && ui.Button(c, a.t("Stop task run")).Disabled(a.busy).Clicked() {
				store, runID := a.store, entry.Last.ID
				a.taskOperation(func() error { return tasks.Stop(store, task.ID, runID) }, nil)
			}
			if ui.Button(c, a.t("Run now")).Disabled(a.busy || entry.Err != nil || running).Clicked() {
				a.runTask(entry)
			}
			if ui.Button(c, a.t("Edit schedule")).Disabled(a.busy || entry.Err != nil || running).Clicked() {
				a.taskDraftFor(&entry)
			}
			action := "Resume schedule"
			if task.Enabled {
				action = "Pause schedule"
			}
			if ui.Button(c, a.t(action)).Disabled(a.busy || entry.Err != nil || running).Clicked() {
				a.updateTask(entry, false)
			}
			if ui.Button(c, a.t("Remove schedule")).Disabled(a.busy || entry.Err != nil || running).Clicked() {
				a.tasksPage.remove = &entry
			}
		})
	})
}

func (a *app) taskRemoveDialog(c *ui.Context) {
	page := a.tasksPage
	entry := *page.remove
	cancel := func() { page.remove = nil }
	a.dialog(c, a.t("Remove schedule"), 460, 0, a.busy, cancel, func() {
		dialogBody(c, func() {
			ui.Text(c, entry.Task.Name).FontWeight(650)
			ui.Text(c, a.t("Remove this schedule? Conversation history is kept."))
		})
		dialogFooter(c, func() {
			if a.actionButton(c, a.t("Cancel"), "").Disabled(a.busy).Clicked() {
				cancel()
			}
			if a.actionButton(c, a.t("Remove schedule"), "danger").Disabled(a.busy).Clicked() {
				a.updateTask(entry, true)
			}
		})
	})
}

func (a *app) taskDialog(c *ui.Context) {
	page := a.tasksPage
	title := "Schedule task"
	if page.draft.task.ID != "" {
		title = "Edit schedule"
	}
	cancel := func() { page.draft = nil }
	a.dialog(c, a.t(title), 680, 680, a.busy, cancel, func() {
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			dialogBody(c, func() {
				if page.draft.errorText != "" {
					ui.Text(c, a.t(page.draft.errorText)).TextColor(c.Theme().Danger)
				}
				a.taskForm(c, page.draft)
			})
		})
		dialogFooter(c, func() {
			if a.actionButton(c, a.t("Cancel"), "").Disabled(a.busy).Clicked() {
				cancel()
			}
			if a.actionButton(c, a.t("Save schedule"), "primary").Disabled(a.busy).Clicked() {
				a.saveTaskDraft()
			}
		})
	})
}

func (a *app) taskForm(c *ui.Context, draft *taskDraft) {
	task, disabled := &draft.task, a.busy
	field(c, a.t("Task name"), &task.Name, disabled, false)
	c.Key("task-instruction")
	ui.TextArea(c, &task.Prompt).Label(a.t("Task instruction")).Placeholder(a.t("Task instruction")).Height(120).FillWidth().Disabled(disabled)
	var labels, ids []string
	selected := ""
	for _, p := range a.preferences.Providers {
		if !provider.Supported(p.Kind) && p.ID != task.ProviderID {
			continue
		}
		label := fmt.Sprintf("%d · %s", len(labels)+1, p.Name)
		ids, labels = append(ids, p.ID), append(labels, label)
		if p.ID == task.ProviderID {
			selected = label
		}
	}
	if selected == "" && task.ProviderID != "" {
		selected = task.ProviderID
		ids, labels = append(ids, task.ProviderID), append(labels, selected)
	}
	c.Key("task-provider")
	if ui.Select(c, &selected, labels).Label(a.t("Provider connection")).FillWidth().Disabled(disabled).Changed() {
		if i := slices.Index(labels, selected); i != -1 {
			task.ProviderID = ids[i]
			for _, p := range a.preferences.Providers {
				if p.ID == task.ProviderID {
					task.Model = settings.Value(p.DefaultModel)
				}
			}
		}
	}
	field(c, a.t("Model ID"), &task.Model, disabled, false)
	choice(c, a.t("Frequency"), &task.Schedule.Frequency, []string{"daily", "weekly", "interval"}, disabled)
	if task.Schedule.Frequency == "interval" {
		field(c, a.t("Interval (minutes)"), &draft.interval, disabled, false)
	} else {
		field(c, a.t("Time (HH:MM)"), &task.Schedule.Time, disabled, false)
		if task.Schedule.Frequency == "weekly" {
			ui.Row(c).Gap(6).Wrap().Children(func() {
				for day := 0; day <= 6; day++ {
					set := slices.Contains(task.Schedule.Days, day)
					if ui.Checkbox(c, &set, a.t(time.Weekday(day).String())).Disabled(disabled).Changed() {
						if set {
							task.Schedule.Days = append(slices.Clone(task.Schedule.Days), day)
							slices.Sort(task.Schedule.Days)
						} else {
							task.Schedule.Days = slices.DeleteFunc(slices.Clone(task.Schedule.Days), func(n int) bool { return n == day })
						}
					}
				}
			})
		}
	}
	choice(c, a.t("Result mode"), &task.ResultMode, []string{"report", "monitor"}, disabled)
	ui.Checkbox(c, &task.Enabled, a.t("Enable schedule")).Disabled(disabled)
	ui.Checkbox(c, &task.FilesEnabled, a.t("Workspace tools")).Disabled(disabled)
	ui.Checkbox(c, &task.WebEnabled, a.t("Web tools")).Disabled(disabled)
	field(c, a.t("Installed skill IDs"), &draft.skills, disabled, false)
	previous := task.IncludeLastResult == nil || *task.IncludeLastResult
	if ui.Checkbox(c, &previous, a.t("Include last successful result")).Disabled(disabled).Changed() {
		task.IncludeLastResult = conversation.Bool(previous)
	}
}
