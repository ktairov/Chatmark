package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"chatmark/internal/tasks"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func clickScheduleField(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	bounds, ok := tt.Find(label)
	if !ok {
		t.Fatalf("Schedule field %q is not visible", label)
	}
	tt.ClickAt(bounds.X+12, bounds.Y+bounds.H+20)
}

func TestTaskPageCreatesRunsAndPausesSchedule(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Scheduled report\"},\"finish_reason\":\"stop\"}]}\n\ndata: {\"usage\":{\"cost\":0}}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.configPath = filepath.Join(t.TempDir(), "settings.json")
	prefs := settings.Defaults()
	prefs.Providers = []settings.Provider{{ID: "test", Name: "Test provider", Kind: "openrouter", BaseURL: server.URL, Models: []string{"test-model"}}}
	var err error
	a.preferences, err = settings.Save(a.configPath, prefs)
	if err != nil {
		t.Fatal(err)
	}
	a.config.ID = "test"
	var registrations []bool
	store, config := a.store, a.configPath
	a.syncTaskRegistration = func(path, root string) error {
		if path != config || root != store.Root {
			return fmt.Errorf("Unexpected scheduler location: %q %q", path, root)
		}
		entries, err := tasks.Catalog(store)
		if err == nil && len(entries) == 1 {
			registrations = append(registrations, entries[0].Task.Enabled)
		}
		return err
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	settle := func() {
		t.Helper()
		pump(t, tt, queue, func() bool { return !a.busy() })
	}
	click("Scheduled tasks")
	pump(t, tt, queue, func() bool { return !a.tasksPage.loading })
	click("Schedule current conversation")
	clickScheduleField(t, tt, "Prompt")
	tt.Type("Give a report")
	tt.Scroll(700, 470, 0, 200)
	clickScheduleField(t, tt, "Repeat")
	click("Every N minutes")
	if !tt.HasText("Interval (minutes)") {
		t.Fatal("The interval field did not replace the calendar time")
	}
	pump(t, tt, queue, func() bool { return a.taskExecutionIssue(a.tasksPage.draft) == "" })
	save, found := tt.Find("Save schedule")
	click("Save schedule")
	if pending, ok := tt.Find("Save schedule"); !found || !a.busy() || !ok || pending != save {
		t.Fatal("The schedule confirmation changed while saving")
	}
	settle()
	if a.tasksPage.draft != nil || len(a.tasksPage.entries) != 1 {
		t.Fatalf("Task was not saved: %s", a.status)
	}
	click("Hide sidebar")
	if _, ok := tt.Find("Settings"); ok {
		t.Fatal("The task toolbar showed Settings with the sidebar hidden")
	}
	if _, ok := tt.Find("Edit schedule"); !ok {
		t.Fatal("The task toolbar lost its schedule actions with the sidebar hidden")
	}
	click("Show sidebar")
	if _, ok := tt.Find("Settings"); !ok {
		t.Fatal("Settings is missing from the sidebar")
	}
	schedule := a.tasksPage.selectedTask().Task.Schedule
	if schedule.Frequency != "interval" || schedule.IntervalMinutes == nil || *schedule.IntervalMinutes != 60 {
		t.Fatalf("Unexpected interval schedule: %+v", schedule)
	}
	click("Edit schedule")
	pump(t, tt, queue, func() bool { return a.tasksPage.draft != nil })
	tt.Scroll(700, 470, 0, 200)
	clickScheduleField(t, tt, "Interval (minutes)")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("90")
	// A scheduler worker can update the same conversation while the editor is open.
	worker, err := workspace.Open(a.store.Root)
	if err != nil {
		t.Fatal(err)
	}
	current, err := worker.Read(a.tasksPage.selectedTask().Path)
	if err != nil {
		t.Fatal(err)
	}
	externalMessage := conversation.NewMessage("assistant", "A report saved while editing")
	externalRun := conversation.TaskRun{ID: conversation.ID(), TaskID: a.tasksPage.selectedTask().Task.ID,
		StartedAt: conversation.Now(), FinishedAt: conversation.String(conversation.Now()), Status: "completed"}
	externalMessage.TaskID, externalMessage.RunID = externalRun.TaskID, externalRun.ID
	if _, err := worker.Mutate(current, func(d conversation.Document) (conversation.Document, error) {
		d, err := d.Append(externalMessage)
		if err != nil {
			return d, err
		}
		return d.WithTaskRun(externalRun)
	}); err != nil {
		t.Fatal(err)
	}
	if err := tasks.MarkRead(worker, current.Path, externalRun.TaskID, externalRun.ID); err != nil {
		t.Fatal(err)
	}
	click("Save schedule")
	settle()
	if interval := a.tasksPage.selectedTask().Task.Schedule.IntervalMinutes; interval == nil || *interval != 90 || a.tasksPage.draft != nil {
		t.Fatalf("Editing did not persist the new interval: %+v, %s", interval, a.status)
	}
	if len(a.file.Document.Messages) != 1 || a.file.Document.Messages[0].ID != externalMessage.ID ||
		len(a.file.Document.TaskRuns) != 1 || a.file.Document.TaskRuns[0].ID != externalRun.ID ||
		settings.Value(a.tasksPage.selectedTask().Task.SeenRunID) != externalRun.ID {
		t.Fatal("Saving the schedule discarded a report or its read marker")
	}
	click("Task actions · " + a.tasksPage.selectedTask().Task.Name)
	if !tt.HasText("Delete task…") {
		t.Fatal("Task actions menu did not open")
	}
	click("Run now")
	settle()
	entry := a.tasksPage.entries[0]
	if entry.Last == nil || entry.Last.Status != "completed" || len(a.file.Document.Messages) != 3 || a.file.Document.Messages[2].Content != "Scheduled report" {
		t.Fatalf("Unexpected report: %+v, %s", entry.Last, a.status)
	}
	pump(t, tt, queue, func() bool { return a.tasksPage.history != nil && !a.tasksPage.history.loading })
	history := a.tasksPage.history
	if !tt.HasText("Run history") || !tt.HasText("Result") || history.results[entry.Last.ID].Content != "Scheduled report" {
		t.Fatal("The selected task did not show its saved result")
	}
	if cost := history.results[entry.Last.ID].Cost; cost == nil || *cost != 0 || !tt.HasText("$0.000") {
		t.Fatal("The scheduled task did not display its recorded zero charge")
	}
	settle()
	if seen := a.tasksPage.entries[0].Task.SeenRunID; seen == nil || *seen != entry.Last.ID {
		t.Fatal("Opening the result did not persist its read status")
	}
	click("Pause schedule")
	settle()
	if a.tasksPage.entries[0].Task.Enabled {
		t.Fatal("Task was not paused")
	}
	if !slices.Equal(registrations, []bool{true, true, false}) {
		t.Fatalf("Creating, editing and pausing did not synchronize the saved schedules: %v", registrations)
	}
	pump(t, tt, queue, func() bool { return a.tasksPage.history != nil && !a.tasksPage.history.loading })
	click("Open conversation")
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.tasksPage != nil || a.file.Document.Meta.ID != entry.Task.ConversationID {
		t.Fatal("Task destination did not open the source conversation")
	}
}

func TestScheduledTaskContextIsEditableAndUsed(t *testing.T) {
	requests := make(chan []provider.Message, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []provider.Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		requests <- payload.Messages
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Previous scheduled report\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.preferences.Providers = []settings.Provider{{ID: "test", Name: "Test provider", Kind: "openai", BaseURL: server.URL, Models: []string{"test-model"}}}
	a.config.ID = "test"
	original := conversation.NewMessage("user", "Original discussion")
	destination, err := a.store.Append(*a.file, original)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &destination
	source, err := a.store.Create("Reference source")
	if err != nil {
		t.Fatal(err)
	}
	selected := conversation.NewMessage("user", "Selected source text")
	if _, err := a.store.Append(source, selected, conversation.NewMessage("assistant", "Unselected source text")); err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	settle := func() {
		t.Helper()
		pump(t, tt, queue, func() bool { return !a.busy() })
	}
	const originalLabel = "Include original discussion (up to 32,000 characters)"
	const lastLabel = "Include the last successful result (up to 6,000 characters)"
	const referenceLabel = "Add a conversation or message"
	click("Scheduled tasks")
	pump(t, tt, queue, func() bool { return !a.tasksPage.loading })
	click("Schedule current conversation")
	clickScheduleField(t, tt, "Prompt")
	tt.Type("Check the source")
	click(originalLabel)
	click(lastLabel)
	clickScheduleField(t, tt, referenceLabel)
	tt.Type("@Reference")
	click("Reference source")
	clickScheduleField(t, tt, referenceLabel)
	tt.Type("@Reference")
	click("Show messages in Reference source")
	pump(t, tt, queue, func() bool { return !a.tasksPage.draft.references.loading })
	click("user: Selected source text")
	tt.Scroll(700, 470, 0, 90)
	click("Remove Reference source")
	pump(t, tt, queue, func() bool { return a.taskExecutionIssue(a.tasksPage.draft) == "" })
	click("Save schedule")
	settle()
	entry := a.tasksPage.selectedTask()
	if entry == nil || entry.Task.SourceMessageIDs == nil || len(*entry.Task.SourceMessageIDs) != 0 ||
		entry.Task.IncludeLastResult == nil || *entry.Task.IncludeLastResult || len(entry.Task.ContextReferences) != 1 {
		t.Fatalf("Unexpected saved task context: %+v", entry)
	}
	var target workspace.Attachment
	if err := entry.Task.ContextReferences[0].Decode(&target); err != nil || target.Kind != "message" || target.Path != source.Document.Meta.ID+"/"+selected.ID {
		t.Fatalf("Unexpected saved reference: %+v, %v", target, err)
	}
	run := func() []provider.Message {
		t.Helper()
		result, err := tasks.Run(context.Background(), a.store, a.preferences, a.configPath, entry.Task.ID, time.Time{})
		if err != nil || result.Status != "completed" {
			t.Fatalf("Task run: %+v, %v", result, err)
		}
		select {
		case messages := <-requests:
			return messages
		default:
			t.Fatal("Task did not reach the provider")
			return nil
		}
	}
	hasText := func(messages []provider.Message, text string) bool {
		return slices.ContainsFunc(messages, func(message provider.Message) bool { return strings.Contains(message.Content, text) })
	}
	messages := run()
	if !hasText(messages, selected.Content) || hasText(messages, original.Content) || hasText(messages, "Unselected source text") {
		t.Fatalf("Unexpected first run context: %+v", messages)
	}
	click("Edit schedule")
	pump(t, tt, queue, func() bool { return a.tasksPage.draft != nil })
	click(originalLabel)
	click(lastLabel)
	tt.Scroll(700, 470, 0, 90)
	click("Remove " + target.Name)
	click("Save schedule")
	settle()
	messages = run()
	if !hasText(messages, original.Content) || !hasText(messages, "Previous scheduled report") || hasText(messages, selected.Content) {
		t.Fatalf("Unexpected edited run context: %+v", messages)
	}
}

func TestTaskExecutionUsesConfiguredModelsAndInstalledSkills(t *testing.T) {
	a, tt, queue := testApp(t)
	a.preferences.Providers = []settings.Provider{
		{ID: "first", Name: "First", Kind: "openai", Models: []string{"gpt-5"}},
		{ID: "second", Name: "Second", Kind: "openai", Models: []string{"plain"}, ModelNames: map[string]string{"plain": "Friendly model"}},
	}
	skillDir := filepath.Join(a.store.Root, ".chatmark", "skills", "summarize")
	if err := os.MkdirAll(skillDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: Summarize\ndescription: Summarize text\n---\nFind the main points."), 0600); err != nil {
		t.Fatal(err)
	}
	owner, err := tasks.Save(a.store, *a.file, conversation.Task{
		Name: "Execution test", Prompt: "Extract the main points", ProviderID: "first", Model: "gpt-5",
		ThinkingMode: settings.Ptr("high"), SkillIDs: []string{"missing"}, FilesEnabled: true,
		Schedule: conversation.Schedule{Frequency: "daily", Time: "09:00"},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.file = &owner
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Scheduled tasks")
	pump(t, tt, queue, func() bool { return !a.tasksPage.loading })
	click("Edit schedule")
	pump(t, tt, queue, func() bool { return a.tasksPage.draft != nil })
	pump(t, tt, queue, func() bool { return !a.tasksPage.draft.skillsLoading })
	draft := a.tasksPage.draft
	if issue := a.taskExecutionIssue(draft); issue != "Remove unavailable skills before saving." {
		t.Fatal(issue)
	}
	click("Save schedule")
	if a.busy() || a.tasksPage.draft == nil {
		t.Fatal("An unavailable skill should block saving")
	}
	tt.Scroll(750, 570, 0, 575)
	click("Task model")
	click("Second · Friendly model")
	if draft.task.Model != "plain" || settings.Value(draft.task.ThinkingMode) != "auto" {
		t.Fatalf("Model change failed to reset Thinking: %+v", draft.task)
	}
	if !draft.task.FilesEnabled || draft.task.WebEnabled {
		t.Fatal("Opening an existing schedule should preserve its tool permissions")
	}
	click("Remove · missing")
	click("Summarize")
	click("Tools: workspace files, Python and web")
	if draft.task.FilesEnabled || draft.task.WebEnabled {
		t.Fatal("The shared tools control did not disable tools")
	}
	click("Tools: workspace files, Python and web")
	click("Save schedule")
	pump(t, tt, queue, func() bool { return !a.busy() })
	task := a.tasksPage.selectedTask().Task
	if a.tasksPage.draft != nil || task.ProviderID != "second" || task.Model != "plain" ||
		!slices.Equal(task.SkillIDs, []string{"summarize"}) || !task.FilesEnabled || !task.WebEnabled {
		t.Fatalf("Unexpected task settings: %+v", task)
	}
}

func TestTaskProgressShowsLiveReportsAndTools(t *testing.T) {
	for _, manual := range []bool{true, false} {
		name := "background"
		if manual {
			name = "manual"
		}
		t.Run(name, func(t *testing.T) {
			finish := make(chan struct{})
			complete := sync.OnceFunc(func() { close(finish) })
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload struct {
					Messages []provider.Message `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
					return
				}
				if !slices.ContainsFunc(payload.Messages, func(message provider.Message) bool { return message.Role == "tool" }) {
					fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"clock","function":{"name":"get_current_datetime","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
					return
				}
				fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Draft report"}}]}`+"\n\n")
				w.(http.Flusher).Flush()
				select {
				case <-finish:
					fmt.Fprint(w, `data: {"choices":[{"delta":{"content":" is complete."}}]}`+"\n\ndata: [DONE]\n\n")
				case <-r.Context().Done():
				}
			}))
			defer server.Close()
			defer complete()

			a, tt, queue := testApp(t)
			a.configPath = filepath.Join(t.TempDir(), "settings.json")
			prefs := settings.Defaults()
			prefs.Providers = []settings.Provider{{ID: "test", Name: "Test", Kind: "openai", BaseURL: server.URL}}
			if _, err := settings.Save(a.configPath, prefs); err != nil {
				t.Fatal(err)
			}
			file, err := tasks.Save(a.store, *a.file, conversation.Task{
				Name: "Live test", Prompt: "Check the time", ProviderID: "test", Model: "test-model", FilesEnabled: true,
				Schedule: conversation.Schedule{Frequency: "daily", Time: "09:00"},
			})
			if err != nil {
				t.Fatal(err)
			}
			a.file = &file
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			click("Scheduled tasks")
			pump(t, tt, queue, func() bool { return a.tasksPage.history != nil && !a.tasksPage.history.loading })
			tt.Advance(2 * time.Second)
			if a.tasksPage.live != nil {
				t.Fatal("Rendering the task page started a progress poll")
			}
			entry := a.tasksPage.selectedTask()
			id := entry.Task.ID
			result := make(chan error, 1)
			if manual {
				click("Run now")
			} else {
				store := a.store
				go func() {
					_, err := tasks.Run(context.Background(), store, prefs, "", id, time.Time{})
					result <- err
				}()
			}
			now := time.Now()
			waitForView := func(done func() bool) {
				t.Helper()
				deadline := time.After(5 * time.Second)
				for !done() {
					tt.Advance(time.Second)
					now = now.Add(time.Second)
					a.pollTaskProgress(now)
					select {
					case fn := <-queue:
						fn()
						tt.Frame()
					case <-time.After(10 * time.Millisecond):
					case <-deadline:
						t.Fatalf("Timed out waiting for task state: %v", tt.Texts())
					}
				}
			}
			waitForView(func() bool {
				view := a.tasksPage.live
				return view != nil && view.progress != nil && view.progress.Content == "Draft report" &&
					tt.HasText("Generating response…") && tt.HasText("Current date and time")
			})
			runID := a.tasksPage.live.progress.RunID
			if progress := a.tasksPage.live.progress; len(progress.Tools) != 1 || progress.Tools[0].Status != provider.ToolCompleted {
				t.Fatalf("Unexpected tool progress: %+v", progress.Tools)
			}
			waitForView(func() bool { return tt.HasText("Draft report") })
			complete()
			if !manual {
				select {
				case err := <-result:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("Background task did not finish")
				}
			}
			waitForView(func() bool {
				history := a.tasksPage.history
				return !a.busy() && history != nil && !history.loading &&
					a.tasksPage.selectedTask().UnreadRun == "" && history.results[runID].Content == "Draft report is complete."
			})
			if progress, err := tasks.ReadProgress(a.store, id, runID); progress != nil || err != nil {
				t.Fatalf("Temporary progress remained after save: %+v, %v", progress, err)
			}
			saved := tasks.RecordedProgress(a.tasksPage.history.runs[0])
			if saved == nil || saved.Content != "" || len(saved.Tools) != 1 || tt.HasText("Generating response…") {
				t.Fatalf("Unexpected saved run progress: %+v", saved)
			}
			click("Tool activity")
			click("Current date and time")
			if !tt.HasText(saved.Tools[0].Summary) || !strings.HasPrefix(saved.Tools[0].Summary, "Local time: ") {
				t.Fatalf("Missing saved tool summary: %v", tt.Texts())
			}
		})
	}
}

func TestBackgroundTaskRefreshNotifiesAndReloadsOpenChat(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Background report\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	prefs := settings.Defaults()
	prefs.Providers = []settings.Provider{{ID: "test", Kind: "openai", BaseURL: server.URL}}
	file, err := tasks.Save(a.store, *a.file, conversation.Task{Name: "External report", Prompt: "Give a report", ProviderID: "test", Model: "fixture", Schedule: conversation.Schedule{Frequency: "daily", Time: "09:00"}})
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	a.pollTasks(time.Now())
	pump(t, tt, queue, func() bool { return !a.taskMonitor.polling })
	id := tasks.ForDocument(file.Document)[0].Task.ID
	run, err := tasks.Run(context.Background(), a.store, prefs, "", id, time.Time{})
	if err != nil || run.Status != "completed" {
		t.Fatalf("External run: %+v %v", run, err)
	}
	a.pollTasks(time.Now())
	pump(t, tt, queue, func() bool { return !a.taskMonitor.polling })
	if a.taskMonitor.notice == nil || !tt.HasText("External report · New task result") || len(a.file.Document.Messages) != 2 {
		t.Fatal("The new result was not announced and loaded into the open chat")
	}
	if err := tt.Click("Open task"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool {
		return !a.busy() && a.tasksPage != nil && a.tasksPage.history != nil && !a.tasksPage.history.loading
	})
	entries, err := tasks.Catalog(a.store)
	if err != nil || len(entries) != 1 || entries[0].UnreadRun != "" || settings.Value(entries[0].Task.SeenRunID) != run.ID {
		t.Fatalf("Read status did not survive reload: %+v %v", entries, err)
	}
}

func TestTaskSidebarSortKeepsTheSelectedTask(t *testing.T) {
	a, tt, _ := testApp(t)
	a.sidebarSort = "Created"
	statePath := filepath.Join(t.TempDir(), "native-state.json")
	a.stateWriter = settings.NewStateWriter(statePath)
	defer a.stateWriter.Close()
	const january = "2026-01-01T10:00:00Z"
	const february = "2026-02-01T11:00:00+01:00"
	const march = "2026-03-01T10:00:00Z"
	alpha := tasks.Entry{Path: "alpha.md", Task: conversation.Task{ID: "alpha", Name: "alpha", CreatedAt: january, UpdatedAt: january},
		Last: &conversation.TaskRun{StartedAt: march}}
	zulu := tasks.Entry{Path: "zulu.md", Task: conversation.Task{ID: "zulu", Name: "Zulu", CreatedAt: february, UpdatedAt: february}}
	chatSort, ok := tt.Find("Sort conversations")
	if !ok {
		t.Fatal("Missing conversation sort selector")
	}
	a.tasksPage = &taskPage{entries: []tasks.Entry{alpha, zulu}, selectedKey: taskKey(alpha.Path, alpha.Task.ID)}
	sortTaskEntries(a.tasksPage.entries, a.state.TaskSort)
	tt.Frame()
	sortControl, ok := tt.Find("Sort tasks")
	if !ok || chatSort.Y != sortControl.Y {
		t.Fatalf("Task sorting was not displayed beside the tabs: %+v", sortControl)
	}

	check := func(first, second string) {
		t.Helper()
		top, foundTop := tt.Find("Task actions · " + first)
		bottom, foundBottom := tt.Find("Task actions · " + second)
		if !foundTop || !foundBottom || top.Y >= bottom.Y || a.tasksPage.selectedTask().Task.ID != alpha.Task.ID {
			t.Fatalf("Expected %q above %q with alpha still selected: %+v, %+v", first, second, top, bottom)
		}
	}
	choose := func(mode string) {
		t.Helper()
		if err := tt.Click("Sort tasks"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(mode); err != nil {
			t.Fatal(err)
		}
	}
	check("alpha", "Zulu")
	choose("Created")
	check("Zulu", "alpha")
	a.tasksPage.entries[1].Last = &conversation.TaskRun{StartedAt: "2026-04-01T10:00:00Z"}
	sortTaskEntries(a.tasksPage.entries, a.state.TaskSort)
	tt.Frame()
	check("Zulu", "alpha")
	choose("Title")
	check("alpha", "Zulu")
	if a.sidebarSort != "Created" {
		t.Fatal("Task sort changed the conversation sort")
	}
	if err := a.stateWriter.Close(); err != nil {
		t.Fatal(err)
	}
	saved, err := settings.LoadState(statePath)
	if err != nil || saved.TaskSort != "Title" {
		t.Fatalf("Task sorting preference was not saved: %+v, %v", saved, err)
	}
}

func TestOpeningTasksKeepsToolbarButtonsStable(t *testing.T) {
	a, tt, queue := testApp(t)
	if _, err := tasks.Save(a.store, *a.file, conversation.Task{
		Name: "Daily review", Prompt: "Review", ProviderID: "test", Model: "test",
		Schedule: conversation.Schedule{Frequency: "daily", Time: "09:00"},
	}); err != nil {
		t.Fatal(err)
	}
	labels := []string{"Settings", "New folder", "New chat", "Hide sidebar"}
	bounds := make(map[string]ui.Rect, len(labels))
	for _, label := range labels {
		var ok bool
		if bounds[label], ok = tt.Find(label); !ok {
			t.Fatalf("Toolbar button %q is missing", label)
		}
	}
	before := bytes.Clone(tt.Image().Pix)
	stride := tt.Image().Stride
	checkToolbar := func() {
		t.Helper()
		for _, label := range labels {
			rect, ok := tt.Find(label)
			if !ok || rect != bounds[label] {
				t.Fatalf("Toolbar button %q moved: %+v -> %+v", label, bounds[label], rect)
			}
			for y := int(rect.Y); y < int(rect.Y+rect.H); y++ {
				start, end := y*stride+4*int(rect.X), y*stride+4*int(rect.X+rect.W)
				if !bytes.Equal(before[start:end], tt.Image().Pix[start:end]) {
					t.Fatalf("Toolbar button %q changed while opening Tasks", label)
				}
			}
		}
	}
	if err := tt.Click("Scheduled tasks"); err != nil {
		t.Fatal(err)
	}
	if a.busy() || a.tasksPage == nil || !a.tasksPage.loading {
		t.Fatal("Loading tasks blocked the workspace")
	}
	if _, ok := tt.Find("Refresh"); ok {
		t.Fatal("Empty-state toolbar flashed before the task catalog loaded")
	}
	checkToolbar()
	pump(t, tt, queue, func() bool { return !a.tasksPage.loading })
	checkToolbar()
	if _, ok := tt.Find("Edit schedule"); !ok {
		t.Fatal("Task actions did not appear when the catalog loaded")
	}
}

func TestTaskDraftReadIsAsyncAndIgnoresReplacedPage(t *testing.T) {
	a, tt, queue := testApp(t)
	page := &taskPage{}
	a.tasksPage = page
	entry := &tasks.Entry{Path: a.file.Path, Task: conversation.Task{ID: "missing-task"}}
	a.taskDraftFor(entry)
	if !page.loading || a.problem != "" {
		t.Fatal("Task read did not return before applying its result")
	}
	pump(t, tt, queue, func() bool { return !page.loading })
	if a.status != "Task not found" {
		t.Fatal("Task read did not report a missing task")
	}
	a.status = "unchanged"
	a.taskDraftFor(entry)
	a.tasksPage = &taskPage{}
	select {
	case finish := <-queue:
		finish()
	case <-time.After(5 * time.Second):
		t.Fatal("Task read did not finish")
	}
	if a.status != "unchanged" || a.tasksPage.draft != nil {
		t.Fatal("A stale task read changed the replacement page")
	}
}

func TestManualTaskAndDetachedChatHaveIndependentCancellation(t *testing.T) {
	for _, stopTaskFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("stopTaskFirst=%v", stopTaskFirst), func(t *testing.T) {
			chatStarted, taskStarted := make(chan struct{}, 1), make(chan struct{}, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct{ Messages []provider.Message }
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				started := chatStarted
				for _, message := range request.Messages {
					if strings.Contains(message.Content, "Scheduled question") {
						started = taskStarted
					}
				}
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Partial answer\"}}]}\n\n")
				w.(http.Flusher).Flush()
				started <- struct{}{}
				<-r.Context().Done()
			}))
			defer server.Close()
			defer server.CloseClientConnections()
			a, tt, queue := testApp(t)
			defer a.cancelGenerations()
			a.configPath = filepath.Join(t.TempDir(), "settings.json")
			prefs := settings.Defaults()
			prefs.Providers = []settings.Provider{{ID: "test", Name: "Test", Kind: "openai", BaseURL: server.URL, Models: []string{"test-model"}}}
			var err error
			a.preferences, err = settings.Save(a.configPath, prefs)
			if err != nil {
				t.Fatal(err)
			}
			a.config = provider.ConfigFromProvider(a.preferences.Providers[0])
			a.config.Model = "test-model"
			taskFile, err := a.store.Create("Scheduled source")
			if err != nil {
				t.Fatal(err)
			}
			taskFile, err = tasks.Save(a.store, taskFile, conversation.Task{Name: "Held task", Prompt: "Scheduled question", ProviderID: "test", Model: "test-model", Schedule: conversation.Schedule{Frequency: "daily", Time: "09:00"}})
			if err != nil {
				t.Fatal(err)
			}
			a.draft = "Foreground question"
			a.send()
			pump(t, tt, queue, func() bool { return a.live != nil && a.live.Content != "" })
			chatPath, chatGeneration := a.file.Path, a.activeGeneration
			<-chatStarted
			a.open(taskFile.Path)
			pump(t, tt, queue, func() bool { return a.openingChat == nil })
			a.openTasks()
			pump(t, tt, queue, func() bool { return !a.tasksPage.loading })
			page := a.tasksPage
			a.runTask(*page.selectedTask())
			select {
			case <-taskStarted:
			case <-time.After(5 * time.Second):
				t.Fatal("Manual task did not start")
			}
			if a.ioBusy || a.cancel != nil || !a.busy() || a.taskRun == nil {
				t.Fatal("Task reused the foreground cancellation or IO state")
			}
			if stopTaskFirst {
				// Task-page Escape must leave the detached generation running.
				tt.Key(0, ui.KeyEscape)
				pump(t, tt, queue, func() bool { return a.taskRun == nil })
				if chatGeneration.cancel == nil || len(a.generations) != 1 {
					t.Fatal("Stopping the task canceled the detached chat")
				}
			}
			if err := tt.Click("Conversations"); err != nil {
				t.Fatal(err)
			}
			a.open(chatPath)
			pump(t, tt, queue, func() bool { return a.openingChat == nil })
			if a.activeGeneration != chatGeneration || a.cancel == nil {
				t.Fatal("Unable to return to the background generation during a task")
			}
			if err := tt.Click("Stop"); err != nil {
				t.Fatal(err)
			}
			pump(t, tt, queue, func() bool { return a.activeGeneration == nil })
			if !stopTaskFirst {
				if a.taskRun == nil || !page.running {
					t.Fatal("Stopping the chat also canceled the manual task")
				}
				if err := tt.Click("Scheduled tasks"); err != nil {
					t.Fatal(err)
				}
				if a.tasksPage != page {
					t.Fatal("Returning to tasks lost the running task's page")
				}
				if err := tt.Click("Stop"); err != nil {
					t.Fatal(err)
				}
				pump(t, tt, queue, func() bool { return a.taskRun == nil })
			}
		})
	}
}

func TestTaskCompletionPreservesForegroundGenerationAndIO(t *testing.T) {
	a, tt, queue := testApp(t)
	target, err := a.store.Create("Streaming destination")
	if err != nil {
		t.Fatal(err)
	}
	chatCtx, cancelChat := context.WithCancel(context.Background())
	defer cancelChat()
	gen := &chatGeneration{file: target, cancel: cancelChat, stop: cancelChat}
	if a.generations == nil {
		a.generations = make(map[string]*chatGeneration)
	}
	a.generations[generationKey(a.store, target.Path)] = gen
	page := &taskPage{}
	a.tasksPage = page
	_, cancelTask := context.WithCancel(context.Background())
	defer cancelTask()
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	run := &manualTaskRun{page: page, id: "test", cancel: cancelTask}
	a.performTaskOperation(func() error { <-release; return nil }, nil, nil, run)
	a.open(target.Path)
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.activeGeneration != gen || a.cancel == nil {
		t.Fatal("Did not attach the foreground generation during a task")
	}
	status, file := a.status, a.file
	// Another asynchronous operation may own IO by the time the task finishes.
	a.ioBusy = true
	close(release)
	pump(t, tt, queue, func() bool { return a.taskRun == nil })
	if !a.ioBusy || a.activeGeneration != gen || a.cancel == nil || a.file != file || a.status != status {
		t.Fatal("Task completion overwrote foreground cancellation, IO or view state")
	}
	a.stopCurrentResponse()
	if chatCtx.Err() != context.Canceled {
		t.Fatal("Foreground Stop was lost after task completion")
	}
}
