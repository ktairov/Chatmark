package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/localtools"
)

func TestWorkspaceInstallsCompactOnce(t *testing.T) {
	root := t.TempDir()
	reopen := func() {
		t.Helper()
		if _, _, _, err := loadWorkspace(root, nil); err != nil {
			t.Fatal(err)
		}
	}
	reopen()
	session, err := localtools.Open(root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	items, err := session.SkillCatalog(t.Context())
	if err != nil || len(items) != 1 || items[0].ID != "compact" || items[0].Title != "Compact" {
		t.Fatalf("Skill catalog: %+v, %v", items, err)
	}
	if text, err := session.Guidance(nil); err != nil || text != "" {
		t.Fatalf("Unexpected default guidance: %q, %v", text, err)
	}
	if text, err := session.Guidance([]string{"compact"}); err != nil || !strings.Contains(text, "Markdown handoff") {
		t.Fatalf("Selected guidance: %q, %v", text, err)
	}
	path := filepath.Join(root, ".chatmark", "skills", "compact", "SKILL.md")
	if err := os.WriteFile(path, []byte("Custom skill"), 0600); err != nil {
		t.Fatal(err)
	}
	reopen()
	if data, err := os.ReadFile(path); err != nil || string(data) != "Custom skill" {
		t.Fatalf("Edited skill: %q, %v", data, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	reopen()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Removed skill was reinstalled: %v", err)
	}
}
