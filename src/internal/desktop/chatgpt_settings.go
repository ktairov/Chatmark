package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"chatmark/internal/chatgptauth"
	"chatmark/internal/settings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type chatGPTAccountView struct {
	session chatgptauth.Session
	err     error
	busy    bool
	cancel  context.CancelFunc
}

func (a *app) chatGPTAccount(c *ui.Context, id string, disabled bool) {
	saved := slices.ContainsFunc(a.preferences.Providers, func(p settings.Provider) bool {
		return p.ID == id && p.Kind == "chatgpt"
	})
	if !saved || a.configPath == "" {
		a.settingsHint(c, "Save the ChatGPT connection before signing in")
		return
	}
	if a.chatGPTAccounts == nil {
		a.chatGPTAccounts = map[string]*chatGPTAccountView{}
	}
	view := a.chatGPTAccounts[id]
	if view == nil {
		view = &chatGPTAccountView{}
		a.chatGPTAccounts[id] = view
		a.changeChatGPTAccount(id, view, "status")
	}
	label := "Not signed in"
	if view.session.SignedIn {
		switch {
		case view.session.Expired:
			label = "ChatGPT session expired"
		case !view.session.PlanEnabled:
			label = "ChatGPT plan usage was not authorized"
		default:
			label = "Signed in to ChatGPT"
		}
	}
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(7).Padding(10).Radius(8).Border(1, t.Border).Children(func() {
		ui.Text(c, a.t("ChatGPT account")).FontSize(13).FontWeight(650)
		ui.Text(c, a.t(label)).FontSize(12).TextColor(t.TextMuted)
		if view.session.Email != "" {
			ui.Text(c, view.session.Email).FontSize(12).Selectable()
		}
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
			if view.busy && view.cancel != nil {
				ui.Text(c, a.t("Waiting for browser sign-in…")).FontSize(12).TextColor(t.TextMuted)
				if quietButton(c, a.t("Cancel")).Clicked() {
					view.cancel()
				}
				return
			}
			if a.actionButton(c, a.t("Continue with ChatGPT"), "").FontSize(13).Disabled(disabled || view.busy).Clicked() {
				a.changeChatGPTAccount(id, view, "sign-in")
			}
			if view.session.SignedIn &&
				a.actionButton(c, a.t("Sign out"), "").FontSize(13).Disabled(disabled || view.busy).Clicked() {
				a.changeChatGPTAccount(id, view, "sign-out")
			}
		})
		if view.err != nil {
			ui.Text(c, a.t(view.err.Error())).FillWidth().FontSize(12).TextColor(t.Danger)
		}
	})
}

func (a *app) changeChatGPTAccount(id string, view *chatGPTAccountView, action string) {
	ctx, cancel := context.WithCancel(context.Background())
	view.busy, view.err = true, nil
	if action == "sign-in" {
		view.cancel = cancel
	}
	root := filepath.Dir(a.configPath)
	go func() {
		defer cancel()
		var info chatgptauth.Session
		var err error
		switch action {
		case "sign-in":
			info, err = chatgptauth.SignIn(ctx, root, id, func(target string) error {
				opened := make(chan error, 1)
				a.update(func() {
					if ctx.Err() != nil {
						opened <- ctx.Err()
						return
					}
					opened <- mygo.Shell.OpenExternal(target)
				})
				select {
				case err := <-opened:
					return err
				case <-ctx.Done():
					return ctx.Err()
				}
			})
		case "sign-out":
			err = chatgptauth.SignOut(ctx, root, id)
			if err == nil {
				info, err = chatgptauth.Status(ctx, root, id)
			}
		default:
			info, err = chatgptauth.Status(ctx, root, id)
		}
		a.update(func() {
			view.busy, view.cancel = false, nil
			if err == nil {
				view.session = info
				if action == "sign-in" || action == "sign-out" {
					delete(a.catalogs, id)
					for key := range a.modelProfiles {
						if key.id == id && key.kind == "chatgpt" {
							delete(a.modelProfiles, key)
						}
					}
				}
			} else if !errors.Is(err, context.Canceled) {
				view.err = err
			}
		})
	}()
}
