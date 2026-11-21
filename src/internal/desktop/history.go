package desktop

import (
	"slices"

	"chatmark/internal/chatmarkdown"
	"chatmark/internal/conversation"
	"chatmark/internal/mathrender"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (a *app) historyView(c *ui.Context) {
	a.configureMarkdown(c)
	messages := a.displayedMessages()
	if !a.showHidden {
		if i := slices.IndexFunc(messages, hiddenMessage); i >= 0 {
			visible := append([]conversation.Message{}, messages[:i]...)
			for _, m := range messages[i+1:] {
				if !hiddenMessage(m) {
					visible = append(visible, m)
				}
			}
			messages = visible
		}
	}
	if a.histories == nil {
		a.histories = map[string]*ui.ListState{}
	}
	key := a.store.Root + "\x00" + a.file.Document.Meta.ID
	list := a.histories[key]
	if list == nil {
		list = &ui.ListState{FollowEnd: true}
		// Retain scroll anchors, without retaining bodies of previously opened chats.
		list.Key = func(i int) any { return a.historyRows[i].ID }
		a.histories[key] = list
	}
	a.historyRows = messages
	if a.revealMessage != "" {
		if index := slices.IndexFunc(messages, func(m conversation.Message) bool { return m.ID == a.revealMessage }); index >= 0 {
			list.ScrollTo(index, ui.Start)
			a.revealMessage = ""
		}
	}
	ui.List(c, list, len(messages)).
		Grow(1).FillWidth().MinHeight(0).Gap(18).
		Rows(func(row ui.ListRow) { a.message(row.Context, messages[row.Index]) })
	if _, last := list.Visible(); last >= 0 && !list.AtEnd() {
		if ui.Button(c, a.t("Jump to latest")).Clicked() {
			list.ScrollToEnd()
		}
	}
}

func hiddenMessage(m conversation.Message) bool {
	return m.State != "" && m.State != "active"
}

var immediateMarkdown = markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}

func (a *app) configureMarkdown(c *ui.Context) {
	options := &a.markdownOptions
	options.OnLink = a.followLink
	options.Reveal = &immediateMarkdown
	options.Theme = &markdown.Theme{TableStripe: c.Theme().Text.Alpha(0.035)}
	if !a.mathInitialized {
		a.mathInitialized = true
		a.mathRenderer, _ = mathrender.New()
	}
	if a.mathRenderer != nil {
		a.mathRenderer.Configure(options, c.Theme().Text, max(14, c.Theme().FontSize)*1.16)
	}
}

type previewText struct{ original, rendered string }

func (a *app) messageMarkdown(c *ui.Context, card ui.Element, message conversation.Message) {
	cached := ui.Local(card, previewText{}, func() previewText { return previewText{} })
	if cached.original != message.Content {
		cached.original = message.Content
		cached.rendered = linkifyConversations(chatmarkdown.Prepare(message.Content))
	}
	if a.live != nil && a.live.ID == message.ID {
		markdown.Stream(c, cached.rendered, &a.markdownOptions).FillWidth()
	} else {
		markdown.View(c, cached.rendered, &a.markdownOptions).FillWidth()
	}
}
