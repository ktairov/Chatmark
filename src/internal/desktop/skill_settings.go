package desktop

import (
	"slices"

	"chatmark/internal/localtools"
	"github.com/egoist/mygo/ui"
)

const (
	skillListPadding = 6
	skillListGap     = 3
	skillRowHeight   = 40
)

func (a *app) skillSettings(c *ui.Context, disabled bool) {
	view := a.settingsResources
	if view == nil {
		return
	}
	t := c.Theme()
	width, height := c.Size()
	stacked := width <= 800
	ui.Column(c).Grow(1).AlignSelf(ui.Stretch).MinWidth(0).MinHeight(0).
		Margin(workspaceInset, workspaceInset, workspaceInset, 0).Padding(16).Gap(12).
		Radius(10).Border(1, t.Border).Background(t.Background).Clip().Children(func() {
		a.settingsSectionHeading(c, "Skills", "Copy a standard SKILL.md folder into this workspace, then refresh the list.", func() {
			a.resourceHeaderActions(c, disabled)
		})
		if a.settingsError != "" {
			ui.Text(c, a.t(a.settingsError)).TextColor(t.Danger)
		}
		layout := ui.Row
		if stacked {
			layout = ui.Column
		}
		layout(c).FillWidth().Grow(1).MinHeight(0).Gap(12).Children(func() {
			list := ui.Scroll(c).MinHeight(0).
				Border(1, t.Border).Radius(8).Background(t.Surface).Clip().Label(a.t("Skill list"))
			if stacked {
				list.FillWidth().Height(min(168, height*.22)).Shrink(0)
			} else {
				list.WidthPercent(31).MinWidth(165).MaxWidth(270).Shrink(0).AlignSelf(ui.Stretch)
			}
			if count := len(view.items); count > 0 {
				contentHeight := float32(2*(skillListPadding+1) + count*skillRowHeight + (count-1)*skillListGap)
				if contentHeight > list.Bounds().H && list.Bounds().H > 0 {
					list.PaddingEnd(max(0, scrollbarTrackWidth(c)-skillListPadding))
				}
			}
			list.Children(func() { a.skillSettingsList(c, view, disabled || view.loading || a.store == nil) })

			details := ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).
				Border(1, t.Border).Radius(8).Background(t.Background).Clip().Label(a.t("Skill preview"))
			if stacked {
				details.FillWidth()
			} else {
				details.AlignSelf(ui.Stretch)
			}
			details.Children(func() { a.skillSettingsPreview(c, view) })
		})
	})
}

func (a *app) skillSettingsList(c *ui.Context, view *settingsResources, disabled bool) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(skillListPadding).Gap(skillListGap).FocusGroup(ui.Vertical).Children(func() {
		for _, skill := range view.items {
			button := ui.ButtonBase(c).Key(skill.ID).Label(skill.Title).FillWidth().MinWidth(0).Height(skillRowHeight).
				Padding(7, 9).AlignItems(ui.Center).Radius(6).Justify(ui.Start).Disabled(disabled)
			switch {
			case view.selected == skill.ID:
				button.Background(t.Selection)
			case button.Hovered() || button.FocusVisible():
				button.Background(t.SurfaceHover)
			}
			button.Children(func() {
				ui.Text(c, skill.Title).Grow(1).MinWidth(0).FontSize(13).FontWeight(650).SingleLine().Ellipsis("…")
			})
			if button.Clicked() {
				view.selected = skill.ID
			}
		}
		if len(view.items) == 0 {
			message := "No skills yet. Open the folder in Finder to add one."
			if view.loading {
				message = "Loading…"
			}
			ui.Text(c, a.t(message)).FillWidth().Padding(8).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

func (a *app) skillSettingsPreview(c *ui.Context, view *settingsResources) {
	t := c.Theme()
	index := slices.IndexFunc(view.items, func(item localtools.CatalogItem) bool { return item.ID == view.selected })
	if index < 0 {
		ui.Text(c, a.t("Select a skill to read its SKILL.md.")).FillWidth().Padding(16).FontSize(13).TextColor(t.TextMuted)
		return
	}
	skill := view.items[index]
	ui.Column(c).FillWidth().Shrink(0).Padding(13, 16).Gap(6).BorderWidth(0, 0, 1).BorderColor(t.Border).
		Children(func() {
			ui.Text(c, skill.Title).FillWidth().FontSize(16).FontWeight(650)
			ui.Text(c, skill.Description).FillWidth().FontSize(13).TextColor(t.TextMuted)
			ui.Text(c, a.t("Folder ID:")+" "+skill.ID).FillWidth().FontSize(11).TextColor(t.TextMuted)
		})
	if skill.Content == "" {
		return
	}
	ui.Scroll(c).Key(skill.ID).Label("SKILL.md").FillWidth().Grow(1).MinHeight(0).
		PaddingEnd(scrollbarGutter(c)).Background(a.paletteColor("code", t.Surface)).
		Children(func() {
			ui.Column(c).FillWidth().Padding(12, 16).Gap(8).Children(func() {
				ui.Text(c, "SKILL.md").FontSize(11).FontWeight(650).TextColor(t.TextMuted)
				ui.Text(c, skill.Content).FillWidth().Font("monospace").FontSize(13).FixedLineHeight(19).Selectable()
			})
		})
}
