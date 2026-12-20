package desktop

import (
	"unicode/utf8"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type treeMenuItem struct {
	label  string
	icon   *ui.SVG
	danger bool
	run    func()
}

type treeMenuState struct {
	key        string
	x, y       float32
	items      []treeMenuItem
	focusFirst bool
}

func (a *app) bindTreeMenu(row ui.Element, key string, items func() []treeMenuItem) {
	if key == a.treeMenuFocus {
		row.Focus()
		a.treeMenuFocus = ""
	}
	if a.organizationUnavailable() || a.form != nil || row.IsDisabled() {
		return
	}
	right := row.RightClicked()
	if !right && !row.Shortcut(ui.Shift, ui.KeyF10) {
		return
	}
	bounds := row.Bounds()
	x, y := bounds.X+12, bounds.Y+bounds.H
	if right {
		if px, py, over := row.PointerPosition(); over {
			x, y = bounds.X+px, bounds.Y+py
		}
	}
	a.treeMenu = &treeMenuState{key: key, x: x, y: y, items: items(), focusFirst: true}
}

func (a *app) drawTreeMenu(c *ui.Context) {
	menu := a.treeMenu
	if menu == nil {
		return
	}
	if a.organizationUnavailable() || a.form != nil {
		a.treeMenu = nil
		return
	}
	width, height := float32(190), float32(12)
	for _, item := range menu.items {
		if item.run == nil {
			height += 9
		} else {
			width = max(width, 54+float32(utf8.RuneCountInString(item.label))*7)
			height += 31
		}
	}
	w, h := c.Size()
	scrollable := height > h-16
	width, height = min(width, w-16), min(height, h-16)
	x, y := min(menu.x, w-width-8), min(menu.y, h-height-8)
	close := func() {
		a.treeMenu, a.treeMenuFocus = nil, menu.key
	}
	c.Key("tree-context-menu")
	ui.Overlay(c, func() {
		backdrop := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Modal()
		if backdrop.Clicked() || backdrop.RightClicked() || backdrop.OverlayShortcut(0, ui.KeyEscape) {
			close()
			return
		}
		backdrop.Children(func() {
			panel := ui.Column(c).Absolute().Left(max(8, x)).Top(max(8, y)).Size(width, height).Role(ui.RoleMenu)
			popupSurface(c, panel)
			panel.Margin(0).Children(func() {
				scroll := ui.Scroll(c).Fill()
				if scrollable {
					compactPopupScrollbar(c, panel, scroll)
				}
				scroll.Children(func() {
					ui.Column(c).FillWidth().FocusGroup(ui.Vertical).Children(func() {
						for _, item := range menu.items {
							if item.run == nil {
								menuDivider(c)
								continue
							}
							button := menuButton(c, item.label, item.icon, item.danger).FontSize(14)
							if menu.focusFirst {
								button.Focus()
								menu.focusFirst = false
							}
							if button.Clicked() {
								close()
								item.run()
							}
						}
					})
				})
			})
		})
	})
}

func (a *app) folderMenu(row ui.Element, path string) {
	a.bindTreeMenu(row, "folder:"+path, func() []treeMenuItem {
		item := func(label string, icon *ui.SVG, operation string, danger bool) treeMenuItem {
			return treeMenuItem{a.t(label), icon, danger, func() { a.beginFolderForm(operation, path) }}
		}
		items := []treeMenuItem{
			{a.t("New conversation"), iconNewChat, false, func() { a.activeFolder = path; a.create() }},
			item("New folder", iconFolder, "new-folder", false),
		}
		if path != "" {
			items = append(items, treeMenuItem{},
				item("Rename folder", iconEdit, "rename-folder", false),
				item("Move folder", iconFolderOpen, "move-folder", false),
				item("Move to Trash", iconTrash, "trash-folder", true))
		}
		return items
	})
}

func (a *app) chatTreeMenu(row ui.Element, entry workspace.Entry) {
	a.bindTreeMenu(row, "chat:"+entry.Path, func() []treeMenuItem {
		item := func(label string, icon *ui.SVG, operation string, danger bool) treeMenuItem {
			return treeMenuItem{a.t(label), icon, danger, func() { a.beginChatForm(operation, entry.Path) }}
		}
		patch := func(label string, icon *ui.SVG, change conversation.MetadataPatch) treeMenuItem {
			return treeMenuItem{a.t(label), icon, false, func() {
				if !a.canOrganizeTarget(organizationTarget{path: entry.Path}) {
					return
				}
				a.runWorkspaceOrganization(func(store *workspace.Store) (string, error) {
					file, err := store.Read(entry.Path)
					if err != nil {
						return "", err
					}
					_, err = store.Organize(file, change)
					return "", err
				}, nil)
			}}
		}
		var items []treeMenuItem
		if !entry.Archived {
			pin := "Pin"
			if entry.Pinned {
				pin = "Unpin"
			}
			items = append(items,
				item("Rename", iconEdit, "rename-chat", false),
				item("Move to Folder", iconFolderOpen, "move-chat", false),
				item("Edit Tags", iconTag, "tags", false),
				patch(pin, iconPin, conversation.MetadataPatch{Pinned: conversation.Bool(!entry.Pinned)}),
				treeMenuItem{})
		}
		archive := "Archive"
		if entry.Archived {
			archive = "Restore"
		}
		return append(items, patch(archive, iconArchive, conversation.MetadataPatch{Archived: conversation.Bool(!entry.Archived)}),
			treeMenuItem{}, item("Move to Trash…", iconTrash, "trash-chat", true))
	})
}
