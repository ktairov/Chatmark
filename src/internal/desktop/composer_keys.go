package desktop

import (
	"strings"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type shortcutChord struct {
	mods ui.Modifiers
	key  ui.Key
}

func parseShortcutChord(binding string) shortcutChord {
	parts := strings.Split(binding, "+")
	var chord shortcutChord
	for _, part := range parts[:len(parts)-1] {
		switch part {
		case "CmdOrCtrl":
			chord.mods |= ui.Cmd
		case "Shift":
			chord.mods |= ui.Shift
		case "Alt":
			chord.mods |= ui.Alt
		default:
			return shortcutChord{}
		}
	}
	for _, key := range shortcutKeys {
		if key.name == parts[len(parts)-1] {
			chord.key = key.key
			break
		}
	}
	return chord
}

func (a *app) composerInput(c *ui.Context, disabled bool) ui.Element {
	input := ui.TextAreaBase(c, &a.draft).Label(a.t("Message")).Placeholder(a.t("Message the model…")).
		Height(chatEditorHeight(c, a.state.ComposerHeight, 63)).Padding(6, 6).FillWidth().Disabled(disabled)
	if disabled || a.modalOpen() {
		return input
	}
	services := c.Services()
	input.OnPaste(func(string) bool {
		for _, item := range services.ReadClipboardData(transfer.PNG).Items() {
			if data, err := item.Read(transfer.PNG); err == nil {
				a.pasteClipboardImage(data)
			}
		}
		return false
	})
	type newlineEdit struct {
		pending bool
		caret   int
	}
	edit := ui.Local(input, "newline", func() newlineEdit { return newlineEdit{} })
	if edit.caret != 0 {
		input.SetTextSelection(edit.caret, edit.caret)
		edit.caret = 0
	}
	submit := parseShortcutChord(a.configuredShortcut(composerSubmit))
	newline := parseShortcutChord(a.configuredShortcut(composerNewline))
	input.OnTextKey(func(key ui.TextKey) bool {
		if a.handleReferenceKey(key) {
			return true
		}
		switch (shortcutChord{mods: key.Mods, key: key.Key}) {
		case submit:
			a.draft = key.Text()
			a.activateSendAction()
			return true
		case newline:
			edit.pending = true
			return true
		}
		return key.Key == ui.KeyEnter
	})

	// Modified keys that are handled as shortcuts skip the editor callback.
	if submit.key != ui.KeyUnknown && input.Shortcut(submit.mods, submit.key) {
		a.activateSendAction()
	}
	if edit.pending || newline.key != ui.KeyUnknown && input.Shortcut(newline.mods, newline.key) {
		start, end := input.TextSelection()
		text := []rune(a.draft)
		start, end = min(start, len(text)), min(end, len(text))
		a.draft = string(text[:start]) + "\n" + string(text[end:])
		edit.pending, edit.caret = false, start+1
		c.Invalidate()
	}
	return input
}
