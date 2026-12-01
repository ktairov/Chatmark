package desktop

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/tasks"
	"chatmark/internal/workspace"
)

func TestNativeCompactControlsRestoreSources(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Faithful summary λ\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = server.URL
	m := conversation.NewMessage("user", "Original source λ")
	other := conversation.NewMessage("assistant", "Reply λ")
	f, err := a.store.Append(*a.file, m, other)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &f
	tt.Frame()
	if err := tt.Click("Select for Compact"); err != nil {
		t.Fatal(err)
	}
	if !a.selectedMessages[m.ID] {
		t.Fatal("Compact action did not select the first endpoint")
	}
	a.selectCompactRange(other.ID)
	tt.Frame()
	if err := tt.Click("Compact selected"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy })
	if a.pendingCompact != nil || len(a.file.Document.Messages) != 3 || a.file.Document.Messages[0].Role != "summary" || a.file.Document.Messages[1].State != "compacted" {
		t.Fatalf("Compact failed: %s", a.status)
	}
	context, err := provider.Context(a.file.Document)
	if err != nil || len(context) != 1 || context[0].Content != "Faithful summary λ" {
		t.Fatal("Provider context still includes compacted originals")
	}
	if err := tt.Click("Restore range"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy })
	if len(a.file.Document.Messages) != 2 || a.file.Document.Messages[0].Content != m.Content || a.file.Document.Messages[0].State != "active" {
		t.Fatal("Restore range did not restore the original")
	}
}

func TestCompactStopAndTruncationDoNotChangeOriginalFile(t *testing.T) {
	for _, stop := range []bool{false, true} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Partial summary\"}}]}\n\n")
			w.(http.Flusher).Flush()
			if stop {
				<-r.Context().Done()
			}
		}))
		a, tt, queue := testApp(t)
		a.config.BaseURL = server.URL
		m := conversation.NewMessage("user", "Original source λ")
		f, _ := a.store.Append(*a.file, m)
		a.file = &f
		a.selectedMessages = map[string]bool{m.ID: true}
		original := f.Document.Raw
		a.compactSelected()
		if stop {
			pump(t, tt, queue, func() bool { return a.live != nil && a.live.Content != "" })
			if err := tt.Click("Stop"); err != nil {
				t.Fatal(err)
			}
		}
		pump(t, tt, queue, func() bool { return !a.busy })
		server.Close()
		data, _ := os.ReadFile(filepath.Join(a.store.Root, f.Path))
		if string(data) != original || a.pendingCompact != nil {
			t.Fatal("Failed Compact modified originals")
		}
	}
}

func TestBranchAndContextMembershipControls(t *testing.T) {
	a, tt, queue := testApp(t)
	u, last := conversation.NewMessage("user", "Branch point λ"), conversation.NewMessage("assistant", "Future answer")
	f, _ := a.store.Append(*a.file, u, last)
	a.file = &f
	parentID := f.Document.Meta.ID
	tt.Frame()
	for _, label := range []string{"Copy link", "Exclude from context", "Include in context"} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("Unexpected action %q below the message", label)
		}
	}
	if err := tt.Click("Context"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("User · Included — " + u.Content); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy })
	ctx, _ := provider.Context(a.file.Document)
	if len(ctx) != 1 || ctx[0].Content != last.Content {
		t.Fatal("Excluded source was sent to provider")
	}
	if err := tt.Click("Close context"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Conversation actions"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Undo change"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy })
	if len(a.file.Document.Context.Excluded) != 0 {
		t.Fatal("Undo did not restore context membership")
	}
	a.branchAt(u.ID)
	pump(t, tt, queue, func() bool { return !a.busy })
	if a.file.Document.Meta.ID == parentID || len(a.file.Document.Messages) != 1 || !strings.HasPrefix(filepath.Base(a.file.Path), "branch_point-br") {
		t.Fatal("Branch did not open independent prefix")
	}
	source, hasSource := tt.Find("Parent conversation")
	prompt, hasPrompt := tt.Find("System prompt")
	if !hasSource || !hasPrompt || source.H != 27 || source.W > 220 || source.X != prompt.X || source.Y+source.H != prompt.Y {
		t.Fatalf("Unexpected branch metadata layout: source %+v, prompt %+v", source, prompt)
	}
	if err := tt.Click("Context"); err != nil {
		t.Fatal(err)
	}
	if _, visible := tt.Find("Parent conversation"); !visible {
		t.Fatal("Opening Context hid the branch source link")
	}
	if err := tt.Click("Parent conversation"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy })
	if a.file.Document.Meta.ID != parentID {
		t.Fatal("Branch source link failed")
	}
}

func TestCloneConversationOpensFullIndependentCopy(t *testing.T) {
	a, tt, queue := testApp(t)
	user := conversation.NewMessage("user", "Original question")
	attachmentPath := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(attachmentPath, []byte("Attachment notes"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := a.store.AppendWithAttachments(*a.file, user, []string{attachmentPath}, true, "", "")
	if err != nil {
		t.Fatal(err)
	}
	file, err = tasks.Save(a.store, file, conversation.Task{
		Name: "Report", Prompt: "Summarize", ProviderID: "test", Model: "test", Enabled: true,
		Schedule: conversation.Schedule{Frequency: "daily", Time: "09:00"},
	})
	if err != nil {
		t.Fatal(err)
	}
	task := tasks.ForDocument(file.Document)[0].Task
	run := conversation.TaskRun{ID: conversation.ID(), TaskID: task.ID, Status: "completed", StartedAt: conversation.Now(), FinishedAt: conversation.String(conversation.Now())}
	report := conversation.NewMessage("assistant", "Saved task result")
	report.TaskID, report.RunID = task.ID, run.ID
	file, err = a.store.Mutate(file, func(d conversation.Document) (conversation.Document, error) {
		d, err := d.Append(report)
		if err != nil {
			return d, err
		}
		d, err = d.ToggleContext(user.ID)
		if err != nil {
			return d, err
		}
		return d.WithTaskRun(run)
	})
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.Frame()
	if err := tt.Click("Clone"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy })
	copy := *a.file
	doc := copy.Document
	if doc.Meta.ID == file.Document.Meta.ID || doc.Meta.ParentID != nil || doc.Meta.Title != file.Document.Meta.Title+" (Clone)" ||
		len(doc.Messages) != 2 || doc.Messages[1].Content != report.Content ||
		len(doc.Context.Excluded) != 1 || doc.Context.Excluded[0] != user.ID {
		t.Fatal("Clone did not preserve the complete conversation and context")
	}
	entries := tasks.ForDocument(doc)
	if len(entries) != 1 || entries[0].Err != nil || entries[0].Task.Enabled || entries[0].Task.ID == task.ID ||
		entries[0].Last == nil || entries[0].Last.ID != run.ID || doc.Messages[1].TaskID != entries[0].Task.ID {
		t.Fatalf("Clone did not retain the paused schedule and its history: %+v", entries)
	}
	var source, cloned workspace.Attachment
	if err := json.Unmarshal(file.Document.Messages[0].Attachments[0], &source); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(doc.Messages[0].Attachments[0], &cloned); err != nil {
		t.Fatal(err)
	}
	data, err := a.store.ReadAttachment(copy, cloned)
	if err != nil || source.Path == cloned.Path || string(data) != "Attachment notes" {
		t.Fatalf("Clone does not own its attachment: %q, %v", data, err)
	}
	if _, err := a.store.Mutate(copy, func(d conversation.Document) (conversation.Document, error) {
		return d.Edit(user.ID, "Experimental question")
	}); err != nil {
		t.Fatal(err)
	}
	original, err := a.store.Read(file.Path)
	if err != nil || original.Document.Raw != file.Document.Raw {
		t.Fatalf("Editing the clone changed the original: %v", err)
	}
}

func TestCompactSaveConflictRetainsSummaryAndRejectsChangedSources(t *testing.T) {
	a, tt, queue := testApp(t)
	m := conversation.NewMessage("user", "Source")
	f, _ := a.store.Append(*a.file, m)
	a.file = &f
	summary := conversation.NewMessage("summary", "Summary")
	a.pendingCompact = &compactSave{file: f, ids: []string{m.ID}, summary: summary}
	external, _ := f.Document.Edit(m.ID, "Externally changed source")
	if err := os.WriteFile(filepath.Join(a.store.Root, f.Path), []byte(external.Raw), 0600); err != nil {
		t.Fatal(err)
	}
	a.savePendingCompact(true)
	pump(t, tt, queue, func() bool { return !a.busy })
	if a.pendingCompact == nil || !strings.Contains(a.status, "source messages changed") {
		t.Fatal("Accepted summary for different source text")
	}
	data, _ := os.ReadFile(filepath.Join(a.store.Root, f.Path))
	if string(data) != external.Raw {
		t.Fatal("Conflict overwrote external source")
	}
}
