package desktop

import "github.com/egoist/mygo/ui"

// Form dimensions and surface colors follow Plainmark's native controls.
func (a *app) actionButton(c *ui.Context, label, kind string) ui.Element {
	t := c.Theme()
	button := ui.ButtonBase(c).Label(label).Height(36).Padding(0, 12).Radius(6).AlignItems(ui.Center).Justify(ui.Center).
		Border(1, t.Border).Background(t.Background).TextColor(t.Text).FontSize(16)
	switch kind {
	case "primary":
		button.Background(t.Accent).BorderColor(t.Accent).TextColor(t.AccentText)
	case "danger":
		button.Background(t.Danger).BorderColor(t.Danger).
			TextColor(readableColor(ui.Hex("#ffffff"), t.Danger, ui.Hex("#000000")))
	}
	if button.Hovered() {
		switch kind {
		case "primary":
			button.Background(t.Accent.Mix(t.Text, .08))
		case "danger":
			button.Background(t.Danger.Mix(t.Text, .08))
		default:
			button.Background(t.Accent.Mix(t.Surface, .86))
		}
	}
	return button.Children(func() { ui.Text(c, label).SingleLine() })
}

func (a *app) dialogActionButton(c *ui.Context, label, kind string) ui.Element {
	t := c.Theme()
	button := ui.ButtonBase(c).Label(label).Height(35).Padding(0, 12).Radius(8).
		AlignItems(ui.Center).Justify(ui.Center).FontSize(14).FontWeight(400).TextColor(t.Text)
	switch kind {
	case "primary":
		button.Padding(0, 14).Background(sendAccent(t.Accent)).TextColor(ui.Hex("#ffffff"))
	case "danger":
		button.Background(t.Danger).TextColor(readableColor(ui.Hex("#ffffff"), t.Danger, ui.Hex("#000000")))
	default:
		button.Border(1, t.Border).Background(a.paletteColor("code", t.Surface))
		if button.Hovered() {
			button.Background(t.SurfaceHover)
		}
	}
	return button.Children(func() { ui.Text(c, label).SingleLine() })
}

func (a *app) formInput(c *ui.Context, key, label string, value *string) ui.Element {
	var input ui.Element
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		formLabel(c, label)
		c.Key(key)
		input = textControl(c, label, value).FillWidth()
	})
	return input
}

// popupSurface follows Plainmark's menu styling while MyGo handles placement.
func popupSurface(c *ui.Context, panel ui.Element) {
	t := c.Theme()
	panel.Margin(5, 0, 0, 0).Padding(5).Radius(9).Background(t.Surface).
		Border(1, t.Border).Shadow(0, 10, 32, 0, ui.RGBA(0, 0, 0, .24))
}

func formSelect(c *ui.Context, label string, value *string, options []string, disabled bool) ui.Element {
	return namedSelect(c, label, value, options, disabled, nil)
}

func namedSelect(c *ui.Context, label string, value *string, options []string, disabled bool, display func(string) string) ui.Element {
	if display == nil {
		display = func(value string) string { return value }
	}
	return valueSelect(c, label, value, options, disabled, display)
}

func valueSelect[T comparable](c *ui.Context, label string, value *T, options []T, disabled bool, display func(T) string) ui.Element {
	t := c.Theme()
	selectParts := ui.SelectBase(c, value)
	button := selectParts.Trigger.Label(label).Height(38).MinWidth(0).Padding(0, 9).Gap(8).
		Radius(6).Border(1, formBorder(c)).Background(t.Surface).AlignItems(ui.Center).
		Disabled(disabled || len(options) == 0)
	if button.Hovered() {
		button.Background(t.Surface.Mix(t.Text, .05))
	}

	button.Children(func() {
		ui.Text(c, display(*value)).FontSize(14).SingleLine().MinWidth(0).Grow(1).Ellipsis("…")
		ui.Icon(c, iconChevronDown).Size(13, 13).Shrink(0).TextColor(t.TextMuted)
	})
	selectList(c, selectParts, *value, options, display, nil, 0)
	return button
}

// MyGo overlays the thumb and its wider pointer target on the scroll viewport.
func scrollbarGutter(c *ui.Context) float32 {
	return max(6, c.Theme().ScrollbarWidth) + 8
}

func scrollbarTrackWidth(c *ui.Context) float32 {
	width := c.Theme().ScrollbarWidth
	if width <= 0 {
		width = 6
	}
	return width + 6
}

func compactPopupScrollbar(c *ui.Context, panel, scroll ui.Element) {
	// Use the popup's edge padding for the track while keeping its full
	// pointer target clear of the menu rows and trailing controls.
	panel.PaddingEnd(1)
	scroll.PaddingEnd(scrollbarTrackWidth(c))
}

// SelectBase supplies keyboard selection and puts the popup inside the active dialog.
func selectList[T comparable](c *ui.Context, parts ui.SelectParts[T], value T, options []T, display func(T) string, icon *ui.SVG, width float32) {
	t := c.Theme()
	parts.Popup(func(panel ui.Element) {
		popupSurface(c, panel)
		panel.MinWidth(max(width, parts.Trigger.Bounds().W)).Radius(8).Shadow(0, 8, 28, 0, ui.RGBA(0, 0, 0, .14))
		const visibleOptions = 7
		scroll := ui.Scroll(c).FillWidth().Height(float32(min(len(options), visibleOptions) * 32))
		if len(options) > visibleOptions {
			compactPopupScrollbar(c, panel, scroll)
		}
		scroll.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				for _, option := range options {
					label := display(option)
					row := parts.Item(option).Label(label).Height(32).FillWidth().Padding(0, 9).Gap(9).
						Radius(5).AlignItems(ui.Center)
					if row.Hovered() || row.Highlighted() && (option != value || parts.Trigger.FocusVisible()) {
						row.Background(t.Background)
					}
					row.Children(func() {
						if icon != nil {
							ui.Icon(c, icon).Size(15, 15).Shrink(0).TextColor(t.TextMuted)
						}
						ui.Text(c, label).FontSize(14).SingleLine().MinWidth(0).Grow(1).Ellipsis("…")
						if option == value {
							ui.Icon(c, iconCheck).Size(14, 14).Shrink(0).TextColor(t.Accent)
						}
					})
				}
			})
		})
	})
}

func formBorder(c *ui.Context) ui.Color {
	t := c.Theme()
	return t.Border.Mix(t.Text, .25)
}

func textControl(c *ui.Context, label string, value *string) ui.Element {
	t := c.Theme()
	return ui.TextInput(c, value).Label(label).Height(38).Padding(9).Radius(6).
		Border(1, formBorder(c)).Background(t.Surface).TextColor(t.Text).FontSize(16)
}

func textAreaControl(c *ui.Context, label string, value *string, height float32) ui.Element {
	t := c.Theme()
	return ui.TextArea(c, value).Label(label).Height(height).FillWidth().Padding(9).Radius(6).
		Border(1, formBorder(c)).Background(t.Surface).TextColor(t.Text).FontSize(14)
}

func formLabel(c *ui.Context, label string) {
	ui.Text(c, label+":").FontSize(13).TextColor(c.Theme().TextMuted)
}

func labeledInput(c *ui.Context, label string, value *string) ui.Element {
	var input ui.Element
	ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
		formLabel(c, label)
		c.Key(label)
		input = textControl(c, label, value).FillWidth()
	})
	return input
}

func field(c *ui.Context, label string, value *string, disabled, password bool) {
	input := labeledInput(c, label, value).Disabled(disabled)
	if password {
		input.Password()
	}
}
func choice(c *ui.Context, label string, value *string, options []string, disabled bool, display func(string) string) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
		formLabel(c, label)
		c.Key(label)
		namedSelect(c, label, value, options, disabled, display).FillWidth()
	})
}
