package desktop

import "github.com/egoist/mygo/ui"

// Form dimensions and surface colors follow Plainmark's native controls.
func (a *app) actionButton(c *ui.Context, label, kind string) ui.Element {
	t := c.Theme()
	button := ui.ButtonBase(c).Label(label).Height(36).Padding(7, 12).Radius(6).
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

func (a *app) formInput(c *ui.Context, key, label string, value *string) ui.Element {
	t := c.Theme()
	var input ui.Element
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, label+":").FontSize(13).TextColor(t.TextMuted)
		c.Key(key)
		input = ui.TextInput(c, value).Label(label).Height(38).FillWidth().Padding(9).Radius(6).
			Border(1, t.Border.Mix(t.Text, .25)).Background(t.Surface).TextColor(t.Text).FontSize(16)
	})
	return input
}
