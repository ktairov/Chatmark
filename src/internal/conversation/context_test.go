package conversation

import (
	"reflect"
	"strings"
	"testing"
)

func TestContextTogglePreservesQuotedMarkersAndUnknownFields(t *testing.T) {
	d, _ := New("Context")
	d.Raw = strings.Replace(d.Raw, `"include_summaries":true`, `"future":{"keep":true},"include_summaries":true`, 1)
	m := NewMessage("user", "```md\n<!-- chatmark:context {\"include_system_prompt\":false} -->\n```")
	d, _ = d.Append(m)
	next, err := d.ToggleContext(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Context.Excluded) != 1 || !next.Context.IncludeSystem || !strings.Contains(next.Raw, `"future":{"keep":true}`) || strings.Contains(next.Raw, `"skill_ids":null`) {
		t.Fatal("Context edit lost fields or changed quoted markers")
	}
	undo, err := NewUndoChange(d, next).Apply(next)
	if err != nil || len(undo.Context.Excluded) != 0 {
		t.Fatalf("Context undo: %v", err)
	}
	if undo.Messages[0].Content != m.Content {
		t.Fatal("Context update changed message content")
	}
}

func TestCompactRangeIsReversibleAndPreservesRawMetadata(t *testing.T) {
	d, _ := New("Compact")
	u, a := NewMessage("user", "Question λ"), NewMessage("assistant", "Answer λ")
	hidden := NewMessage("note", "Deleted secret")
	hidden.State = "deleted"
	d, _ = d.Append(u, hidden, a)
	d.Raw = strings.Replace(d.Raw, `"role":"user"`, `"future":{"keep":true},"role":"user"`, 1)
	d, _ = Parse(d.Raw)
	before := d
	summary := NewMessage("summary", "Summary λ")
	prompt := "Keep details"
	summary.CompactPrompt = &prompt
	compacted, err := d.Compact([]string{u.ID, a.ID}, summary)
	if err != nil {
		t.Fatal(err)
	}
	if len(compacted.Messages) != 4 || compacted.Messages[0].Role != "summary" || compacted.Messages[1].State != "compacted" || compacted.Messages[2].State != "deleted" || len(compacted.Messages[0].SourceIDs) != 2 {
		t.Fatal("Incorrect compact graph")
	}
	if !strings.Contains(compacted.Raw, `"future":{"keep":true}`) {
		t.Fatal("Compact dropped unknown metadata")
	}
	restored, err := compacted.RestoreCompact(summary.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before.Messages, restored.Messages) {
		t.Fatalf("Restore did not recover the source messages: %+v", restored.Messages)
	}
	for _, ids := range [][]string{{a.ID, u.ID}, {u.ID, u.ID}, {hidden.ID}, {"missing"}} {
		if _, err := before.CompactPositions(ids); err == nil {
			t.Fatal("Accepted invalid compact range")
		}
	}
}

func TestCompactRetainsExactIndentedSourceBody(t *testing.T) {
	d, _ := New("Indented source")
	m := NewMessage("user", "    indented code λ\n\nA paragraph")
	d, _ = d.Append(m)
	summary := NewMessage("summary", "Summary")
	compacted, err := d.Compact([]string{m.ID}, summary)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(compacted.Raw, "-->\n    indented code λ\n\nA paragraph\n\n<!-- /chatmark:message -->") {
		t.Fatal("Compact rewrote source indentation")
	}
	restored, err := compacted.RestoreCompact(summary.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(restored.Raw, "-->\n    indented code λ") {
		t.Fatal("Restore lost original body bytes")
	}
}

func TestNestedCompactAndBranchAtSummaryKeepRestorableSources(t *testing.T) {
	d, _ := New("Parent")
	u, a, last := NewMessage("user", "Question"), NewMessage("assistant", "Answer"), NewMessage("user", "Later")
	d, _ = d.Append(u, a)
	inner := NewMessage("summary", "Inner summary")
	d, err := d.Compact([]string{u.ID, a.ID}, inner)
	if err != nil {
		t.Fatal(err)
	}
	d, _ = d.Append(last)
	outer := NewMessage("summary", "Outer summary")
	d, err = d.Compact([]string{inner.ID, last.ID}, outer)
	if err != nil {
		t.Fatal(err)
	}
	branch, err := d.Branch(outer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if branch.Meta.ID == d.Meta.ID || branch.Meta.ParentID == nil || *branch.Meta.ParentID != d.Meta.ID || branch.Meta.ForkID == nil || *branch.Meta.ForkID != outer.ID || len(branch.Messages) != 5 {
		t.Fatal("Branch lost source graph or identity")
	}
	branch, err = branch.RestoreCompact(outer.ID)
	if err != nil {
		t.Fatal(err)
	}
	branch, err = branch.RestoreCompact(inner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(branch.Messages) != 3 || branch.Messages[0].Content != u.Content || branch.Messages[2].Content != last.Content {
		t.Fatal("Nested restore lost messages")
	}
	if d.Messages[0].ID != outer.ID {
		t.Fatal("Branch mutated parent")
	}
}

func TestBranchPrunesFutureContextAndTaskJournal(t *testing.T) {
	d, _ := New("Parent")
	u, a, last := NewMessage("user", "Branch here λ"), NewMessage("assistant", "Answer"), NewMessage("user", "Future")
	d, _ = d.Append(u, a, last)
	ctx := d.Context
	ctx.Excluded = []string{last.ID}
	d, _ = d.WithContext(ctx)
	d.Raw = strings.Replace(d.Raw, "<!-- chatmark:context ", "<!-- chatmark:task-run {\"id\":\"old\"} -->\n<!-- chatmark:context ", 1)
	d, _ = Parse(d.Raw)
	branch, err := d.Branch(u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(branch.Messages) != 1 || len(branch.Context.Excluded) != 0 || strings.Contains(branch.Raw, "chatmark:task-run") || branch.Meta.Title != "Branch here λ" {
		t.Fatal("Branch copied future context or journal")
	}
}
