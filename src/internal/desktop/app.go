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
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type app struct {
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
}

func Run(root string) error {
	mygo.App.SetName("Chatmark Go Preview")
	mygo.Theme.SetSource(mygo.ThemeSystem)
	a := &app{drafts: map[string]string{}, previews: map[string]*markdown.Options{}, status: "Choose a workspace to begin", config: provider.Config{Kind: "ollama", BaseURL: "http://localhost:11434", Model: os.Getenv("CHATMARK_MODEL"), APIKey: os.Getenv("CHATMARK_API_KEY")}}
	if value := os.Getenv("CHATMARK_BASE_URL"); value != "" {
		a.config.BaseURL = value
		a.config.Kind = "openai"
	}
	if root != "" {
		s, err := workspace.Open(root)
		if err != nil {
			return err
		}
		a.store = s
		a.entries, _ = s.List()
		a.status = "Workspace: " + s.Root
	}
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: "Chatmark — Go Preview", Width: 1120, Height: 800, MinWidth: 800, MinHeight: 600, Content: ui.View(a.view)})
		a.menu()
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if !a.canClose() {
				e.PreventDefault()
				a.closePrompt = true
				if a.cancel != nil {
					a.cancel()
				}
			}
		})
		mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
			if !a.canClose() {
				e.PreventDefault()
				a.closePrompt = true
				if a.cancel != nil {
					a.cancel()
				}
			}
		})
		if a.store != nil {
			a.refresh()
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
func (a *app) blocked() bool           { return a.busy || len(a.pending) > 0 }
func (a *app) navigationBlocked() bool { return a.blocked() || a.editingID != "" || a.renaming }
func (a *app) canClose() bool {
	if a.navigationBlocked() || strings.TrimSpace(a.draft) != "" {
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
	a.busy = true
	go func() {
		s, err := workspace.Open(paths[0])
		var entries []workspace.Entry
		if err == nil {
			entries, err = s.List()
		}
		a.update(func() {
			a.busy = false
			if s != nil {
				a.keepDraft()
				a.store, a.entries, a.file, a.draft = s, entries, nil, ""
				a.previews = map[string]*markdown.Options{}
			}
			a.result("Workspace opened", err)
		})
	}()
}
func (a *app) keepDraft() {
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
		entries, err := s.List()
		a.update(func() { a.busy = false; a.entries = entries; a.result("Chat list refreshed", err) })
	}()
}
func (a *app) open(path string) {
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
				a.draft = a.drafts[filepath.Join(s.Root, path)]
				a.previews = map[string]*markdown.Options{}
			}
			a.result("Opened "+path, err)
		})
	}()
}
func (a *app) create() {
	if a.navigationBlocked() || a.store == nil {
		return
	}
	a.keepDraft()
	a.busy = true
	s := a.store
	go func() {
		f, err := s.Create("New conversation")
		entries, listErr := s.List()
		a.update(func() {
			a.busy = false
			if err == nil {
				a.file = &f
				a.draft = ""
				a.entries = entries
				a.previews = map[string]*markdown.Options{}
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
		current, err := store.Read(file.Path)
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
		return &mygo.MenuItem{Label: label, Accelerator: shortcut, Click: func(*mygo.MenuItem, *mygo.Window) { a.update(fn) }}
	}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "File", Submenu: []*mygo.MenuItem{item("Open workspace…", "CmdOrCtrl+O", a.choose), item("New conversation", "CmdOrCtrl+N", a.create), item("Refresh", "CmdOrCtrl+R", a.refresh)}},
		{Label: "Edit", Submenu: []*mygo.MenuItem{{Role: mygo.RoleUndo}, {Role: mygo.RoleRedo}, mygo.Separator(), {Role: mygo.RoleCut}, {Role: mygo.RoleCopy}, {Role: mygo.RolePaste}, {Role: mygo.RoleSelectAll}}},
	}))
}

func (a *app) view(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Fill().Background(t.Background).Children(func() {
		ui.Column(c).Width(250).FillHeight().Padding(12).Gap(10).Background(t.Surface).Children(func() {
			ui.Text(c, "Chatmark").Bold().FontSize(22)
			ui.Text(c, "Go / MyGo preview").TextColor(t.TextMuted)
			if ui.Button(c, "Open workspace…").FillWidth().Disabled(a.navigationBlocked()).Clicked() {
				a.choose()
			}
			ui.Row(c).Gap(6).Children(func() {
				if ui.Button(c, "New chat").Disabled(a.store == nil || a.navigationBlocked()).Clicked() {
					a.create()
				}
				if ui.Button(c, "Refresh").Disabled(a.store == nil || a.blocked()).Clicked() {
					a.refresh()
				}
			})
			c.Key("search")
			search := ui.TextInput(c, &a.query).Placeholder("Search titles…").Label("Search conversations").FillWidth()
			if a.focusSearch {
				search.Focus()
				a.focusSearch = false
			}
			ui.Scroll(c).Grow(1).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, entry := range a.entries {
						if !strings.Contains(strings.ToLower(entry.Title+" "+entry.Path), strings.ToLower(a.query)) {
							continue
						}
						label := entry.Title
						if entry.Encrypted {
							label = "[Locked] " + label
						}
						active := a.file != nil && a.file.Path == entry.Path
						if ui.Button(c, label).Key(entry.Path).FillWidth().Selected(active).Disabled(a.navigationBlocked()).Tooltip(entry.Path).Clicked() {
							a.open(entry.Path)
						}
					}
				})
			})
			if a.store != nil {
				ui.Text(c, a.store.Root).FontSize(11).TextColor(t.TextMuted)
			}
		})
		ui.Column(c).Grow(1).FillHeight().MinWidth(0).Padding(16).Gap(10).Children(func() {
			if a.closePrompt {
				ui.Text(c, "There is unsaved work. A running response is being stopped and saved.").TextColor(t.Danger)
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, "Stay").Clicked() {
						a.closePrompt = false
					}
					if ui.Button(c, "Discard drafts and quit").Disabled(a.blocked()).Clicked() {
						a.draft = ""
						a.editingID, a.editDraft, a.renaming = "", "", false
						clear(a.drafts)
						mygo.App.Quit()
					}
				})
			}
			a.connection(c)
			if a.file == nil {
				ui.Text(c, "Open a chat or create a new conversation.").Grow(1)
			} else {
				if a.renaming {
					ui.Row(c).Gap(8).Children(func() {
						c.Key("rename")
						input := ui.TextInput(c, &a.titleDraft).Label("Conversation title").Grow(1).Disabled(a.blocked())
						if ui.Button(c, "Save title").Disabled(a.blocked()).Clicked() || input.Submitted() {
							a.saveTitle()
						}
						if ui.Button(c, "Cancel rename").Disabled(a.blocked()).Clicked() {
							a.renaming = false
						}
					})
				} else {
					ui.Row(c).Gap(8).FillWidth().Children(func() {
						ui.Text(c, a.file.Document.Meta.Title).Bold().FontSize(20).Grow(1)
						if ui.Button(c, "Rename").Disabled(a.navigationBlocked() || a.file.Document.ReadOnly != "").Clicked() {
							a.startRename()
						}
						_, canUndo := a.undo[a.key()]
						if ui.Button(c, "Undo change").Disabled(!canUndo || a.navigationBlocked()).Clicked() {
							a.undoLast()
						}
					})
				}
				if reason := a.file.Document.ReadOnly; reason != "" {
					ui.Text(c, reason).TextColor(t.TextMuted)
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
					if ui.Button(c, "Jump to latest").Clicked() {
						scroll.Y = math.MaxFloat32
					}
				}
				if len(a.pending) > 0 {
					ui.Text(c, "Reply is in memory; disk save failed. Copy it before resolving an external edit.").TextColor(t.Danger)
					if ui.Button(c, "Retry saving reply").Disabled(a.busy).Clicked() {
						a.retry()
					}
					if ui.Button(c, "Reload disk version (keep reply)").Disabled(a.busy).Clicked() {
						a.reloadPending()
					}
				}
				c.Key("composer:" + documentKey)
				ui.TextArea(c, &a.draft).Label("Message").Placeholder("Write a message… (Cmd/Ctrl+Enter to send)").Height(110).FillWidth().Disabled(a.navigationBlocked() || a.file.Document.ReadOnly != "")
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, "Send").Disabled(a.navigationBlocked() || a.file.Document.ReadOnly != "" || strings.TrimSpace(a.draft) == "").Clicked() {
						a.send()
					}
					if ui.Button(c, "Stop").Disabled(a.cancel == nil).Clicked() {
						if a.cancel != nil {
							a.cancel()
						}
					}
				})
			}
			ui.Text(c, a.status).Key("status").FontSize(12).TextColor(t.TextMuted)
		})
	})
	if c.Shortcut(ui.Cmd, ui.KeyEnter) {
		if a.editingID != "" {
			a.saveEdit()
		} else if a.renaming {
			a.saveTitle()
		} else {
			a.send()
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyF) {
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
		}
	}
}

func (a *app) connection(c *ui.Context) {
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			for _, kind := range []string{"ollama", "openai"} {
				if ui.Button(c, kind).Selected(a.config.Kind == kind).Disabled(a.blocked()).Clicked() {
					a.config.Kind = kind
					if kind == "ollama" {
						a.config.BaseURL = "http://localhost:11434"
					} else {
						a.config.BaseURL = "https://api.openai.com/v1"
					}
				}
			}
			c.Key("model")
			ui.TextInput(c, &a.config.Model).Placeholder("Model ID").Label("Model ID").Grow(1).Disabled(a.blocked())
		})
		ui.Row(c).Gap(6).Children(func() {
			c.Key("endpoint")
			ui.TextInput(c, &a.config.BaseURL).Placeholder("Base URL").Label("Provider base URL").Grow(1).Disabled(a.blocked())
			c.Key("api-key")
			ui.TextInput(c, &a.config.APIKey).Password().Placeholder("API key (session only)").Label("API key").Width(240).Disabled(a.blocked())
		})
	})
}

func (a *app) message(c *ui.Context, m conversation.Message) {
	if m.State != "" && m.State != "active" {
		return
	}
	ui.Column(c).Key(m.ID).FillWidth().Gap(5).Padding(10).Radius(8).Background(c.Theme().Surface).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, strings.ToUpper(m.Role)).Bold().Grow(1)
			if ui.Button(c, "Copy").Key("copy:" + m.ID).Clicked() {
				mygo.Clipboard.WriteText(m.Content)
			}
		})
		if m.Inconsistent {
			ui.Text(c, "Earlier messages changed; this answer may be outdated").TextColor(c.Theme().Warning)
		}
		if m.Reasoning != "" {
			if a.thinking == nil {
				a.thinking = map[string]bool{}
			}
			if ui.Button(c, "Thinking").Selected(a.thinking[m.ID]).Clicked() {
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
		if a.editingID == m.ID {
			c.Key("edit:" + m.ID)
			ui.TextArea(c, &a.editDraft).Label("Edit message").Height(180).FillWidth().Disabled(a.blocked())
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "Save edit").Disabled(a.blocked()).Clicked() {
					a.saveEdit()
				}
				if ui.Button(c, "Cancel edit").Disabled(a.blocked()).Clicked() {
					a.editingID, a.editDraft = "", ""
				}
			})
		} else {
			markdown.View(c, m.Content, opts).FillWidth()
			ui.Row(c).Gap(8).Children(func() {
				disabled := a.navigationBlocked() || a.file.Document.ReadOnly != ""
				if ui.Button(c, "Edit").Disabled(disabled).Clicked() {
					a.startEdit(m)
				}
				if m.Role == "assistant" {
					if ui.Button(c, "Regenerate").Disabled(disabled).Clicked() {
						a.generate("regenerate", m.ID)
					}
					if ui.Button(c, "Continue").Disabled(disabled).Clicked() {
						a.generate("continue", m.ID)
					}
				}
			})
		}
		if m.Error != "" {
			ui.Text(c, fmt.Sprintf("Interrupted: %s", m.Error)).TextColor(c.Theme().Danger)
		}
	})
}
