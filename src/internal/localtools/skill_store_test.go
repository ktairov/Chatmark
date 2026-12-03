package localtools

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testSkill = "---\nname: Workshop\ndescription: Explain the workshop process.\n---\n\nUse the template."

func TestSkillManagementSharesRevisionsAndCopiesPackages(t *testing.T) {
	workspace := t.TempDir()
	session, err := Open(workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	ctx := t.Context()
	created, err := session.SaveSkill(ctx, "workshop", testSkill, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.SaveSkill(ctx, "workshop", testSkill, ""); !errors.Is(err, ErrSkillExists) {
		t.Fatalf("Expected a duplicate ID conflict: %v", err)
	}
	source := filepath.Join(workspace, filepath.FromSlash(skillBase), "workshop")
	if err := os.WriteFile(filepath.Join(source, "template.txt"), []byte("Package resource"), 0600); err != nil {
		t.Fatal(err)
	}
	updated, err := session.SaveSkill(ctx, "workshop", testSkill+"\nRevised.", created.Revision)
	if err != nil || updated.Revision == created.Revision {
		t.Fatalf("Save failed: %+v, %v", updated, err)
	}
	if _, err := session.SaveSkill(ctx, "workshop", testSkill, created.Revision); err == nil {
		t.Fatal("Overwrote a newer revision")
	}
	if err := session.DuplicateSkill(ctx, "workshop", "workshop-copy"); err != nil {
		t.Fatal(err)
	}
	export := t.TempDir()
	if err := session.ExportSkill(ctx, "workshop-copy", export); err != nil {
		t.Fatal(err)
	}
	if err := session.ImportSkill(ctx, filepath.Join(export, "workshop-copy"), "imported"); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(workspace, filepath.FromSlash(skillBase), "imported", "template.txt"))
	if err != nil || string(content) != "Package resource" {
		t.Fatalf("Package resource was lost: %q, %v", content, err)
	}
	if err := session.TrashSkill("workshop", created.Revision, func(string) error {
		t.Error("Trashed a newer revision")
		return nil
	}); err == nil {
		t.Fatal("Expected stale removal to fail")
	}
}

func TestSkillToolsRespectWritePermissionAndDoNotActivate(t *testing.T) {
	s, err := Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	call := func(tool string, arguments map[string]string) string {
		t.Helper()
		raw, _ := json.Marshal(arguments)
		result, err := s.Call(t.Context(), tool, raw)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	raw, _ := json.Marshal(map[string]string{"id": "workshop", "markdown": testSkill})
	if _, err := s.Call(t.Context(), "create_skill", raw); err == nil {
		t.Fatal("Created a skill without write access")
	}
	s.AllowChanges = true
	call("create_skill", map[string]string{"id": "workshop", "markdown": testSkill})
	if list := call("list_skills", map[string]string{"query": "workshop"}); !strings.Contains(list, "Workshop") || strings.Contains(list, "Use the template") {
		t.Fatalf("Unexpected catalog result: %s", list)
	}
	var current SkillDocument
	if err := json.Unmarshal([]byte(call("read_skill", map[string]string{"id": "workshop"})), &current); err != nil || current.Markdown != testSkill {
		t.Fatalf("Unexpected read result: %+v, %v", current, err)
	}
	if len(s.loaded) > 0 {
		t.Fatal("Reading the skill activated it")
	}
	if _, err := s.Call(t.Context(), "update_skill", raw); err == nil {
		t.Fatal("Updated without a revision")
	}
	call("update_skill", map[string]string{"id": "workshop", "markdown": testSkill + "\nUpdated.", "expected_revision": current.Revision})
	s.Protected = true
	if _, err := s.Call(t.Context(), "create_skill", raw); err == nil || !strings.Contains(err.Error(), "not authorized") {
		t.Fatalf("Unexpected access in a protected chat: %v", err)
	}
}

func TestSkillMarkdownKeepsCustomFrontmatter(t *testing.T) {
	original := "---\nname: Workshop\ndescription: Check drafts.\ncustom:\n  tags: [drafts]\n---\n\nOriginal instructions."
	edited, err := SkillMarkdown(original, "Workshop: review", "Check drafts.\nPreserve the examples.", "Revised instructions.")
	if err != nil {
		t.Fatal(err)
	}
	skill, err := decodeSkill("workshop", edited)
	if err != nil || skill.Title != "Workshop: review" || skill.Instructions != "Revised instructions." ||
		!strings.Contains(edited, "tags: [drafts]") {
		t.Fatalf("Unexpected edited skill: %+v, %v", skill, err)
	}
}
