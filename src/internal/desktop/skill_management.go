package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"chatmark/internal/localtools"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type skillEdit struct {
	mode, id, source, problem string
	saved                     localtools.SkillDocument
	title, description, body  string
}

func (a *app) skillSettingsHeader(c *ui.Context, view *settingsResources, disabled bool) {
	disabled = disabled || view.loading || a.store == nil || view.skillEdit != nil
	ui.Row(c).FillWidth().Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.t("Skills")).Grow(1).FontSize(18).FontWeight(650)
		if a.settingsAction(c, "New skill", iconPlus, disabled).Clicked() {
			view.skillEdit = &skillEdit{mode: "New skill"}
		}
		if a.settingsAction(c, "Import skill", iconImport, disabled).Clicked() {
			a.chooseSkillFolder(view, "")
		}
		if iconButton(c, a.t("Refresh"), iconRefresh).Disabled(disabled).Clicked() {
			a.loadSettingsResources("Skills")
		}
		if iconButton(c, a.t("Open in Finder"), iconFolderOpen).Disabled(disabled).Clicked() {
			a.openWorkspaceResource("skills", true)
		}
	})
	label := a.t("Search skills")
	textControl(c, label, &view.query).Placeholder(label).FillWidth().Height(33).FontSize(13).Disabled(disabled)
}

func (a *app) skillActions(c *ui.Context, view *settingsResources, item localtools.CatalogItem, disabled bool) {
	ui.Row(c).FillWidth().Wrap().Gap(5).Children(func() {
		if a.settingsAction(c, "Edit skill", iconEdit, disabled).FontSize(11).Clicked() {
			edit := &skillEdit{mode: "Edit skill", id: item.ID}
			view.skillEdit = edit
			var doc localtools.SkillDocument
			a.runSkillChange(view, edit, func(s *localtools.Session) error {
				var err error
				doc, err = s.ReadSkill(item.ID)
				return err
			}, func() {
				edit.saved = doc
				edit.title, edit.description, edit.body = doc.Title, doc.Description, doc.Instructions
			})
		}
		if a.settingsAction(c, "Duplicate skill", iconCopy, disabled).FontSize(11).Clicked() {
			view.skillEdit = &skillEdit{mode: "Duplicate skill", id: item.ID + "-copy", source: item.ID}
		}
		if a.settingsAction(c, "Export skill", iconImport, disabled).FontSize(11).Clicked() {
			a.chooseSkillFolder(view, item.ID)
		}
		if a.settingsAction(c, "Delete skill", iconTrash, disabled).FontSize(11).Clicked() {
			view.skillEdit = &skillEdit{mode: "Delete skill", id: item.ID, source: item.Title, saved: localtools.SkillDocument{Revision: item.Revision}}
		}
	})
}

func (a *app) loadSkillFiles(view *settingsResources, id string) {
	view.skillFiles, view.skillFilesError = nil, ""
	if id == "" || a.store == nil || !slices.ContainsFunc(view.items, func(item localtools.CatalogItem) bool {
		return item.ID == id && item.Revision != ""
	}) {
		return
	}
	root := a.store.Root
	go func() {
		var files []string
		session, err := localtools.Open(root, "")
		if err == nil {
			defer session.Close()
			files, err = session.SkillFiles(context.Background(), id)
		}
		a.update(func() {
			if a.settingsResources != view || view.selected != id || a.store == nil || a.store.Root != root {
				return
			}
			if err != nil {
				view.skillFilesError = err.Error()
			} else {
				view.skillFiles = slices.DeleteFunc(files, func(name string) bool { return name == "SKILL.md" })
			}
		})
	}()
}

func (a *app) chooseSkillFolder(view *settingsResources, exportingID string) {
	mode := "Import skill"
	if exportingID != "" {
		mode = "Export skill"
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: a.t(mode), Directory: true, CreateDirectories: exportingID != ""})
	if err != nil {
		a.settingsError = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	if exportingID == "" {
		view.skillEdit = &skillEdit{mode: mode, id: filepath.Base(paths[0]), source: paths[0]}
		return
	}
	a.runSkillChange(view, nil, func(s *localtools.Session) error {
		return s.ExportSkill(context.Background(), exportingID, paths[0])
	}, nil)
}

func (a *app) skillManagementDialog(c *ui.Context, view *settingsResources) {
	edit := view.skillEdit
	if edit == nil {
		return
	}
	disabled := a.busy()
	close := func() { view.skillEdit = nil }
	action := "Save skill"
	if edit.mode == "Import skill" || edit.mode == "Duplicate skill" {
		action = edit.mode
	}
	a.dialog(c, a.t(edit.mode), 590, 0, disabled, close, func() {
		ui.Scroll(c).FillWidth().MaxHeight(450).Children(func() {
			dialogBody(c, func() {
				switch edit.mode {
				case "Delete skill":
					ui.Text(c, edit.source).FillWidth().FontSize(15).Bold()
					a.settingsHint(c, "Move this skill and its package files to the Trash?")
				case "Import skill", "Duplicate skill":
					field(c, a.t("Skill ID"), &edit.id, disabled, false)
					a.settingsHint(c, "Choose a unique folder ID for this skill.")
				default:
					if edit.mode == "New skill" {
						field(c, a.t("Skill ID"), &edit.id, disabled, false)
					} else {
						a.settingsHint(c, a.t("Folder ID:")+" "+edit.id)
					}
					field(c, a.t("Skill name"), &edit.title, disabled, false)
					field(c, a.t("Description"), &edit.description, disabled, false)
					label := a.t("Markdown instructions")
					formLabel(c, label)
					textAreaControl(c, label, &edit.body, 215).Font("monospace").FontSize(13).Disabled(disabled)
				}
				if edit.problem != "" {
					ui.Text(c, a.t(edit.problem)).FillWidth().FontSize(12).TextColor(c.Theme().Danger)
				}
			})
		})
		if edit.mode == "Delete skill" {
			a.destructiveDialogFooter(c, a.t("Move to Trash"), disabled, disabled || strings.TrimSpace(edit.id) == "", close, func() {
				a.saveSkillChange(view, edit)
			})
			return
		}
		dialogFooter(c, func() {
			if a.dialogActionButton(c, a.t("Cancel"), "").Disabled(disabled).Clicked() {
				close()
			}
			unavailable := strings.TrimSpace(edit.id) == "" || edit.mode == "Edit skill" && edit.saved.Revision == ""
			if edit.mode == "New skill" || edit.mode == "Edit skill" {
				unavailable = unavailable || strings.TrimSpace(edit.title) == "" || strings.TrimSpace(edit.description) == "" || strings.TrimSpace(edit.body) == ""
			}
			if a.dialogActionButton(c, a.t(action), "primary").Disabled(disabled || unavailable).Clicked() {
				a.saveSkillChange(view, edit)
			}
		})
	})
}

func (a *app) saveSkillChange(view *settingsResources, edit *skillEdit) {
	id := strings.TrimSpace(edit.id)
	input := *edit
	trash := a.trash
	if trash == nil {
		trash = mygo.Shell.TrashItem
	}
	a.runSkillChange(view, edit, func(s *localtools.Session) error {
		ctx := context.Background()
		switch input.mode {
		case "Delete skill":
			return s.TrashSkill(id, input.saved.Revision, trash)
		case "Import skill":
			return s.ImportSkill(ctx, input.source, id)
		case "Duplicate skill":
			return s.DuplicateSkill(ctx, input.source, id)
		default:
			markdown, err := localtools.SkillMarkdown(input.saved.Markdown, input.title, input.description, input.body)
			if err != nil {
				return err
			}
			_, err = s.SaveSkill(ctx, id, markdown, input.saved.Revision)
			return err
		}
	}, func() {
		view.selected, view.skillEdit = id, nil
		a.loadSettingsResources("Skills")
		a.refreshComposerSkills()
	})
}

func (a *app) runSkillChange(view *settingsResources, edit *skillEdit, work func(*localtools.Session) error, done func()) {
	if a.store == nil || a.busy() {
		return
	}
	root := a.store.Root
	if edit != nil {
		edit.problem = ""
	}
	a.settingsError = ""
	a.ioBusy = true
	go func() {
		session, err := localtools.Open(root, "")
		if err == nil {
			defer session.Close()
			err = work(session)
		}
		a.update(func() {
			a.ioBusy = false
			if err != nil {
				message := err.Error()
				if errors.Is(err, localtools.ErrSkillExists) {
					message = "A skill with this ID already exists. Choose a different ID."
				}
				if edit != nil {
					edit.problem = message
				} else {
					a.settingsError = message
				}
				return
			}
			if done != nil {
				done()
			}
		})
	}()
}
