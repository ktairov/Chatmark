package desktop

import (
	"encoding/json"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	runtimeassets "chatmark"
	"chatmark/internal/settings"
	"github.com/egoist/mygo/ui"
)

type shortcutAction struct {
	ID, Label, Group, Shortcut string
}

const (
	settingsShortcut = "chatmark.settings"
	composerSubmit   = "chatmark.composer.submit"
	composerNewline  = "chatmark.composer.newline"
)

func isComposerShortcut(id string) bool {
	return id == composerSubmit || id == composerNewline
}

var shortcutRegistry = func() struct {
	Actions  []shortcutAction
	Reserved []string
} {
	var registry struct {
		Actions  []shortcutAction
		Reserved []string
	}
	if err := json.Unmarshal(runtimeassets.Keybindings, &registry); err != nil {
		panic(err)
	}
	return registry
}()

var shortcutSyntax = regexp.MustCompile(`^CmdOrCtrl(\+Alt)?(\+Shift)?\+([A-Z0-9]|F([1-9]|1[0-9]|2[0-4])|Enter|Space|Backspace|Delete|Home|End|PageUp|PageDown|Up|Down|Left|Right|Comma|Period|Slash|Backslash|Minus|Equal|Semicolon|Quote|Backquote|BracketLeft|BracketRight)$`)

func actionBinding(action shortcutAction, overrides map[string]string) string {
	if binding, ok := overrides[action.ID]; ok {
		return binding
	}
	return action.Shortcut
}

func (a *app) configuredShortcut(id string) string {
	for _, action := range shortcutRegistry.Actions {
		if action.ID == id {
			return actionBinding(action, a.preferences.Keybindings)
		}
	}
	return ""
}

func displayShortcut(binding string) string {
	if runtime.GOOS == "darwin" {
		return strings.NewReplacer("CmdOrCtrl+", "⌘", "Alt+", "⌥", "Shift+", "⇧", "Comma", ",").Replace(binding)
	}
	return strings.ReplaceAll(binding, "CmdOrCtrl", "Ctrl")
}

func validateShortcut(action shortcutAction, binding string, overrides map[string]string) error {
	if binding == "" {
		return nil
	}
	composerEnter := isComposerShortcut(action.ID) && (binding == "Enter" || binding == "Shift+Enter")
	if !composerEnter && !shortcutSyntax.MatchString(binding) {
		return fmt.Errorf("Use CmdOrCtrl with a supported key")
	}
	if slices.Contains(shortcutRegistry.Reserved, binding) {
		return fmt.Errorf("This shortcut is reserved for editing or window controls.")
	}
	for _, other := range shortcutRegistry.Actions {
		if other.ID != action.ID && actionBinding(other, overrides) == binding {
			return fmt.Errorf("Shortcut is already assigned to %s", other.Label)
		}
	}
	return nil
}

func (a *app) shortcutSettings(c *ui.Context, disabled bool) {
	draft := a.settingsDraft
	a.settingsHint(c, "Click a shortcut and press its keys. Escape cancels recording.")
	t := c.Theme()
	c.Key("search-shortcuts")
	textControl(c, a.t("Search keybindings"), &a.shortcutSearch).Placeholder(a.t("Search commands…")).FillWidth().Disabled(disabled)
	group := ""
	for _, action := range shortcutRegistry.Actions {
		if !strings.Contains(strings.ToLower(a.t(action.Label)+" "+a.t(action.Group)), strings.ToLower(a.shortcutSearch)) {
			continue
		}
		if group != action.Group {
			group = action.Group
			ui.Text(c, a.t(group)).FontSize(13).FontWeight(650).Margin(8, 0, 0)
		}
		c.Key(action.ID)
		ui.Column(c).FillWidth().Gap(6).Padding(6, 0).BorderWidth(0, 0, 1).BorderColor(t.Border).Children(func() {
			binding := actionBinding(action, draft.Keybindings)
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.t(action.Label)).Grow(1).FontSize(13)
				label := displayShortcut(binding)
				if label == "" {
					label = a.t("Not assigned")
				}
				recording := a.shortcutEditing == action.ID
				if recording {
					label = a.t("Press shortcut…")
				}
				record := a.actionButton(c, label, "").Label(a.t("Edit shortcut") + " · " + a.t(action.Label)).
					Width(146).Height(32).FontSize(12).Disabled(disabled)
				if recording {
					record.BorderColor(t.Accent).Background(t.Selection)
					if record.Shortcut(0, ui.KeyEscape) {
						a.shortcutEditing, a.settingsError = "", ""
					} else if value := recordShortcut(record, isComposerShortcut(action.ID)); value != "" {
						if err := validateShortcut(action, value, draft.Keybindings); err != nil {
							a.settingsError = err.Error()
						} else {
							a.assignShortcut(action.ID, value)
						}
					}
				}
				if record.Clicked() {
					a.shortcutEditing, a.settingsError = action.ID, ""
				}
				if iconButton(c, a.t("Clear shortcut")+" · "+a.t(action.Label), iconClose).Size(32, 32).Disabled(disabled || binding == "").Clicked() {
					a.assignShortcut(action.ID, "")
				}
				if _, customized := draft.Keybindings[action.ID]; iconButton(c, a.t("Reset shortcut")+" · "+a.t(action.Label), iconRefresh).
					Size(32, 32).Disabled(disabled || !customized).Clicked() {
					if err := validateShortcut(action, action.Shortcut, draft.Keybindings); err != nil {
						a.settingsError = err.Error()
					} else {
						delete(draft.Keybindings, action.ID)
						a.shortcutEditing, a.settingsError = "", ""
					}
				}
			})
		})
	}
}

var shortcutKeys = func() []struct {
	key  ui.Key
	name string
} {
	keys := []struct {
		key  ui.Key
		name string
	}{
		{ui.KeyEnter, "Enter"}, {ui.KeySpace, "Space"}, {ui.KeyBackspace, "Backspace"}, {ui.KeyDelete, "Delete"},
		{ui.KeyHome, "Home"}, {ui.KeyEnd, "End"}, {ui.KeyPageUp, "PageUp"}, {ui.KeyPageDown, "PageDown"},
		{ui.KeyUp, "Up"}, {ui.KeyDown, "Down"}, {ui.KeyLeft, "Left"}, {ui.KeyRight, "Right"},
		{ui.KeyComma, "Comma"}, {ui.KeyPeriod, "Period"}, {ui.KeySlash, "Slash"}, {ui.KeyBackslash, "Backslash"},
		{ui.KeyMinus, "Minus"}, {ui.KeyEqual, "Equal"}, {ui.KeySemicolon, "Semicolon"}, {ui.KeyQuote, "Quote"},
		{ui.KeyBackquote, "Backquote"}, {ui.KeyBracketLeft, "BracketLeft"}, {ui.KeyBracketRight, "BracketRight"},
	}
	add := func(key ui.Key, name string) {
		keys = append(keys, struct {
			key  ui.Key
			name string
		}{key, name})
	}
	for i := range 26 {
		add(ui.KeyA+ui.Key(i), string(rune('A'+i)))
	}
	for i := range 10 {
		add(ui.Key0+ui.Key(i), strconv.Itoa(i))
	}
	for i := range 12 {
		add(ui.KeyF1+ui.Key(i), "F"+strconv.Itoa(i+1))
	}
	return keys
}()

func recordShortcut(element ui.Element, composer bool) string {
	if composer {
		if element.Shortcut(0, ui.KeyEnter) {
			return "Enter"
		}
		if element.Shortcut(ui.Shift, ui.KeyEnter) {
			return "Shift+Enter"
		}
	}
	for _, mods := range []struct {
		mod    ui.Modifiers
		suffix string
	}{{0, ""}, {ui.Alt, "+Alt"}, {ui.Shift, "+Shift"}, {ui.Alt | ui.Shift, "+Alt+Shift"}} {
		for _, key := range shortcutKeys {
			if element.Shortcut(ui.Cmd|mods.mod, key.key) {
				return "CmdOrCtrl" + mods.suffix + "+" + key.name
			}
		}
	}
	return ""
}

func (a *app) resetShortcuts(draft *settings.Settings) {
	for _, action := range shortcutRegistry.Actions {
		delete(draft.Keybindings, action.ID)
	}
	a.shortcutEditing, a.settingsError = "", ""
}

func (a *app) assignShortcut(id, value string) {
	if a.settingsDraft.Keybindings == nil {
		a.settingsDraft.Keybindings = map[string]string{}
	}
	a.settingsDraft.Keybindings[id] = value
	a.shortcutEditing, a.settingsError = "", ""
}
