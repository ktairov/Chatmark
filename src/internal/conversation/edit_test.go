package conversation

import (
	"strings"
	"testing"
)

func TestEditAndUndoPreserveMetadataAndLaterReplies(t *testing.T) {
	d, _ := New("Title")
	u, a := NewMessage("user", "Original λ"), NewMessage("assistant", "Old answer")
	d, _ = d.Append(u, a)
	raw := strings.Replace(d.Raw, `"role":"user"`, `"future":{"nested":[1,2]},"role":"user"`, 1)
	d, _ = Parse(raw)
	edited, err := d.Edit(u.ID, "Edited λ\n```md\n<!-- /chatmark:message -->\n```")
	if err != nil {
		t.Fatal(err)
	}
	if !edited.Messages[1].Inconsistent || !strings.Contains(edited.Raw, `"future":{"nested":[1,2]}`) {
		t.Fatal("Edit lost metadata or inconsistency marker")
	}
	later, _ := edited.Append(NewMessage("assistant", "New answer"))
	undone, err := NewUndoChange(d, edited).Apply(later)
	if err != nil {
		t.Fatal(err)
	}
	if len(undone.Messages) != 3 || undone.Messages[0].Content != u.Content || undone.Messages[1].Inconsistent || undone.Messages[2].Content != "New answer" {
		t.Fatal("Undo removed later messages or failed to restore fields")
	}
	conflicting, _ := edited.Edit(u.ID, "Another edit")
	if _, err := NewUndoChange(d, edited).Apply(conflicting); err == nil {
		t.Fatal("Undo overwrote subsequent edit")
	}
}

func TestRenameAndSummaryHistory(t *testing.T) {
	d, _ := New("Before")
	summary := NewMessage("summary", "Summary")
	d, _ = d.Append(summary)
	title := "После λ"
	next, err := d.Update(&title, nil)
	if err != nil || next.Meta.Title != title {
		t.Fatalf("Rename: %v", err)
	}
	next, err = next.Edit(summary.ID, "New summary")
	if err != nil || len(next.Messages[0].SummaryEdits) != 1 || !strings.Contains(string(next.Messages[0].SummaryEdits[0]), "Summary") {
		t.Fatalf("Summary edit: %v", err)
	}
	if _, err := next.Update(new(string), nil); err == nil {
		t.Fatal("Accepted empty title")
	}
}
