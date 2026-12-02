package desktop

import (
	"fmt"
	"slices"
	"strings"

	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

const (
	defaultSidebarWidth      = 290
	minSidebarWidth          = 240
	maxSidebarWidth          = 640
	minConversationPaneWidth = 360
	sidebarDividerWidth      = 1
	workspaceInset           = 7
	workspaceRadius          = 13
	workspaceToolbarHeight   = 44
)

func toolbarHeight(c *ui.Context) float32 {
	return max(workspaceToolbarHeight, c.TitleBar().Height-2*workspaceInset)
}

func (a *app) workspaceToolbar(c *ui.Context) ui.Element {
	bar := c.TitleBar()
	left, right := float32(10), float32(10)
	if a.sidebarHidden {
		left = max(left, bar.Left+8-workspaceInset)
	}
	right = max(right, bar.Right+8-workspaceInset)
	row := ui.Row(c).FillWidth().Height(toolbarHeight(c)).Shrink(0).Padding(0, right, 0, left).AlignItems(ui.Center)
	if bar.Height > 0 {
		row.DragWindow()
	}
	return row
}

func clampSidebarWidth(width, window float32) float32 {
	available := window - sidebarDividerWidth - 2*workspaceInset - minConversationPaneWidth
	return min(max(minSidebarWidth, width), max(minSidebarWidth, min(maxSidebarWidth, available)))
}

func (a *app) conversationPaneWidth(window float32) float32 {
	if a.sidebarHidden {
		return window - 2*workspaceInset
	}
	return window - clampSidebarWidth(a.sidebarWidth, window) - sidebarDividerWidth - 2*workspaceInset
}

func (a *app) workspaceLayout(c *ui.Context, windowWidth float32, main func()) {
	visible := !a.sidebarHidden
	ui.Row(c).Fill().Background(c.Theme().Surface).Children(func() {
		var divider ui.Element
		width := clampSidebarWidth(a.sidebarWidth, windowWidth)
		if visible {
			ui.Column(c).Key("workspace-sidebar").Width(width).FillHeight().Shrink(0).Clip().Children(func() { a.sidebar(c) })
			maxWidth := clampSidebarWidth(maxSidebarWidth, windowWidth)
			divider = ui.Box(c).Key("sidebar-divider").Width(sidebarDividerWidth).FillHeight().Shrink(0).
				Focusable().Role(ui.RoleSplitter).Label(a.t("Divider")).Range(minSidebarWidth, float64(maxWidth), float64(width))
		}
		// Keep the conversation in the same part of the tree as the sidebar changes.
		main()
		if visible {
			a.resizeSidebar(c, divider, width, windowWidth)
		}
	})
}

func (a *app) resizeSidebar(c *ui.Context, divider ui.Element, width, windowWidth float32) {
	theme := c.Theme()
	gripWidth := theme.Space(1.5)
	grip := ui.Box(c).Key("sidebar-resize-grip").Absolute().Start(width - (gripWidth-sidebarDividerWidth)/2).
		Top(0).Bottom(0).Width(gripWidth).Cursor(ui.CursorResizeEW)
	delta, _, held := grip.Dragged()
	if held {
		divider.Focus()
	}
	if divider.Shortcut(0, ui.KeyLeft) {
		delta -= theme.Space(2.5)
	}
	if divider.Shortcut(0, ui.KeyRight) {
		delta += theme.Space(2.5)
	}
	if c.Direction() == ui.RightToLeft {
		delta = -delta
	}
	if next := clampSidebarWidth(width+delta, windowWidth); next != width {
		a.sidebarWidth, a.layoutChanged = next, c.Now()
		c.Invalidate()
	}
	color := ui.Transparent
	if held || grip.Hovered() {
		color = theme.Accent
	}
	divider.Background(color)
}

func (a *app) sidebarFontSize() float32 {
	size := a.preferences.SidebarFontSize
	if size == 0 {
		size = 13
	}
	return float32(min(21, max(11, size)))
}

func (a *app) sidebar(c *ui.Context) {
	const inset = 10
	ui.Column(c).Fill().Padding(workspaceInset, 0).Gap(7).FontSize(a.sidebarFontSize()).
		Background(c.Theme().Surface).Children(func() {
		ui.Column(c).FillWidth().Padding(0, inset).Gap(7).Children(func() {
			bar := c.TitleBar()
			header := ui.Row(c).FillWidth().Padding(0, 5, 0, max(5, bar.Left+8-inset)).
				AlignItems(ui.Center).Gap(3).MinHeight(toolbarHeight(c))
			if bar.Height > 0 {
				header.DragWindow()
			}
			header.Children(func() {
				if iconButton(c, a.t("Settings"), iconSettings).Disabled(a.navigationBlocked()).Clicked() {
					a.openSettings()
				}
				ui.Text(c, "Chatmark").FontWeight(650).FontSize(14).SingleLine().MinWidth(0).Grow(1)
				if a.headerControl(c, a.t("New folder"), iconFolder, a.store == nil || a.navigationBlocked()).Clicked() {
					a.beginFolderForm("new-folder", a.activeFolder)
				}
				if a.headerControl(c, a.t("New chat"), iconNewChat, a.store == nil || a.chatNavigationBlocked()).Clicked() {
					a.create()
				}
			})
			a.sidebarSearch(c)
			a.sidebarTabs(c)
		})

		tags := map[string]int{}
		for _, entry := range a.entries {
			for _, tag := range entry.Tags {
				tags[tag]++
			}
		}
		if tags[a.tagFilter] == 0 {
			a.tagFilter = ""
		}

		if a.tasksPage != nil {
			ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).MarginX(inset).PaddingEnd(scrollbarGutter(c)).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() { a.sidebarTasks(c) })
			})
		} else {
			a.sidebarTree(c, inset)
		}
		if a.tasksPage == nil {
			ui.Column(c).FillWidth().Padding(0, inset).Children(func() {
				ui.Column(c).FillWidth().Padding(6, 0).Gap(3).BorderWidth(1, 0, 0).BorderColor(c.Theme().Border).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(5).Children(func() {
						ui.Icon(c, iconTag).Size(13, 13).TextColor(c.Theme().TextMuted)
						ui.Text(c, a.t("Tags")).FontSize(11).TextColor(c.Theme().TextMuted)
						ui.Spacer(c)
						if quietButton(c, a.t("Manage")).FontSize(11).TextColor(c.Theme().Accent).Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
							a.tagManager = true
						}
					})
					if len(tags) == 0 {
						ui.Text(c, a.t("No tags yet")).FontSize(11).TextColor(c.Theme().TextMuted)
						return
					}
					ui.Scroll(c).FillWidth().MaxHeight(110).PaddingEnd(scrollbarGutter(c)).Children(func() {
						ui.Row(c).FillWidth().Wrap().Gap(5).Children(func() {
							names := make([]string, 0, len(tags))
							for tag := range tags {
								names = append(names, tag)
							}
							slices.Sort(names)
							for _, tag := range names {
								if a.sidebarChip(c, tag, fmt.Sprint(tags[tag]), a.tagFilter == tag).Clicked() {
									if a.tagFilter == tag {
										a.tagFilter = ""
									} else {
										a.tagFilter = tag
									}
								}
							}
						})
					})
				})
			})
		}

		ui.Column(c).FillWidth().Padding(0, inset).Children(func() { a.workspaceFooter(c) })
	})
}

func (a *app) entryMatches(e workspace.Entry) bool {
	return e.Archived == a.showArchive && workspace.Matches(e, a.query) && (a.tagFilter == "" || slices.ContainsFunc(e.Tags, func(tag string) bool { return strings.EqualFold(tag, a.tagFilter) }))
}
