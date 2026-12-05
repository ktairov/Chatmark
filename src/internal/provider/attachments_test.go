package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
)

func TestAttachmentContextDoesNotReadImportedLinks(t *testing.T) {
	store, _ := workspace.Open(t.TempDir())
	f, err := store.Create("Attachments")
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "private.txt")
	if err = os.WriteFile(source, []byte("external private content"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err = store.AppendWithAttachments(f, conversation.NewMessage("user", "Linked"), []string{source}, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(t.TempDir(), "photo.png")
	if err = os.WriteFile(image, []byte("\x89PNG\r\n\x1a\nfixture"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err = store.AppendWithAttachments(f, conversation.NewMessage("user", "Copied"), []string{image}, true, "", "")
	if err != nil {
		t.Fatal(err)
	}
	context, err := ContextWithAttachments(store, f, f.Document)
	if err != nil || len(context) != 2 || len(context[1].Images) != 1 || context[0].Content != "Linked" {
		t.Fatalf("Unexpected attachment context: %+v %v", context, err)
	}
	for _, kind := range []string{"openai", "ollama"} {
		wire, err := json.Marshal(wireMessages(kind, context))
		if err != nil {
			t.Fatal(err)
		}
		expected := "data:image/png;base64,"
		if kind == "ollama" {
			expected = `"images":[`
		}
		if !strings.Contains(string(wire), expected) || strings.Contains(string(wire), "external private content") {
			t.Fatalf("Incorrect attachment wire format for %s", kind)
		}
	}
}

func TestAttachmentOwnershipSurvivesContextFiltering(t *testing.T) {
	store, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file, err := store.Create("Context ownership")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"excluded", "included"} {
		path := filepath.Join(t.TempDir(), text+".txt")
		if err := os.WriteFile(path, []byte(text+" attachment"), 0600); err != nil {
			t.Fatal(err)
		}
		file, err = store.AppendWithAttachments(file, conversation.NewMessage("user", text), []string{path}, true, "", "")
		if err != nil {
			t.Fatal(err)
		}
	}
	doc := file.Document
	doc.System = "Instructions"
	doc.Context.IncludeSystem = true
	doc.Context.Excluded = []string{doc.Messages[0].ID}
	doc.Messages = append([]conversation.Message{conversation.NewMessage("summary", "Summary")}, doc.Messages...)
	messages, err := ContextWithAttachments(store, file, doc)
	if err != nil || len(messages) != 3 {
		t.Fatalf("Context: %+v %v", messages, err)
	}
	if messages[0].Content != "Instructions" || messages[1].Content != "Summary" || !strings.Contains(messages[2].Content, "included attachment") || strings.Contains(messages[2].Content, "excluded attachment") {
		t.Fatalf("Attachments lost their source: %+v", messages)
	}
}
