package desktop

import (
	"strings"

	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"github.com/egoist/mygo/ui"
)

type modelChoice struct {
	provider, model string
}

type modelGroup struct {
	id, label string
	models    []provider.Model
}

func modelDisplayName(connection settings.Provider, id string) string {
	if connection.Kind == provider.AntigravityKind && id == provider.AntigravityModel {
		return "CLI default"
	}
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
		for _, model := range a.catalogs[connection.ID] {
			index, exists := positions[model.ID]
			if !exists {
				if connection.Kind == "chatgpt" {
					continue
				}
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
				label = a.modelChoiceLabel(connection, current.model)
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
	wasOpen := ui.Local(trigger, "catalog-open", func() bool { return false })
	picker.Popup(func(panel ui.Element) {
		if !*wasOpen {
			a.refreshOllamaCatalogs(c.Now())
		}
		groups := a.modelGroups()
		w, h := c.Size()
		popupSurface(c, panel)
		panel.AttachTo(trigger, ui.AnchorTopLeft, ui.AnchorBottomLeft).Margin(0).Top(-8).
			Width(min(340, w-40)).Padding(6).Radius(10).Shadow(0, 14, 42, 0, ui.RGBA(0, 0, 0, .13)).
			Label(a.t("Available provider models"))
		const providerLabelHeight = 18
		menuHeight := float32(0)
		if len(groups) == 0 {
			menuHeight = 26
		}
		for index, group := range groups {
			if index > 0 {
				menuHeight += 11
			}
			menuHeight += providerLabelHeight + 29*float32(len(group.models))
		}
		viewportHeight := min(420, h/2, menuHeight)
		scroll := ui.Scroll(c).FillWidth().Height(viewportHeight)
		if menuHeight > viewportHeight {
			compactPopupScrollbar(c, panel, scroll)
		}
		scroll.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				for index, group := range groups {
					if index > 0 {
						menuDivider(c)
					}
					ui.Row(c).Height(providerLabelHeight).FillWidth().AlignItems(ui.End).Children(func() {
						ui.Text(c, group.label).FontSize(10).FontWeight(650).TextColor(t.TextMuted).Padding(0, 8).Grow(1)
					})
					for _, model := range group.models {
						a.modelMenuOption(c, picker, current, group.id, model)
					}
				}
				if len(groups) == 0 {
					ui.Text(c, a.t("No models configured. Add one in Providers.")).FontSize(11).TextColor(t.TextMuted).Padding(4, 8)
				}
			})
		})
	})
	*wasOpen = picker.Open()
	if trigger.Changed() {
		a.selectProvider(current.provider)
		a.config.Model = current.model
		a.persistSession()
	}
}

func (a *app) modelChoiceLabel(p settings.Provider, id string) string {
	return p.Name + " · " + a.catalogModelName(p, id)
}

func (a *app) catalogModelName(connection settings.Provider, id string) string {
	for _, model := range a.catalogs[connection.ID] {
		if model.ID == id && model.Name != "" && model.Name != id {
			return model.Name
		}
	}
	return modelDisplayName(connection, id)
}

func (a *app) responseModelName(providerID, model string) string {
	if model == "" {
		return ""
	}
	var legacyName string
	for _, p := range a.preferences.Providers {
		if p.ID == providerID {
			name := a.catalogModelName(p, model)
			if name != model {
				return name
			}
			return ""
		}
	}
	// Older messages can identify the provider by protocol kind.
	for _, p := range a.preferences.Providers {
		if p.Kind != providerID {
			continue
		}
		name := a.catalogModelName(p, model)
		if name == model {
			continue
		}
		if legacyName != "" && legacyName != name {
			return ""
		}
		legacyName = name
	}
	return legacyName
}

func (a *app) modelMenuOption(c *ui.Context, picker ui.SelectParts[modelChoice], current modelChoice, id string, model provider.Model) {
	t := c.Theme()
	value := modelChoice{provider: id, model: model.ID}
	selected := current == value
	c.Key(value)
	row := ui.Row(c).FillWidth().Height(29).Radius(6).AlignItems(ui.Center)
	row.Children(func() {
		option := picker.Item(value).Label(model.Name).Grow(1).MinWidth(0).Height(29).Radius(6).
			Padding(0, 8).PaddingStart(16).Gap(8).AlignItems(ui.Center)
		ink := t.Text
		if option.Highlighted() {
			row.Background(t.Selection)
		}
		if selected {
			ink = readableColor(t.Accent, t.Surface, t.Text)
		}
		option.Children(func() {
			label := model.Name
			if label == "" {
				label = model.ID
			}
			ui.Text(c, label).FontSize(12).TextColor(ink).SingleLine().Grow(1).MinWidth(0).Ellipsis("…")
			if selected {
				ui.Icon(c, iconCheck).Size(13, 13).Shrink(0).TextColor(ink)
			}
		})
		isDefault := settings.Value(a.preferences.DefaultProvider) == id && settings.Value(a.preferences.DefaultModel) == model.ID
		star := iconStar
		label := a.t("Make default for new conversations")
		if isDefault {
			star, label = iconStarFilled, a.t("Remove default model")
		}
		button := ui.ButtonBase(c).Label(label+" · "+model.ID).Tooltip(label).Size(28, 28).Shrink(0).
			Radius(6).AlignItems(ui.Center).Justify(ui.Center).Disabled(a.busy())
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
	withBusy(a, func() bool { return a.configPath == path }, func() (settings.Settings, error) {
		return settings.Save(path, next)
	}, func(saved settings.Settings, err error) {
		if err != nil {
			a.reportError("Saving default model", err)
			return
		}
		a.preferences = saved
	})
}
