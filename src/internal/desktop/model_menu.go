package desktop

import (
	"strings"

	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"github.com/egoist/mygo/ui"
)

type modelChoice struct {
	provider, model    string
	connectionSettings bool
}

type modelGroup struct {
	id, label string
	models    []provider.Model
}

func modelDisplayName(connection settings.Provider, id string) string {
	if name := strings.TrimSpace(connection.ModelNames[id]); name != "" {
		return name
	}
	return id
}

func (a *app) modelGroups() []modelGroup {
	var groups []modelGroup
	for _, connection := range a.preferences.Providers {
		group := modelGroup{id: connection.ID, label: connection.Name}
		if connection.Local {
			group.label = a.t("Local · ") + group.label
		}
		positions := map[string]int{}
		for _, id := range connection.Models {
			if _, exists := positions[id]; !exists {
				positions[id] = len(group.models)
				group.models = append(group.models, provider.Model{ID: id, Name: modelDisplayName(connection, id)})
			}
		}
		if model := settings.Value(connection.DefaultModel); model != "" && len(group.models) == 0 {
			positions[model] = len(group.models)
			group.models = append(group.models, provider.Model{ID: model, Name: modelDisplayName(connection, model)})
		}
		for _, model := range a.catalogs[connection.ID] {
			index, exists := positions[model.ID]
			if !exists {
				positions[model.ID] = len(group.models)
				group.models = append(group.models, model)
			} else if model.Name != "" && model.Name != model.ID {
				group.models[index].Name = model.Name
			}
		}
		if len(group.models) > 0 {
			groups = append(groups, group)
		}
	}
	return groups
}

func (a *app) modelPicker(c *ui.Context, disabled bool) {
	t := c.Theme()
	current := modelChoice{provider: a.config.ID, model: a.config.Model}
	label := a.t("Choose model")
	if current.model != "" {
		label = current.model
		for _, connection := range a.preferences.Providers {
			if connection.ID == current.provider {
				label = connection.Name + " · " + a.catalogModelName(connection, current.model)
				break
			}
		}
	}
	c.Key("composer-model")
	picker := ui.SelectBase(c, &current)
	trigger := picker.Trigger.Label(a.t("Model")).Tooltip(label).MaxWidth(240).Height(28).Padding(0, 7).
		Radius(6).Gap(6).AlignItems(ui.Center).Background(a.paletteColor("code", t.Surface)).Disabled(disabled)
	if trigger.Hovered() {
		trigger.Background(t.SurfaceHover)
	}
	trigger.Children(func() {
		ui.Text(c, label).FontSize(11).SingleLine().MinWidth(0).Ellipsis("…")
		ui.Icon(c, iconChevronUp).Size(13, 13).Shrink(0).TextColor(t.TextMuted)
	})
	picker.Popup(func(panel ui.Element) {
		groups := a.modelGroups()
		w, h := c.Size()
		popupSurface(c, panel)
		panel.AttachTo(trigger, ui.AnchorTopLeft, ui.AnchorBottomLeft).Margin(0).Top(-8).
			Width(min(340, w-40)).Padding(6).Radius(10).Shadow(0, 14, 42, 0, ui.RGBA(0, 0, 0, .13)).
			Label(a.t("Available provider models"))
		menuHeight := float32(0)
		if len(groups) == 0 {
			menuHeight = 55
		}
		for index, group := range groups {
			if index > 0 {
				menuHeight += 11
			}
			menuHeight += 22 + 29*float32(len(group.models))
		}
		viewportHeight := min(420, h/2, menuHeight)
		scroll := ui.Scroll(c).FillWidth().Height(viewportHeight)
		if menuHeight > viewportHeight {
			scroll.PaddingEnd(scrollbarGutter(c))
		}
		scroll.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				for index, group := range groups {
					if index > 0 {
						menuDivider(c)
					}
					ui.Row(c).Height(22).FillWidth().AlignItems(ui.Center).Children(func() {
						ui.Text(c, group.label).FontSize(10).FontWeight(650).TextColor(t.TextMuted).Padding(0, 8).Grow(1)
						if index == 0 {
							advanced := picker.Item(modelChoice{connectionSettings: true}).Label(a.t("Connection settings")).
								Tooltip(a.t("Connection settings")).Size(26, 22).Radius(5).AlignItems(ui.Center).Justify(ui.Center)
							if advanced.Highlighted() {
								advanced.Background(t.Selection)
							}
							advanced.Children(func() {
								ui.Icon(c, iconSettings).Size(13, 13).TextColor(t.TextMuted)
							})
						}
					})
					for _, model := range group.models {
						a.modelMenuOption(c, picker, current, group.id, model)
					}
				}
				if len(groups) == 0 {
					ui.Text(c, a.t("No models configured. Add one in Providers.")).FontSize(11).TextColor(t.TextMuted).Padding(4, 8)
					advanced := picker.Item(modelChoice{connectionSettings: true})
					if advanced.Highlighted() {
						advanced.Background(t.Selection)
					}
					menuRow(c, advanced, a.t("Connection settings"), iconSettings, false).Height(28)
				}
			})
		})
	})
	if trigger.Changed() {
		if current.connectionSettings {
			a.modelConnectionOpen = true
		} else {
			a.selectProvider(current.provider)
			a.config.Model = current.model
			a.persistSession()
		}
	}
}

func (a *app) catalogModelName(connection settings.Provider, id string) string {
	for _, model := range a.catalogs[connection.ID] {
		if model.ID == id && model.Name != "" && model.Name != id {
			return model.Name
		}
	}
	return modelDisplayName(connection, id)
}

func (a *app) modelMenuOption(c *ui.Context, picker ui.SelectParts[modelChoice], current modelChoice, id string, model provider.Model) {
	t := c.Theme()
	value := modelChoice{provider: id, model: model.ID}
	selected := current == value
	c.Key(value)
	row := ui.Row(c).FillWidth().Height(29).Radius(6).AlignItems(ui.Center)
	row.Children(func() {
		option := picker.Item(value).Label(model.Name).Grow(1).MinWidth(0).Height(29).Radius(6).
			Padding(0, 8).Gap(8).AlignItems(ui.Center)
		ink := t.Text
		if option.Highlighted() {
			row.Background(t.Selection)
		}
		if selected {
			ink = readableColor(t.Accent, t.Surface, t.Text)
		}
		option.Children(func() {
			if selected {
				ui.Icon(c, iconCheck).Size(13, 13).Shrink(0).TextColor(ink)
			} else {
				ui.Box(c).Size(13, 13).Shrink(0)
			}
			label := model.Name
			if label == "" {
				label = model.ID
			}
			ui.Text(c, label).FontSize(12).TextColor(ink).SingleLine().MinWidth(0).Ellipsis("…")
		})
		isDefault := settings.Value(a.preferences.DefaultProvider) == id && settings.Value(a.preferences.DefaultModel) == model.ID
		star := iconStar
		label := a.t("Make default for new conversations")
		if isDefault {
			star, label = iconStarFilled, a.t("Remove default model")
		}
		button := ui.ButtonBase(c).Label(label+" · "+model.ID).Tooltip(label).Size(28, 28).Shrink(0).
			Radius(6).AlignItems(ui.Center).Justify(ui.Center).Disabled(a.busy)
		color := t.TextMuted
		if isDefault {
			color = t.Accent
		}
		if button.Hovered() {
			row.Background(t.Selection)
		}
		button.Children(func() { ui.Icon(c, star).Size(14, 14).TextColor(color) })
		if button.Clicked() {
			a.saveModelDefault(value, isDefault)
		}
	})
}

func (a *app) modelConnectionDialog(c *ui.Context) {
	close := func() { a.modelConnectionOpen = false }
	a.dialog(c, a.t("Connection settings"), 460, 0, a.catalogBusy, close, func() {
		dialogBody(c, func() { a.connection(c) })
		dialogFooter(c, func() {
			if a.dialogActionButton(c, a.t("Done"), "primary").Disabled(a.catalogBusy).Clicked() {
				a.persistSession()
				close()
			}
		})
	})
}

func (a *app) saveModelDefault(model modelChoice, clear bool) {
	if a.navigationBlocked() || a.configPath == "" {
		return
	}
	next, path := a.preferences.Clone(), a.configPath
	if clear {
		next.DefaultProvider, next.DefaultModel = nil, nil
	} else {
		next.DefaultProvider, next.DefaultModel = settings.Ptr(model.provider), settings.Ptr(model.model)
	}
	a.busy = true
	go func() {
		saved, err := settings.Save(path, next)
		a.update(func() {
			a.busy = false
			if err != nil {
				a.reportProblem(err.Error())
				return
			}
			a.preferences = saved
		})
	}()
}
