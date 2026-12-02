package desktop

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) dialog(c *ui.Context, title string, width, height float32, disabled bool, dismiss func(), contents func()) {
	a.dialogWithAppearance(c, title, width, height, disabled, dismiss, contents, nil)
}

func (a *app) dialogWithAppearance(c *ui.Context, title string, width, height float32, disabled bool, dismiss func(), contents func(), style func(backdrop, panel ui.Element)) {
	open := true
	windowWidth, windowHeight := c.Size()
	c.Key("dialog:" + title)
	ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.Hex("#1e2523aa"))
		t := c.Theme()
		border := t.Border.Mix(t.Background, .35)
		panel.Label(title).Width(min(width, windowWidth-48)).MaxHeight(windowHeight-48).Radius(15).Border(1, border).
			Background(t.Background).Shadow(0, 22, 80, 0, ui.RGBA(0, 0, 0, .4)).Clip()
		if style != nil {
			style(backdrop, panel)
		}
		if height > 0 {
			panel.Height(min(height, windowHeight-48))
		}
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Row(c).FillWidth().Height(46).Shrink(0).Padding(0, 16).AlignItems(ui.Center).
				BorderWidth(0, 0, 1).BorderColor(border).Children(func() {
				ui.Text(c, title).FontSize(15).FontWeight(650).Grow(1)
				if iconButton(c, a.t("Close"), iconClose).Disabled(disabled).Clicked() {
					dismiss()
				}
			})
			contents()
		})
	})
	if !open && !disabled {
		dismiss()
	}
}

func dialogBody(c *ui.Context, contents func()) {
	ui.Column(c).FillWidth().Padding(18, 20).Gap(10).Children(contents)
}

func dialogFooter(c *ui.Context, contents func()) {
	ui.Row(c).FillWidth().Height(58).Shrink(0).Padding(0, 16).AlignItems(ui.Center).
		Justify(ui.End).Gap(7).BorderWidth(1, 0, 0).BorderColor(c.Theme().Border).Children(contents)
}

func (a *app) quitDialog(c *ui.Context) {
	stay := func() { a.quitPrompt = false }
	a.dialog(c, a.t("Quit Chatmark"), 440, 0, false, stay, func() {
		dialogBody(c, func() {
			if a.busy || len(a.generations) > 0 {
				ui.Text(c, a.t("Waiting for the current operation to finish…"))
			} else {
				ui.Text(c, a.t("Discard unsaved changes before quitting?"))
			}
		})
		dialogFooter(c, func() {
			if a.dialogActionButton(c, a.t("Cancel"), "").Clicked() {
				stay()
			}
			busy := a.blocked() || len(a.generations) > 0
			if a.recovery.path != "" {
				busy = a.workspaceRecoveryBusy()
			}
			if a.dialogActionButton(c, a.t("Discard drafts and quit"), "danger").Disabled(busy).Clicked() {
				if a.recovery.path != "" {
					a.clearUnavailableWorkspace()
				}
				a.recovery.items = nil
				a.draft = ""
				a.editingID, a.editDraft, a.renaming = "", "", false
				a.settingsOpen, a.settingsDraft, a.form = false, nil, nil
				a.password, a.composerSkills, a.pendingAttachments = nil, nil, nil
				clear(a.drafts)
				stay()
				mygo.App.Quit()
			}
		})
	})
}
