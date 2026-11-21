package desktop

import (
	"os"

	"chatmark/internal/settings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) generalSettings(c *ui.Context, draft *settings.Settings, disabled bool, close func()) {
	a.settingsHint(c, "Workspace and portable settings backup.")
	ui.Divider(c)
	ui.Text(c, a.t("Workspace")).FontSize(14).FontWeight(650)
	ui.Text(c, draft.WorkspaceRoot).FillWidth().TextColor(c.Theme().TextMuted).FontSize(12).Selectable()
	if a.settingsAction(c, "Manage workspaces", iconFolderOpen, disabled).AlignSelf(ui.Start).Clicked() {
		close()
		a.workspaceManager = true
	}
	a.settingsHint(c, "Chats remain portable Markdown files and can be synchronized with your own Git repository.")
	ui.Divider(c)
	ui.Text(c, a.t("Settings backup")).FontSize(14).FontWeight(650)
	if a.settingsAction(c, "Export without secrets", iconImport, disabled).AlignSelf(ui.Start).Clicked() {
		a.exportSettings()
	}
}

func (a *app) exportSettings() {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: a.t("Export without secrets"), DefaultPath: "chatmark-settings.json"})
	if err != nil {
		a.settingsError = err.Error()
		return
	}
	if path == "" {
		return
	}
	data, err := a.preferences.Export()
	if err == nil {
		err = os.WriteFile(path, data, 0600)
	}
	if err != nil {
		a.settingsError = err.Error()
		return
	}
	a.settingsError = ""
	a.settingsNotice = a.t("Settings exported")
}

func (a *app) settingsAction(c *ui.Context, label string, glyph *ui.SVG, disabled bool) ui.Element {
	t := c.Theme()
	button := ui.ButtonBase(c).Label(a.t(label)).Height(36).Gap(7).Padding(0, 10).Radius(8).
		AlignItems(ui.Center).Border(1, t.Border).Background(a.paletteColor("code", t.Background)).Disabled(disabled)
	if button.Hovered() {
		button.Background(t.SurfaceHover)
	}
	return button.Children(func() {
		ui.Icon(c, glyph).Size(15, 15).Shrink(0).TextColor(t.TextMuted)
		ui.Text(c, a.t(label)).FontSize(13).SingleLine()
	})
}

func (a *app) toolsSettings(c *ui.Context, disabled bool) {
	t := c.Theme()
	a.settingsHint(c, "Give the model access to tools only when you enable them in a chat.")
	ui.Divider(c)
	ui.Text(c, a.t("Available tools")).FontSize(14).FontWeight(650).Margin(8, 0, 0)
	a.settingsHint(c, "Use the globe button beside the message field to enable or disable all tools together. Tool calls appear under the assistant’s reply.")
	ui.Column(c).FillWidth().Padding(12).Gap(9).Border(1, t.Border).Radius(8).
		Background(a.paletteColor("code", t.Surface)).Children(func() {
		ui.Row(c).Gap(9).Children(func() {
			ui.Icon(c, iconTools).Size(15, 15).TextColor(t.Accent)
			ui.Column(c).Gap(3).Children(func() {
				ui.Text(c, a.t("Built-in tools")).FontSize(14).FontWeight(650)
				a.settingsHint(c, "One switch · workspace, Python, and web")
			})
		})
		for _, tool := range []struct {
			text string
			icon *ui.SVG
		}{
			{"List, read, and search workspace files and conversations. Read PDF attachments as extracted text.", iconContext},
			{"Create, replace, or delete files only in outputs/.", iconFolderOpen},
			{"Create an article from a conversation in a workspace folder, then open it or export Markdown. Articles are saved unencrypted.", iconContext},
			{"Run isolated Python for calculations and text processing.", iconType},
			{"Discover and load installed skills; read their references, assets and script source without executing scripts automatically.", iconBook},
			{"Recall saved workspace or conversation memories.", iconContext},
			{"Read public web pages and PDF text without a key. Scanned PDFs require OCR, which is not supported.", iconTools},
			{"Search the web with a Brave Search API key.", iconSearch},
		} {
			ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(8).Children(func() {
				ui.Icon(c, tool.icon).Size(13, 13).Shrink(0).TextColor(t.TextMuted)
				ui.Text(c, a.t(tool.text)).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
			})
		}
	})
	a.settingsHint(c, "Current date and time are available whenever tools are enabled. Tool results are sent to the selected model.")
	ui.Divider(c)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Icon(c, iconKey).Size(15, 15).TextColor(t.TextMuted)
		ui.Text(c, a.t("Brave Search")).FontSize(14).FontWeight(650).Grow(1).Margin(0, 7)
		status := "No key saved"
		switch {
		case a.settingsBraveRemove:
			status = "Removal pending"
		case a.settingsBraveInput != "":
			status = "New key pending"
		case a.settingsDraft.BraveSearchKey != "":
			status = "Key saved"
		}
		ui.Text(c, a.t(status)).FontSize(11).Padding(3, 7).Radius(10).Border(1, t.Border).TextColor(t.TextMuted)
	})
	a.settingsHint(c, "A key enables Web search. Reading a page does not need one.")
	formLabel(c, a.t("Brave Search API key"))
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Children(func() {
		c.Key("brave-key")
		input := textControl(c, a.t("Brave Search API key"), &a.settingsBraveInput).Password().Width(470).Shrink(1).
			Placeholder(a.t("Paste a Brave Search API key")).Disabled(disabled)
		if input.Changed() {
			a.settingsBraveRemove = false
		}
		if a.settingsDraft.BraveSearchKey != "" {
			label := "Remove key"
			if a.settingsBraveRemove {
				label = "Undo removal"
			}
			if a.actionButton(c, a.t(label), "").FontSize(13).Disabled(disabled).Clicked() {
				a.settingsBraveInput, a.settingsBraveRemove = "", !a.settingsBraveRemove
			}
		}
	})
	a.settingsHint(c, "The complete key is never shown here. It stays in local app settings and is excluded from settings export.")
}
