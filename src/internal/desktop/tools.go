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
	canSetPermissions := enabled && !disabled && !a.file.IsProtected()
	tip = a.t(tip)
	if canSetPermissions {
		tip += " · " + a.t("Right-click for tool permissions")
	}
	tools.Tooltip(tip)
	if tools.Clicked() {
		a.setToolsEnabled(!enabled)
	}
	if canSetPermissions && (tools.RightClicked() || tools.Shortcut(ui.Shift, ui.KeyF10)) {
		a.toolPermissionsOpen = !a.toolPermissionsOpen
	}
	if canSetPermissions {
		ui.PopoverBase(c, tools, &a.toolPermissionsOpen, func(panel ui.Element) {
			popupSurface(c, panel)
			panel.AttachTo(tools, ui.AnchorTopLeft, ui.AnchorBottomLeft).Margin(0).Top(-7).Width(340).Padding(10)
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, a.t("Tool permissions")).FontSize(12).FontWeight(650)
				a.toolPermission(c, &a.toolChangesRequest, "Allow file and memory changes for next reply")
				a.toolPermission(c, &a.articleRequest, "Allow article creation for next reply")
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
		a.articleRequest, a.toolChangesRequest, a.toolPermissionsOpen = "", "", false
	}
	a.persistSession()
}

func (a *app) toolPermission(c *ui.Context, permission *string, label string) {
	value, key := *permission == a.toolPermissionKey(), a.toolPermissionKey()
	if ui.Checkbox(c, &value, a.t(label)).FontSize(12).Changed() {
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
