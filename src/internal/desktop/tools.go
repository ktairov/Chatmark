package desktop

import (
	"chatmark/internal/provider"
	"github.com/egoist/mygo/ui"
)

func (a *app) toolsEnabled() bool {
	return a.config.Kind != provider.AntigravityKind && a.store != nil && a.file != nil && a.state.Tools[a.store.Root][a.file.Document.Meta.ID]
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
	}
}
