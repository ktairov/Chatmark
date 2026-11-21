package desktop

import "github.com/egoist/mygo/ui"

func chromeIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

var (
	iconClose        = chromeIcon(`<path d="m6 6 12 12M18 6 6 18"/>`)
	iconSettings     = chromeIcon(`<path d="m9 3-.7 2.3-2 .9L4 5.5l-2 3.4 1.8 1.7v2.8L2 15.1l2 3.4 2.3-.7 2 .9L9 21h4l.7-2.3 2-.9 2.3.7 2-3.4-1.8-1.7v-2.8L20 8.9l-2-3.4-2.3.7-2-.9L13 3z"/><circle cx="11" cy="12" r="3"/>`)
	iconFolder       = chromeIcon(`<path d="M3 6h7l2 2h9v12H3zM12 11v6m-3-3h6"/>`)
	iconPlus         = chromeIcon(`<path d="M12 4v16M4 12h16"/>`)
	iconNewChat      = chromeIcon(`<path d="M4 4h16v13H9l-5 4zM12 7v7m-3.5-3.5h7"/>`)
	iconWorkspace    = chromeIcon(`<rect x="4" y="5" width="16" height="14" rx="2"/><path d="M4 9h16"/>`)
	iconSidebar      = chromeIcon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16m7-11-3 3 3 3"/>`)
	iconEdit         = chromeIcon(`<path d="m4 16-1 5 5-1L20 8l-4-4L4 16zM14 6l4 4"/>`)
	iconTag          = chromeIcon(`<path d="M3 4h8l9 9-7 7-9-9z"/><circle cx="8" cy="9" r="1"/>`)
	iconMore         = chromeIcon(`<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>`)
	iconContext      = chromeIcon(`<path d="M6 3h8l4 4v14H6zM14 3v5h4M9 12h6m-6 4h6"/>`)
	iconAttach       = chromeIcon(`<path d="m8 13 6-6a3 3 0 0 1 4 4l-8 8a5 5 0 0 1-7-7l9-9"/>`)
	iconSend         = chromeIcon(`<path d="M12 19V5m-6 6 6-6 6 6"/>`)
	iconClock        = chromeIcon(`<circle cx="12" cy="12" r="8"/><path d="M12 7v5l3 2"/>`)
	iconPlay         = chromeIcon(`<path d="m8 5 12 7-12 7z"/>`)
	iconPause        = chromeIcon(`<path d="M9 6v12m6-12v12"/>`)
	iconWarning      = chromeIcon(`<circle cx="12" cy="12" r="8"/><path d="M12 8v4m0 4h.01"/>`)
	iconStop         = chromeIcon(`<rect x="6" y="6" width="12" height="12" rx="2"/>`)
	iconImport       = chromeIcon(`<path d="M12 4v11m-4-4 4 4 4-4M4 16v4h16v-4"/>`)
	iconBook         = chromeIcon(`<path d="M12 5v15M12 5C8 3 5 3 3 4v15c3-1 6-1 9 1 3-2 6-2 9-1V4c-2-1-5-1-9 1z"/>`)
	iconKeyboard     = chromeIcon(`<rect x="3" y="6" width="18" height="12" rx="2"/><path d="M7 10h.01m3 0h.01m4 0h.01m3 0h.01M8 14h8"/>`)
	iconLanguage     = chromeIcon(`<path d="M3 6h12M9 3v3M5 9c1 3 4 5 7 7m-6 0c4-2 7-5 7-10m1 15 4-9 4 9m-7-2h6"/>`)
	iconType         = chromeIcon(`<path d="M4 6V4h16v2M12 4v16m-4 0h8"/>`)
	iconPalette      = chromeIcon(`<path d="M20 11a8 8 0 1 0-8 9h1a2 2 0 0 0 2-2c0-1-1-1-1-2s1-2 2-2h2a2 2 0 0 0 2-3z"/><path d="M7 11h.01M10 7h.01M15 7h.01"/>`)
	iconTools        = chromeIcon(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c4 4 4 14 0 18m0-18c-4 4-4 14 0 18"/>`)
	iconFolderClosed = chromeIcon(`<path d="M3 6h7l2 2h9v11H3z"/>`)
	iconFolderOpen   = chromeIcon(`<path d="M3 18V6h7l2 2h8v3M3 18l3-7h16l-3 7H3z"/>`)
	iconChevronDown  = chromeIcon(`<path d="m7 10 5 5 5-5"/>`)
	iconChevronUp    = chromeIcon(`<path d="m7 14 5-5 5 5"/>`)
	iconArchive      = chromeIcon(`<rect x="3" y="4" width="18" height="5" rx="1"/><path d="M5 9v11h14V9m-9 4h4"/>`)
	iconTrash        = chromeIcon(`<path d="M4 7h16M6 7l1 13h10l1-13m-9 0V4h6v3m-4 4v5m3-5v5"/>`)
	iconLink         = chromeIcon(`<path d="m9 15 6-6m-7 7-1 1a4 4 0 0 1-6-6l4-4a4 4 0 0 1 6 0m2 2 1-1a4 4 0 1 1 6 6l-4 4a4 4 0 0 1-6 0"/>`)
	iconKey          = chromeIcon(`<circle cx="8" cy="8" r="4"/><path d="m11 11 8 8m-3-3 3-3"/>`)
	iconStar         = chromeIcon(`<path d="m12 3 2.7 5.5 6.1.9-4.4 4.3 1 6.1-5.4-2.9-5.4 2.9 1-6.1-4.4-4.3 6.1-.9z"/>`)
	iconStarFilled   = chromeIcon(`<path fill="currentColor" d="m12 3 2.7 5.5 6.1.9-4.4 4.3 1 6.1-5.4-2.9-5.4 2.9 1-6.1-4.4-4.3 6.1-.9z"/>`)
	iconChevronRight = chromeIcon(`<path d="m10 7 5 5-5 5"/>`)
	iconCheck        = chromeIcon(`<path d="m5 12 4 4 10-10"/>`)
	iconSearch       = chromeIcon(`<circle cx="10.5" cy="10.5" r="5.5"/><path d="m15 15 5 5"/>`)
	iconPin          = chromeIcon(`<path d="m14 4 6 6-3 1-2 4v3l-9-9h3l4-2zM10 14l-6 6"/>`)
	iconLock         = chromeIcon(`<rect x="5" y="10" width="14" height="10" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>`)
	iconBranch       = chromeIcon(`<path d="M6 8v9m0-7a8 8 0 0 0 10-3"/><circle cx="6" cy="5" r="2"/><circle cx="6" cy="19" r="2"/><circle cx="17" cy="5" r="2"/>`)
	// Match the Lucide RefreshCw used by the Tauri frontend.
	iconRefresh = chromeIcon(`<path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M8 16H3v5"/>`)
)

func iconButton(c *ui.Context, label string, glyph *ui.SVG) ui.Element {
	button := ui.ButtonBase(c).Label(label).Tooltip(label).Size(32, 32).Radius(8).AlignItems(ui.Center).Justify(ui.Center)
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	return button.Children(func() { ui.Icon(c, glyph).Size(17, 17).TextColor(c.Theme().Text) })
}
