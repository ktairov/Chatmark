package desktop

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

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
		c.Key("article-card:" + entry.ID)
		ui.Row(c).Wrap().Gap(6).Children(func() {
			ui.Text(c, entry.Title).Bold()
			if a.actionButton(c, a.t("Open article"), "primary").Disabled(a.navigationBlocked()).Clicked() {
				a.followLink("chatmark://conversation/" + entry.ID)
			}
			if a.actionButton(c, a.t("Export article Markdown"), "").Disabled(a.navigationBlocked() || entry.Encrypted).Clicked() {
				a.exportArticle(entry.Path)
			}
		})
	}
}

func (a *app) articleSourceView(c *ui.Context) {
	reference := a.file.Document.Meta.ArticleSource
	if reference == nil {
		return
	}
	ui.Row(c).Wrap().Gap(6).Children(func() {
		if a.actionButton(c, a.t("Source conversation"), "").Disabled(a.navigationBlocked()).Clicked() {
			a.followLink("chatmark://conversation/" + reference.ConversationID + "#" + reference.MessageID)
		}
		if a.actionButton(c, a.t("Export article Markdown"), "").Disabled(a.navigationBlocked() || a.file.IsProtected()).Clicked() {
			a.exportArticle(a.file.Path)
		}
	})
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
