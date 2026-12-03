package desktop

import (
	"slices"

	"chatmark/internal/localtools"
	"github.com/egoist/mygo/ui"
)

func (a *app) skillSettings(c *ui.Context, disabled bool) {
	view := a.settingsResources
	if view == nil {
		return
	}
	t := c.Theme()
	width, _ := c.Size()
	layout := ui.Row
	if width <= 760 {
		layout = ui.Column
	}
	layout(c).FillWidth().Gap(12).Children(func() {
		list := ui.Scroll(c).MinHeight(350).MaxHeight(470).MinWidth(180).
			Border(1, t.Border).Radius(8).Clip().Label(a.t("Skill list"))
		preview := ui.Scroll(c).MinHeight(350).MaxHeight(470).MinWidth(0).
			Border(1, t.Border).Radius(8).Clip().Label(a.t("Skill preview")).
			Background(a.paletteColor("code", t.Background))
		if width <= 760 {
			list.FillWidth().MinHeight(0)
			preview.FillWidth()
		} else {
			list.WidthPercent(35).Shrink(0)
			preview.Grow(1)
		}
		if len(view.items) > 11 {
			list.PaddingEnd(scrollbarGutter(c))
		}
		list.Children(func() { a.skillSettingsList(c, view, disabled || view.loading || a.store == nil) })
		preview.Children(func() { a.skillSettingsPreview(c, view) })
	})
}

func (a *app) skillSettingsList(c *ui.Context, view *settingsResources, disabled bool) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(5).Gap(3).Children(func() {
		for _, skill := range view.items {
			c.Key(skill.ID)
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				button := ui.ButtonBase(c).Label(skill.Title).Grow(1).MinWidth(0).Padding(8).
					Radius(6).Justify(ui.Start).Disabled(disabled)
				if button.Hovered() || view.selected == skill.ID {
					button.Background(a.paletteColor("selected", t.Selection))
				}
				button.Children(func() {
					ui.Column(c).FillWidth().MinWidth(0).Children(func() {
						ui.Text(c, skill.Title).FontSize(13).FontWeight(650).SingleLine().Ellipsis("…")
						ui.Text(c, skill.Description).FontSize(11).TextColor(a.chromeMuted(c)).SingleLine().Ellipsis("…")
					})
				})
				if button.Clicked() {
					view.selected = skill.ID
				}
			})
		}
		if len(view.items) == 0 {
			ui.Text(c, a.t("No skills yet. Open the folder in Finder to add one.")).
				FillWidth().Margin(11, 0).FontSize(11).TextColor(a.chromeMuted(c))
		}
	})
}

func (a *app) skillSettingsPreview(c *ui.Context, view *settingsResources) {
	muted := a.chromeMuted(c)
	ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() {
		index := slices.IndexFunc(view.items, func(item localtools.CatalogItem) bool { return item.ID == view.selected })
		if index < 0 {
			ui.Text(c, a.t("Select a skill to read its SKILL.md. Add, edit, or remove skill folders in Finder. Referenced files require Tools; scripts are not executed automatically.")).
				FillWidth().FontSize(11).TextColor(muted)
			return
		}
		skill := view.items[index]
		ui.Text(c, skill.Title).FontSize(14).FontWeight(650)
		ui.Text(c, skill.Description).FillWidth().FontSize(11).TextColor(muted)
		ui.Text(c, a.t("Folder ID:")+" "+skill.ID).FillWidth().FontSize(11).TextColor(muted)
		ui.Text(c, a.t("Select this skill in the chat to use its instructions. Enable Tools to read referenced files.")).
			FillWidth().FontSize(11).TextColor(muted)
		if skill.Content != "" {
			ui.Text(c, skill.Content).FillWidth().Font("monospace").FontSize(12).FixedLineHeight(18).Selectable()
		}
	})
}
