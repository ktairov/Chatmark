package desktop

import (
	"os"
	"unicode/utf8"

	"chatmark/internal/settings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) settingsSectionHeading(c *ui.Context, title, description string, actions func()) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Padding(0, 0, 14).
		BorderWidth(0, 0, 1).BorderColor(c.Theme().Border).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, a.t(title)).FontSize(16).FontWeight(650)
			ui.Text(c, a.t(description)).FillWidth().FontSize(11).TextColor(a.chromeMuted(c))
		})
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(actions)
	})
}

var iconCompactResize = chromeIcon(`<path d="M6 19 19 6M12 19l7-7"/>`)

func (a *app) compactSettings(c *ui.Context, prompt *string, disabled bool) {
	t := c.Theme()
	panel := ui.Column(c).Key("compact-instructions").FillWidth()
	height := ui.Local(panel, "height", func() float32 { return 168 })
	panel.Children(func() {
		ui.TextArea(c, prompt).Label(a.t("Compact instructions")).FillWidth().Height(*height).Padding(8).
			FontSize(12).Radius(8).Border(1, t.Border).Background(a.paletteColor("code", t.Background)).Disabled(disabled)
		grip := ui.Box(c).Absolute().Bottom(2).Right(2).Size(13, 13).Role(ui.RoleNone).
			AlignItems(ui.Center).Justify(ui.Center)
		if !disabled {
			grip.Cursor(ui.CursorResizeNS)
			if _, dy, held := grip.Dragged(); held && dy != 0 {
				_, windowHeight := c.Size()
				*height = min(max(*height+dy, 64), max(168, windowHeight))
				c.Invalidate()
			}
		}
		grip.Children(func() { ui.Icon(c, iconCompactResize).Size(11, 11).TextColor(a.chromeMuted(c)) })
	})
}

func (a *app) generalSettings(c *ui.Context, draft *settings.Settings, disabled bool, close func()) {
	a.settingsHint(c, "Workspace and portable settings backup.")
	ui.Divider(c)
	ui.Text(c, a.t("Workspace")).FontSize(14).FontWeight(650)
	ui.Text(c, draft.WorkspaceRoot).FillWidth().TextColor(c.Theme().TextMuted).FontSize(12).Selectable()
	if a.settingsAction(c, "Manage workspaces", iconFolderOpen, disabled).AlignSelf(ui.Start).Clicked() {
		close()
		a.openWorkspaceManager()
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
	a.braveSearchSettings(c, disabled)
}

func (a *app) braveSearchSettings(c *ui.Context, disabled bool) {
	t := c.Theme()
	savedKey := a.settingsDraft.BraveSearchKey
	status, statusColor, statusBackground, statusBorder := "No key saved", a.chromeMuted(c), a.paletteColor("code", t.Surface), t.Border
	switch {
	case a.settingsBraveRemove:
		status = "Removal pending"
	case a.settingsBraveInput != "":
		status = "New key pending"
	case savedKey != "":
		status, statusColor, statusBackground, statusBorder = "Key saved", t.Accent, t.Selection, t.Border.Mix(t.Accent, .25)
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Children(func() {
		ui.Icon(c, iconKey).Size(15, 15).Shrink(0).TextColor(a.chromeMuted(c))
		ui.Text(c, a.t("Brave Search")).FontSize(13).FontWeight(650).Grow(1)
		ui.Text(c, a.t(status)).FontSize(10).SingleLine().Padding(4, 9).Radius(12).
			Border(1, statusBorder).Background(statusBackground).TextColor(statusColor)
	})
	ui.Text(c, a.t("A key enables Web search. Reading a page does not need one.")).
		FontSize(11).LineHeight(1.5).TextColor(a.chromeMuted(c))
	label, placeholder := "API key", "Paste a Brave Search API key"
	if savedKey != "" {
		label, placeholder = "Replace API key", "Paste a new key to replace the saved one"
		a.savedBraveKeyRow(c, braveKeyHint(savedKey), disabled)
	}
	ui.Column(c).FillWidth().MaxWidth(480).Gap(6).Children(func() {
		ui.Text(c, a.t(label)).FontSize(12).TextColor(t.TextMuted)
		c.Key("brave-key")
		if textControl(c, a.t(label), &a.settingsBraveInput).Password().FillWidth().Height(36).
			FontSize(12).Padding(0, 9).Radius(8).Background(a.paletteColor("code", t.Surface)).
			BorderColor(t.Border).Placeholder(a.t(placeholder)).PlaceholderColor(a.chromeMuted(c)).
			Disabled(disabled).Changed() && a.settingsBraveInput != "" {
			a.settingsBraveRemove = false
		}
	})
	pending := ""
	if a.settingsBraveRemove {
		pending = "The saved key will be removed when you save settings."
	} else if a.settingsBraveInput != "" {
		pending = "The new key will be stored when you save settings."
	}
	if pending != "" {
		ui.Text(c, a.t(pending)).FontSize(11).LineHeight(1.5).TextColor(t.TextMuted)
	}
	ui.Text(c, a.t("The complete key is never shown here. It stays in local app settings and is excluded from settings export.")).
		FontSize(11).LineHeight(1.5).TextColor(a.chromeMuted(c)).Margin(3, 0, 0)
}

func (a *app) savedBraveKeyRow(c *ui.Context, hint string, disabled bool) {
	t := c.Theme()
	ui.Row(c).FillWidth().MaxWidth(480).Margin(4, 0, 3).Padding(8, 10).Gap(10).AlignItems(ui.Center).
		Radius(8).Border(1, t.Border).Background(a.paletteColor("code", t.Surface)).Children(func() {
		ui.Text(c, a.t("Saved key")).FontSize(11).TextColor(a.chromeMuted(c)).SingleLine()
		ui.Text(c, hint).Font("monospace").FontSize(12).Grow(1).MinWidth(0).SingleLine()
		label := "Remove key"
		if a.settingsBraveRemove {
			label = "Undo removal"
		}
		button := ui.ButtonBase(c).Label(a.t(label)).Shrink(0).Padding(5).Disabled(disabled)
		button.Children(func() {
			text := ui.Text(c, a.t(label)).FontSize(11).SingleLine().TextColor(t.Accent)
			if button.Hovered() {
				text.Underline()
			}
		})
		if button.Clicked() {
			a.settingsBraveInput, a.settingsBraveRemove = "", !a.settingsBraveRemove
		}
	})
}

func braveKeyHint(key string) string {
	const mask = "••••"
	if utf8.RuneCountInString(key) < 8 {
		return mask
	}
	suffix := key[len(key)-4:]
	for i := range len(suffix) {
		char := suffix[i]
		if !(char >= '0' && char <= '9' || char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z') {
			return mask
		}
	}
	return mask + suffix
}
