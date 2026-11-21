package desktop

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *app) messageError(c *ui.Context, message string) {
	t := c.Theme()
	ui.Text(c, a.t("Generation failed:")+" "+a.t(message)).
		AlignSelf(ui.Stretch).MinWidth(0).Margin(0, 14, 10).Padding(8).
		FontSize(11).FixedLineHeight(15.4).Radius(7).
		Background(t.Selection).TextColor(a.paletteColor("heading", t.Warning)).Selectable()
}

func (a *app) errorToasts(c *ui.Context) {
	t := c.Theme()
	width, height := c.Size()
	fontSize := a.sidebarFontSize()
	ui.ToastViewportBase(c, func(viewport ui.Element, items []ui.Toast) {
		viewport.Padding(18).Gap(6)
		for _, item := range items {
			toast := ui.ToastBase(c, item)
			root := toast.Root.AlignSelf(ui.End).Padding(10, 10, 10, 14).Radius(10).
				Border(1, t.Border.Mix(t.Danger, .55)).Background(t.Surface).
				Shadow(0, 12, 40, 0, ui.RGBA(0, 0, 0, .25))
			expanded := ui.Local(root, item.Title, func() bool { return false })
			limit, align := float32(420), ui.Center
			if *expanded {
				limit, align = 720, ui.Start
				root.MaxHeight(min(height*.7, 520))
			}
			root.Width(min(limit, width-36)).Children(func() {
				ui.Row(c).FillWidth().AlignItems(align).Gap(6).TextColor(t.Danger).Children(func() {
					if *expanded {
						ui.Scroll(c).Grow(1).MinWidth(0).MaxHeight(min(height*.62, 460)).
							PaddingEnd(scrollbarGutter(c)).Children(func() {
							ui.Text(c, item.Title).FillWidth().FontSize(fontSize).FixedLineHeight(fontSize * 1.45).Selectable()
						})
					} else {
						ui.Text(c, strings.Join(strings.Fields(item.Title), " ")).Grow(1).MinWidth(0).
							FontSize(fontSize).FixedLineHeight(fontSize * 1.45).SingleLine().Ellipsis("…")
					}
					label := a.t("Details")
					if *expanded {
						label = a.t("Less")
					}
					toggle := ui.ButtonBase(c).Label(label).Expanded(*expanded).Padding(5, 2).Shrink(0).
						AlignItems(ui.Center).Justify(ui.Center)
					toggle.Children(func() { ui.Text(c, label).FontSize(11).SingleLine().Underline() })
					if toggle.Clicked() {
						*expanded = !*expanded
					}
					toast.CloseButton().Label(a.t("Dismiss error")).Size(32, 32).Shrink(0).
						AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						ui.Icon(c, iconClose).Size(17, 17)
					})
				})
			})
		}
	})
}
