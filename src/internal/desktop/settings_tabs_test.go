package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"chatmark/internal/settings"
)

func TestCompactSettingsResizesAndRestoresPrompt(t *testing.T) {
	a, tt, queue := testApp(t)
	a.preferences.CompactPrompt = "Original prompt."
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return a.settingsOpen })
	if err := tt.Click("Compact"); err != nil {
		t.Fatal(err)
	}
	editor, ok := tt.Find("Compact instructions")
	if !ok || editor.H != 168 {
		t.Fatalf("Unexpected Compact prompt bounds: %+v", editor)
	}
	x, y := editor.X+editor.W-8, editor.Y+editor.H-8
	tt.Press(x, y)
	tt.Move(x, y+64)
	tt.Release(x, y+64)
	if resized, _ := tt.Find("Compact instructions"); resized.H <= editor.H {
		t.Fatalf("Dragging the corner did not resize the prompt: %+v", resized)
	}
	if err := tt.Click("Restore default"); err != nil {
		t.Fatal(err)
	}
	if a.settingsDraft.CompactPrompt != settings.DefaultCompactPrompt {
		t.Fatal("The default prompt was not restored in the draft")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if a.settingsOpen || a.preferences.CompactPrompt != "Original prompt." {
		t.Fatal("Cancel did not preserve the saved prompt")
	}
}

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
	if !hasList || !hasPreview || list.H < 350 || preview.X-list.X-list.W < 10 {
		t.Fatalf("Skills did not use two separate panels: list %+v, preview %+v", list, preview)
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
