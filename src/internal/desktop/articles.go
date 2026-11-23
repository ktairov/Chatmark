package desktop

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var iconArrowUpRight = chromeIcon(`<path d="M7 17 17 7M7 7h10v10"/>`)

func (a *app) articleCards(c *ui.Context, messageID string) {
	if a.file == nil {
		return
	}
	sourceID := a.file.Document.Meta.ID
	for _, entry := range a.entries {
		reference := entry.ArticleSource
		if entry.Archived || reference == nil || reference.ConversationID != sourceID || reference.MessageID != messageID {
			continue
		}
		t := c.Theme()
		c.Key("article-card:" + entry.ID)
		ui.Row(c).FillWidth().MinWidth(0).Margin(6, 0).Padding(12, 14).Gap(10).
			AlignItems(ui.Center).Border(1, t.Border).Radius(9).Background(t.Surface).Children(func() {
			ui.Icon(c, iconContext).Size(17, 17).Shrink(0).TextColor(a.chromeMuted(c))
			ui.Row(c).Grow(1).MinWidth(0).Wrap().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, entry.Title).FontSize(14).FontWeight(600).FixedLineHeight(28).Grow(1).Basis(90).MinWidth(0)
				ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
					if a.articleCardButton(c, "Open", "Open article", iconArrowUpRight).Disabled(a.navigationBlocked()).Clicked() {
						a.followLink("chatmark://conversation/" + entry.ID)
					}
					if a.articleCardButton(c, "Export", "Export article Markdown", iconImport).Disabled(a.navigationBlocked() || entry.Encrypted).Clicked() {
						a.exportArticle(entry.Path)
					}
				})
			})
		})
	}
}

func (a *app) articleCardButton(c *ui.Context, label, help string, glyph *ui.SVG) ui.Element {
	t := c.Theme()
	button := ui.ButtonBase(c).Label(a.t(help)).Tooltip(a.t(help)).Height(28).Padding(0, 9).
		Gap(5).AlignItems(ui.Center).Radius(6).Border(1, t.Border).Background(a.paletteColor("code", t.Surface))
	if button.Hovered() {
		button.Background(t.SurfaceHover)
	}
	return button.Children(func() {
		ui.Icon(c, glyph).Size(14, 14)
		ui.Text(c, a.t(label)).FontSize(12).SingleLine()
	})
}

func (a *app) articleSourceView(c *ui.Context) {
	reference := a.file.Document.Meta.ArticleSource
	if reference == nil {
		return
	}
	label, ink := a.t("Source conversation"), a.chromeMuted(c)
	button := ui.ButtonBase(c).Label(label).AlignSelf(ui.Start).AlignItems(ui.Center).
		Height(27).Gap(4).MinWidth(0).Disabled(a.navigationBlocked()).Children(func() {
		ui.Icon(c, iconBranch).Size(17, 17).Shrink(0).TextColor(ink)
		ui.Text(c, label).FontSize(12).TextColor(ink).SingleLine().MinWidth(0).Ellipsis("…")
	})
	if button.Clicked() {
		a.followLink("chatmark://conversation/" + reference.ConversationID + "#" + reference.MessageID)
	}
}

func (a *app) exportArticle(path string) {
	if a.navigationBlocked() {
		return
	}
	folders, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: a.t("Export article Markdown"), Directory: true, CreateDirectories: true})
	if err != nil {
		a.reportProblem(err.Error())
		return
	}
	if len(folders) == 0 {
		return
	}
	a.busy = true
	store := a.store
	go func() {
		file, err := store.Read(path)
		var result string
		if err == nil {
			result, err = store.ExportArticle(file, folders[0])
		}
		a.update(func() { a.busy = false; a.result(result, err) })
	}()
}
