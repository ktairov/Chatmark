package desktop

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
)

const referenceRowHeight = 28

type referencePickerState struct {
	key, query, dismissed, expanded, problem string
	open, loading                            bool
	active, request                          int
	messages                                 []conversation.Message
	list                                     ui.ListState
}

type referenceOption struct {
	entry   workspace.Entry
	message *conversation.Message
}

func referenceQuery(text string) (int, string) {
	start := strings.LastIndexByte(text, '@')
	if start < 0 {
		return -1, ""
	}
	if start > 0 {
		r, _ := utf8.DecodeLastRuneInString(text[:start])
		if !unicode.IsSpace(r) {
			return -1, ""
		}
	}
	query := text[start+1:]
	if strings.ContainsAny(query, "\\\r\n") {
		return -1, ""
	}
	return start, query
}

func (p *referencePickerState) reset(query string) {
	p.query, p.expanded, p.problem = query, "", ""
	p.active = 0
	p.list.ScrollTo(0, ui.Start)
	p.messages, p.loading = nil, false
	p.request++
}

func (a *app) referenceOptions(p *referencePickerState, query, excludedChat string) []referenceOption {
	needle := strings.ToLower(query)
	var options []referenceOption
	count := 0
	for _, entry := range a.entries {
		if entry.ID == excludedChat || entry.Encrypted || !strings.Contains(strings.ToLower(entry.Title), needle) {
			continue
		}
		options = append(options, referenceOption{entry: entry})
		if p.expanded == entry.ID {
			for i := range p.messages {
				options = append(options, referenceOption{entry: entry, message: &p.messages[i]})
			}
		}
		count++
		if count == 30 {
			break
		}
	}
	return options
}

func (a *app) expandReference(p *referencePickerState, entry workspace.Entry) {
	closing := p.expanded == entry.ID
	p.request++
	request := p.request
	p.messages, p.problem, p.expanded, p.loading = nil, "", "", false
	if closing {
		return
	}
	p.expanded, p.loading = entry.ID, true
	store := a.store
	go func() {
		source, err := store.Read(entry.Path)
		a.update(func() {
			if a.store != store || !p.open || p.request != request {
				return
			}
			p.loading = false
			if err != nil {
				p.problem = err.Error()
				return
			}
			if source.Document.Meta.ID != entry.ID || source.IsProtected() {
				p.problem = "Referenced conversation is unavailable."
				return
			}
			for _, message := range source.Document.Messages {
				if (message.State == "" || message.State == "active") && message.Role != "tool" && !slices.Contains(source.Document.Context.Excluded, message.ID) {
					p.messages = append(p.messages, message)
				}
			}
		})
	}()
}

func (o referenceOption) target() (id, name string) {
	name = o.entry.Title
	if m := o.message; m != nil {
		id = m.ID
		name += " · " + m.Role + ": " + referencePreview(m.Content, 50)
	}
	return id, name
}

func (a *app) addReference(p *referencePickerState, option referenceOption) {
	id, name := option.target()
	a.pendingAttachments = append(a.pendingAttachments, workspace.PrepareReference(option.entry.ID, id, name))
	p.open = false
	p.reset("")
}

func referencePreview(text string, limit int) string {
	line := []rune(strings.Join(strings.Fields(text), " "))
	return string(line[:min(len(line), limit)])
}

func (a *app) handleReferenceKey(key ui.TextKey) bool {
	p := a.composerReferences
	if p == nil || p.key != a.key() || a.file == nil {
		return false
	}
	return a.referenceKey(key, p, a.file.Document.Meta.ID, func(option referenceOption) {
		a.addReference(p, option)
	})
}

func (a *app) referenceKey(key ui.TextKey, p *referencePickerState, excludedChat string, choose func(referenceOption)) bool {
	if key.Mods != 0 {
		return false
	}
	switch key.Key {
	case ui.KeyEnter, ui.KeyDown, ui.KeyUp, ui.KeyRight, ui.KeyLeft:
	default:
		return false
	}
	text := key.Text()
	start, query := referenceQuery(text)
	if start < 0 || text == p.dismissed {
		return false
	}
	if query != p.query {
		p.reset(query)
	}
	p.open = true
	options := a.referenceOptions(p, query, excludedChat)
	if len(options) == 0 {
		return false
	}
	p.active = min(p.active, len(options)-1)
	option := options[p.active]
	switch key.Key {
	case ui.KeyEnter:
		choose(option)
		key.SetText(text[:start])
	case ui.KeyDown, ui.KeyUp:
		step := 1
		if key.Key == ui.KeyUp {
			step = -1
		}
		p.active = (p.active + step + len(options)) % len(options)
		p.list.ScrollIntoView(p.active)
	case ui.KeyRight, ui.KeyLeft:
		if (key.Key == ui.KeyRight) != (p.expanded == option.entry.ID) {
			p.active = slices.IndexFunc(options, func(row referenceOption) bool { return row.entry.ID == option.entry.ID })
			a.expandReference(p, option.entry)
		}
	}
	return true
}

func (a *app) referencePicker(c *ui.Context, input ui.Element, disabled bool) {
	p := a.composerReferences
	if p == nil || p.key != a.key() {
		p = &referencePickerState{key: a.key()}
		a.composerReferences = p
	}
	start, query := referenceQuery(a.draft)
	if query != p.query || start < 0 && p.open {
		p.reset(query)
	}
	p.open = !disabled && start >= 0 && p.dismissed != a.draft
	button := a.composerIcon(c, a.t("Add reference"), iconAt, 14, p.open, disabled).
		Tooltip(a.t("Reference a conversation or message (@)")).Expanded(p.open)
	if button.Clicked() {
		if start < 0 {
			if r, _ := utf8.DecodeLastRuneInString(a.draft); a.draft != "" && !unicode.IsSpace(r) {
				a.draft += " "
			}
			start, a.draft = len(a.draft), a.draft+"@"
		}
		p.dismissed, p.open = "", true
		input.Focus()
		end := utf8.RuneCountInString(a.draft)
		input.SetTextSelection(end, end)
		c.Invalidate()
	}
	if !p.open {
		return
	}
	panel := ui.PopoverBase(c, button, &p.open, func(panel ui.Element) {
		w, h := c.Size()
		popupSurface(c, panel)
		panel.AttachTo(button, ui.AnchorTopLeft, ui.AnchorBottomLeft).Margin(0).Top(-7).
			Width(min(390, w-32)).Label(a.t("Conversation references"))
		a.referenceList(c, panel, p, a.referenceOptions(p, query, a.file.Document.Meta.ID), min(280, h/2), func(option referenceOption) {
			a.draft = a.draft[:start]
			a.addReference(p, option)
			input.Focus()
			c.Invalidate()
		})
	})
	if panel.Dismissed() {
		p.dismissed = a.draft
		p.reset(query)
	}
}

func (a *app) referenceList(c *ui.Context, panel ui.Element, p *referencePickerState, options []referenceOption, maxHeight float32, choose func(referenceOption)) {
	ui.Column(c).FillWidth().Children(func() {
		ui.Text(c, a.t("Reference a conversation or message")).FontSize(12).TextColor(a.chromeMuted(c)).Padding(7)
		if len(options) == 0 {
			ui.Text(c, a.t("No matching conversations")).FontSize(12).Padding(7)
			return
		}
		p.active = min(p.active, len(options)-1)
		contentHeight := float32(len(options) * referenceRowHeight)
		viewport := min(maxHeight, contentHeight)
		list := ui.List(c, &p.list, len(options)).FillWidth().Height(viewport)
		if contentHeight > viewport {
			compactPopupScrollbar(c, panel, list)
		}
		list.Rows(func(row ui.ListRow) {
			option := options[row.Index]
			a.referenceRow(row.Context, p, row.Index, option, func() { choose(option) })
		})
		if p.expanded != "" && len(p.messages) == 0 {
			label := "No messages in this conversation"
			if p.loading {
				label = "Loading…"
			} else if p.problem != "" {
				label = p.problem
			}
			ui.Text(c, a.t(label)).FontSize(12).FillWidth().Padding(7)
		}
	})
}

func (a *app) referenceRow(c *ui.Context, p *referencePickerState, i int, option referenceOption, choose func()) {
	title, id, indent := option.entry.Title, option.entry.ID, float32(7)
	if m := option.message; m != nil {
		preview := referencePreview(m.Content, 110)
		if preview == "" {
			preview = a.t("Empty message")
		}
		title, id, indent = m.Role+": "+preview, id+"/"+m.ID, 19
	}
	ui.Row(c).Key(id).Height(referenceRowHeight).FillWidth().AlignItems(ui.Center).Children(func() {
		button := ui.ButtonBase(c).Label(title).Tooltip(title).Grow(1).MinWidth(0).FillHeight().
			Padding(0, 7, 0, indent).Radius(6).AlignItems(ui.Center).Justify(ui.Start)
		if button.Hovered() || p.active == i {
			button.Background(c.Theme().SurfaceHover)
		}
		button.Children(func() { ui.Text(c, title).FontSize(12).MinWidth(0).SingleLine().Ellipsis("…") })
		if button.Clicked() {
			choose()
			return
		}
		if option.message == nil {
			label := strings.ReplaceAll(a.t("Show messages in {value0}"), "{value0}", option.entry.Title)
			expanded := p.expanded == option.entry.ID
			icon := iconChevronRight
			if expanded {
				icon = iconChevronDown
			}
			if iconButton(c, label, icon).Size(26, referenceRowHeight).Expanded(expanded).Clicked() {
				p.active = i
				a.expandReference(p, option.entry)
			}
		}
	})
}
