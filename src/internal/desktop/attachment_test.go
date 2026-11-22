package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
)

func TestAttachCopiesTheSelectedFileBeforeSending(t *testing.T) {
	a, tt, queue := testApp(t)
	a.create()
	pump(t, tt, queue, func() bool { return !a.busy })
	source := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(source, []byte("Selected contents"), 0600); err != nil {
		t.Fatal(err)
	}
	a.chooseAttachment(func(options mygo.OpenDialogOptions) ([]string, error) {
		if options.Multiple || options.Directory || options.Message != "Attach a file" || !options.CreateDirectories {
			t.Fatalf("Unexpected attachment dialog options: %+v", options)
		}
		return []string{source}, nil
	})
	pump(t, tt, queue, func() bool { return !a.busy })
	if !a.file.IsDraft() || len(a.pendingAttachments) != 1 || !tt.HasText("file: notes.txt") {
		t.Fatal("Attaching the selected file did not preserve the unsent draft")
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	a.generate("send-only", "")
	pump(t, tt, queue, func() bool { return !a.busy })
	if a.file.IsDraft() || len(a.file.Document.Messages) != 1 || len(a.pendingAttachments) != 0 {
		t.Fatal("Sending did not save the attachment-only message")
	}
	attachments := a.file.Document.Messages[0].Attachments
	if len(attachments) != 1 {
		t.Fatalf("Expected one saved attachment, got %d", len(attachments))
	}
	var attachment workspace.Attachment
	if err := json.Unmarshal(attachments[0], &attachment); err != nil {
		t.Fatal(err)
	}
	data, err := a.store.ReadAttachment(*a.file, attachment)
	if err != nil || string(data) != "Selected contents" || !attachment.Copied {
		t.Fatalf("The selected copy was not saved: %q, %v", data, err)
	}
}
