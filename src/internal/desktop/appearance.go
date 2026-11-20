package desktop

import (
	_ "embed"
	"encoding/json"
	"math"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The palettes and translations come from the existing Chatmark frontend.
//
//go:embed themes.json
var themeData []byte

//go:embed ru.json
var russianData []byte
var palettes = func() map[string]map[string]map[string]string {
	var result map[string]map[string]map[string]string
	if err := json.Unmarshal(themeData, &result); err != nil {
		panic(err)
	}
	return result
}()
var russian = func() map[string]string {
	var result map[string]string
	if err := json.Unmarshal(russianData, &result); err != nil {
		panic(err)
	}
	return result
}()

func (a *app) t(text string) string {
	language := a.preferences.Language
	if language == "system" {
		language = a.resolvedLanguage
	}
	if strings.HasPrefix(language, "ru") {
		if value, ok := russian[text]; ok {
			return value
		}
	}
	return text
}
func (a *app) translatedStatus() string {
	if strings.HasPrefix(a.status, "Opened ") {
		if a.t("Settings") != "Settings" {
			return "Открыт " + strings.TrimPrefix(a.status, "Opened ")
		}
	}
	return a.t(a.status)
}
func (a *app) applyAppearance(c *ui.Context) {
	previousLanguage := a.resolvedLanguage
	a.resolvedLanguage = c.Locale()
	if a.win != nil && previousLanguage != a.resolvedLanguage && a.preferences.Language == "system" {
		a.menu()
	}
	prefs := a.preferences
	if a.settingsOpen && a.settingsDraft != nil {
		prefs = *a.settingsDraft
	}
	dark := c.Theme().Dark
	if prefs.ColorMode == "dark" {
		dark = true
	} else if prefs.ColorMode == "light" {
		dark = false
	}
	theme, mode, id := ui.LightTheme(), "light", prefs.DayTheme
	if dark {
		theme, mode, id = ui.DarkTheme(), "dark", prefs.NightTheme
	}
	if palettes[id] == nil {
		if dark {
			id = "mariana"
		} else {
			id = "ayu"
		}
	}
	p := palettes[id][mode]
	theme.Background, theme.Surface, theme.SurfaceHover = ui.Hex(p["page"]), ui.Hex(p["control"]), ui.Hex(p["selected"])
	theme.SurfacePressed, theme.Text, theme.TextMuted = ui.Hex(p["accentSoft"]), ui.Hex(p["text"]), ui.Hex(p["textSecondary"])
	theme.Border, theme.Accent, theme.Danger, theme.Warning = ui.Hex(p["border"]), ui.Hex(p["accent"]), ui.Hex(p["danger"]), ui.Hex(p["warning"])
	theme.AccentHover, theme.AccentPressed = theme.Accent.Mix(theme.Text, .1), theme.Accent.Mix(theme.Text, .2)
	linear := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= .04045 {
			return x / 12.92
		}
		return math.Pow((x+.055)/1.055, 2.4)
	}
	luminance := .2126*linear(theme.Accent.R) + .7152*linear(theme.Accent.G) + .0722*linear(theme.Accent.B)
	theme.AccentText = ui.Hex("#ffffff")
	if luminance > .179 {
		theme.AccentText = ui.Hex("#000000")
	}
	theme.Selection, theme.Focus = ui.Hex(p["accentSoft"]), theme.Accent.Alpha(.6)
	if c.Preferences().HighContrast {
		theme.Border = theme.Border.Mix(theme.Text, .4)
		theme.TextMuted = theme.TextMuted.Mix(theme.Text, .3)
	}
	c.SetTheme(theme)
	if a.win != nil && (a.nativeDark == nil || *a.nativeDark != dark) {
		source := mygo.ThemeLight
		if dark {
			source = mygo.ThemeDark
		}
		a.win.SetWindowButtonsTheme(source)
		copy := dark
		a.nativeDark = &copy
	}
	a.syncLocale()
}
