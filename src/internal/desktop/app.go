// Package desktop owns all MyGo widgets and UI state. As in Plainmark,
// workers capture immutable inputs and publish results through Window.Update.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type app struct {
	tasksPage            *taskPage
	skillDraft           *string
	toolChangesRequest   string
	articleRequest       string
	win                  *mygo.Window
	store                *workspace.Store
	entries              []workspace.Entry
	file                 *workspace.File
	config               provider.Config
	draft, query, status string
	drafts               map[string]string
	busy                 bool
	cancel               context.CancelFunc
	live                 *conversation.Message
	pending              []conversation.Message
	closePrompt          bool
	previews             map[string]*markdown.Options
	dispatch             func(func())
	scrolls              map[string]*ui.ScrollState
	editingID, editDraft string
	renaming             bool
	titleDraft           string
	undo                 map[string]undoChange
	thinking             map[string]bool
	focusSearch          bool
	preferences          settings.Settings
	configPath           string
	state                settings.State
	stateWriter          *settings.StateWriter
	settingsOpen         bool
	settingsDraft        *settings.Settings
	settingsProvider     int
	settingsModels       string
	settingsHeaders      string
	settingsError        string
	catalogs             map[string][]provider.Model
	catalogBusy          bool
	resolvedLanguage     string
	nativeLocale         string
	nativeDark           *bool
	workspaceOptions     []string
	folders              []string
	activeFolder         string
	showArchive          bool
	tagFilter            string
	expanded             map[string]*bool
	form                 *organizationForm
	trash                func(string) error
	revealMessage        string
	selectedMessages     map[string]bool
	showHidden           bool
	pendingCompact       *compactSave
	password             *passwordForm
	attachmentPaths      []string
	linkAttachments      bool
	assetPreview         ui.ImageSource
	previewID            string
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
			} else {
				e.PreventDefault()
				a.closePrompt = true
				if a.cancel != nil {
					a.cancel()
				}
			}
		})
		mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
			if a.canClose() {
				a.persistSession()
			} else {
				e.PreventDefault()
				a.closePrompt = true
				if a.cancel != nil {
					a.cancel()
				}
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
	return a.blocked() || a.editingID != "" || a.renaming || a.settingsOpen || a.form != nil || a.password != nil || a.skillDraft != nil
}
func (a *app) canClose() bool {
	if a.navigationBlocked() || a.hasDraft() {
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
		a.status = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	a.switchWorkspace(paths[0])
}

func (a *app) switchWorkspace(root string) {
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
				a.folders, a.activeFolder, a.showArchive, a.tagFilter = folders, "", false, ""
				a.selectedMessages, a.showHidden = nil, false
				a.keepDraft()
				a.store, a.entries, a.file, a.draft = s, entries, file, ""
				a.attachmentPaths = nil
				a.assetPreview = nil
				if file != nil {
					a.draft = a.drafts[filepath.Join(s.Root, file.Path)]
				}
				a.previews = map[string]*markdown.Options{}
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
	if a.file != nil {
		a.drafts[filepath.Join(a.store.Root, a.file.Path)] = a.draft
	}
}
func (a *app) result(success string, err error) {
	if err != nil {
		a.status = err.Error()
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
func (a *app) open(path string) {
	if a.protectedDraftBlocksNavigation() {
		return
	}
	if a.navigationBlocked() {
		return
	}
	a.keepDraft()
	a.busy = true
	s := a.store
	go func() {
		f, err := s.Read(path)
		a.update(func() {
			a.busy = false
			if err == nil {
				a.file = &f
				a.attachmentPaths = nil
				a.assetPreview = nil
				a.selectChatModel()
				a.showArchive = f.Document.Meta.Archived
				a.selectedMessages, a.showHidden = nil, false
				if !a.showArchive {
					a.activeFolder = folderFor(f.Path)
				}
				a.draft = a.drafts[filepath.Join(s.Root, path)]
				a.previews = map[string]*markdown.Options{}
			}
			if err == nil {
				a.rememberWorkspace()
			}
			a.result("Opened "+path, err)
		})
	}()
}
func (a *app) create() {
	if a.protectedDraftBlocksNavigation() {
		return
	}
	if a.navigationBlocked() || a.store == nil {
		return
	}
	a.keepDraft()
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
	go func() {
		f, err := s.Create(title)
		if err == nil && folder != "" {
			f, err = s.Move(f, folder)
		}
		if err == nil {
			f, err = s.Mutate(f, func(d conversation.Document) (conversation.Document, error) {
				return d.WithModel(responseIdentity(cfg), cfg.Model)
			})
		}
		entries, listErr := s.ListAll()
		a.update(func() {
			a.busy = false
			if err == nil {
				a.file = &f
				a.attachmentPaths = nil
				a.assetPreview = nil
				a.config = cfg
				a.selectedMessages, a.showHidden = nil, false
				a.showArchive, a.query, a.tagFilter = false, "", ""
				a.draft = ""
				a.entries = entries
				a.previews = map[string]*markdown.Options{}
			}
			if err == nil {
				a.rememberWorkspace()
			}
			a.result("Conversation created", errors.Join(err, listErr))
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

func (a *app) menu() {
	item := func(label, shortcut string, fn func()) *mygo.MenuItem {
		return &mygo.MenuItem{Label: a.t(label), Accelerator: shortcut, Click: func(*mygo.MenuItem, *mygo.Window) { a.update(fn) }}
	}
	prefs := item("Settings", "CmdOrCtrl+,", a.openSettings)
	edit := []*mygo.MenuItem{{Role: mygo.RoleUndo}, {Role: mygo.RoleRedo}, mygo.Separator(), {Role: mygo.RoleCut}, {Role: mygo.RoleCopy}, {Role: mygo.RolePaste}, {Role: mygo.RoleSelectAll}, mygo.Separator(), item("Undo change", "CmdOrCtrl+Alt+Z", a.undoLast)}
	file := []*mygo.MenuItem{item("Open workspace…", "CmdOrCtrl+O", a.choose), item("New conversation", "CmdOrCtrl+N", a.create), item("Refresh", "CmdOrCtrl+R", a.refresh), item("Scheduled tasks", "", a.openTasks), item("Import conversation", "CmdOrCtrl+Shift+O", a.importChat)}
	menus := []*mygo.MenuItem{{Label: a.t("File"), Submenu: file}, {Label: a.t("Edit"), Submenu: edit}}
	if runtime.GOOS == "darwin" {
		menus = append([]*mygo.MenuItem{{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{{Role: mygo.RoleAbout}, prefs, mygo.Separator(), {Role: mygo.RoleQuit}}}}, menus...)
	} else {
		menus[1].Submenu = append(edit, mygo.Separator(), prefs)
		menus[0].Submenu = append(file, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleQuit})
	}
	mygo.App.SetMenu(mygo.NewMenu(menus))
}

func (a *app) view(c *ui.Context) {
	a.applyAppearance(c)
	t := c.Theme()
	ui.Row(c).Fill().Background(t.Background).Children(func() {
		a.sidebar(c)
		ui.Column(c).Grow(1).FillHeight().MinWidth(0).Padding(16).Gap(10).Children(func() {
			if a.closePrompt {
				ui.Text(c, a.t("There is unsaved work. A running response is being stopped and saved.")).TextColor(t.Danger)
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, a.t("Stay")).Clicked() {
						a.closePrompt = false
					}
					if ui.Button(c, a.t("Discard drafts and quit")).Disabled(a.blocked()).Clicked() {
						a.draft = ""
						a.editingID, a.editDraft, a.renaming = "", "", false
						a.settingsOpen, a.settingsDraft, a.form = false, nil, nil
						a.password = nil
						a.skillDraft = nil
						a.attachmentPaths = nil
						clear(a.drafts)
						mygo.App.Quit()
					}
				})
			}
			if a.settingsOpen {
				a.settingsView(c)
				return
			}
			if a.tasksPage != nil {
				a.taskPageView(c)
				return
			}
			if a.form != nil {
				a.organizationFormView(c)
			}
			a.connection(c)
			if a.file == nil {
				ui.Text(c, a.t("Open a chat or create a new conversation.")).Grow(1)
			} else {
				if a.renaming {
					ui.Row(c).Gap(8).Children(func() {
						c.Key("rename")
						input := ui.TextInput(c, &a.titleDraft).Label(a.t("Conversation title")).Grow(1).Disabled(a.blocked())
						if ui.Button(c, a.t("Save title")).Disabled(a.blocked()).Clicked() || input.Submitted() {
							a.saveTitle()
						}
						if ui.Button(c, a.t("Cancel rename")).Disabled(a.blocked()).Clicked() {
							a.renaming = false
						}
					})
				} else {
					ui.Row(c).Gap(8).FillWidth().Children(func() {
						ui.Text(c, a.file.Document.Meta.Title).Bold().FontSize(20).Grow(1)
						if ui.Button(c, a.t("Rename")).Disabled(a.navigationBlocked() || a.file.Document.Meta.Archived).Clicked() {
							a.startRename()
						}
						_, canUndo := a.undo[a.key()]
						if ui.Button(c, a.t("Undo change")).Disabled(!canUndo || a.navigationBlocked()).Clicked() {
							a.undoLast()
						}
					})
				}
				a.chatOrganization(c)
				a.protectView(c)
				a.articleSourceView(c)
				a.passwordView(c)
				a.contextToolbar(c)
				if reason := a.file.Document.ReadOnly; reason != "" {
					ui.Text(c, a.t(reason)).TextColor(t.TextMuted)
				}
				documentKey := filepath.Join(a.store.Root, a.file.Path)
				c.Key(documentKey)
				if a.scrolls == nil {
					a.scrolls = map[string]*ui.ScrollState{}
				}
				scroll := a.scrolls[documentKey]
				if scroll == nil {
					scroll = &ui.ScrollState{Y: math.MaxFloat32}
					a.scrolls[documentKey] = scroll
				}
				if scroll.Y >= scroll.MaxY-2 {
					scroll.Y = math.MaxFloat32
				}
				ui.Scroll(c).TrackScroll(scroll).Grow(1).FillWidth().MinHeight(0).Children(func() {
					ui.Column(c).FillWidth().Gap(18).Children(func() {
						for _, message := range a.displayedMessages() {
							a.message(c, message)
						}
					})
				})
				if scroll.Y < scroll.MaxY-20 {
					if ui.Button(c, a.t("Jump to latest")).Clicked() {
						scroll.Y = math.MaxFloat32
					}
				}
				if len(a.pending) > 0 {
					ui.Text(c, a.t("Reply is in memory; disk save failed. Copy it before resolving an external edit.")).TextColor(t.Danger)
					if ui.Button(c, a.t("Retry saving reply")).Disabled(a.busy).Clicked() {
						a.retry()
					}
					if ui.Button(c, a.t("Reload disk version (keep reply)")).Disabled(a.busy).Clicked() {
						a.reloadPending()
					}
				}
				a.attachmentComposer(c)
				a.skillEditor(c)
				c.Key("composer:" + documentKey)
				ui.TextArea(c, &a.draft).Label(a.t("Message")).Placeholder(a.t("Write a message… (Cmd/Ctrl+Enter to send)")).Height(110).FillWidth().Disabled(a.navigationBlocked() || a.file.Document.ReadOnly != "")
				ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
					a.toolsControls(c)
					if ui.Button(c, a.t("Send")).Disabled(a.navigationBlocked() || a.file.Document.ReadOnly != "" || !a.hasDraft()).Clicked() {
						a.send()
					}
					if ui.Button(c, a.t("Stop")).Disabled(a.cancel == nil).Clicked() {
						if a.cancel != nil {
							a.cancel()
						}
					}
				})
			}
			ui.Text(c, a.translatedStatus()).Key("status").FontSize(12).TextColor(t.TextMuted)
		})
	})
	if !a.settingsOpen && c.Shortcut(ui.Cmd, ui.KeyEnter) {
		if a.editingID != "" {
			a.saveEdit()
		} else if a.renaming {
			a.saveTitle()
		} else {
			a.send()
		}
	}
	if !a.settingsOpen && c.Shortcut(ui.Cmd, ui.KeyF) {
		a.focusSearch = true
	}
	if c.Shortcut(0, ui.KeyF2) {
		a.startRename()
	}
	if c.Shortcut(ui.Cmd|ui.Alt, ui.KeyZ) {
		a.undoLast()
	}
	if c.Shortcut(0, ui.KeyEscape) {
		if a.cancel != nil {
			a.cancel()
		} else if !a.busy {
			a.editingID, a.editDraft, a.renaming = "", "", false
			a.settingsOpen, a.settingsDraft, a.form = false, nil, nil
			a.password = nil
			a.skillDraft = nil
		}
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
	ui.Column(c).FillWidth().Gap(6).Children(func() {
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
				if ui.Select(c, &selected, labels).Label(a.t("Provider")).Width(200).Disabled(a.navigationBlocked()).Changed() {
					for i, label := range labels {
						if label == selected {
							a.selectProvider(a.preferences.Providers[i].ID)
							a.persistSession()
							break
						}
					}
				}
			} else {
				ui.Text(c, a.t("Session connection"))
			}
			c.Key("model")
			ui.TextInput(c, &a.config.Model).Placeholder(a.t("Model ID")).Label(a.t("Model ID")).Grow(1).MinWidth(0).Disabled(a.navigationBlocked())
			if ui.Button(c, a.t("Settings")).Disabled(a.navigationBlocked()).Clicked() {
				a.openSettings()
			}
		})
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if len(options) > 0 {
				selectedModel := a.config.Model
				c.Key("model-picker")
				if ui.Select(c, &selectedModel, options).Label(a.t("Model")).Grow(1).MinWidth(0).Disabled(a.navigationBlocked()).Changed() {
					a.config.Model = selectedModel
					a.persistSession()
				}
			}
			if ui.Button(c, a.t("Refresh model catalog")).Disabled(a.navigationBlocked() || a.catalogBusy).Clicked() {
				a.fetchCatalog(false)
			}
		})
	})
	if !provider.Supported(a.config.Kind) {
		ui.Text(c, a.t("This provider's inference protocol is not yet ported")).TextColor(c.Theme().Warning)
	}
}

func (a *app) message(c *ui.Context, m conversation.Message) {
	if m.State != "" && m.State != "active" && !a.showHidden {
		return
	}
	card := ui.Column(c).Key(m.ID).FillWidth().Gap(5).Padding(10).Radius(8).Background(c.Theme().Surface)
	card.Children(func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, a.t(strings.ToUpper(m.Role))).Bold().Grow(1)
			if ui.Button(c, a.t("Copy link")).Clicked() {
				mygo.Clipboard.WriteText("chatmark://conversation/" + a.file.Document.Meta.ID + "#" + m.ID)
			}
			if ui.Button(c, a.t("Copy")).Key("copy:" + m.ID).Clicked() {
				mygo.Clipboard.WriteText(m.Content)
			}
		})
		if a.revealMessage == m.ID {
			card.ScrollIntoView()
			a.revealMessage = ""
		}
		if m.Inconsistent {
			ui.Text(c, a.t("Earlier messages changed; this answer may be outdated")).TextColor(c.Theme().Warning)
		}
		if m.State != "" && m.State != "active" {
			ui.Text(c, a.t("Hidden message")+": "+m.State).TextColor(c.Theme().TextMuted)
		}
		if slices.Contains(a.file.Document.Context.Excluded, m.ID) {
			ui.Text(c, a.t("Excluded from context")).TextColor(c.Theme().TextMuted)
		}
		if m.Reasoning != "" {
			if a.thinking == nil {
				a.thinking = map[string]bool{}
			}
			if ui.Button(c, a.t("Thinking")).Selected(a.thinking[m.ID]).Clicked() {
				a.thinking[m.ID] = !a.thinking[m.ID]
			}
			if a.thinking[m.ID] {
				ui.Text(c, m.Reasoning).TextColor(c.Theme().TextMuted)
			}
		}
		opts := a.previews[m.ID]
		if opts == nil {
			opts = &markdown.Options{}
			a.previews[m.ID] = opts
		}
		opts.OnLink = a.followLink
		if a.editingID == m.ID {
			c.Key("edit:" + m.ID)
			ui.TextArea(c, &a.editDraft).Label(a.t("Edit message")).Height(180).FillWidth().Disabled(a.blocked())
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, a.t("Save edit")).Disabled(a.blocked()).Clicked() {
					a.saveEdit()
				}
				if ui.Button(c, a.t("Cancel edit")).Disabled(a.blocked()).Clicked() {
					a.editingID, a.editDraft = "", ""
				}
			})
		} else {
			markdown.View(c, linkifyConversations(m.Content), opts).FillWidth()
			ui.Row(c).Gap(8).Children(func() {
				disabled := a.navigationBlocked() || a.file.Document.ReadOnly != "" || (m.State != "" && m.State != "active")
				if ui.Button(c, a.t("Edit")).Disabled(disabled).Clicked() {
					a.startEdit(m)
				}
				if m.Role == "assistant" {
					if ui.Button(c, a.t("Regenerate")).Disabled(disabled).Clicked() {
						a.generate("regenerate", m.ID)
					}
					if ui.Button(c, a.t("Continue")).Disabled(disabled).Clicked() {
						a.generate("continue", m.ID)
					}
				}
			})
		}
		if a.editingID != m.ID {
			a.messageContextActions(c, m)
		}
		a.messageAttachments(c, m)
		a.articleCards(c, m.ID)
		if m.Error != "" {
			ui.Text(c, a.t("Interrupted")+": "+a.t(m.Error)).TextColor(c.Theme().Danger)
		}
	})
}
