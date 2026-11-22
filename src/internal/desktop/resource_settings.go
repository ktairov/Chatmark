package desktop

import (
	"context"
	"slices"
	"strings"

	"chatmark/internal/localtools"
	"github.com/egoist/mygo/ui"
)

type settingsResources struct {
	section, selected, query, scope string
	items                           []localtools.CatalogItem
	defaults                        []string
	loading                         bool
	memoryEdit                      *memoryDraft
	memoryDelete                    *localtools.CatalogItem
}

func (a *app) loadSettingsResources(section string) {
	if section != "Skills" && section != "Memory" {
		return
	}
	if a.settingsResources == nil || a.settingsResources.section != section {
		a.settingsResources = &settingsResources{section: section, scope: "All"}
	}
	view := a.settingsResources
	if a.store == nil || view.loading {
		return
	}
	view.loading = true
	root := a.store.Root
	go func() {
		var items []localtools.CatalogItem
		var defaults []string
		session, err := localtools.Open(root, "")
		if err == nil {
			defer session.Close()
			if section == "Skills" {
				items, err = session.SkillCatalog(context.Background())
				if err == nil {
					defaults, err = session.DefaultSkills()
				}
			} else {
				items, err = session.MemoryCatalog(context.Background())
			}
		}
		a.update(func() {
			view.loading = false
			if !a.settingsOpen || a.settingsSection != section || a.settingsResources != view {
				return
			}
			if err != nil {
				a.settingsError = err.Error()
				return
			}
			view.items, view.defaults = items, defaults
			if section == "Memory" && len(items) > 0 && view.selected == "" {
				view.selected = items[0].ID
			}
		})
	}()
}

func (a *app) resourceHeaderActions(c *ui.Context, disabled bool) {
	view := a.settingsResources
	if view == nil {
		return
	}
	folder := "memory"
	if view.section == "Skills" {
		folder = "skills"
	}
	if a.settingsAction(c, "Refresh", iconRefresh, disabled || view.loading || view.memoryEdit != nil || a.store == nil).Clicked() {
		a.loadSettingsResources(view.section)
	}
	if a.settingsAction(c, "Open in Finder", iconFolderOpen, disabled || a.store == nil).Clicked() {
		a.openWorkspaceResource(folder, true)
	}
}

func (a *app) resourceSettings(c *ui.Context, disabled bool) {
	view := a.settingsResources
	if view == nil {
		return
	}
	skills := view.section == "Skills"
	help := "Explicitly saved facts, decisions and preferences for this workspace."
	if skills {
		help = "Copy a standard SKILL.md folder into this workspace, then refresh the list."
	}
	a.settingsHint(c, help)
	ui.Divider(c)
	if !skills {
		a.settingsHint(c, "Memory changes apply immediately.")
		filterDisabled := disabled || view.memoryEdit != nil
		c.Key("search-memory")
		textControl(c, a.t("Search memory"), &view.query).Placeholder(a.t("Search title, tags or text")).FillWidth().Disabled(filterDisabled)
		c.Key("memory-scope")
		namedSelect(c, a.t("Scope"), &view.scope, []string{"All", "Workspace", "Conversation"}, filterDisabled, func(scope string) string {
			if scope == "All" {
				return a.t("All scopes")
			}
			return a.t(scope)
		}).FillWidth()
	}
	t := c.Theme()
	ui.Row(c).FillWidth().MinHeight(230).Border(1, t.Border).Radius(8).Children(func() {
		ui.Column(c).Width(195).MinWidth(0).AlignSelf(ui.Stretch).Padding(8).Gap(4).BorderEndWidth(1).BorderColor(t.Border).Children(func() {
			shown := 0
			for _, item := range view.items {
				if !skills && (view.scope != "All" && !strings.EqualFold(view.scope, item.Scope) ||
					!strings.Contains(strings.ToLower(item.Title+" "+strings.Join(item.Tags, " ")+" "+item.Content), strings.ToLower(view.query))) {
					continue
				}
				shown++
				button := ui.ButtonBase(c).Key(item.ID).Label(item.Title).FillWidth().Padding(8).Radius(6).Justify(ui.Start).
					Disabled(disabled || view.loading || view.memoryEdit != nil)
				if button.Hovered() || item.ID == view.selected {
					button.Background(t.Selection)
				}
				button.Children(func() {
					ui.Column(c).FillWidth().Gap(3).Children(func() {
						ui.Text(c, item.Title).FontSize(13).FontWeight(650).MinWidth(0)
						label := item.Description
						if !skills {
							label = a.t(item.Scope)
							if len(item.Tags) > 0 {
								label += " · " + strings.Join(item.Tags, ", ")
							}
						}
						ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
					})
				})
				if button.Clicked() && view.selected != item.ID {
					view.selected = item.ID
					view.memoryEdit = nil
				}
			}
			if shown == 0 {
				empty := "No memories yet. Ask the model to remember a fact or decision with Tools enabled."
				if skills {
					empty = "No skills yet. Open the folder in Finder to add one."
				} else if len(view.items) > 0 {
					empty = "No matching memories."
				}
				a.settingsHint(c, empty)
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).AlignSelf(ui.Stretch).Padding(12).Gap(8).Children(func() {
			index := slices.IndexFunc(view.items, func(item localtools.CatalogItem) bool { return item.ID == view.selected })
			if index < 0 {
				if skills {
					a.settingsHint(c, "Select a skill to read its SKILL.md.")
				} else {
					a.settingsHint(c, "Select a memory to view its content.")
				}
				return
			}
			item := view.items[index]
			if !skills {
				a.memorySettingsDetails(c, view, item, disabled || view.loading)
				return
			}
			ui.Text(c, item.Title).FontSize(15).FontWeight(650)
			ui.Text(c, item.Description).FontSize(12).TextColor(t.TextMuted)
			chosen := slices.Contains(view.defaults, item.ID)
			if ui.Checkbox(c, &chosen, a.t("Use by default in new conversations")).Disabled(disabled || view.loading || item.Content == "").Changed() {
				a.changeDefaultSkill(view, item.ID, chosen)
			}
			ui.Text(c, item.Content).FontSize(13).FillWidth().Selectable()
		})
	})
}

func (a *app) changeDefaultSkill(view *settingsResources, id string, enabled bool) {
	ids := slices.Clone(view.defaults)
	if enabled {
		ids = append(ids, id)
	} else {
		ids = slices.DeleteFunc(ids, func(current string) bool { return current == id })
	}
	root := a.store.Root
	view.loading = true
	go func() {
		session, err := localtools.Open(root, "")
		if err == nil {
			defer session.Close()
			err = session.SaveDefaultSkills(context.Background(), ids)
		}
		a.update(func() {
			view.loading = false
			if err != nil {
				a.settingsError = err.Error()
			} else {
				view.defaults, a.settingsError = ids, ""
			}
		})
	}()
}
