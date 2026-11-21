// Package desktop owns all MyGo widgets and UI state. As in Plainmark,
// workers capture immutable inputs and publish results through Window.Update.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"chatmark/internal/conversation"
	"chatmark/internal/localtools"
	"chatmark/internal/mathrender"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type app struct {
	attachmentOptionsOpen                    bool
	sendAction                               string
	settingsBraveInput, settingsOutputTokens string
	settingsBraveRemove                      bool
	settingsNotice, settingsThemePreview     string
	providerEditorOpen, providerAdvanced     bool
	chatGPTAccounts                          map[string]*chatGPTAccountView
	generations                              map[string]*chatGeneration
	toolActivities                           map[string]*chatToolActivity
	activeGeneration                         *chatGeneration
	openingChat                              *chatOpen
	providerQuery, providerManualModel       string
	settingsResources                        *settingsResources
	shortcutEditing, shortcutSearch          string
	nativeMenuItems                          []*mygo.MenuItem
	menuColorMode                            string

	treeMenu                                                                 *treeMenuState
	treeMenuFocus                                                            string
	problem                                                                  string
	sidebarWidthChanged                                                      time.Time
	sidebarWidth                                                             float32
	workspaceManager, chatsCollapsed, pinnedCollapsed                        bool
	tagManager                                                               bool
	sidebarSelectionKey                                                      string
	sidebarSort                                                              string
	branchExpanded                                                           map[string]bool
	settingsSection                                                          string
	sidebarHidden, contextOpen, toolboxOpen, systemOpen, modelConnectionOpen bool
	palette                                                                  map[string]string
	tasksPage                                                                *taskPage
	composerSkills                                                           *composerSkills
	toolPermissionsOpen                                                      bool
	toolChangesRequest                                                       string
	articleRequest                                                           string
	win                                                                      *mygo.Window
	store                                                                    *workspace.Store
	entries                                                                  []workspace.Entry
	file                                                                     *workspace.File
	contextEstimateFile                                                      *workspace.File
	contextEstimateTokens                                                    uint64
	config                                                                   provider.Config
	draft, query, status                                                     string
	drafts                                                                   map[string]string
	busy                                                                     bool
	cancel                                                                   context.CancelFunc
	live                                                                     *conversation.Message
	pending                                                                  []conversation.Message
	quitPrompt                                                               bool
	markdownOptions                                                          markdown.Options
	mathRenderer                                                             *mathrender.Renderer
	mathInitialized                                                          bool
	dispatch                                                                 func(func())
	histories                                                                map[string]*ui.ListState
	historyRows                                                              []conversation.Message
	editingID, editDraft                                                     string
	renaming                                                                 bool
	titleDraft                                                               string
	undo                                                                     map[string]undoChange
	thinking                                                                 map[string]bool
	focusSearch                                                              bool
	preferences                                                              settings.Settings
	configPath                                                               string
	state                                                                    settings.State
	stateWriter                                                              *settings.StateWriter
	settingsOpen                                                             bool
	settingsDraft                                                            *settings.Settings
	settingsProvider                                                         int

	settingsHeaders  string
	settingsError    string
	catalogs         map[string][]provider.Model
	catalogBusy      bool
	resolvedLanguage string
	nativeLocale     string
	nativeDark       *bool
	workspaceOptions []string
	folders          []string
	activeFolder     string
	showArchive      bool
	tagFilter        string
	expanded         map[string]*bool
	form             *organizationForm
	trash            func(string) error
	revealMessage    string
	selectedMessages map[string]bool
	showHidden       bool
	pendingCompact   *compactSave
	password         *passwordForm
	attachmentPaths  []string
	linkAttachments  bool
	assetPreview     ui.ImageSource
	previewID        string
}

func Run(root string) error {
	mygo.App.SetName("Chatmark Go Preview")
	mygo.App.SetLanguages("en", "ru")
	mygo.Theme.SetSource(mygo.ThemeSystem)
	a, err := loadApp(root)
	if err != nil {
		return err
	}
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: "Chatmark — Go Preview", Width: 1120, Height: 800, MinWidth: 800, MinHeight: 600, Content: ui.View(a.view)})
		a.menu()
		if a.configPath != "" && a.state.Workspaces != nil {
			a.stateWriter = settings.NewStateWriter(filepath.Join(filepath.Dir(a.configPath), "native-state.json"))
		}
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if a.canClose() {
				a.persistSession()
				return
			}
			e.PreventDefault()
			a.cancelGenerations()
			a.win.Hide()
		})
		mygo.App.OnActivate(func(hasVisibleWindows bool) {
			if !hasVisibleWindows {
				a.win.Show()
			}
		})
		mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
			if a.canClose() {
				a.persistSession()
				return
			}
			e.PreventDefault()
			a.cancelGenerations()
			a.win.Show()
			if len(a.pending) == 0 && a.pendingCompact == nil {
				a.quitPrompt = true
			}
		})
		if a.store != nil {
			a.persistSession()
		}
	})
	mygo.App.OnQuit(func() {
		if a.stateWriter != nil {
			if err := a.stateWriter.Close(); err != nil {
				fmt.Fprintln(os.Stderr, "Navigation:", err)
			}
		}
	})
	return mygo.App.Run()
}

func (a *app) update(fn func()) {
	if a.dispatch != nil {
		a.dispatch(fn)
		return
	}
	a.win.Update(fn)
}
func (a *app) blocked() bool { return a.busy || len(a.pending) > 0 || a.pendingCompact != nil }
func (a *app) navigationBlocked() bool {
	return a.blocked() || a.editingID != "" || a.renaming || a.settingsOpen || a.form != nil || a.password != nil
}
func (a *app) canClose() bool {
	if a.navigationBlocked() || len(a.generations) > 0 || a.hasDraft() {
		return false
	}
	active := ""
	if a.file != nil {
		active = filepath.Join(a.store.Root, a.file.Path)
	}
	for path, draft := range a.drafts {
		if path == active {
			continue
		}
		if strings.TrimSpace(draft) != "" {
			return false
		}
	}
	return true
}
func (a *app) choose() {
	if a.navigationBlocked() {
		return
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Directory: true})
	if err != nil {
		a.reportProblem(err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	a.switchWorkspace(paths[0])
}

func (a *app) switchWorkspace(root string) {
	if len(a.generations) > 0 {
		a.reportProblem("Finish or stop active replies before switching workspaces.")
		return
	}
	if a.protectedDraftBlocksNavigation() {
		return
	}
	if a.navigationBlocked() {
		return
	}
	a.tasksPage = nil
	a.busy = true
	navigation := a.state.Workspaces
	roots := append(slices.Clone(a.workspaceOptions), root)
	go func() {
		s, entries, file, err := loadWorkspace(root, navigation)
		options := canonicalRoots(roots)
		var folders []string
		if s != nil {
			folders, _ = s.Folders()
		}
		a.update(func() {
			a.busy = false
			if s != nil {
				a.workspaceOptions = options
				a.expanded, a.branchExpanded = nil, nil
				a.chatsCollapsed, a.pinnedCollapsed = false, false
				a.folders, a.activeFolder, a.showArchive, a.tagFilter = folders, "", false, ""
				a.selectedMessages, a.showHidden = nil, false
				a.keepDraft()
				a.store, a.entries, a.file, a.draft = s, entries, file, ""
				a.toolActivities = nil
				a.attachmentPaths = nil
				a.toolPermissionsOpen, a.attachmentOptionsOpen = false, false
				a.assetPreview = nil
				if file != nil {
					a.draft = a.drafts[filepath.Join(s.Root, file.Path)]
				}
				a.restoreSelection()
				a.rememberWorkspace()
			}
			a.result("Workspace opened", err)
		})
	}()
}

func (a *app) keepDraft() {
	if a.file != nil && a.file.IsUnlocked() {
		a.clearProtectedView()
		return
	}
	if a.file != nil && !a.file.IsDraft() {
		a.drafts[filepath.Join(a.store.Root, a.file.Path)] = a.draft
	}
}
func (a *app) reportProblem(message string) {
	a.status, a.problem = message, message
}
func (a *app) result(success string, err error) {
	if err != nil {
		a.reportProblem(err.Error())
	} else {
		a.status = success
	}
}
func (a *app) refresh() {
	if a.blocked() || a.store == nil {
		return
	}
	a.busy = true
	s := a.store
	go func() {
		entries, err := s.ListAll()
		folders, folderErr := s.Folders()
		a.update(func() {
			a.busy = false
			a.entries, a.folders = entries, folders
			a.result("Chat list refreshed", errors.Join(err, folderErr))
		})
	}()
}

type chatOpen struct {
	key, origin string
	tasksPage   *taskPage
}

func (a *app) open(path string) {
	if a.store == nil || a.protectedDraftBlocksNavigation() || a.chatNavigationBlocked() {
		return
	}
	s := a.store
	key, origin := generationKey(s, path), a.key()
	if a.openingChat != nil && a.openingChat.key == key {
		return
	}
	a.clearOpeningChat()
	if key == origin && a.tasksPage == nil && a.file.Document.Meta.Archived == a.showArchive {
		return
	}
	request := &chatOpen{key: key, origin: origin, tasksPage: a.tasksPage}
	a.openingChat = request
	go func() {
		f, err := s.Read(path)
		a.update(func() {
			if a.openingChat != request {
				return
			}
			defer a.clearOpeningChat()
			if a.store != s || a.key() != request.origin || a.tasksPage != request.tasksPage ||
				a.chatNavigationBlocked() || a.protectedDraftBlocksNavigation() {
				return
			}
			if err != nil {
				a.result("", err)
				return
			}
			a.keepDraft()
			a.detachGeneration()
			a.tasksPage = nil
			a.file = &f
			a.attachmentPaths = nil
			a.toolPermissionsOpen, a.attachmentOptionsOpen = false, false
			a.assetPreview = nil
			a.selectChatModel()
			a.showArchive = f.Document.Meta.Archived
			a.selectedMessages, a.showHidden = nil, false
			if !a.showArchive {
				a.activeFolder = folderFor(f.Path)
			}
			a.draft = a.drafts[key]
			a.rememberWorkspace()
			a.result("Opened "+path, nil)
			a.attachGeneration()
		})
	}()
}
func (a *app) create() {
	if a.protectedDraftBlocksNavigation() {
		return
	}
	if a.chatNavigationBlocked() || a.store == nil {
		return
	}
	a.keepDraft()
	a.detachGeneration()
	a.busy = true
	s := a.store
	cfg := a.config
	previous := a.config
	a.selectProvider(settings.Value(a.preferences.DefaultProvider))
	if settings.Value(a.preferences.DefaultProvider) != "" {
		cfg = a.config
	}
	a.config = previous
	title := a.t("New conversation")
	folder := a.activeFolder
	if a.showArchive {
		folder = ""
	}
	go func() {
		f, err := s.NewDraft(title, folder)
		if err == nil {
			if session, openErr := localtools.Open(s.Root, ""); openErr == nil {
				skills, _ := session.DefaultSkills()
				_ = session.Close()
				if len(skills) > 0 {
					ctx := f.Document.Context
					ctx.Skills = skills
					f.Document, err = f.Document.WithContext(ctx)
				}
			}
			if err == nil {
				f.Document, err = f.Document.WithModel(responseIdentity(cfg), cfg.Model)
			}
		}
		a.update(func() {
			a.busy = false
			if err == nil {
				a.file = &f
				a.attachmentPaths = nil
				a.toolPermissionsOpen, a.attachmentOptionsOpen = false, false
				a.assetPreview = nil
				a.config = cfg
				a.selectedMessages, a.showHidden = nil, false
				a.showArchive, a.query, a.tagFilter = false, "", ""
				a.draft = ""
				a.activeFolder = folder
			}
			if err == nil {
				a.rememberWorkspace()
			}
			a.result("Conversation draft", err)
			if err != nil {
				a.attachGeneration()
			}
		})
	}()
}

func (a *app) send() { a.generate("send", "") }

func (a *app) retry() {
	if a.busy || len(a.pending) == 0 {
		return
	}
	a.busy = true
	file, pending, store := *a.file, a.pending, a.store
	go func() {
		saved := file
		var err error
		for _, reply := range pending {
			saved, err = writeReply(store, saved, reply)
			if err != nil {
				break
			}
		}
		a.update(func() {
			a.busy = false
			if err == nil {
				a.file = &saved
				a.pending = nil
			}
			a.result("Response saved", err)
		})
	}()
}

func (a *app) reloadPending() {
	if a.busy || len(a.pending) == 0 {
		return
	}
	a.busy = true
	file, store := *a.file, a.store
	go func() {
		current, err := store.Reload(file)
		if err == nil && current.Document.Meta.ID != file.Document.Meta.ID {
			err = errors.New("File now belongs to a different chat")
		}
		if err == nil && current.Document.ReadOnly != "" {
			err = errors.New(current.Document.ReadOnly)
		}
		a.update(func() {
			a.busy = false
			if err == nil {
				a.file = &current
			}
			a.result("Disk version loaded. Review it, then retry saving the pending reply", err)
		})
	}()
}

func (a *app) view(c *ui.Context) {
	a.applyAppearance(c)
	t := c.Theme()
	main := func() {
		column := ui.Column(c).Grow(1).FillHeight().MinWidth(0)
		if a.tasksPage != nil || a.file == nil {
			column.Padding(0, 0, 8).Gap(7)
		}
		column.Children(func() {
			if a.tasksPage != nil {
				a.taskPageView(c)
				return
			}
			if a.file == nil {
				ui.Row(c).Height(54).Padding(0, 14).AlignItems(ui.Center).FillWidth().Children(func() {
					a.sidebarToggle(c)
					ui.Spacer(c)
					if a.sidebarHidden {
						a.settingsButton(c)
					}
				})
				ui.Column(c).Grow(1).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, assistantAvatar).Size(38, 38).TextColor(t.Accent)
					ui.Text(c, a.t("Open a chat or create a new conversation.")).TextColor(t.TextMuted).Margin(12, 0)
				})
			} else {
				a.chatHeader(c)
				windowWidth, _ := c.Size()
				ui.Row(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
					ui.Column(c).Grow(1).FillHeight().MinWidth(0).Padding(7, 16, 8).Gap(7).Children(func() {
						a.articleSourceView(c)
						a.systemDisclosure(c)
						ui.Box(c).Height(13).Shrink(0)
						if !a.contextOpen && (a.pendingCompact != nil || a.file.Document.Meta.ParentID != nil) {
							a.contextRecovery(c)
						}

						if reason := a.file.Document.ReadOnly; reason != "" {
							ui.Text(c, a.t(reason)).TextColor(t.TextMuted)
						}
						documentKey := filepath.Join(a.store.Root, a.file.Path)
						c.Key(documentKey)
						a.historyView(c)
						if len(a.pending) > 0 {
							ui.Text(c, a.t("Reply is in memory; disk save failed. Copy it before resolving an external edit.")).TextColor(t.Danger)
							if a.actionButton(c, a.t("Retry saving reply"), "primary").Disabled(a.busy).Clicked() {
								a.retry()
							}
							if a.actionButton(c, a.t("Reload disk version (keep reply)"), "").Disabled(a.busy).Clicked() {
								a.reloadPending()
							}
						}
						a.composer(c, documentKey)

					})
					if a.contextOpen && windowWidth > 850 {
						a.contextPanel(c)
					}
				})

			}
		})
	}
	if a.sidebarHidden {
		main()
	} else {
		width, _ := c.Size()
		if a.sidebarWidth == 0 {
			a.sidebarWidth = 290
		}
		a.sidebarWidth = min(max(240, a.sidebarWidth), max(240, min(520, width-420)))
		if ui.Split(c, &a.sidebarWidth, func() { a.sidebar(c) }, main).Fill().Changed() {
			a.sidebarWidthChanged = c.Now()
		}
	}
	if !a.sidebarWidthChanged.IsZero() {
		if remaining := 250*time.Millisecond - c.Now().Sub(a.sidebarWidthChanged); remaining > 0 {
			c.After(remaining)
		} else {
			a.sidebarWidthChanged = time.Time{}
			a.persistSession()
		}
	}
	if width, _ := c.Size(); a.contextOpen && a.file != nil && a.tasksPage == nil && width <= 850 {
		c.Key("context-drawer")
		ui.Overlay(c, func() {
			drawer := ui.Column(c).Absolute().Right(0).Top(54).Bottom(0).Width(310).
				Shadow(-15, 0, 35, 0, ui.RGBA(0, 0, 0, .18))
			if drawer.OverlayShortcut(0, ui.KeyEscape) {
				a.contextOpen = false
				return
			}
			drawer.Children(func() { a.contextPanel(c) })
		})
	}
	a.drawTreeMenu(c)
	if a.modelConnectionOpen {
		a.modelConnectionDialog(c)
	}
	if a.workspaceManager {
		a.workspaceDialog(c)
	}
	if a.tagManager {
		a.tagManagerDialog(c)
	}
	if a.settingsOpen {
		a.settingsView(c)
	}
	if a.renaming {
		a.renameDialog(c)
	}
	if a.form != nil {
		a.organizationFormView(c)
	}
	if a.password != nil {
		a.passwordView(c)
	}
	if a.tasksPage != nil && a.tasksPage.draft != nil {
		a.taskDialog(c)
	}
	if a.tasksPage != nil && a.tasksPage.remove != nil {
		a.taskRemoveDialog(c)
	}
	if a.quitPrompt {
		a.quitDialog(c)
	}
	if a.problem != "" {
		c.AddToast(ui.Toast{ID: "chatmark-error", Title: a.t(a.problem), Type: "error"})
		a.problem = ""
	}

	dialogOpen := a.modalOpen()
	if a.win != nil && c.Shortcut(ui.Cmd, ui.KeyW) {
		a.win.Close()
	}
	if (!dialogOpen || a.renaming) && c.Shortcut(ui.Cmd, ui.KeyEnter) {
		if a.editingID != "" {
			a.saveEdit()
		} else if a.renaming {
			a.saveTitle()
		} else if len(a.compactIDs()) >= 2 {
			a.compactSelected()
		} else if len(a.compactIDs()) == 0 {
			a.activateSendAction()
		}
	}
	if !dialogOpen && (a.win == nil && c.Shortcut(ui.Cmd, ui.KeyK) || c.Shortcut(ui.Cmd, ui.KeyF)) {
		a.searchFromMenu()
	}
	if !dialogOpen && c.Shortcut(ui.Cmd, ui.KeyR) {
		a.refresh()
	}
	if !dialogOpen && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyO) {
		a.importChat()
	}
	if !dialogOpen && c.Shortcut(0, ui.KeyF2) {
		a.startRename()
	}
	if !dialogOpen && c.Shortcut(ui.Cmd|ui.Alt, ui.KeyZ) {
		a.undoLast()
	}
	if !dialogOpen && c.Shortcut(0, ui.KeyEscape) {
		if a.cancel != nil {
			a.cancel()
		} else if !a.busy {
			a.editingID, a.editDraft, a.renaming = "", "", false
			a.settingsOpen, a.settingsDraft, a.form = false, nil, nil
			a.password = nil
		}
	}
	if a.win != nil {
		a.menu()
	}
}

func (a *app) connection(c *ui.Context) {
	options := []string{}
	for _, p := range a.preferences.Providers {
		if p.ID == a.config.ID {
			options = append(options, p.Models...)
		}
	}
	for _, m := range a.catalogs[a.config.ID] {
		if !slices.Contains(options, m.ID) {
			options = append(options, m.ID)
		}
	}
	disabled := a.navigationBlocked()
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			labels := []string{}
			selected := ""
			for i, p := range a.preferences.Providers {
				label := fmt.Sprintf("%d · %s", i+1, p.Name)
				labels = append(labels, label)
				if p.ID == a.config.ID {
					selected = label
				}
			}
			if len(labels) > 0 {
				c.Key("provider-picker")
				if formSelect(c, a.t("Provider"), &selected, labels, disabled).Grow(1).Changed() {
					if i := slices.Index(labels, selected); i >= 0 {
						a.selectProvider(a.preferences.Providers[i].ID)
						a.persistSession()
					}
				}
			} else {
				ui.Text(c, a.t("Session connection"))
			}
			if len(options) > 0 {
				selectedModel := a.config.Model
				c.Key("model-picker")
				if formSelect(c, a.t("Model"), &selectedModel, options, disabled).Grow(1).Changed() {
					a.config.Model = selectedModel
					a.persistSession()
				}
			}
		})
		labeledInput(c, a.t("Model ID"), &a.config.Model).Placeholder(a.t("Model ID")).Disabled(disabled)
		if quietButton(c, a.t("Refresh model catalog")).AlignSelf(ui.Start).Disabled(disabled || a.catalogBusy).Clicked() {
			a.fetchCatalog(false)
		}
	})
	if !provider.Supported(a.config.Kind) {
		ui.Text(c, a.t("This provider's inference protocol is not yet ported")).TextColor(c.Theme().Warning)
	}
}

func (a *app) message(c *ui.Context, m conversation.Message) {
	if m.State != "" && m.State != "active" && !a.showHidden {
		return
	}
	streaming := a.live != nil && a.live.ID == m.ID
	card := ui.Column(c).Key(m.ID).Grow(1).MinWidth(0).Gap(6).Padding(5, 0, 0)
	card.Children(func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ink := c.Theme().Text
			if m.Role == "user" {
				ink = readableColor(c.Theme().Accent, c.Theme().Background, ink)
			}
			role := m.Role
			if role != "" {
				role = strings.ToUpper(role[:1]) + role[1:]
			}
			ui.Text(c, a.t(role)).FontWeight(650).FontSize(14).TextColor(ink)
			if stamp, err := time.Parse(time.RFC3339Nano, m.CreatedAt); err == nil {
				ui.Text(c, stamp.Local().Format("Jan 2, 3:04 PM")).TextColor(c.Theme().TextMuted).FontSize(11)
			}
			if m.Model != "" {
				ui.Text(c, m.Model).FontSize(11).TextColor(c.Theme().TextMuted)
			}
		})
		if m.Inconsistent {
			ui.Text(c, a.t("Earlier messages changed; this answer may be outdated")).TextColor(c.Theme().Warning)
		}
		if m.State != "" && m.State != "active" {
			ui.Text(c, a.t("Hidden message")+": "+m.State).TextColor(c.Theme().TextMuted)
		}
		if slices.Contains(a.file.Document.Context.Excluded, m.ID) {
			ui.Text(c, a.t("Excluded from context")).TextColor(c.Theme().TextMuted)
		}
		a.messageThinking(c, m, streaming)
		if a.editingID == m.ID {
			c.Key("edit:" + m.ID)
			textAreaControl(c, a.t("Edit message"), &a.editDraft, 180).Disabled(a.blocked())
			ui.Row(c).Gap(8).Children(func() {
				if a.actionButton(c, a.t("Save edit"), "primary").Disabled(a.blocked()).Clicked() {
					a.saveEdit()
				}
				if a.actionButton(c, a.t("Cancel edit"), "").Disabled(a.blocked()).Clicked() {
					a.editingID, a.editDraft = "", ""
				}
			})
		} else {
			messageMarkdown(c, card, m.Content, streaming, &a.markdownOptions)
		}
		a.articleCards(c, m.ID)
		a.messageToolActivity(c, m.ID, streaming)
		if m.Error != "" {
			ui.Text(c, a.t("Interrupted")+": "+a.t(m.Error)).TextColor(c.Theme().Danger)
		}
		a.messageAttachments(c, m)
		if a.editingID != m.ID {
			a.messageFooter(c, card, m, streaming)
		}
	})
}
