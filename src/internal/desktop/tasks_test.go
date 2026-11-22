package desktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"chatmark/internal/settings"
)

func TestTaskPageCreatesRunsAndPausesSchedule(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Scheduled report\"},\"finish_reason\":\"stop\"}]}\n\ndata: {\"usage\":{\"cost\":0}}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.configPath = filepath.Join(t.TempDir(), "settings.json")
	prefs := settings.Defaults()
	prefs.Providers = []settings.Provider{{ID: "test", Name: "Test provider", Kind: "openrouter", BaseURL: server.URL}}
	var err error
	a.preferences, err = settings.Save(a.configPath, prefs)
	if err != nil {
		t.Fatal(err)
	}
	a.config.ID = "test"
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	settle := func() {
		t.Helper()
		pump(t, tt, queue, func() bool { return !a.busy })
	}
	click("Scheduled tasks")
	settle()
	click("Schedule current conversation")
	click("Task instruction")
	tt.Type("Give a report")
	click("Frequency")
	click("Every N minutes")
	if !tt.HasText("Interval (minutes)") {
		t.Fatal("The interval field did not replace the calendar time")
	}
	click("Save schedule")
	if !tt.HasText("Saving…") {
		t.Fatal("The schedule dialog did not show its pending action")
	}
	settle()
	if a.tasksPage.draft != nil || len(a.tasksPage.entries) != 1 {
		t.Fatalf("Task was not saved: %s", a.status)
	}
	schedule := a.tasksPage.selectedTask().Task.Schedule
	if schedule.Frequency != "interval" || schedule.IntervalMinutes == nil || *schedule.IntervalMinutes != 60 {
		t.Fatalf("Unexpected interval schedule: %+v", schedule)
	}
	click("Task actions · " + a.tasksPage.selectedTask().Task.Name)
	if !tt.HasText("Delete task…") {
		t.Fatal("Task actions menu did not open")
	}
	click("Run now")
	settle()
	entry := a.tasksPage.entries[0]
	if entry.Last == nil || entry.Last.Status != "completed" || len(a.file.Document.Messages) != 2 || a.file.Document.Messages[1].Content != "Scheduled report" {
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
	click("Pause schedule")
	settle()
	if a.tasksPage.entries[0].Task.Enabled {
		t.Fatal("Task was not paused")
	}
	pump(t, tt, queue, func() bool { return a.tasksPage.history != nil && !a.tasksPage.history.loading })
	click("Open conversation")
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.tasksPage != nil || a.file.Document.Meta.ID != entry.Task.ConversationID {
		t.Fatal("Task destination did not open the source conversation")
	}
}
