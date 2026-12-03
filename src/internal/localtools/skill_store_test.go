package localtools

import (
	"errors"
	"os"
	"path/filepath"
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
