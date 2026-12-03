package tasks

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"chatmark/internal/conversation"
	"chatmark/internal/settings"
	"chatmark/internal/workspace"
)

func TestCalendarUsesLegacySlotsAcrossClockChanges(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	daily := conversation.Schedule{Frequency: "daily", Time: "01:30"}
	fold := time.Date(2025, 11, 2, 12, 0, 0, 0, loc)
	got := Slot(daily, fold, false)
	if got.UTC().Format(time.RFC3339) != "2025-11-02T05:30:00Z" || SlotID(daily, got) != "2025-11-02-0130" {
		t.Fatalf("Unexpected fall-back slot: %s", got)
	}
	daily.Time = "02:30"
	spring := time.Date(2025, 3, 9, 12, 0, 0, 0, loc)
	got = Slot(daily, spring, false)
	if got.Day() != 8 || got.Hour() != 2 {
		t.Fatalf("Nonexistent time was scheduled: %s", got)
	}
	weekly := conversation.Schedule{Frequency: "weekly", Time: "09:00", Days: []int{int(time.Monday)}}
	got = Slot(weekly, spring, true)
	if got.Day() != 10 || got.Hour() != 9 {
		t.Fatalf("Unexpected weekly slot: %s", got)
	}
	interval := 15
	s := conversation.Schedule{Frequency: "interval", IntervalMinutes: &interval}
	got = Slot(s, time.Unix(1799, 0), false)
	if SlotID(s, got) != "interval-15-900" || Slot(s, time.Unix(1799, 0), true).Unix() != 1800 {
		t.Fatalf("Unexpected interval slot: %s", got)
	}
}

func TestRunsShareSlotLockAndMonitorBaseline(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		seen := calls.Add(1)
		var request struct{ Messages []map[string]any }
		if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		text, _ := request.Messages[len(request.Messages)-1]["content"].(string)
		if !strings.Contains(text, "Selected before scheduling") || strings.Contains(text, "Added later") || !strings.Contains(text, "Check status") {
			t.Errorf("Unexpected task context: %q", text)
		}
		result := "Initial report"
		if seen == 2 {
			if !strings.Contains(text, "Initial report") {
				t.Errorf("Missing baseline: %q", text)
			}
			result = noChange
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", result)
	}))
	defer server.Close()
	store, file, prefs, task := fixture(t, server.URL, "monitor")
	file, err := store.Append(file, conversation.NewMessage("user", "Added later"))
	if err != nil {
		t.Fatal(err)
	}
	slot := Slot(task.Schedule, time.Now(), false)
	lease, err := store.LockTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), store, prefs, "", task.ID, slot); !errors.Is(err, workspace.ErrTaskBusy) {
		t.Fatalf("A task already locked by another runner was started: %v", err)
	}
	lease.Close()
	ctx := context.Background()
	first, err := Run(ctx, store, prefs, "", task.ID, slot)
	if err != nil || first.Status != "completed" {
		t.Fatalf("First run: %+v, %v", first, err)
	}
	reopened, err := workspace.Open(store.Root)
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := Run(ctx, reopened, prefs, "", task.ID, slot)
	if err != nil || repeated.ID != first.ID || calls.Load() != 1 {
		t.Fatalf("Repeated slot executed again: %+v, %v", repeated, err)
	}
	manual, err := Run(ctx, reopened, prefs, "", task.ID, time.Time{})
	if err != nil || manual.Status != "unchanged" || calls.Load() != 2 {
		t.Fatalf("Manual monitor run: %+v, %v", manual, err)
	}
	saved, err := reopened.Read(file.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Document.Messages) != 4 || len(saved.Document.TaskRuns) != 2 || saved.Document.Messages[3].Content != "Initial report" {
		t.Fatalf("Unexpected persisted task messages: %+v, runs: %+v", saved.Document.Messages, saved.Document.TaskRuns)
	}
}

func TestFinishedJournalRecoversWithoutRepeatingProviderCall(t *testing.T) {
	store, file, prefs, task := fixture(t, "http://127.0.0.1:1", "report")
	slot := Slot(task.Schedule, time.Now(), false)
	run := conversation.TaskRun{
		TaskID: task.ID, ID: SlotID(task.Schedule, slot), StartedAt: conversation.Now(), Status: "completed",
		FinishedAt: conversation.String(conversation.Now()),
	}
	message := conversation.NewMessage("assistant", "Recovered content")
	message.TaskID, message.RunID = task.ID, run.ID
	message.ID = "task-" + task.ID + "-" + run.ID + "-assistant"
	run.Progress, _ = json.Marshal(progress{TaskProgress: TaskProgress{RunID: run.ID}, Pending: []pendingMessage{{message, message.Content}}})
	if err := writeActive(store, run); err != nil {
		t.Fatal(err)
	}
	recovered, err := Run(context.Background(), store, prefs, "", task.ID, slot)
	if err != nil || recovered.Status != "completed" {
		t.Fatalf("Recover saved journal: %+v, %v", recovered, err)
	}
	saved, err := store.Read(file.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Document.TaskRuns) != 1 || len(saved.Document.Messages) != 2 || saved.Document.Messages[1].Content != message.Content {
		t.Fatalf("Lost journal or report during recovery")
	}
	if runs, err := activeRuns(store, task.ID); err != nil || len(runs) != 0 {
		t.Fatalf("Runtime was not cleaned: %+v, %v", runs, err)
	}
}

func TestConversationQueueCanBeStoppedAndLaterRunCanProceed(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Report\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	store, file, prefs, task := fixture(t, server.URL, "report")
	slot := Slot(task.Schedule, time.Now(), false)
	type outcome struct {
		run conversation.TaskRun
		err error
	}
	start := func(slot time.Time) (*workspace.TaskConversation, chan outcome, conversation.TaskRun) {
		t.Helper()
		lease, err := store.LockTaskConversation(task.ConversationID)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { lease.Close() })
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		t.Cleanup(cancel)
		done := make(chan outcome, 1)
		go func() {
			run, err := Run(ctx, store, prefs, "", task.ID, slot)
			done <- outcome{run, err}
		}()
		for ctx.Err() == nil {
			run, err := LiveRun(store, task.ID)
			if err != nil {
				t.Fatal(err)
			}
			if run != nil {
				if run.Status != "queued" {
					t.Fatalf("Expected queued run, got %+v", run)
				}
				return lease, done, *run
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("No queued run appeared")
		return nil, nil, conversation.TaskRun{}
	}
	lease, done, queued := start(slot)
	if err := Stop(store, task.ID, queued.ID); err != nil {
		t.Fatal(err)
	}
	stopped := <-done
	if stopped.err != nil || stopped.run.Status != "stopped" || calls.Load() != 0 {
		t.Fatalf("Stopping queued run contacted provider or failed: %+v, calls %d", stopped, calls.Load())
	}
	history, err := History(store, file.Document, task.ID)
	if err != nil || len(history) != 1 || history[0].Status != "stopped" {
		t.Fatalf("Stopped run missing from history while conversation is locked: %+v, %v", history, err)
	}
	lease.Close()
	repeated, err := Run(context.Background(), store, prefs, "", task.ID, slot)
	if err != nil || repeated.ID != queued.ID || repeated.Status != "stopped" || calls.Load() != 0 {
		t.Fatalf("Stopped schedule slot was retried: %+v, %v", repeated, err)
	}
	lease, done, queued = start(time.Time{})
	lease.Close()
	completed := <-done
	if completed.err != nil || completed.run.ID != queued.ID || completed.run.Status != "completed" || calls.Load() != 1 {
		t.Fatalf("Queued run did not execute after release: %+v, calls %d", completed, calls.Load())
	}
}

func TestTaskHistorySavesToolDetailsWithoutToolPayloads(t *testing.T) {
	for _, kind := range []string{"openai", "ollama"} {
		t.Run(kind, func(t *testing.T) { testTaskHistorySavesToolDetails(t, kind) })
	}
}

func testTaskHistorySavesToolDetails(t *testing.T, kind string) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		first := calls.Add(1) == 1
		if kind == "ollama" {
			if first {
				fmt.Fprintln(w, `{"message":{"tool_calls":[{"id":"first","function":{"index":0,"name":"read_file","arguments":{"path":"fixture.txt","start_line":1,"content":"private argument"}}}]},"done":false}`)
				fmt.Fprintln(w, `{"message":{"tool_calls":[{"id":"second","function":{"index":0,"name":"read_file","arguments":{"path":"missing.txt"}}}]},"done":false}`)
				fmt.Fprintln(w, `{"done":true}`)
			} else {
				fmt.Fprintln(w, `{"message":{"content":"Report"},"done":true}`)
			}
			return
		}
		if first {
			fmt.Fprintln(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"first","function":{"name":"read_file","arguments":"{\"path\":\"fixture.txt\",\"start_line\":1,\"content\":\"private argument\"}"}},{"index":1,"id":"second","function":{"name":"read_file","arguments":"{\"path\":\"missing.txt\"}"}}]},"finish_reason":"tool_calls"}]}`)
			fmt.Fprint(w, "\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Report\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	store, file, prefs, task := fixture(t, server.URL, "report")
	prefs.Providers[0].Kind = kind
	task.FilesEnabled = true
	if _, err := Save(store, file, task); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.Root, "fixture.txt"), []byte("private tool result"), 0600); err != nil {
		t.Fatal(err)
	}
	run, err := Run(context.Background(), store, prefs, "", task.ID, time.Time{})
	if err != nil || run.Status != "completed" {
		t.Fatalf("Task status %q: %s (%v)", run.Status, settings.Value(run.Error), err)
	}
	saved, err := store.Read(file.Path)
	if err != nil {
		t.Fatal(err)
	}
	messages := saved.Document.Messages
	if last := messages[len(messages)-1]; last.RunID != run.ID || last.Content != "Report" || calls.Load() != 2 {
		t.Fatalf("Tool results did not lead to a saved report: %+v", last)
	}
	history, err := History(store, saved.Document, task.ID)
	if err != nil || len(history) != 1 {
		t.Fatalf("Could not load saved run: %+v, %v", history, err)
	}
	run = history[0]
	details := RecordedProgress(run)
	if details == nil || len(details.Tools) != 2 || strings.Contains(string(run.Progress), "private") {
		t.Fatalf("Unexpected recorded activity: %s", run.Progress)
	}
	success, failure := details.Tools[0], details.Tools[1]
	if success.Status != "completed" || success.Target != "fixture.txt" ||
		!strings.Contains(string(success.Arguments), `"start_line":"1"`) || success.Summary != "1 line returned" {
		t.Fatalf("Missing successful tool details: %+v", success)
	}
	if failure.Status != "failed" || failure.Target != "missing.txt" || failure.Error != "Workspace path is unavailable" {
		t.Fatalf("Missing failed tool details: %+v", failure)
	}
}

func TestChatGPTTaskUsesTheExplicitSettingsDirectoryForAuth(t *testing.T) {
	t.Setenv("CHATMARK_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	config := filepath.Join(dir, "custom-settings.json")
	// A malformed file produces a distinct error before OAuth makes a request.
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte("{malformed"), 0600); err != nil {
		t.Fatal(err)
	}
	store, file, prefs, task := fixture(t, "https://api.openai.com/v1", "report")
	id := conversation.ID()
	prefs.Providers[0].ID, prefs.Providers[0].Kind = id, "chatgpt"
	task.ProviderID = id
	if _, err := Save(store, file, task); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Save(config, prefs); err != nil {
		t.Fatal(err)
	}
	prefs, err := settings.Load(config)
	if err != nil {
		t.Fatal(err)
	}
	run, err := Run(context.Background(), store, prefs, config, task.ID, time.Time{})
	if err != nil || run.Status != "failed" || settings.Value(run.Error) != "Cannot read the ChatGPT credential file" {
		t.Fatalf("Task did not use the explicit auth directory: %+v, %v", run, err)
	}
}

func fixture(t *testing.T, baseURL, mode string) (*workspace.Store, workspace.File, settings.Settings, conversation.Task) {
	t.Helper()
	store, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file, err := store.Create("Task test")
	if err != nil {
		t.Fatal(err)
	}
	file, err = store.Append(file, conversation.NewMessage("user", "Selected before scheduling"))
	if err != nil {
		t.Fatal(err)
	}
	prefs := settings.Defaults()
	prefs.Providers = []settings.Provider{{ID: "test-provider", Name: "Test", Kind: "openai", BaseURL: baseURL}}
	interval := 15
	task := conversation.Task{Name: "Check", Prompt: "Check status", Model: "test", ProviderID: "test-provider", ResultMode: mode, Schedule: conversation.Schedule{Frequency: "interval", IntervalMinutes: &interval}}
	file, err = Save(store, file, task)
	if err != nil {
		t.Fatal(err)
	}
	task = ForDocument(file.Document)[0].Task
	task.Enabled, task.ScheduledAfter = true, conversation.String("2020-01-01T00:00:00Z")
	file, err = store.Mutate(file, func(doc conversation.Document) (conversation.Document, error) { return doc.WithTask(task.ID, &task) })
	if err != nil {
		t.Fatal(err)
	}
	return store, file, prefs, task
}

func TestSaveProtectsConcurrentlyEditedOrDeletedSchedule(t *testing.T) {
	store, original, _, draft := fixture(t, "", "report")
	newer := draft
	newer.Schedule.IntervalMinutes = new(45)
	current, err := Save(store, original, newer)
	if err != nil {
		t.Fatal(err)
	}
	draft.Schedule.IntervalMinutes = new(30)
	if _, err := Save(store, original, draft); !errors.Is(err, errScheduleChanged) {
		t.Fatalf("A stale editor could overwrite a changed schedule: %v", err)
	}
	if _, err := Remove(store, current, draft.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(store, current, newer); !errors.Is(err, errScheduleChanged) {
		t.Fatalf("A stale editor could recreate a deleted schedule: %v", err)
	}
}

func TestCatalogSkipsUnreadableTaskOwnerWhenOtherChatsAreReadable(t *testing.T) {
	store, file, _, task := fixture(t, "", "report")
	broken, err := store.Create("Broken task owner")
	if err != nil {
		t.Fatal(err)
	}
	task.ID = ""
	broken, err = Save(store, broken, task)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.Root, broken.Path), []byte(broken.Document.Raw+"<!-- chatmark:message {invalid} -->\n"), 0600); err != nil {
		t.Fatal(err)
	}
	entries, err := Catalog(store)
	if err != nil || len(entries) != 1 || entries[0].Path != file.Path || entries[0].Err != nil {
		t.Fatalf("Damaged chat blocked a readable schedule: %+v, %v", entries, err)
	}
	if err := os.Remove(filepath.Join(store.Root, file.Path)); err != nil {
		t.Fatal(err)
	}
	if _, err := Catalog(store); err == nil {
		t.Fatal("Expected an error with no readable chats")
	}
}

func TestStopTargetsTheActiveRun(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Partial report\"}}]}\n\n")
		w.(http.Flusher).Flush()
		close(started)
		<-req.Context().Done()
	}))
	defer server.Close()
	store, file, prefs, task := fixture(t, server.URL, "report")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type result struct {
		run conversation.TaskRun
		err error
	}
	finished := make(chan result, 1)
	go func() {
		run, err := Run(ctx, store, prefs, "", task.ID, time.Time{})
		finished <- result{run, err}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	entries, err := Catalog(store)
	if err != nil || len(entries) != 1 || entries[0].Last == nil || entries[0].Last.Status != "running" {
		t.Fatalf("Active run is unavailable: %+v, %v", entries, err)
	}
	if err := Stop(store, task.ID, "old-run"); err == nil {
		t.Fatal("Accepted a stop request for a different run")
	}
	if err := Stop(store, task.ID, entries[0].Last.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-finished:
		if got.err != nil || got.run.Status != "stopped" {
			t.Fatalf("Stop returned %+v, %v", got.run, got.err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	saved, err := store.Read(file.Path)
	if err != nil {
		t.Fatal(err)
	}
	if last := saved.Document.Messages[len(saved.Document.Messages)-1]; !last.Interrupted || last.Content != "Partial report" {
		t.Fatalf("Did not preserve interrupted output: %+v", last)
	}
}

func TestRegistrationEscapesPathsAndInvokesHeadlessTick(t *testing.T) {
	var plist struct {
		Args []string `xml:"dict>array>string"`
	}
	// ProgramArguments is the first array and the bundle association comes last.
	executable := "/Applications/Chatmark & Notes.app/Contents/MacOS/chatmark"
	config := "/Users/Example Settings/Work & Home/settings.json"
	if err := xml.Unmarshal(registrationXML(executable, config), &plist); err != nil {
		t.Fatal(err)
	}
	want := []string{executable, "scheduler-tick", "--config", config, "com.chatmark.go-preview"}
	if !slices.Equal(plist.Args, want) {
		t.Fatalf("Unexpected LaunchAgent arguments: %q", plist.Args)
	}
	if !strings.Contains(string(registrationXML(executable, config)), "<key>AbandonProcessGroup</key><true/>") {
		t.Fatal("LaunchAgent must let independent task workers outlive the tick")
	}
}

func TestRegistrationTracksEnabledSchedulesAcrossWorkspaces(t *testing.T) {
	store, file, prefs, task := fixture(t, "http://127.0.0.1:1", "report")
	other, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(t.TempDir(), "settings.json")
	prefs.WorkspaceRoots = []string{store.Root}
	if _, err := settings.Save(config, prefs); err != nil {
		t.Fatal(err)
	}
	if needed, err := registrationNeeded(config, other.Root); err != nil || !needed {
		t.Fatalf("An enabled schedule in a different workspace was missed: %v, %v", needed, err)
	}
	task.Enabled = false
	if _, err := Save(store, file, task); err != nil {
		t.Fatal(err)
	}
	if needed, err := registrationNeeded(config, other.Root); err != nil || needed {
		t.Fatalf("A paused schedule kept registration needed: %v, %v", needed, err)
	}
	if _, err := registrationNeeded(config, filepath.Join(other.Root, "disconnected")); err == nil {
		t.Fatal("A missing workspace was treated as empty")
	}
}

func TestDispatchIncludesBusyConversationAndSkipsTaskAlreadyRunning(t *testing.T) {
	store, _, _, first := fixture(t, "http://127.0.0.1:1", "report")
	file, err := store.Create("Second conversation")
	if err != nil {
		t.Fatal(err)
	}
	second := first
	second.ID, second.ConversationID = conversation.ID(), file.Document.Meta.ID
	if _, err := store.Mutate(file, func(doc conversation.Document) (conversation.Document, error) {
		return doc.WithTask(second.ID, &second)
	}); err != nil {
		t.Fatal(err)
	}
	lease, err := store.LockTaskConversation(first.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	now := time.Now()
	dispatch := func() []string {
		t.Helper()
		var ids []string
		if err := dispatchWorkspace(context.Background(), store, now, func(id string, slot time.Time) error {
			if !slot.Equal(Slot(first.Schedule, now, false)) {
				t.Errorf("Worker received the wrong schedule slot: %v", slot)
			}
			ids = append(ids, id)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	if ids := dispatch(); len(ids) != 2 || !slices.Contains(ids, first.ID) || !slices.Contains(ids, second.ID) {
		t.Fatalf("A busy conversation prevented dispatch: %v", ids)
	}
	active, err := store.LockTask(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer active.Close()
	if ids := dispatch(); !slices.Equal(ids, []string{second.ID}) {
		t.Fatalf("An active task was dispatched again: %v", ids)
	}
}

func TestStartupRegistrationInstallsOnlyForEnabledSchedules(t *testing.T) {
	store, file, prefs, task := fixture(t, "http://127.0.0.1:1", "report")
	config := filepath.Join(t.TempDir(), "settings.json")
	prefs.WorkspaceRoots = []string{store.Root}
	if _, err := settings.Save(config, prefs); err != nil {
		t.Fatal(err)
	}
	installs := 0
	install := func() error { installs++; return nil }
	if err := installMissingScheduler(config, "", install); err != nil || installs != 1 {
		t.Fatalf("Startup ignored the enabled schedule: %d installations, %v", installs, err)
	}
	task.Enabled = false
	if _, err := Save(store, file, task); err != nil {
		t.Fatal(err)
	}
	if err := installMissingScheduler(config, "", install); err != nil || installs != 1 {
		t.Fatalf("Startup tried to install the scheduler for paused tasks: %d installations, %v", installs, err)
	}
}

func TestSchedulerDetectsFailedSpawnAndNewExecutableRevision(t *testing.T) {
	if schedulerSpawnFailed([]byte("state = not running\nlast exit code = 0\njob state = exited\n")) ||
		!schedulerSpawnFailed([]byte("state = not running\nlast exit code = 78: EX_CONFIG\n\tjob state = spawn failed\n")) {
		t.Fatal("Scheduler status did not distinguish an idle agent from a failed launch")
	}
	path := filepath.Join(t.TempDir(), "Chatmark")
	if err := os.WriteFile(path, []byte("previous"), 0700); err != nil {
		t.Fatal(err)
	}
	before, err := schedulerRevision(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replacement build"), 0700); err != nil {
		t.Fatal(err)
	}
	after, err := schedulerRevision(path)
	if err != nil || before == after {
		t.Fatalf("Replacing the app left the scheduler revision unchanged: %v", err)
	}
}

func TestBundledSchedulerRequiresATeamSignature(t *testing.T) {
	for _, test := range []struct {
		signature string
		want      bool
	}{
		{"Signature=adhoc\nTeamIdentifier=not set\n", false},
		{"TeamIdentifier=\n", false},
		{"Identifier=com.chatmark.go-preview\nTeamIdentifier=EXAMPLE123\n", true},
	} {
		if got := hasSigningTeam([]byte(test.signature)); got != test.want {
			t.Fatalf("Unexpected eligibility for %q: %v", test.signature, got)
		}
	}
}
