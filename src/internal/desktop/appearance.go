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

func (a *app) language() string {
	language := a.preferences.Language
	if a.settingsOpen && a.settingsDraft != nil {
		language = a.settingsDraft.Language
	}
	if language == "system" {
		language = a.resolvedLanguage
	}
	return language
}

func (a *app) t(text string) string {
	if strings.HasPrefix(a.language(), "ru") {
		if value, ok := russian[text]; ok {
			return value
		}
	}
	return text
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
		if a.settingsThemePreview != "" {
			prefs.ColorMode = a.settingsThemePreview
		}
	} else if a.menuColorMode != "" {
		prefs.ColorMode = a.menuColorMode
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
	a.palette = p
	theme.Font = displayFont(prefs.UIFont)
	theme.FontSize = 14
	theme.Radius = 8
	theme.Background, theme.Surface, theme.SurfaceHover = ui.Hex(p["page"]), ui.Hex(p["control"]), ui.Hex(p["accentSoft"])
	theme.SurfacePressed, theme.Text, theme.TextMuted = ui.Hex(p["accentSoft"]), ui.Hex(p["text"]), ui.Hex(p["textSecondary"])
	theme.Border, theme.Accent, theme.Danger, theme.Warning = ui.Hex(p["border"]), ui.Hex(p["accent"]), ui.Hex(p["danger"]), ui.Hex(p["warning"])
	theme.AccentHover, theme.AccentPressed = theme.Accent.Mix(theme.Text, .1), theme.Accent.Mix(theme.Text, .2)

	theme.AccentText = ui.Hex("#ffffff")
	if luminance(theme.Accent) > .179 {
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

func (a *app) chromeMuted(c *ui.Context) ui.Color {
	if c.Preferences().HighContrast {
		return c.Theme().TextMuted
	}
	return a.paletteColor("muted", c.Theme().TextMuted)
}

func luminance(color ui.Color) float64 {
	linear := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= .04045 {
			return x / 12.92
		}
		return math.Pow((x+.055)/1.055, 2.4)
	}
	return .2126*linear(color.R) + .7152*linear(color.G) + .0722*linear(color.B)
}

func readableColor(color, background, text ui.Color) ui.Color {
	level := luminance(background)
	contrast := func(c ui.Color) float64 {
		x := luminance(c)
		return (max(x, level) + .05) / (min(x, level) + .05)
	}
	if contrast(color) >= 4.5 {
		return color
	}
	if contrast(text) < 4.5 {
		text = ui.Hex("#ffffff")
		if level > .179 {
			text = ui.Hex("#000000")
		}
	}
	low, high := float32(0), float32(1)
	for range 12 {
		mid := (low + high) / 2
		if contrast(color.Mix(text, mid)) >= 4.5 {
			high = mid
		} else {
			low = mid
		}
	}
	return color.Mix(text, high)
}
