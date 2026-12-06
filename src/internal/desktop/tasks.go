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
	"chatmark/internal/localtools"
	"chatmark/internal/settings"
	"chatmark/internal/tasks"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type taskPage struct {
	selectedKey  string
	menuKey      string
	entries      []tasks.Entry
	registration tasks.SchedulerState
	draft        *taskDraft
	remove       *tasks.Entry
	running      bool
	history      *taskHistory
	live         *taskLiveView
	seenAttempt  string
	loading      bool
	loadRevision uint64
}

type manualTaskRun struct {
	page   *taskPage
	id     string
	cancel context.CancelFunc
}
type taskDraft struct {
	file          workspace.File
	task          conversation.Task
	interval      string
	errorText     string
	skills        []localtools.CatalogItem
	skillsLoading bool
	skillsError   error
	referenceText string
	references    referencePickerState
}

func (a *app) openTasks() {
	if a.store == nil || a.pageNavigationBlocked() {
		return
	}
	if a.taskRun != nil {
		a.tasksPage = a.taskRun.page
		return
	}
	if a.tasksPage == nil {
		a.tasksPage = &taskPage{}
	}
	a.refreshTasks()
}

func (a *app) refreshTasks() {
	page, store, config := a.tasksPage, a.store, a.configPath
	if page == nil || store == nil || a.busy() || page.loading {
		return
	}
	page.loading = true
	page.loadRevision++
	revision := page.loadRevision
	go func() {
		entries, err := tasks.Catalog(store)
		chats, listErr := store.ListAll()
		registration := tasks.RegistrationState(config)
		a.update(func() {
			if a.tasksPage != page || a.store != store || page.loadRevision != revision {
				return
			}
			page.loading = false
			if !a.busy() && (listErr == nil || len(chats) > 0) {
				a.setEntries(chats)
			}
			if err == nil {
				sortTaskEntries(entries, a.state.TaskSort)
				page.entries, page.registration = entries, registration
				page.rememberSelectedTask()
				a.loadTaskHistory()
			}
			if !a.busy() {
				a.result("Loading scheduled tasks", "Scheduled tasks", err)
			}
		})
	}()
}

func (a *app) taskOperation(work func() error, done func()) {
	a.performTaskOperation(work, done, nil, nil)
}

func (a *app) scheduleOperation(work func() error, done func()) {
	a.performTaskOperation(work, done, a.syncTaskRegistration, nil)
}

func (a *app) performTaskOperation(work func() error, done func(), syncRegistration func(string, string) error, run *manualTaskRun) {
	if a.tasksPage == nil || a.busy() {
		return
	}
	page, store, config := a.tasksPage, a.store, a.configPath
	activeFile, draft := a.file, a.tasksPage.draft
	page.loading = false
	page.loadRevision++
	active, activeID := "", ""
	if a.file != nil {
		active, activeID = a.file.Path, a.file.Document.Meta.ID
	}
	if run == nil {
		a.ioBusy = true
	} else {
		a.taskRun, page.running = run, true
	}
	go func() {
		failure := work()
		var registrationErr error
		if failure == nil && syncRegistration != nil {
			registrationErr = syncRegistration(config, store.Root)
		}
		entries, err := tasks.Catalog(store)
		chats, listErr := store.ListAll()
		registration := tasks.RegistrationState(config)
		var refreshed *workspace.File
		if active != "" {
			if file, err := store.Read(active); err == nil && file.Document.Meta.ID == activeID && !file.IsProtected() {
				refreshed = &file
			}
		}
		a.update(func() {
			if run == nil {
				a.ioBusy = false
			} else {
				a.taskRun, page.running = nil, false
			}
			sortTaskEntries(entries, a.state.TaskSort)
			page.entries, page.registration = entries, registration
			page.rememberSelectedTask()
			if !a.ioBusy && !a.generating() && (listErr == nil || len(chats) > 0) {
				a.setEntries(chats)
			}
			if refreshed != nil && a.store == store && a.file == activeFile && !a.ioBusy && !a.generating() {
				a.file = refreshed
			}
			if failure == nil && done != nil {
				done()
			}
			if run != nil && a.tasksPage != page {
				return
			}
			switch {
			case failure != nil:
				a.reportError("Updating scheduled task", failure)
				if draft != nil && page.draft == draft {
					draft.errorText = a.describeProblem(failure).title
				}
			case err != nil:
				a.reportProblem(err.Error())
			case registrationErr != nil:
				msg := strings.ReplaceAll(a.t("Schedule saved. Background scheduling: {value0}"), "{value0}", a.t(registrationErr.Error()))
				a.reportProblem(msg)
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
		if a.file == nil || a.file.IsProtected() || a.file.Document.ReadOnly {
			return
		}
		task := conversation.Task{Name: a.file.Document.Meta.Title, ProviderID: a.config.ID, Model: a.config.Model,
			Enabled: true, ResultMode: "report", ThinkingMode: settings.Ptr(a.file.Document.Meta.ThinkingMode), SkillIDs: slices.Clone(a.file.Document.Context.Skills), Schedule: conversation.Schedule{Frequency: "daily", Time: "09:00"}}
		if _, configured := a.taskModel(modelChoice{task.ProviderID, task.Model}); !configured {
			task.ProviderID = settings.Value(a.preferences.DefaultProvider)
			task.Model = settings.Value(a.preferences.DefaultModel)
		}
		a.editTaskDraft(&taskDraft{file: *a.file, task: task, interval: "60"})
		return
	}
	page, store := a.tasksPage, a.store
	if page == nil || store == nil || page.loading || a.busy() {
		return
	}
	path, id := entry.Path, entry.Task.ID
	page.loading = true
	page.loadRevision++
	revision := page.loadRevision
	run(a, func() bool { return a.store == store && a.tasksPage == page && page.loadRevision == revision }, func() (workspace.File, error) {
		return store.Read(path)
	}, func(file workspace.File, err error) {
		page.loading = false
		if err != nil {
			a.reportError("Opening scheduled task", err)
			return
		}
		for _, current := range tasks.ForDocument(file.Document) {
			if current.Task.ID != id {
				continue
			}
			if current.Task.ResultMode == "" {
				current.Task.ResultMode = "report"
			}
			draft := &taskDraft{file: file, task: current.Task, interval: "60"}
			if value := current.Task.Schedule.IntervalMinutes; value != nil {
				draft.interval = strconv.Itoa(*value)
			}
			a.editTaskDraft(draft)
			return
		}
		a.reportProblem("Task not found")
	})
}

func (a *app) saveTaskDraft() {
	draft, store, page := a.tasksPage.draft, a.store, a.tasksPage
	task := draft.task
	if issue := a.taskFormIssue(draft); issue != "" {
		draft.errorText = issue
		return
	}
	task.Schedule, _ = draft.schedule()
	if task.ID == "" {
		task.ID, task.CreatedAt = conversation.ID(), conversation.Now()
	}
	a.scheduleOperation(func() error {
		_, err := tasks.Save(store, draft.file, task)
		return err
	}, func() {
		page.draft = nil
		page.selectedKey = taskKey(draft.file.Path, task.ID)
	})
}

func (a *app) updateTask(entry tasks.Entry, remove bool) {
	store, page := a.store, a.tasksPage
	a.scheduleOperation(func() error {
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
	if a.tasksPage == nil || a.busy() {
		return
	}
	store, path := a.store, a.configPath
	ctx, cancel := context.WithCancel(context.Background())
	run := &manualTaskRun{page: a.tasksPage, id: entry.Task.ID, cancel: cancel}
	a.status = "Running scheduled task…"
	a.performTaskOperation(func() error {
		defer cancel()
		prefs, err := settings.Load(path)
		if err != nil {
			return err
		}
		result, err := tasks.Run(ctx, store, prefs, path, entry.Task.ID, time.Time{})
		if err != nil {
			return err
		}
		if result.Error != nil {
			return fmt.Errorf("%s", *result.Error)
		}
		return nil
	}, nil, nil, run)
}

func taskKey(path, id string) string { return path + ":" + id }

func (page *taskPage) selectedTask() *tasks.Entry {
	if page == nil || len(page.entries) == 0 {
		return nil
	}
	index := slices.IndexFunc(page.entries, func(entry tasks.Entry) bool { return taskKey(entry.Path, entry.Task.ID) == page.selectedKey })
	return &page.entries[max(index, 0)]
}

func (page *taskPage) rememberSelectedTask() {
	if selected := page.selectedTask(); selected != nil {
		page.selectedKey = taskKey(selected.Path, selected.Task.ID)
	}
}

func sortTaskEntries(entries []tasks.Entry, mode string) {
	slices.SortFunc(entries, func(a, b tasks.Entry) int {
		var order int
		if mode == "Title" {
			order = strings.Compare(strings.ToLower(a.Task.Name), strings.ToLower(b.Task.Name))
		} else {
			order = taskSortDate(b, mode).Compare(taskSortDate(a, mode))
		}
		if order != 0 {
			return order
		}
		if order := strings.Compare(a.Task.ID, b.Task.ID); order != 0 {
			return order
		}
		return strings.Compare(a.Path, b.Path)
	})
}

func taskSortDate(entry tasks.Entry, mode string) time.Time {
	date, _ := time.Parse(time.RFC3339Nano, entry.Task.CreatedAt)
	if mode == "Created" {
		return date
	}
	if updated, _ := time.Parse(time.RFC3339Nano, entry.Task.UpdatedAt); updated.After(date) {
		date = updated
	}
	if entry.Last != nil {
		if started, _ := time.Parse(time.RFC3339Nano, entry.Last.StartedAt); started.After(date) {
			date = started
		}
	}
	return date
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
		row := a.sidebarTreeRow(c, "task-select", entry.Task.Name, false, false, a.busy()).Height(46).Grow(1).MinWidth(0)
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
		more := iconButton(c, a.t("Task actions")+" · "+entry.Task.Name, iconMore).Size(28, 28).Disabled(a.busy())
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
		panel.AttachTo(anchor, ui.AnchorBottomRight, ui.AnchorTopRight).Width(190).
			Role(ui.RoleMenu).Label(a.t("Task actions"))
		ui.Column(c).FillWidth().FocusGroup(ui.Vertical).Children(func() {
			disabled := a.busy() || entry.Err != nil || entry.Last != nil && entry.Last.FinishedAt == nil
			action := func(label string, icon *ui.SVG, danger bool, run func()) {
				if menuButton(c, a.t(label), icon, danger).FontSize(14).Disabled(disabled).Clicked() {
					open = false
					key := taskKey(entry.Path, entry.Task.ID)
					if page.selectedKey != key {
						page.selectedKey = key
						a.loadTaskHistory()
					}
					run()
				}
			}
			action("Run now", iconPlay, false, func() { a.runTask(entry) })
			action("Schedule…", iconEdit, false, func() { a.taskDraftFor(&entry) })
			pause, icon := "Resume", iconCalendarCheck
			if entry.Task.Enabled {
				pause, icon = "Pause", iconPause
			}
			action(pause, icon, false, func() { a.updateTask(entry, false) })
			menuDivider(c)
			action("Delete task…", iconTrash, true, func() { page.remove = &entry })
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
	case entry.Last != nil && entry.Last.FinishedAt == nil && entry.Last.Status == "queued":
		return a.t("Queued")
	case entry.Last != nil && entry.Last.FinishedAt == nil:
		return a.t("Running")
	case !entry.Task.Enabled:
		return a.t("Paused")
	}
	if runtime.GOOS == "darwin" {
		switch a.tasksPage.registration {
		case tasks.SchedulerChecking:
			return a.t("Checking background scheduler…")
		case tasks.SchedulerMissing:
			return a.t("Schedule not installed")
		case tasks.SchedulerApproval:
			return a.t("Allow background scheduling in Login Items")
		case tasks.SchedulerLaunchFailed:
			return a.t("Background scheduler failed to launch")
		}
	}
	if next := tasks.Slot(entry.Task.Schedule, time.Now(), true); !next.IsZero() {
		return next.Format("2006-01-02 15:04 MST")
	}
	return a.t("Not scheduled")
}

func (a *app) taskPageView(c *ui.Context) {
	page, t := a.tasksPage, c.Theme()
	entry := page.selectedTask()
	a.workspaceToolbar(c).Gap(5).
		BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
		a.sidebarToggle(c)
		title := a.t("Scheduled tasks")
		if entry != nil {
			title = entry.Task.Name
			a.taskStatusIcon(c, *entry)
		}
		a.workspaceTitleArea(c).Children(func() {
			ui.Text(c, title).FontSize(14).FontWeight(650).SingleLine().Ellipsis("…").MinWidth(0)
		})
		if page.running {
			if iconButton(c, a.t("Stop"), iconStop).Clicked() && a.taskRun != nil {
				a.taskRun.cancel()
			}
		} else if entry != nil {
			a.taskActions(c, *entry)
		}
		if entry == nil && !page.loading {
			if iconButton(c, a.t("Refresh"), iconRefresh).Disabled(a.busy()).Clicked() {
				a.refreshTasks()
			}
			if iconButton(c, a.t("Close"), iconClose).Disabled(a.busy()).Clicked() {
				a.tasksPage = nil
			}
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
			}
			if page.loading {
				ui.Text(c, a.t("Loading…")).TextColor(t.TextMuted)
				return
			}
			if !a.busy() {
				ui.Text(c, a.t("No scheduled tasks")).TextColor(t.TextMuted)
			}
			ui.Row(c).FillWidth().Gap(7).Wrap().Children(func() {
				if a.actionButton(c, a.t("Schedule current conversation"), "").FontSize(13).Disabled(a.busy() || a.file == nil || a.file.Document.ReadOnly || a.file.IsProtected()).Clicked() {
					a.taskDraftFor(nil)
				}
				if runtime.GOOS == "darwin" {
					if a.actionButton(c, a.t(a.backgroundScheduleLabel()), "").FontSize(13).Disabled(a.busy()).Clicked() {
						a.toggleBackgroundSchedule()
					}
				}
			})
		})
	})
}

func (a *app) backgroundScheduleLabel() string {
	if a.tasksPage == nil {
		return "Enable background scheduling"
	}
	switch a.tasksPage.registration {
	case tasks.SchedulerReady:
		return "Disable background scheduling"
	case tasks.SchedulerLaunchFailed:
		return "Repair background scheduler"
	default:
		return "Enable background scheduling"
	}
}

func (a *app) toggleBackgroundSchedule() {
	if a.tasksPage != nil {
		enable, path := a.tasksPage.registration != tasks.SchedulerReady, a.configPath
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
	case runtime.GOOS == "darwin" && a.tasksPage.registration != tasks.SchedulerReady && a.tasksPage.registration != tasks.SchedulerChecking:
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
	disabled := a.busy() || entry.Err != nil || running
	if iconButton(c, a.t("Edit schedule"), iconEdit).Disabled(disabled).Clicked() {
		a.taskDraftFor(&entry)
	}
	if running {
		if iconButton(c, a.t("Stop task run"), iconStop).Disabled(a.busy()).Clicked() {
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
	a.dialog(c, a.t("Remove schedule"), 460, 0, a.busy(), cancel, func() {
		dialogBody(c, func() {
			ui.Text(c, entry.Task.Name).FontWeight(650)
			ui.Text(c, a.t("Remove this schedule? Conversation history is kept."))
		})
		a.destructiveDialogFooter(c, a.t("Remove schedule"), a.busy(), a.busy(), cancel, func() {
			a.updateTask(entry, true)
		})
	})
}

func (a *app) taskDialog(c *ui.Context) {
	page := a.tasksPage
	draft := page.draft
	cancel := func() { page.draft = nil }
	_, height := c.Size()
	a.dialog(c, a.t("Schedule task"), 620, height*.65+110, a.busy(), cancel, func() {
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().PaddingEnd(scrollbarGutter(c)).Children(func() {
			ui.Column(c).FillWidth().Padding(20, max(0, 20-scrollbarGutter(c)), 20, 20).Gap(16).Children(func() {
				a.taskForm(c, draft)
				if draft.errorText != "" {
					ui.Text(c, a.t(draft.errorText)).FillWidth().TextColor(c.Theme().Danger)
				}
			})
		})
		dialogFooter(c, func() {
			if a.dialogActionButton(c, a.t("Cancel"), "").Disabled(a.busy()).Clicked() {
				cancel()
			}
			if a.dialogActionButton(c, a.t("Save schedule"), "primary").Disabled(a.busy() || a.taskFormIssue(draft) != "").Clicked() {
				a.saveTaskDraft()
			}
		})
	})
}

func (draft *taskDraft) schedule() (conversation.Schedule, error) {
	schedule := draft.task.Schedule
	schedule.IntervalMinutes = nil
	if schedule.Frequency == "interval" {
		value, err := strconv.Atoi(strings.TrimSpace(draft.interval))
		if err != nil {
			return schedule, fmt.Errorf("Choose a whole-minute interval from 1 to 525600")
		}
		schedule.IntervalMinutes, schedule.Days = &value, nil
	}
	return schedule, tasks.ValidateSchedule(schedule)
}

func (a *app) taskFormIssue(draft *taskDraft) string {
	if strings.TrimSpace(draft.task.Name) == "" || strings.TrimSpace(draft.task.Prompt) == "" {
		return "Task name, instruction, provider and model are required"
	}
	if _, err := draft.schedule(); err != nil {
		return err.Error()
	}
	return a.taskExecutionIssue(draft)
}

func (a *app) taskForm(c *ui.Context, draft *taskDraft) {
	task, disabled := &draft.task, a.busy()
	taskInput(c, a.t("Name"), &task.Name, disabled)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		taskFieldLabel(c, a.t("Prompt"))
		c.Key("task-instruction")
		textAreaControl(c, a.t("Prompt"), &task.Prompt, 110).Disabled(disabled)
	})
	previousMode := task.ResultMode
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		taskFieldLabel(c, a.t("Result mode"))
		namedSelect(c, a.t("Task result mode"), &task.ResultMode, []string{"report", "monitor"}, disabled, func(value string) string {
			return a.t(map[string]string{"report": "Report — save every result", "monitor": "Monitoring — save significant changes only"}[value])
		}).FillWidth().Height(36).Radius(8)
	})
	if task.ResultMode == "monitor" {
		if previousMode != task.ResultMode {
			task.IncludeLastResult = new(true)
		}
		ui.Text(c, a.t("The first run establishes a baseline. Later runs compare findings with the last successful report; unchanged runs are recorded in history without adding messages.")).FontSize(12).TextColor(c.Theme().TextMuted)
	}
	a.taskRunContext(c, draft, disabled)
	ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(6).Children(func() {
			label := a.t("Repeat")
			taskFieldLabel(c, label)
			namedSelect(c, label, &task.Schedule.Frequency, []string{"daily", "weekly", "interval"}, disabled, func(value string) string {
				return a.t(map[string]string{"daily": "Daily", "weekly": "Weekly", "interval": "Every N minutes"}[value])
			}).FillWidth().Height(36).Radius(8)
		})
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
			if task.Schedule.Frequency == "interval" {
				taskInput(c, a.t("Interval (minutes)"), &draft.interval, disabled)
			} else {
				taskInput(c, a.t("Local time"), &task.Schedule.Time, disabled).Placeholder("HH:MM")
			}
		})
	})
	if task.Schedule.Frequency == "interval" {
		a.taskFormNote(c, "Minimum interval: 1 minute. Frequent runs can incur provider and search API charges.")
	}
	if task.Schedule.Frequency == "weekly" {
		a.taskFieldset(c, "Days", func() {
			ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
				for day, label := range []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"} {
					set := slices.Contains(task.Schedule.Days, day)
					if ui.Checkbox(c, &set, a.t(label)).Disabled(disabled).Changed() {
						if set {
							task.Schedule.Days = append(slices.Clone(task.Schedule.Days), day)
							slices.Sort(task.Schedule.Days)
						} else {
							task.Schedule.Days = slices.DeleteFunc(slices.Clone(task.Schedule.Days), func(n int) bool { return n == day })
						}
					}
				}
			})
		})
	}
	ui.Checkbox(c, &task.Enabled, a.t("Enable schedule")).Disabled(disabled)
	a.taskExecution(c, draft, disabled)
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		providerName, modelName := task.ProviderID, task.Model
		for _, p := range a.preferences.Providers {
			if p.ID == task.ProviderID {
				providerName, modelName = p.Name, a.catalogModelName(p, task.Model)
				break
			}
		}
		if providerName != "" && modelName != "" {
			ui.Text(c, providerName+" · "+modelName).FontSize(12).Bold().TextColor(c.Theme().TextMuted)
		}
		a.taskFormNote(c, "Settings belong to this task; changing the destination’s model does not change future runs.")
		if runtime.GOOS == "darwin" {
			a.taskFormNote(c, "Runs in the background, even with Chatmark closed.")
		}
		a.taskFormNote(c, "External providers receive the selected task context.")
	})
}

func taskFieldLabel(c *ui.Context, label string) {
	ui.Text(c, label).FontSize(14)
}

func taskInput(c *ui.Context, label string, value *string, disabled bool) ui.Element {
	var input ui.Element
	ui.Column(c).MinWidth(0).FillWidth().Gap(6).Children(func() {
		taskFieldLabel(c, label)
		c.Key(label)
		input = textControl(c, label, value).FillWidth().Height(36).Radius(8).FontSize(14).Disabled(disabled)
	})
	return input
}

func (a *app) taskFieldset(c *ui.Context, label string, contents func()) {
	theme := c.Theme()
	ui.Column(c).FillWidth().MinWidth(0).Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Margin(8, 0, 0).Padding(24, 12, 12).Gap(12).
			Radius(8).Border(1, theme.Border).Children(contents)
		ui.Row(c).Absolute().Top(0).Left(12).Padding(0, 4).Background(theme.Background).Children(func() {
			taskFieldLabel(c, a.t(label))
		})
	})
}

func (a *app) taskFormNote(c *ui.Context, label string) {
	ui.Text(c, a.t(label)).FillWidth().FontSize(12).TextColor(c.Theme().TextMuted)
}
