package desktop

import (
	"context"
	"slices"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/localtools"
	"github.com/egoist/mygo/ui"
)

const (
	skillNextReply = "Next reply"
	skillWholeChat = "Whole conversation"
)

type composerSkills struct {
	key, query, problem     string
	visible, loading, focus bool
	ready, refresh          bool
	catalog                 []localtools.CatalogItem
	next                    []string
}

func (a *app) composerSkillsKey() string {
	if a.store == nil || a.file == nil {
		return ""
	}
	return a.store.Root + "\x00" + a.file.Document.Meta.ID
}

func (a *app) chatSkills() *composerSkills {
	if a.composerSkills != nil && a.composerSkills.key == a.composerSkillsKey() {
		return a.composerSkills
	}
	return nil
}

func (a *app) openSkillPicker() {
	key := a.composerSkillsKey()
	if key == "" {
		return
	}
	if a.chatSkills() == nil {
		a.composerSkills = &composerSkills{key: key}
	}
	picker := a.composerSkills
	picker.visible, picker.focus, picker.query = true, true, ""
	if !picker.loading {
		a.loadComposerSkills(picker)
	}
}

func (a *app) loadComposerSkills(picker *composerSkills) {
	if picker.loading {
		picker.refresh = true
		return
	}
	picker.problem = ""
	picker.loading = true
	root := a.store.Root
	go func() {
		var catalog []localtools.CatalogItem
		session, err := localtools.Open(root, "")
		if err == nil {
			defer session.Close()
			catalog, err = session.SkillCatalog(context.Background())
		}
		a.update(func() {
			picker.loading = false
			picker.catalog, picker.ready = catalog, err == nil
			if err != nil {
				picker.problem = err.Error()
			}
			if picker.refresh && a.chatSkills() == picker {
				picker.refresh = false
				a.loadComposerSkills(picker)
			}
		})
	}()
}

func (a *app) refreshComposerSkills() {
	if picker := a.chatSkills(); picker != nil {
		a.loadComposerSkills(picker)
	}
}

func (p *composerSkills) skillLabel(id string) (string, bool) {
	for _, skill := range p.catalog {
		if skill.ID == id {
			return skill.Title, p.ready && skill.Revision == ""
		}
	}
	return id, p.ready
}

func (a *app) skillPicker(c *ui.Context, disabled bool) {
	picker := a.chatSkills()
	visible := picker != nil && picker.visible
	button := a.composerIcon(c, a.t("Select skills"), iconBook, 14, visible, disabled).Expanded(visible)
	if button.Clicked() || button.Shortcut(0, ui.KeyDown) {
		if visible {
			picker.visible = false
		} else {
			a.openSkillPicker()
		}
		picker = a.chatSkills()
	}
	if picker == nil || disabled {
		return
	}
	ui.PopoverBase(c, button, &picker.visible, func(panel ui.Element) {
		popupSurface(c, panel)
		w, _ := c.Size()
		panel.AttachTo(button, ui.AnchorTopLeft, ui.AnchorBottomLeft).Margin(0).Top(-7).
			Width(min(320, w-32)).Label(a.t("Skills"))
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			c.Key("skill-query")
			search := textControl(c, a.t("Search skills"), &picker.query).
				Placeholder(a.t("Search skills")).Height(30).FontSize(13).FillWidth().FocusRing(false)
			if picker.focus {
				search.Focus()
				picker.focus = false
			}
			var matches []localtools.CatalogItem
			for _, skill := range picker.catalog {
				if skill.Content != "" && strings.Contains(strings.ToLower(skill.ID+" "+skill.Title+" "+skill.Description), strings.ToLower(picker.query)) {
					matches = append(matches, skill)
				}
			}
			if len(matches) == 0 {
				message := a.t("No matching skills. Add one in Settings → Skills.")
				if picker.loading {
					message = a.t("Loading…")
				} else if picker.problem != "" {
					message = picker.problem
				}
				ui.Text(c, message).FontSize(12).TextColor(c.Theme().TextMuted).Padding(8).FillWidth()
				return
			}
			if search.Submitted() {
				a.chooseComposerSkill(picker, matches[0].ID)
				button.Focus()
			}
			focusFirst := search.Shortcut(0, ui.KeyDown)
			const visibleSkills = 5
			scroll := ui.Scroll(c).FillWidth().Height(float32(min(len(matches), visibleSkills) * 44))
			if len(matches) > visibleSkills {
				compactPopupScrollbar(c, panel, scroll)
				search.MarginEnd(4)
			}
			scroll.Children(func() {
				ui.Column(c).FillWidth().FocusGroup(ui.Vertical).Children(func() {
					for i, skill := range matches {
						if a.skillOption(c, skill, i == 0 && focusFirst, i == 0 && search.Focused()).Clicked() {
							a.chooseComposerSkill(picker, skill.ID)
							button.Focus()
						}
					}
				})
			})
		})
	})
}

func (a *app) skillOption(c *ui.Context, skill localtools.CatalogItem, focus, highlighted bool) ui.Element {
	t := c.Theme()
	picker := a.chatSkills()
	selected := slices.Contains(picker.next, skill.ID) || slices.Contains(a.file.Document.Context.Skills, skill.ID)
	button := ui.ButtonBase(c).Key(skill.ID).Label(skill.Title).FillWidth().Height(44).
		Padding(5, 8).Radius(6).Gap(6).Justify(ui.Start).AlignItems(ui.Center)
	if focus {
		button.Focus()
	}
	if button.Hovered() || button.FocusVisible() || highlighted {
		button.Background(t.SurfaceHover)
	}
	return button.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, skill.Title).FontSize(13).FontWeight(650).SingleLine().Ellipsis("…")
			ui.Text(c, skill.Description).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
		})
		if selected {
			ui.Icon(c, iconCheck).Size(13, 13).TextColor(t.Accent).Shrink(0)
		}
	})
}

func (a *app) chooseComposerSkill(picker *composerSkills, id string) {
	picker.visible = false
	permanent := a.file.Document.Context.Skills
	if slices.Contains(picker.next, id) || slices.Contains(permanent, id) {
		return
	}
	if len(picker.next)+len(permanent) >= 8 {
		a.reportProblem("Choose at most 8 skills.")
		return
	}
	picker.next = append(picker.next, id)
}

func (a *app) skillChips(c *ui.Context, disabled bool) {
	permanent := a.file.Document.Context.Skills
	picker := a.chatSkills()
	if picker == nil && len(permanent) > 0 {
		picker = &composerSkills{key: a.composerSkillsKey()}
		a.composerSkills = picker
		a.loadComposerSkills(picker)
	}
	var next []string
	if picker != nil {
		next = picker.next
	}
	if len(permanent)+len(next) == 0 {
		return
	}
	t := c.Theme()
	ui.Row(c).FillWidth().Wrap().Gap(4).Padding(4, 4, 0).Children(func() {
		for _, id := range slices.Concat(permanent, next) {
			c.Key(id)
			persistent := slices.Contains(permanent, id)
			name, unavailable := picker.skillLabel(id)

			ui.Row(c).AlignItems(ui.Center).Gap(6).Height(28).Padding(0, 5, 0, 8).Radius(7).
				Border(1, t.Border).Background(a.paletteColor("code", t.Surface)).Children(func() {
				ui.Icon(c, iconBook).Size(13, 13).Shrink(0).TextColor(t.TextMuted)
				ui.Text(c, name).FontSize(12).MaxWidth(145).SingleLine().Ellipsis("…").Tooltip(name)
				if unavailable {
					ui.Text(c, a.t("Skill unavailable")).FontSize(10).TextColor(t.Warning)
				} else {
					a.skillScopePicker(c, id, name, persistent, disabled)
				}
				if iconButton(c, a.t("Remove skill")+" · "+name, iconClose).Size(17, 17).Disabled(disabled).Clicked() {
					a.changeComposerSkill(id, persistent, true)
				}
			})
		}
	})
}

func (a *app) skillScopePicker(c *ui.Context, id, name string, persistent, disabled bool) {
	t := c.Theme()
	scope := skillNextReply
	if persistent {
		scope = skillWholeChat
	}
	picker := ui.SelectBase(c, &scope)
	button := picker.Trigger.Label(a.t("Skill scope")+" · "+name).Tooltip(a.t(scope)).
		Height(21).Padding(0, 5).Gap(3).AlignItems(ui.Center).Radius(4).Disabled(disabled)
	if persistent {
		button.Background(t.Selection)
	} else if button.Hovered() || button.FocusVisible() {
		button.Background(t.SurfaceHover)
	}
	button.Children(func() {
		ui.Text(c, a.t(scope)).FontSize(10).SingleLine()
		ui.Icon(c, iconChevronDown).Size(11, 11).TextColor(t.TextMuted)
	})
	picker.Popup(func(panel ui.Element) {
		popupSurface(c, panel)
		panel.AttachTo(button, ui.AnchorTopLeft, ui.AnchorBottomLeft).Margin(0).Top(-6).Width(184).
			Label(a.t("Skill scope"))
		for _, option := range []string{skillNextReply, skillWholeChat} {
			row := picker.Item(option).Label(a.t(option)).FillWidth().Height(30).Padding(0, 7).
				Gap(8).AlignItems(ui.Center).Radius(6)
			if row.Hovered() || row.Highlighted() || option == scope {
				row.Background(t.SurfaceHover)
			}
			row.Children(func() {
				ui.Text(c, a.t(option)).FontSize(12).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
				if option == scope {
					ui.Icon(c, iconCheck).Size(13, 13).Shrink(0).TextColor(t.Accent)
				}
			})
		}
	})
	if button.Changed() && (scope == skillWholeChat) != persistent {
		a.changeComposerSkill(id, persistent, false)
	}
}

func (a *app) changeComposerSkill(id string, persistent, remove bool) {
	if a.chatSkills() == nil {
		a.composerSkills = &composerSkills{key: a.composerSkillsKey()}
	}
	picker := a.composerSkills
	removeNext := func() { picker.next = slices.DeleteFunc(picker.next, func(value string) bool { return value == id }) }
	if !persistent && remove {
		removeNext()
		return
	}
	root := a.store.Root
	a.mutate(func(d conversation.Document) (conversation.Document, error) {
		next := d.Context
		if persistent {
			next.Skills = slices.DeleteFunc(slices.Clone(next.Skills), func(value string) bool { return value == id })
		} else {
			next.Skills = append(slices.Clone(next.Skills), id)
			session, err := localtools.Open(root, d.Meta.ID)
			if err != nil {
				return d, err
			}
			defer session.Close()
			if _, err := session.Guidance(next.Skills); err != nil {
				return d, err
			}
		}
		return d.WithContext(next)
	}, func() {
		if persistent && !remove {
			picker.next = append(picker.next, id)
		} else {
			removeNext()
		}
	})
}
