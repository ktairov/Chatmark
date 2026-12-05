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
	"weak"

	"chatmark/internal/conversation"
	"chatmark/internal/mathrender"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"chatmark/internal/tasks"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type app struct {
	sendAction                               string
	settingsBraveInput, settingsOutputTokens string
	settingsBraveRemove                      bool
	settingsNotice, settingsThemePreview     string
	providerEditorOpen, providerAdvanced     bool
	chatGPTAccounts                          map[string]*chatGPTAccountView
	antigravity                              provider.Antigravity
	generations                              map[string]*chatGeneration
	toolActivities                           map[string]map[string][]toolActivityRow
	activeGeneration                         *chatGeneration
	openingChat                              *chatOpen
	readingChat                              bool
	providerQuery, providerManualModel       string
	settingsResources                        *settingsResources
	shortcutEditing, shortcutSearch          string
	nativeMenuItems                          []*mygo.MenuItem
	menuColorMode                            string

	treeMenu                                            *treeMenuState
	treeMenuFocus                                       string
	problem                                             string
	problemNotice                                       *errorNotice
	layoutChanged                                       time.Time
	sidebarWidth                                        float32
	workspaceManager                                    *workspaceManager
	chatsCollapsed, pinnedCollapsed                     bool
	tagManager                                          bool
	sidebarSelectionKey                                 string
	sidebarSort                                         string
	branchExpanded                                      map[string]bool
	settingsSection                                     string
	sidebarHidden, contextOpen, toolboxOpen, systemOpen bool
	palette                                             map[string]string
	tasksPage                                           *taskPage
	syncTaskRegistration                                func(config, workspace string) error
	taskMonitor                                         taskMonitor
	recovery                                            workspaceRecovery
	modelProfiles                                       map[modelProfileKey]*modelProfileView
	composerSkills                                      *composerSkills
	win                                                 *mygo.Window
	store                                               *workspace.Store
	entries                                             []workspace.Entry
	sidebarSearchCache                                  sidebarSearchCache
	file                                                *workspace.File
	contextEstimateFile                                 weak.Pointer[workspace.File]
	contextEstimateTokens                               uint64
	config                                              provider.Config
	draft, query, status                                string
	drafts                                              map[string]composerDraft
	ioBusy                                              bool
	ioRevision                                          uint64
	cancel                                              context.CancelFunc
	stopResponse                                        context.CancelFunc
	live                                                *conversation.Message
	pending                                             []conversation.Message
	quitPrompt                                          bool
	markdownOptions                                     markdown.Options
	mathRenderer                                        *mathrender.Renderer
	mathInitialized                                     bool
	dispatch                                            func(func())
	historyAnchors                                      map[string]string
	historyList                                         *ui.ListState
	historyKey                                          string
	historyRowIDs                                       []string
	editingID, editDraft                                string
	systemDraft                                         *string
	renaming                                            bool
	titleDraft                                          string
	undo                                                map[string]conversation.UndoChange
	undoOrder                                           []string
	thinking                                            map[string]bool
	focusSearch                                         bool
	preferences                                         settings.Settings
	configPath                                          string
	state                                               settings.State
	stateWriter                                         *settings.StateWriter
	settingsOpen                                        bool
	settingsDraft                                       *settings.Settings
	settingsProvider                                    int

	settingsHeaders string
	settingsError   string
	catalogs        map[string][]provider.Model
	catalogBusy     bool

	ollamaCatalogs      map[string]ollamaCatalog
	ollamaDraftCatalogs map[string]ollamaCatalog
	ollamaDiscovery     bool
	ollamaRefresh       time.Time

	resolvedLanguage string
	nativeLocale     string
	nativeDark       *bool
	workspaceOptions []string
	folders          []string
	activeFolder     string
	showArchive      bool
	tagFilter        string
	expanded         map[string]bool
	form             *organizationForm
	trash            func(string) error
	revealMessage    string
	showHidden       bool
	password         *passwordForm
	protectHidden    bool
	cleanProtected   bool

	pendingAttachments []workspace.PreparedAttachment
	composerReferences *referencePickerState
	assetPreview       ui.ImageSource
	previewID          string
}

func Run(root string) error {
	mygo.App.SetName("Chatmark")
	mygo.App.SetLanguages("en", "ru")
	mygo.Theme.SetSource(mygo.ThemeSystem)
	a, err := loadApp(root)
	if err != nil {
		return err
	}
	a.syncTaskRegistration = tasks.SyncRegistration
	stopMonitors := make(chan struct{})
	mygo.App.WhenReady(func() {
		if a.configPath != "" && a.state.Workspaces != nil {
			a.stateWriter = settings.NewStateWriter(filepath.Join(filepath.Dir(a.configPath), "native-state.json"))
		}
		a.setupWindow()
		a.pollBackground(time.Now())
		go a.monitorBackground(stopMonitors)
		a.menu()
		a.refreshOllamaCatalogs(time.Now())
		if a.configPath != "" {
			config, workspace := a.configPath, a.currentWorkspaceRoot()
			go func() {
				if err := tasks.RefreshRegistration(config, workspace); err != nil {
					fmt.Fprintln(os.Stderr, "Background scheduling:", err)
				}
			}()
		}
		if a.store != nil {
			a.persistSession()
		}
	})
	mygo.App.OnQuit(func() {
		a.invalidateSidebarSearch()
		close(stopMonitors)
		a.antigravity.Close()
		if a.stateWriter != nil {
			if err := a.stateWriter.Close(); err != nil {
				fmt.Fprintln(os.Stderr, "Navigation:", err)
			}
		}
	})
	return mygo.App.Run()
}

func (a *app) update(fn func()) {
	update := func() {
		fn()
		a.protectAfterUpdate()
	}
	if a.dispatch != nil {
		a.dispatch(update)
		return
	}
	a.win.Update(update)
}

func (a *app) protectAfterUpdate() {
	if a.protectHidden && (a.cleanProtected || a.file != nil && a.file.IsUnlocked()) {
		a.discardHiddenProtectedView()
		a.cleanProtected = a.busy()
	}
}
func (a *app) generating() bool { return a.activeGeneration != nil }
func (a *app) busy() bool       { return a.ioBusy || a.generating() }
func (a *app) blocked() bool    { return a.busy() || len(a.pending) > 0 }
func (a *app) navigationBlocked() bool {
	return a.blocked() || a.editingID != "" || a.systemDraft != nil || a.renaming || a.settingsOpen || a.form != nil || a.password != nil
}
func (a *app) canClose() bool {
	if a.navigationBlocked() || len(a.generations) > 0 || a.hasDraft() || len(a.recovery.items) > 0 {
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
		if draft.hasContent() {
			return false
		}
	}
	return true
}
func (a *app) choose() {
	if a.recovery.path == "" && a.navigationBlocked() || a.recovery.path != "" && a.workspaceRecoveryBusy() {
		return
	}
	start := a.currentWorkspaceRoot()
	if a.recovery.path != "" {
		start = ""
	}
	if root := a.chooseWorkspaceFolder("", start); root != "" {
		a.switchWorkspace(root)
	}
}

func (a *app) switchWorkspace(root string) {
	a.openWorkspaceLocation(root, "")
}

func (a *app) openWorkspaceLocation(root, name string) {
	if a.recovery.path != "" {
		a.reopenWorkspaceLocation(root, name)
		return
	}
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
	a.ioBusy = true
	navigation := a.state.Workspaces
	roots := slices.Clone(a.workspaceRoots())
	current := a.currentWorkspaceRoot()
	go func() {
		if name == "" && current != "" && canonicalWorkspacePath(root) == current {
			a.update(func() { a.ioBusy = false })
			return
		}
		s, entries, file, err := loadWorkspaceLocation(root, name, navigation)
		var folders []string
		if s != nil {
			folders, _ = s.Folders()
			roots = canonicalRoots(append(roots, s.Root))
		}
		a.update(func() {
			a.ioBusy = false
			if s != nil {
				a.workspaceManager, a.tasksPage = nil, nil
				a.workspaceOptions = roots
				a.expanded, a.branchExpanded = nil, nil
				a.chatsCollapsed, a.pinnedCollapsed = false, false
				a.folders, a.activeFolder, a.showArchive, a.tagFilter = folders, "", false, ""
				a.showHidden = false
				a.keepDraft()
				a.store, a.file = s, file
				a.setEntries(entries)
				a.toolActivities = nil
				a.assetPreview = nil
				a.restoreDraft()
				a.restoreSelection()
				a.rememberWorkspace()
			}
			a.result("Workspace opened", err)
		})
	}()
}

func (a *app) reportProblem(message string) {
	a.reportError("", errors.New(message))
}
func (a *app) result(success string, err error) {
	if err != nil {
		operation := map[string]string{"Changes saved": "Saving changes", "Response saved": "Saving response", "Workspace opened": "Opening workspace", "Chat list refreshed": "Refreshing conversations", "Protection updated": "Updating protection"}[success]
		a.reportError(operation, err)
	} else {
		a.status = success
	}
}
func (a *app) refresh() {
	if a.blocked() || a.store == nil {
		return
	}
	s := a.store
	type listing struct {
		entries []workspace.Entry
		folders []string
	}
	withBusy(a, nil, func() (listing, error) {
		entries, err := s.ListAll()
		folders, folderErr := s.Folders()
		return listing{entries, folders}, errors.Join(err, folderErr)
	}, func(result listing, err error) {
		a.folders = result.folders
		a.setEntries(result.entries)
		a.result("Chat list refreshed", err)
	})
}

type chatOpen struct {
	store             *workspace.Store
	path, key, origin string
	id, revealMessage string
	showHidden        bool
	tasksPage         *taskPage
}

func (a *app) open(path string) {
	a.openChat(chatOpen{path: path})
}

func (a *app) openChat(target chatOpen) {
	if a.store == nil || a.protectedDraftBlocksNavigation() || a.chatNavigationBlocked() {
		return
	}
	s := a.store
	key, origin := generationKey(s, target.path), a.key()
	if target.path == "" {
		key = "conversation:" + target.id
	}
	if a.openingChat != nil && a.openingChat.key == key {
		return
	}
	a.clearOpeningChat()
	if target.id == "" && target.revealMessage == "" && key == origin && a.tasksPage == nil && a.file.Document.Meta.Archived == a.showArchive {
		return
	}
	target.store, target.key, target.origin, target.tasksPage = s, key, origin, a.tasksPage
	a.openingChat = &target
	a.readOpeningChat()
}

func (a *app) readOpeningChat() {
	request := a.openingChat
	if request == nil || a.readingChat {
		return
	}
	if !a.canOpenChat(request) {
		a.clearOpeningChat()
		return
	}
	// Finish the current read before loading the latest selection. Intermediate
	// clicks only replace the pending path, so their documents never get parsed.
	a.readingChat = true
	go func() {
		var f workspace.File
		var err error
		if request.id != "" {
			f, err = request.store.Find(request.id)
		} else {
			f, err = request.store.Read(request.path)
		}
		if err == nil && request.revealMessage != "" && !f.Document.Meta.Encrypted &&
			!slices.ContainsFunc(f.Document.Messages, func(m conversation.Message) bool { return m.ID == request.revealMessage }) {
			err = errors.New("Linked message is hidden or no longer exists")
		}
		a.update(func() {
			a.readingChat = false
			if a.openingChat != request {
				a.readOpeningChat()
				return
			}
			defer a.clearOpeningChat()
			if !a.canOpenChat(request) {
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
			a.assetPreview = nil
			a.selectChatModel()
			a.showArchive = f.Document.Meta.Archived
			a.showHidden = request.showHidden
			a.revealMessage = request.revealMessage
			if !a.showArchive {
				a.activeFolder = folderFor(f.Path)
			}
			a.restoreDraft()
			a.rememberWorkspace()
			a.result("Opened "+f.Path, nil)
			a.attachGeneration()
		})
	}()
}

func (a *app) canOpenChat(request *chatOpen) bool {
	return a.store == request.store && a.key() == request.origin && a.tasksPage == request.tasksPage &&
		!a.chatNavigationBlocked() && !a.protectedDraftBlocksNavigation()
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
	folder := a.activeFolder
	if a.showArchive {
		folder = ""
	}
	for key, draft := range a.drafts {
		if draft.file != nil && key == generationKey(a.store, draft.file.Path) {
			a.file = draft.file
			a.restoreDraft()
			a.selectChatModel()
			a.finishDraftOpen(folderFor(draft.file.Path))
			a.status = "Conversation draft"
			return
		}
	}
	a.ioBusy = true
	s := a.store
	cfg := a.config
	previous := a.config
	a.selectProvider(settings.Value(a.preferences.DefaultProvider))
	if settings.Value(a.preferences.DefaultProvider) != "" {
		cfg = a.config
	}
	a.config = previous
	title := a.t("New conversation")
	go func() {
		f, err := s.NewDraft(title, folder)
		if err == nil {
			f.Document, err = f.Document.WithModel(responseIdentity(cfg), cfg.Model)
		}
		a.update(func() {
			a.ioBusy = false
			if err == nil {
				a.file = &f
				a.setToolsEnabled(true)
				a.config = cfg
				a.restoreDraft()
				a.finishDraftOpen(folder)
			}
			a.result("Conversation draft", err)
			if err != nil {
				a.attachGeneration()
			}
		})
	}()
}

func (a *app) finishDraftOpen(folder string) {
	a.tasksPage, a.assetPreview = nil, nil
	a.showHidden = false
	a.showArchive, a.query, a.tagFilter = false, "", ""
	a.activeFolder = folder
	a.rememberWorkspace()
}

func (a *app) send() { a.generate("send", "") }

func (a *app) retry() {
	if a.busy() || len(a.pending) == 0 {
		return
	}
	a.ioBusy = true
	file, pending, store := *a.file, a.pending, a.store
	go func() {
		saved := file
		var err error
		for _, reply := range pending {
			saved, err = writeReply(store.Mutate, saved, reply)
			if err != nil {
				break
			}
		}
		var entry workspace.Entry
		if err == nil {
			entry = saved.ListingEntry()
		}
		a.update(func() {
			a.ioBusy = false
			if err == nil {
				a.updateChatEntry(store, entry)
				a.file = &saved
				a.pending = nil
			}
			if err != nil {
				a.reportReplySaveError(err, nil)
			} else {
				a.result("Response saved", nil)
			}
		})
	}()
}

func (a *app) reloadPending() {
	if a.busy() || len(a.pending) == 0 {
		return
	}
	a.ioBusy = true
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
			a.ioBusy = false
			if err == nil {
				a.file = &current
			}
			a.result("Disk version loaded. Review it, then retry saving the pending reply", err)
		})
	}()
}

func (a *app) view(c *ui.Context) {
	a.applyAppearance(c)
	if a.tasksPage != nil || a.file == nil || a.recovery.path != "" {
		a.releaseHistory()
	}
	if a.recovery.path != "" {
		a.workspaceRecoveryView(c)
		bar := c.TitleBar()
		if bar.Height > 0 {
			dragTitleBar(ui.Box(c).Absolute().Top(0).Left(bar.Left).Right(bar.Right).Height(bar.Height), a.toggleWindowSize)
		}
		return
	}
	t := c.Theme()
	windowWidth, _ := c.Size()
	if a.sidebarWidth == 0 {
		a.sidebarWidth = defaultSidebarWidth
	}
	locked := a.file != nil && a.file.IsProtected() && !a.file.IsUnlocked()
	contextDocked := a.contextPanelDocked(windowWidth)
	main := func() {
		column := ui.Column(c).Key("workspace-content").Grow(1).AlignSelf(ui.Stretch).MinWidth(0).
			Margin(workspaceInset).
			Radius(workspaceRadius).Border(1, t.Border).Background(t.Background).Clip()
		if a.tasksPage != nil || a.file == nil {
			column.Padding(0, 0, 8).Gap(7)
		}
		column.Children(func() {
			if a.tasksPage != nil {
				a.taskPageView(c)
				return
			}
			if locked {
				a.lockedConversation(c)
				return
			}
			if a.file == nil {
				a.workspaceToolbar(c).Children(func() {
					a.sidebarToggle(c)
					a.workspaceTitleArea(c)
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
				ui.Row(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
					ui.Column(c).Grow(1).FillHeight().MinWidth(0).Padding(7, chatColumnPadding, 8).Gap(7).Children(func() {
						a.systemDisclosure(c)
						ui.Box(c).Height(13).Shrink(0)

						if reason := a.file.Document.ReadOnly; reason != "" {
							ui.Text(c, a.t(reason)).TextColor(t.TextMuted)
						}
						documentKey := filepath.Join(a.store.Root, a.file.Path)
						c.Key(documentKey)
						a.historyView(c)
						if len(a.pending) > 0 {
							ui.Text(c, a.t("Reply is in memory; disk save failed. Copy it before resolving an external edit.")).TextColor(t.Danger)
							if a.actionButton(c, a.t("Retry saving reply"), "primary").Disabled(a.busy()).Clicked() {
								a.retry()
							}
							if a.actionButton(c, a.t("Reload disk version (keep reply)"), "").Disabled(a.busy()).Clicked() {
								a.reloadPending()
							}
						}
						a.composer(c, documentKey)

					})
					if a.contextOpen && contextDocked {
						a.contextPanel(c)
					}
				})

			}
		})
	}
	a.workspaceLayout(c, windowWidth, main)
	if !a.layoutChanged.IsZero() {
		if remaining := 250*time.Millisecond - c.Now().Sub(a.layoutChanged); remaining > 0 {
			c.After(remaining)
		} else {
			a.layoutChanged = time.Time{}
			a.persistSession()
		}
	}
	if a.contextOpen && a.file != nil && !locked && a.tasksPage == nil && !contextDocked {
		c.Key("context-drawer")
		ui.Overlay(c, func() {
			drawer := ui.Column(c).Absolute().Right(workspaceInset+1).Top(workspaceInset+toolbarHeight(c)).
				Bottom(workspaceInset+1).Width(contextPanelWidth).
				Shadow(-15, 0, 35, 0, ui.RGBA(0, 0, 0, .18))
			if drawer.OverlayShortcut(0, ui.KeyEscape) {
				a.contextOpen = false
				return
			}
			drawer.Children(func() { a.contextPanel(c) })
		})
	}
	a.drawTreeMenu(c)
	if a.workspaceManager != nil {
		a.workspaceDialog(c)
	}
	if a.tagManager {
		a.tagManagerDialog(c)
	}
	if a.settingsOpen {
		a.settingsView(c)
		a.memoryDeleteDialog(c)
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
	a.publishProblem(c)
	a.errorToasts(c)
	a.taskNotice(c)
	if len(a.recovery.items) > 0 {
		a.recoveredTextNotice(c)
	}

	dialogOpen := a.modalOpen()
	settingsKey := parseShortcutChord(a.configuredShortcut(settingsShortcut))
	if !dialogOpen && settingsKey.key != ui.KeyUnknown && c.Shortcut(settingsKey.mods, settingsKey.key) {
		a.openSettings()
	}
	if a.win != nil && c.Shortcut(ui.Cmd, ui.KeyW) {
		a.win.Close()
	}
	if !dialogOpen && a.systemDraft != nil && c.Shortcut(ui.Cmd, ui.KeyEnter) {
		a.saveSystemPrompt()
	}
	if ((!dialogOpen && a.editingID != "") || a.renaming) && c.Shortcut(ui.Cmd, ui.KeyEnter) {
		if a.editingID != "" {
			a.saveEdit()
		} else {
			a.saveTitle()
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
			a.stopCurrentResponse()
		} else if !a.busy() {
			a.editingID, a.editDraft, a.renaming, a.systemDraft = "", "", false, nil
			a.settingsOpen, a.settingsDraft, a.form = false, nil, nil
			a.password = nil
		}
	}
	if a.win != nil {
		a.menu()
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
			ui.Text(c, a.t(role)).FontWeight(700).FontSize(14).TextColor(ink)
			if stamp, err := time.Parse(time.RFC3339Nano, m.CreatedAt); err == nil {
				ui.Text(c, stamp.Local().Format("Jan 2, 3:04 PM")).TextColor(c.Theme().TextMuted).FontSize(11)
			}
			name := m.ModelName
			if name == "" && m.Model != "" {
				name = a.responseModelName(m.Provider, m.Model)
				if name == "" {
					name = m.Model
				}
			}
			if name != "" {
				ui.Text(c, name).MinWidth(0).SingleLine().Ellipsis("…").FontSize(11).TextColor(c.Theme().TextMuted)
			}
		})
		if m.State != "" && m.State != "active" {
			ui.Text(c, a.t("Hidden message")+": "+m.State).TextColor(c.Theme().TextMuted)
		}
		if slices.Contains(a.file.Document.Context.Excluded, m.ID) {
			ui.Text(c, a.t("Excluded from context")).TextColor(c.Theme().TextMuted)
		}
		a.messageThinking(c, m, streaming)
		if a.editingID == m.ID {
			a.inlineMessageEditor(c)
		} else {
			a.messageMarkdown(c, card, m.Content, streaming, &a.markdownOptions, a.chatMessageWidth(c))
		}
		a.articleCards(c, m.ID)
		a.messageToolActivity(c, m.ID, streaming)
		if m.StoppedByUser && m.Error == "" {
			ui.Text(c, a.t("Response stopped")).FontSize(11).TextColor(c.Theme().TextMuted).Margin(0, 14, 10)
		} else if m.Error != "" {
			a.messageError(c, m)
		}
		a.messageAttachments(c, m)
		if a.editingID != m.ID {
			a.messageFooter(c, card, m, streaming)
		}
	})
}
