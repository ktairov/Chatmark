package desktop

import (
	"encoding/json"
	"strings"
	"testing"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestComposerReferencesOpenSearchAndSend(t *testing.T) {
	a, tt, queue := testApp(t)
	source, err := a.store.Create("Reference source")
	if err != nil {
		t.Fatal(err)
	}
	visible := conversation.NewMessage("user", "Visible note")
	hidden := conversation.NewMessage("assistant", "Excluded note")
	hidden.State = "excluded"
	source, err = a.store.Append(source, visible, hidden)
	if err != nil {
		t.Fatal(err)
	}
	a.refresh()
	pump(t, tt, queue, func() bool { return !a.busy() })

	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Add reference")
	if a.draft != "@" || !tt.HasText("Reference a conversation or message") {
		t.Fatalf("The @ button did not open the reference picker: %q, %v", a.draft, tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if len(a.pendingAttachments) != 1 || a.draft != "" {
		t.Fatalf("Enter did not add the selected conversation: %q, %d", a.draft, len(a.pendingAttachments))
	}
	tt.Type("Read @Reference")
	tt.Key(0, ui.KeyRight)
	pump(t, tt, queue, func() bool { return !a.composerReferences.loading })
	if !tt.HasText("user: Visible note") || tt.HasText("Excluded note") {
		t.Fatalf("Expanding the conversation did not show its visible message: %v", tt.Texts())
	}
	click("user: Visible note")
	if len(a.pendingAttachments) != 2 || a.draft != "Read " {
		t.Fatalf("Selecting a message did not preserve text before the mention: %q, %d", a.draft, len(a.pendingAttachments))
	}

	a.generate("send-only", "")
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.file.Document.Messages) != 1 || len(a.file.Document.Messages[0].Attachments) != 2 {
		t.Fatal("The sent message did not save both references")
	}
	var reference workspace.Attachment
	if err := json.Unmarshal(a.file.Document.Messages[0].Attachments[1], &reference); err != nil {
		t.Fatal(err)
	}
	if reference.Copied || reference.Kind != "message" || reference.Path != source.Document.Meta.ID+"/"+visible.ID {
		t.Fatalf("Unexpected saved reference: %+v", reference)
	}
	messages, err := provider.ContextWithAttachments(a.store, *a.file, a.file.Document)
	if err != nil || len(messages) != 1 {
		t.Fatalf("Building the model context failed: %v, %v", messages, err)
	}
	content := messages[0].Content
	if !strings.Contains(content, "Referenced conversation: Reference source") ||
		!strings.Contains(content, "Referenced message: Reference source") ||
		strings.Count(content, "Visible note") != 2 || strings.Contains(content, "Excluded note") {
		t.Fatalf("Unexpected model context: %q", content)
	}
	click(reference.Name)
	pump(t, tt, queue, func() bool { return a.openingChat == nil })
	if a.file.Document.Meta.ID != source.Document.Meta.ID || !tt.HasText(visible.Content) {
		t.Fatal("Opening the saved reference did not reveal its source")
	}
}
