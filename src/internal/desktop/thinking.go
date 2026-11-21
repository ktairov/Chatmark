package desktop

import (
	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"github.com/egoist/mygo/ui"
)

func (a *app) thinkingPicker(c *ui.Context, disabled bool) {
	cfg := a.config
	modes := provider.ThinkingChoices(cfg)
	if cfg.Model == "" || len(modes) < 2 {
		return
	}
	mode := provider.ThinkingMode(cfg, a.file.Document.Meta.ThinkingMode)
	c.Key("composer-thinking")
	picker := ui.SelectBase(c, &mode)
	t := c.Theme()
	button := picker.Trigger.Label(a.t("Thinking mode")).Height(28).Gap(5).Padding(0, 7).
		AlignItems(ui.Center).Radius(6).Background(a.paletteColor("code", t.Surface)).Disabled(disabled)
	button.Children(func() {
		ui.Text(c, a.t("Thinking")+": "+a.thinkingLabel(mode)).FontSize(11).SingleLine()
		ui.Icon(c, iconChevronDown).Size(12, 12).TextColor(t.TextMuted)
	})
	selectList(c, picker, mode, modes, a.thinkingLabel, nil, 130)
	if button.Changed() {
		if a.file.IsDraft() {
			doc, err := a.file.Document.WithThinkingMode(mode)
			if err != nil {
				a.reportProblem(err.Error())
				return
			}
			a.file.Document = doc
		} else {
			a.mutate(func(d conversation.Document) (conversation.Document, error) { return d.WithThinkingMode(mode) }, nil)
		}
	}
}

func (a *app) thinkingLabel(mode string) string {
	labels := map[string]string{
		"auto": "Auto", "off": "Off", "none": "Off", "on": "On", "adaptive": "Adaptive",
		"minimal": "Minimal", "low": "Low", "medium": "Medium", "high": "High", "xhigh": "Extra high",
	}
	if label, ok := labels[mode]; ok {
		return a.t(label)
	}
	return mode
}
