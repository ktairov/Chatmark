package desktop

import "github.com/egoist/mygo/ui"

const minChatEditorHeight float32 = 48

func maxChatEditorHeight(c *ui.Context) float32 {
	_, height := c.Size()
	return max(minChatEditorHeight, height*.45)
}

func chatEditorHeight(c *ui.Context, preferred, fallback float32) float32 {
	if preferred <= 0 {
		return fallback
	}
	return min(max(preferred, minChatEditorHeight), maxChatEditorHeight(c))
}

func (a *app) chatEditorGrip(c *ui.Context, input ui.Element, preferred *float32, fromTop, disabled bool) {
	height := input.Bounds().H
	grip := ui.Box(c).Key("editor-resize").Absolute().AlignItems(ui.Center).Justify(ui.Center).
		Focusable().Role(ui.RoleSplitter).Range(float64(minChatEditorHeight), float64(maxChatEditorHeight(c)), float64(height)).Disabled(disabled)
	label, direction := "Resize message editor", float32(1)
	if fromTop {
		label, direction = "Resize composer", -1
		grip.Top(0).StartPercent(50).MarginStart(-17).Size(34, 13)
	} else {
		grip.Bottom(3).End(5).Size(16, 16)
	}
	grip.Label(a.t(label)).Tooltip(a.t("Drag to resize. Double-click to reset."))
	if !disabled {
		grip.Cursor(ui.CursorResizeNS)
	}
	ink := a.chromeMuted(c)
	if grip.Hovered() || grip.FocusVisible() {
		ink = c.Theme().Accent
	}
	grip.Children(func() {
		if fromTop {
			ui.Box(c).Size(18, 2).Radius(1).Background(ink.Alpha(.65))
		} else {
			ui.Icon(c, iconCompactResize).Size(11, 11).TextColor(ink)
		}
	})
	if disabled {
		return
	}
	doubleClick := grip.DoubleClicked()
	if doubleClick || grip.Shortcut(0, ui.KeyHome) {
		if doubleClick {
			input.Focus()
		}
		if *preferred != 0 {
			*preferred, a.layoutChanged = 0, c.Now()
			c.Invalidate()
		}
		return
	}
	_, dy, _ := grip.Dragged()
	if _, _, released := grip.DragEnded(); released {
		input.Focus()
	}
	if grip.Shortcut(0, ui.KeyUp) {
		dy -= 16
	}
	if grip.Shortcut(0, ui.KeyDown) {
		dy += 16
	}
	if dy == 0 {
		return
	}
	if next := chatEditorHeight(c, max(minChatEditorHeight, height+direction*dy), minChatEditorHeight); next != height {
		*preferred, a.layoutChanged = next, c.Now()
		c.Invalidate()
	}
}
