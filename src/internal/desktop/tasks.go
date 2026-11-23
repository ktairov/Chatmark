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
	selectedKey string
	menuKey     string
	entries     []tasks.Entry
	registered  bool
	draft       *taskDraft
	remove      *tasks.Entry
	running     bool
	history     *taskHistory
	seenAttempt string
}
type taskDraft struct {
	file          workspace.File
	task          conversation.Task
	interval      string
	errorText     string
	skills        string
	referenceText string
	references    referencePickerState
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
				a.reportProblem(failure.Error())
				if page.draft != nil {
					page.draft.errorText = a.status
				}
			case err != nil:
				a.reportProblem(err.Error())
			default:
				a.status = "Scheduled tasks"
			}
			if a.tasksPage == page {
				a.loadTaskHistory()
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
			Enabled: true, ResultMode: "report", ThinkingMode: settings.Ptr(a.file.Document.Meta.ThinkingMode), SkillIDs: slices.Clone(a.file.Document.Context.Skills), Schedule: conversation.Schedule{Frequency: "daily", Time: "09:00"}}
		if len(a.preferences.Providers) > 0 && !slices.ContainsFunc(a.preferences.Providers, func(p settings.Provider) bool { return p.ID == task.ProviderID }) {
			p := a.preferences.Providers[0]
			task.ProviderID, task.Model = p.ID, settings.Value(p.DefaultModel)
		}
		a.tasksPage.draft = &taskDraft{file: *a.file, task: task, interval: "60", skills: strings.Join(task.SkillIDs, ", ")}
		return
	}
	file, err := a.store.Read(entry.Path)
	if err != nil {
		a.reportProblem(err.Error())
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
	a.reportProblem("Task not found")
}

func (a *app) saveTaskDraft() {
	draft, store, page := a.tasksPage.draft, a.store, a.tasksPage
	task := draft.task
	if task.ID == "" {
		task.ID, task.CreatedAt = conversation.ID(), conversation.Now()
	}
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
	}, func() {
		page.draft = nil
		page.selectedKey = taskKey(draft.file.Path, task.ID)
	})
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

func taskKey(path, id string) string { return path + ":" + id }

func (page *taskPage) selectedTask() *tasks.Entry {
	if page == nil || len(page.entries) == 0 {
		return nil
	}
	index := slices.IndexFunc(page.entries, func(entry tasks.Entry) bool { return taskKey(entry.Path, entry.Task.ID) == page.selectedKey })
	return &page.entries[max(index, 0)]
}

func (a *app) sidebarTaskRow(c *ui.Context, entry tasks.Entry) {
	page, t := a.tasksPage, c.Theme()
	key := taskKey(entry.Path, entry.Task.ID)
	selected := page.selectedTask()
	active := selected != nil && selected.Path == entry.Path && selected.Task.ID == entry.Task.ID
	c.Key("sidebar-task:" + key)
	container := ui.Row(c).FillWidth().Gap(3).Padding(0, 4, 0, 0).Radius(6).AlignItems(ui.Center)
	if active {
		container.Background(a.paletteColor("selected", t.Selection))
	} else if container.Hovered() {
		container.Background(t.SurfaceHover)
	}
	container.Children(func() {
		row := a.sidebarTreeRow(c, "task-select", entry.Task.Name, false, false, a.busy).Height(46).Grow(1).MinWidth(0)
		row.Children(func() {
			a.taskStatusIcon(c, entry)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, entry.Task.Name).SingleLine().MinWidth(0).Ellipsis("…")
					if entry.UnreadRun != "" {
						ui.Box(c).Size(7, 7).Radius(4).Background(t.Accent).Shrink(0).Tooltip(a.t("Unread task result"))
					}
				})
				ui.Text(c, a.taskNextRun(entry)).FontSize(11).TextColor(t.TextMuted).SingleLine().MinWidth(0).Ellipsis("…")
			})
		})
		if row.Clicked() && page.selectedKey != key {
			page.selectedKey = key
			a.loadTaskHistory()
		}
		more := iconButton(c, a.t("Task actions")+" · "+entry.Task.Name, iconMore).Size(28, 28).Disabled(a.busy)
		if more.Clicked() || more.Shortcut(0, ui.KeyDown) {
			if page.menuKey == key {
				page.menuKey = ""
			} else {
				page.menuKey = key
			}
		}
		if page.menuKey == key {
			a.taskSidebarMenu(c, more, entry)
		}
	})
}

func (a *app) taskSidebarMenu(c *ui.Context, anchor ui.Element, entry tasks.Entry) {
	page := a.tasksPage
	open := true
	ui.PopoverBase(c, anchor, &open, func(panel ui.Element) {
		popupSurface(c, panel)
		panel.AttachTo(anchor, ui.AnchorBottomRight, ui.AnchorTopRight).Width(150).Radius(8).Role(ui.RoleMenu).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .2))
		ui.Column(c).FillWidth().FocusGroup(ui.Vertical).Children(func() {
			disabled := a.busy || entry.Err != nil || entry.Last != nil && entry.Last.FinishedAt == nil
			action := func(label string, danger bool, run func()) {
				if menuButton(c, a.t(label), nil, danger).Height(20).FontSize(14).Disabled(disabled).Clicked() {
					open = false
					key := taskKey(entry.Path, entry.Task.ID)
					if page.selectedKey != key {
						page.selectedKey = key
						a.loadTaskHistory()
					}
					run()
				}
			}
			action("Run now", false, func() { a.runTask(entry) })
			action("Schedule…", false, func() { a.taskDraftFor(&entry) })
			pause := "Resume"
			if entry.Task.Enabled {
				pause = "Pause"
			}
			action(pause, false, func() { a.updateTask(entry, false) })
			action("Delete task…", true, func() { page.remove = &entry })
		})
	})
	if !open {
		page.menuKey = ""
	}
}

func (a *app) taskNextRun(entry tasks.Entry) string {
	switch {
	case entry.Err != nil:
		return a.t("Failed")
	case entry.Last != nil && entry.Last.FinishedAt == nil:
		return a.t("Running")
	case !entry.Task.Enabled:
		return a.t("Paused")
	case runtime.GOOS == "darwin" && !a.tasksPage.registered:
		return a.t("Schedule not installed")
	}
	if next := tasks.Slot(entry.Task.Schedule, time.Now(), true); !next.IsZero() {
		return next.Format("2006-01-02 15:04 MST")
	}
	return a.t("Not scheduled")
}

func (a *app) taskPageView(c *ui.Context) {
	page, t := a.tasksPage, c.Theme()
	entry := page.selectedTask()
	ui.Row(c).Height(54).FillWidth().Padding(0, 14).AlignItems(ui.Center).Gap(10).Shrink(0).
		BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
		a.sidebarToggle(c)
		title := a.t("Scheduled tasks")
		if entry != nil {
			title = entry.Task.Name
			a.taskStatusIcon(c, *entry)
		}
		ui.Text(c, title).FontSize(16).FontWeight(650).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
		if page.running {
			if iconButton(c, a.t("Stop"), iconStop).Clicked() && a.cancel != nil {
				a.cancel()
			}
		} else if entry != nil {
			a.taskActions(c, *entry)
		}
		if entry == nil {
			if iconButton(c, a.t("Refresh"), iconRefresh).Disabled(a.busy).Clicked() {
				a.refreshTasks()
			}
			if iconButton(c, a.t("Close"), iconClose).Disabled(a.busy).Clicked() {
				a.tasksPage = nil
			}
		}
		if a.sidebarHidden {
			a.settingsButton(c)
		}
	})
	if a.tasksPage == nil {
		return
	}
	if entry != nil {
		c.Key("task-page:" + taskKey(entry.Path, entry.Task.ID))
	}
	ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(a.readingWidth()+40).AlignSelf(ui.Center).Padding(27, 20, 20).Gap(18).Children(func() {
			if entry != nil {
				ui.Column(c).Key("task-details:" + entry.Task.ID).FillWidth().Gap(24).Children(func() {
					a.taskDetails(c, *entry)
				})
				return
			} else if !a.busy {
				ui.Text(c, a.t("No scheduled tasks")).TextColor(t.TextMuted)
			}
			ui.Row(c).FillWidth().Gap(7).Wrap().Children(func() {
				if a.actionButton(c, a.t("Schedule current conversation"), "").FontSize(13).Disabled(a.busy || a.file == nil || a.file.Document.ReadOnly != "" || a.file.IsProtected()).Clicked() {
					a.taskDraftFor(nil)
				}
				if runtime.GOOS == "darwin" {
					if a.actionButton(c, a.t(a.backgroundScheduleLabel()), "").FontSize(13).Disabled(a.busy).Clicked() {
						a.toggleBackgroundSchedule()
					}
				}
			})
		})
	})
}

func (a *app) backgroundScheduleLabel() string {
	if a.tasksPage != nil && a.tasksPage.registered {
		return "Disable background scheduling"
	}
	return "Enable background scheduling"
}

func (a *app) toggleBackgroundSchedule() {
	if a.tasksPage != nil {
		enable, path := !a.tasksPage.registered, a.configPath
		a.taskOperation(func() error { return tasks.SetRegistration(path, enable) }, nil)
	}
}

var iconCalendarCheck = chromeIcon(`<path d="M8 2v4M16 2v4M3 10h18m-12 6 2 2 4-4"/><rect x="3" y="4" width="18" height="18" rx="2"/>`)

func (a *app) taskStatusIcon(c *ui.Context, entry tasks.Entry) {
	status := "scheduled"
	switch {
	case entry.Err != nil:
		status = "failed"
	case entry.Last != nil && entry.Last.FinishedAt == nil:
		status = entry.Last.Status
	case !entry.Task.Enabled:
		status = "paused"
	case runtime.GOOS == "darwin" && !a.tasksPage.registered:
		status = "uninstalled"
	case entry.Last != nil:
		status = entry.Last.Status
	}
	a.taskRunIcon(c, status)
}

func (a *app) taskRunIcon(c *ui.Context, status string) {
	glyph, ink := iconClock, a.chromeMuted(c)
	switch status {
	case "queued", "running":
		glyph = iconPlay
	case "paused":
		glyph = iconPause
	case "uninstalled":
		glyph = iconWarning
	case "completed":
		glyph = iconCheck
	case "stopped":
		glyph = iconStop
	case "failed":
		glyph, ink = iconWarning, c.Theme().Danger
	}
	ui.Icon(c, glyph).Size(17, 17).Shrink(0).TextColor(ink).Tooltip(a.t(status))
}

func (a *app) taskActions(c *ui.Context, entry tasks.Entry) {
	task := entry.Task
	running := entry.Last != nil && entry.Last.FinishedAt == nil
	disabled := a.busy || entry.Err != nil || running
	if iconButton(c, a.t("Edit schedule"), iconEdit).Disabled(disabled).Clicked() {
		a.taskDraftFor(&entry)
	}
	if running {
		if iconButton(c, a.t("Stop task run"), iconStop).Disabled(a.busy).Clicked() {
			store, runID := a.store, entry.Last.ID
			a.taskOperation(func() error { return tasks.Stop(store, task.ID, runID) }, nil)
		}
	} else if iconButton(c, a.t("Run now"), iconPlay).Disabled(disabled).Clicked() {
		a.runTask(entry)
	}
	action, glyph := "Resume schedule", iconCalendarCheck
	if task.Enabled {
		action, glyph = "Pause schedule", iconPause
	}
	if iconButton(c, a.t(action), glyph).Disabled(disabled).Clicked() {
		a.updateTask(entry, false)
	}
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
			if a.dialogActionButton(c, a.t("Cancel"), "").Disabled(a.busy).Clicked() {
				cancel()
			}
			if a.dialogActionButton(c, a.t("Remove schedule"), "danger").Disabled(a.busy).Clicked() {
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
	a.dialog(c, a.t(title), 620, 680, a.busy, cancel, func() {
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			dialogBody(c, func() {
				if page.draft.errorText != "" {
					ui.Text(c, a.t(page.draft.errorText)).TextColor(c.Theme().Danger)
				}
				a.taskForm(c, page.draft)
			})
		})
		dialogFooter(c, func() {
			if a.dialogActionButton(c, a.t("Cancel"), "").Disabled(a.busy).Clicked() {
				cancel()
			}
			label := "Save schedule"
			if a.busy {
				label = "Saving…"
			}
			if a.dialogActionButton(c, a.t(label), "primary").Disabled(a.busy).Clicked() {
				a.saveTaskDraft()
			}
		})
	})
}

func (a *app) taskForm(c *ui.Context, draft *taskDraft) {
	task, disabled := &draft.task, a.busy
	field(c, a.t("Task name"), &task.Name, disabled, false)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		formLabel(c, a.t("Task instruction"))
		c.Key("task-instruction")
		textAreaControl(c, a.t("Task instruction"), &task.Prompt, 110).Disabled(disabled)
	})
	previousMode := task.ResultMode
	choice(c, a.t("Result mode"), &task.ResultMode, []string{"report", "monitor"}, disabled, func(value string) string {
		return a.t(map[string]string{"report": "Report — save every result", "monitor": "Monitoring — save significant changes only"}[value])
	})
	if task.ResultMode == "monitor" {
		if previousMode != task.ResultMode {
			task.IncludeLastResult = new(true)
		}
		ui.Text(c, a.t("The first run establishes a baseline. Later runs compare findings with the last successful report; unchanged runs are recorded in history without adding messages.")).FontSize(12).TextColor(c.Theme().TextMuted)
	}
	a.taskRunContext(c, draft, disabled)
	ui.Row(c).FillWidth().Gap(12).Children(func() {
		choice(c, a.t("Frequency"), &task.Schedule.Frequency, []string{"daily", "weekly", "interval"}, disabled, func(value string) string {
			return a.t(map[string]string{"daily": "Daily", "weekly": "Weekly", "interval": "Every N minutes"}[value])
		})
		if task.Schedule.Frequency == "interval" {
			field(c, a.t("Interval (minutes)"), &draft.interval, disabled, false)
		} else {
			field(c, a.t("Time (HH:MM)"), &task.Schedule.Time, disabled, false)
		}
	})
	if task.Schedule.Frequency == "weekly" {
		ui.Row(c).FillWidth().Gap(8).Wrap().Padding(8).Radius(6).Border(1, c.Theme().Border).Children(func() {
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
	ui.Checkbox(c, &task.Enabled, a.t("Enable schedule")).Disabled(disabled)
	ui.Column(c).FillWidth().Padding(12).Gap(10).Radius(8).Border(1, c.Theme().Border).Children(func() {
		ui.Text(c, a.t("Execution")).FontWeight(650)
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			a.taskProvider(c, task, disabled)
			field(c, a.t("Model ID"), &task.Model, disabled, false)
		})
		for _, p := range a.preferences.Providers {
			if p.ID != task.ProviderID {
				continue
			}
			cfg := connection(p)
			cfg.Model = task.Model
			if slices.Contains(p.Models, task.Model) || task.Model == settings.Value(p.DefaultModel) {
				a.inspectModel(cfg, false, false)
			}
			cfg = a.discoveredThinking(cfg)
			modes := provider.ThinkingChoices(cfg)
			if len(modes) > 1 {
				mode := provider.ThinkingMode(cfg, settings.Value(task.ThinkingMode))
				formLabel(c, a.t("Task thinking mode"))
				c.Key("task-thinking")
				if namedSelect(c, a.t("Task thinking mode"), &mode, modes, disabled, a.thinkingLabel).FillWidth().Changed() {
					task.ThinkingMode = settings.Ptr(mode)
				}
			}
			break
		}
		ui.Row(c).Gap(12).Wrap().Children(func() {
			ui.Checkbox(c, &task.FilesEnabled, a.t("Workspace tools")).Disabled(disabled)
			ui.Checkbox(c, &task.WebEnabled, a.t("Web tools")).Disabled(disabled)
		})
		field(c, a.t("Installed skill IDs"), &draft.skills, disabled, false)
	})
}

func (a *app) taskProvider(c *ui.Context, task *conversation.Task, disabled bool) {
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
	ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
		label := a.t("Provider connection")
		formLabel(c, label)
		c.Key("task-provider")
		if formSelect(c, label, &selected, labels, disabled).FillWidth().Changed() {
			if i := slices.Index(labels, selected); i != -1 {
				task.ProviderID = ids[i]
				for _, p := range a.preferences.Providers {
					if p.ID == task.ProviderID {
						task.Model = settings.Value(p.DefaultModel)
					}
				}
			}
		}
	})
}
