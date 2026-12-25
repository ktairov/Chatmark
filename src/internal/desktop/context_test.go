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

func TestFirstMessageRenamesBranchAndKeepsItOpen(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Branch reply\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = server.URL
	fork := conversation.NewMessage("assistant", "Original discussion")
	source, err := a.store.Append(*a.file, fork)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &source
	a.branchAt(fork.ID)
	pump(t, tt, queue, func() bool { return !a.busy() })
	branch := *a.file
	a.draft = "# New **topic**\n\nA different question"
	a.send()
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file.Path == branch.Path || a.file.Document.Meta.Title != "New topic" ||
		a.file.Document.Meta.ID != branch.Document.Meta.ID || !tt.HasText("New topic") {
		t.Fatalf("Unexpected branch after sending: %s (%s)", a.file.Document.Meta.Title, a.file.Path)
	}
	for _, entry := range a.entries {
		if entry.Path == branch.Path {
			t.Fatal("The previous branch path is still visible in the sidebar")
		}
	}
	current, err := a.store.Read(a.file.Path)
	if err != nil || len(current.Document.Messages) != 3 || current.Document.Messages[2].Content != "Branch reply" ||
		current.Document.Meta.ForkID == nil || *current.Document.Meta.ForkID != fork.ID {
		t.Fatalf("The renamed branch lost its parent link or response: %v", err)
	}
	a.draft = "A later question"
	a.generate("send-only", "")
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file.Document.Meta.Title != "New topic" {
		t.Fatal("A later message renamed the branch again")
	}
}

func TestLegacyCompactControlsRestoreSources(t *testing.T) {
	a, tt, queue := testApp(t)
	m := conversation.NewMessage("user", "Original source λ")
	other := conversation.NewMessage("assistant", "Reply λ")
	f, err := a.store.Append(*a.file, m, other)
	if err != nil {
		t.Fatal(err)
	}
	f, err = a.store.Mutate(f, func(d conversation.Document) (conversation.Document, error) {
		return d.Compact([]string{m.ID, other.ID}, conversation.NewMessage("summary", "Faithful summary λ"))
	})
	if err != nil {
		t.Fatal(err)
	}
	a.file = &f
	tt.Frame()
	context, err := provider.Context(a.file.Document)
	if err != nil || len(context) != 1 || context[0].Content != "Faithful summary λ" {
		t.Fatal("Provider context still includes compacted originals")
	}
	if err := tt.Click("Restore range"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.file.Document.Messages) != 2 || a.file.Document.Messages[0].Content != m.Content || a.file.Document.Messages[0].State != "active" {
		t.Fatal("Restore range did not restore the original")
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
	pump(t, tt, queue, func() bool { return !a.busy() })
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
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.file.Document.Context.Excluded) != 0 {
		t.Fatal("Undo did not restore context membership")
	}
	a.branchAt(u.ID)
	pump(t, tt, queue, func() bool { return !a.busy() })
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
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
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
	pump(t, tt, queue, func() bool { return !a.busy() })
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
