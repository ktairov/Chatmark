package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSkillSettingsUsesSeparatePanelsWithoutDefaults(t *testing.T) {
	a, tt, queue := testApp(t)
	skills := filepath.Join(a.store.Root, ".chatmark", "skills")
	folder := filepath.Join(skills, "demo")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "SKILL.md"), []byte("---\nname: Demo skill\ndescription: Inspect a sample document\n---\nRead the sample."), 0600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(skills, "config.json")
	if err := os.WriteFile(config, []byte(`{"default_skill_ids":["missing"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Settings")
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	click("Skills")
	settle := func() {
		t.Helper()
		pump(t, tt, queue, func() bool { return !a.settingsResources.loading })
	}
	settle()
	list, hasList := tt.Find("Skill list")
	preview, hasPreview := tt.Find("Skill preview")
	if !hasList || !hasPreview || list.H < 350 || preview.X-list.X-list.W < 10 || list.Y != preview.Y || list.H != preview.H {
		t.Fatalf("Skills did not use two separate panels: list %+v, preview %+v", list, preview)
	}
	row, ok := tt.Find("Demo skill")
	if !ok || row.X-list.X != list.X+list.W-row.X-row.W {
		t.Fatalf("List without overflow has asymmetric row insets: list %+v, row %+v", list, row)
	}
	if _, ok := tt.Find("Default · Demo skill"); ok {
		t.Fatal("Unexpected default skill control")
	}
	click("Demo skill")
	if !tt.HasText("Folder ID: demo") || !tt.HasText("Read the sample.") {
		t.Fatalf("The selected skill was not previewed: %v", tt.Texts())
	}
	tt.SetSize(750, 800)
	list, _ = tt.Find("Skill list")
	preview, _ = tt.Find("Skill preview")
	if preview.X != list.X || preview.Y < list.Y+list.H+10 {
		t.Fatalf("Skill panels did not stack in the narrow window: list %+v, preview %+v", list, preview)
	}
}

func TestSkillSettingsCreatesAndEditsSkill(t *testing.T) {
	a, tt, queue := testApp(t)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	typeInto := func(label, text string) {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(text)
	}

	click("Settings")
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	click("Skills")
	pump(t, tt, queue, func() bool { return !a.settingsResources.loading })
	click("New skill")
	typeInto("Skill ID", "review")
	typeInto("SKILL.md", "---\nname: Review\ndescription: Check a draft.\n---\n\nReport concrete issues.")
	click("Save skill")
	pump(t, tt, queue, func() bool { return !a.busy && !a.settingsResources.loading })
	if !tt.HasText("Report concrete issues.") {
		t.Fatal("New skill did not appear in the preview")
	}

	click("Edit skill")
	pump(t, tt, queue, func() bool { return !a.busy })
	typeInto("SKILL.md", "---\nname: Draft review\ndescription: Check a draft.\n---\n\nReport concrete issues.")
	click("Save skill")
	pump(t, tt, queue, func() bool { return !a.busy && !a.settingsResources.loading })
	if !tt.HasText("Draft review") || !tt.HasText("Folder ID: review") {
		t.Fatal("Editing the name changed or hid the skill ID")
	}
}
