package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
)

func TestImportPausesTasksPreservesHistoryAndRejectsDuplicateIDs(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := conversation.ID()
	source := func() (string, conversation.TaskRun) {
		t.Helper()
		doc, err := conversation.New("Scheduled source")
		if err != nil {
			t.Fatal(err)
		}
		task := conversation.Task{ID: id, Name: "Report", ConversationID: doc.Meta.ID, Prompt: "Report", ProviderID: "fixture", Model: "test",
			Schedule: conversation.Schedule{Frequency: "daily", Time: "09:00"}, Enabled: true}
		doc, err = doc.WithTask(id, &task)
		if err != nil {
			t.Fatal(err)
		}
		run := conversation.TaskRun{TaskID: id, ID: conversation.ID(), StartedAt: conversation.Now(), FinishedAt: conversation.String(conversation.Now()), Status: "completed"}
		doc, err = doc.WithTaskRun(run)
		if err != nil {
			t.Fatal(err)
		}
		raw := strings.Replace(doc.Raw, "enabled: true", "enabled: true\n      future_task_field: retained", 1)
		raw = strings.Replace(raw, "conversation_id: "+doc.Meta.ID, "conversation_id: old-owner", 1)
		path := filepath.Join(t.TempDir(), "export.md")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		return path, run
	}
	path, run := source()
	file, err := store.Import(path)
	if err != nil {
		t.Fatal(err)
	}
	var task conversation.Task
	doc := file.Document
	if len(doc.Meta.Tasks) != 1 || doc.Meta.Tasks[0].Decode(&task) != nil || task.Enabled || task.ID != id || task.ConversationID != doc.Meta.ID ||
		!strings.Contains(doc.Raw, "future_task_field: retained") || len(doc.TaskRuns) != 1 || doc.TaskRuns[0].ID != run.ID {
		t.Fatalf("Import did not pause and retain the original task: %+v, %+v", task, doc.TaskRuns)
	}
	duplicate, _ := source()
	if _, err := store.Import(duplicate); err == nil || !strings.Contains(err.Error(), "this ID already exists") {
		t.Fatalf("Duplicate task ID: %v", err)
	}
	entries, err := store.ListAll()
	if err != nil || len(entries) != 1 {
		t.Fatalf("Duplicate import changed the workspace: %+v, %v", entries, err)
	}
}

func TestExportedConversationLargerThanAttachmentLimitCanBeImported(t *testing.T) {
	source, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file, err := source.Create("Large conversation")
	if err != nil {
		t.Fatal(err)
	}
	chunk := strings.Repeat("x", 1<<20)
	messages := make([]conversation.Message, 33)
	for i := range messages {
		messages[i] = conversation.NewMessage("assistant", chunk)
	}
	file, err = source.Append(file, messages...)
	if err != nil {
		t.Fatal(err)
	}
	path, err := source.Export(file, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	destination, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	imported, err := destination.Import(path)
	if err != nil {
		t.Fatal(err)
	}
	if imported.Document.Meta.ID != file.Document.Meta.ID || len(imported.Document.Messages) != len(messages) {
		t.Fatal("Import did not restore the conversation ID and all messages")
	}
	for i, message := range imported.Document.Messages {
		if message.ID != messages[i].ID || message.Content != chunk {
			t.Fatalf("Import changed message %d", i)
		}
	}
}
