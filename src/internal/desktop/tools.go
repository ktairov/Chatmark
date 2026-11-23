package desktop

import "github.com/egoist/mygo/ui"

func (a *app) toolsEnabled() bool {
	return a.store != nil && a.file != nil && a.state.Tools[a.store.Root][a.file.Document.Meta.ID]
}

func (a *app) toolsControls(c *ui.Context, disabled bool) {
	enabled := a.toolsEnabled()
	tip := "Enable all tools"
	if enabled {
		tip = "Disable all tools"
	}
	tools := a.composerIcon(c, a.t("Workspace tools"), iconTools, 17, enabled, disabled).
		Role(ui.RoleSwitch).Checked(enabled)
	tools.Tooltip(a.t(tip))
	if tools.Clicked() {
		enabled = !enabled
		a.setToolsEnabled(enabled)
		a.persistSession()
	}
	permissions := a.composerIcon(c, a.t("Tool permissions"), iconChevronUp, 13, a.toolPermissionsOpen, disabled).
		Width(22).Expanded(a.toolPermissionsOpen)
	if !disabled && (permissions.Clicked() || tools.RightClicked() || tools.Shortcut(ui.Shift, ui.KeyF10)) {
		a.toolPermissionsOpen = !a.toolPermissionsOpen
	}
	if !disabled {
		ui.PopoverBase(c, permissions, &a.toolPermissionsOpen, func(panel ui.Element) {
			popupSurface(c, panel)
			panel.AttachTo(tools, ui.AnchorTopLeft, ui.AnchorBottomLeft).Margin(0).Top(-7).
				Width(340).Padding(10).Label(a.t("Tool permissions"))
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, a.t("Tool permissions")).FontSize(12).FontWeight(650)
				a.toolPermission(c, &a.toolChangesRequest, "Allow file and memory changes for next reply", !enabled || a.file.IsProtected())
				info := "Tools can save an article when requested."
				if !enabled {
					info = "Enable Tools to save articles from this chat."
				} else if a.file.IsProtected() {
					info = "Articles require an active unprotected conversation"
				}
				ui.Text(c, a.t(info)).FontSize(11).TextColor(c.Theme().TextMuted).FillWidth()
			})
		})
	}
}

func (a *app) setToolsEnabled(enabled bool) {
	if a.state.Tools == nil {
		a.state.Tools = map[string]map[string]bool{}
	}
	root, id := a.store.Root, a.file.Document.Meta.ID
	if a.state.Tools[root] == nil {
		a.state.Tools[root] = map[string]bool{}
	}
	if enabled {
		a.state.Tools[root][id] = true
	} else {
		delete(a.state.Tools[root], id)
		a.toolChangesRequest, a.toolPermissionsOpen = "", false
	}
}

func (a *app) toolPermission(c *ui.Context, permission *string, label string, disabled bool) {
	value, key := *permission == a.toolPermissionKey(), a.toolPermissionKey()
	if ui.Checkbox(c, &value, a.t(label)).FontSize(12).Disabled(disabled).Changed() {
		*permission = ""
		if value {
			*permission = key
		}
	}
}

func (a *app) toolPermissionKey() string {
	if a.store == nil || a.file == nil {
		return ""
	}
	return a.store.Root + "\x00" + a.file.Document.Meta.ID
}
