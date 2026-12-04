package desktop

import (
	"context"
	"time"

	"chatmark/internal/provider"
	"github.com/egoist/mygo/ui"
)

func (a *app) antigravitySettings(c *ui.Context, disabled bool) {
	a.settingsHint(c, "Install the official Antigravity CLI, then sign in with agy acp --login in Terminal.")
	a.settingsHint(c, "Antigravity manages the account, model, and quota. Chatmark connects to it for interactive chats.")
	if a.actionButton(c, a.t("Check Antigravity connection"), "").Height(32).FontSize(13).AlignSelf(ui.Start).Disabled(disabled).Clicked() {
		a.catalogBusy = true
		a.settingsError, a.settingsNotice = "", ""
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			err := provider.CheckAntigravity(ctx)
			a.update(func() {
				a.catalogBusy = false
				if err != nil {
					a.settingsError = err.Error()
				} else {
					a.settingsNotice = "Antigravity is connected"
				}
			})
		}()
	}
	if a.providerEditorOpen {
		if a.settingsError != "" {
			ui.Text(c, a.t(a.settingsError)).TextColor(c.Theme().Danger)
		}
		if a.settingsNotice != "" {
			a.settingsHint(c, a.settingsNotice)
		}
	}
}
