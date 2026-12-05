package desktop

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestAttachCopiesTheSelectedFileBeforeSending(t *testing.T) {
	a, tt, queue := testApp(t)
	a.create()
	pump(t, tt, queue, func() bool { return !a.busy() })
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
	pump(t, tt, queue, func() bool { return !a.busy() })
	if !a.file.IsDraft() || len(a.pendingAttachments) != 1 || !tt.HasText("file: notes.txt") {
		t.Fatal("Attaching the selected file did not preserve the unsent draft")
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	a.generate("send-only", "")
	pump(t, tt, queue, func() bool { return !a.busy() })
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

func TestComposerPastesImageWithOrWithoutText(t *testing.T) {
	for _, text := range []string{"", "Image caption"} {
		a, tt, queue := testApp(t)
		var pngData bytes.Buffer
		if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("Message"); err != nil {
			t.Fatal(err)
		}
		tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pngData.Bytes()), transfer.Bytes(transfer.Text, []byte(text)))))
		tt.Key(ui.Cmd, ui.KeyV)
		if len(a.pendingAttachments) != 1 || a.draft != text || !tt.HasText("image: Pasted image.png") {
			t.Fatalf("Paste did not keep the image and text: %q, %v", a.draft, tt.Texts())
		}
		a.generate("send-only", "")
		pump(t, tt, queue, func() bool { return !a.busy() })
		m := a.file.Document.Messages[0]
		var asset workspace.Attachment
		if len(m.Attachments) != 1 || json.Unmarshal(m.Attachments[0], &asset) != nil || m.Content != text {
			t.Fatalf("Unexpected saved message: %+v", m)
		}
		saved, err := a.store.ReadAttachment(*a.file, asset)
		if err != nil || !asset.Copied || asset.Kind != "image" || !bytes.Equal(saved, pngData.Bytes()) {
			t.Fatalf("Pasted image was not saved as a copied attachment: %+v, %v", asset, err)
		}
	}
}

func TestAttachmentOnlyDraftSurvivesChatSwitch(t *testing.T) {
	for _, published := range []bool{false, true} {
		name := "unpublished"
		if published {
			name = "published"
		}
		t.Run(name, func(t *testing.T) {
			a, tt, queue := testApp(t)
			other, err := a.store.Create("Other chat")
			if err != nil {
				t.Fatal(err)
			}
			if !published {
				a.create()
				pump(t, tt, queue, func() bool { return !a.busy() })
			}
			original := *a.file
			path := filepath.Join(t.TempDir(), "notes.txt")
			if err := os.WriteFile(path, []byte("Original contents"), 0600); err != nil {
				t.Fatal(err)
			}
			attachment, err := workspace.PrepareAttachment(path)
			if err != nil {
				t.Fatal(err)
			}
			a.addPendingAttachment(attachment)
			a.open(other.Path)
			pump(t, tt, queue, func() bool { return a.openingChat == nil })
			if a.file.Path != other.Path || a.hasDraft() || a.canClose() {
				t.Fatal("The pending attachment should belong only to the original conversation")
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if published {
				a.open(original.Path)
				pump(t, tt, queue, func() bool { return a.openingChat == nil })
			} else {
				a.create()
				tt.Frame()
			}
			if a.file.Document.Meta.ID != original.Document.Meta.ID || len(a.pendingAttachments) != 1 || !tt.HasText("file: notes.txt") {
				t.Fatal("Returning to the original conversation did not restore its attachment")
			}
			a.generate("send-only", "")
			pump(t, tt, queue, func() bool { return !a.busy() })
			msg := a.file.Document.Messages[0]
			var stored workspace.Attachment
			if len(msg.Attachments) != 1 || json.Unmarshal(msg.Attachments[0], &stored) != nil {
				t.Fatalf("Unexpected message attachments: %v", msg.Attachments)
			}
			data, err := a.store.ReadAttachment(*a.file, stored)
			if err != nil || string(data) != "Original contents" || !a.canClose() {
				t.Fatalf("The original attachment was not saved or the draft was not cleared: %q, %v", data, err)
			}
		})
	}
}
