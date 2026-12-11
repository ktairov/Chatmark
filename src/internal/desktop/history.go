package desktop

import (
	"slices"
	"strings"

	"chatmark/internal/chatmarkdown"
	"chatmark/internal/conversation"
	"chatmark/internal/mathrender"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func (a *app) prepareHistory() []conversation.Message {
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
	key := a.store.Root + "\x00" + a.file.Document.Meta.ID
	if key != a.historyKey {
		a.releaseHistory()
		a.historyKey = key
		a.historyList = &ui.ListState{FollowEnd: true, Key: a.historyRowKey}
		if anchor := a.historyAnchors[key]; anchor != "" {
			if i := slices.IndexFunc(messages, func(m conversation.Message) bool { return m.ID == anchor }); i >= 0 {
				a.historyList.ScrollTo(i, ui.Start)
			}
		}
	}
	return messages
}

func (a *app) historyView(c *ui.Context, messages []conversation.Message) {
	a.configureMarkdown(c)
	list := a.historyList
	// The list states outlive the rendered history. Keep IDs for their keys
	// without retaining message content in the key callback.
	a.historyRowIDs = a.historyRowIDs[:0]
	for _, message := range messages {
		a.historyRowIDs = append(a.historyRowIDs, message.ID)
	}
	if a.revealMessage != "" {
		if index := slices.IndexFunc(messages, func(m conversation.Message) bool { return m.ID == a.revealMessage }); index >= 0 {
			list.ScrollTo(index, ui.Start)
			a.revealMessage = ""
		}
	}
	c.Key(a.historyKey)
	ui.List(c, list, len(messages)).
		Grow(1).FillWidth().MinHeight(0).Padding(0, scrollbarGutter(c)).Gap(8).
		Rows(func(row ui.ListRow) {
			var found *findRow
			if row.Index < len(a.find.rows) && len(a.find.rows[row.Index].hits) > 0 {
				found = &a.find.rows[row.Index]
			}
			a.historyMessage(row.Context, messages[row.Index], row.Index == len(messages)-1, found)
		})
}

// Save only the scroll anchor. MyGo's list state retains its last row builder.
func (a *app) releaseHistory() {
	if a.historyList == nil {
		return
	}
	a.find = chatFind{}
	first, last := a.historyList.Visible()
	delete(a.historyAnchors, a.historyKey)
	if !a.historyList.AtEnd() && last >= first && first >= 0 && first < len(a.historyRowIDs) {
		if a.historyAnchors == nil {
			a.historyAnchors = make(map[string]string)
		}
		a.historyAnchors[a.historyKey] = a.historyRowIDs[first]
	}
	a.historyKey, a.historyList, a.historyRowIDs = "", nil, nil
}

func (a *app) historyRowKey(index int) any {
	if index < 0 || index >= len(a.historyRowIDs) {
		// A lock can clear the IDs before the current frame is replaced.
		return index
	}
	return a.historyRowIDs[index]
}

func hiddenMessage(m conversation.Message) bool {
	return m.State != "" && m.State != "active"
}

var immediateMarkdown = markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}

func (a *app) configureMarkdown(c *ui.Context) {
	options := &a.markdownOptions
	options.OnLink = a.followLink
	options.Reveal = &immediateMarkdown
	t := c.Theme()
	size := a.preferences.ContentFontSize
	if size == 0 {
		size = 16
	}
	readingSize := float32(min(26, max(13, size)))
	code := a.paletteColor("code", t.Surface)
	codeColors := editor.DefaultTheme(t)
	codeColors.Text = t.Text
	for _, group := range []struct {
		name  string
		kinds []editor.TokenKind
	}{
		{"keyword", []editor.TokenKind{editor.TokenKeyword, editor.TokenOperator}},
		{"string", []editor.TokenKind{editor.TokenString, editor.TokenRegexp}},
		{"number", []editor.TokenKind{editor.TokenNumber, editor.TokenConstant, editor.TokenEscape}},
		{"function", []editor.TokenKind{editor.TokenFunction, editor.TokenType, editor.TokenProperty, editor.TokenAttribute}},
		{"comment", []editor.TokenKind{editor.TokenComment}},
	} {
		color := readableColor(a.paletteColor("syntax-"+group.name, t.Text), code, t.Text)
		for _, kind := range group.kinds {
			codeColors.Tokens[kind].Color = color
		}
	}
	if old := options.Theme; old != nil && old.CodeColors != nil && *old.CodeColors == *codeColors {
		codeColors = old.CodeColors
	}
	options.Theme = &markdown.Theme{
		Font: displayFont(a.preferences.ReadingFont), FontSize: readingSize, LineHeight: 1.65,
		Text: a.paletteColor("textSecondary", t.Text), CodeBackground: code, CodeBlockBackground: code,
		CodeColors: codeColors, QuoteBar: t.Accent, TableHeader: t.Surface, TableStripe: t.Text.Alpha(.025),
	}
	for i := range options.Theme.Headings {
		options.Theme.Headings[i].Color = a.paletteColor("heading", t.Text)
	}
	if !a.mathInitialized {
		a.mathInitialized = true
		a.mathRenderer, _ = mathrender.New()
	}
	if a.mathRenderer != nil {
		a.mathRenderer.Configure(options, c.Theme().Text, readingSize*1.16)
	}
}

type previewText struct {
	original, rendered    string
	conversationLinkLabel string
	listMarkerDigits      int
	listDocument          *parser.Document
	preparation           chatmarkdown.Preview
}

func (a *app) messageMarkdown(c *ui.Context, card ui.Element, source string, streaming bool, options *markdown.Options, tableWidth float32) {
	cached := ui.Local(card, previewText{}, func() previewText { return previewText{} })
	label := a.t("Open conversation")
	if cached.original != source || cached.conversationLinkLabel != label {
		cached.original, cached.conversationLinkLabel = source, label
		cached.rendered = linkifyConversations(cached.preparation.Prepare(source), label)
		cached.updateListMarkers(options.Extensions, streaming)
	} else if !streaming && cached.listDocument != nil {
		cached.updateListMarkers(options.Extensions, false)
	}
	if !streaming {
		cached.preparation = chatmarkdown.Preview{}
	}
	a.renderPreparedMessage(c, card, cached.rendered, streaming, options, tableWidth, cached.listMarkerDigits)
}

func (a *app) renderPreparedMessage(c *ui.Context, card ui.Element, source string, streaming bool, options *markdown.Options, tableWidth float32, digits int) {
	if digits > 0 && options.Theme != nil {
		theme := *options.Theme
		fitListMarkers(c, &theme, digits)
		fitted := ui.Local(card, "list-markdown-options", func() markdown.Options { return markdown.Options{} })
		copyMarkdownRendering(fitted, options)
		fitted.Theme = &theme
		options = fitted
	}
	if tableWidth > 0 && strings.Contains(source, "|") {
		tableAwareMarkdown(c, source, streaming, options, tableWidth)
		return
	}
	renderMarkdown(c, source, streaming, options)
}

func renderMarkdown(c *ui.Context, source string, streaming bool, options *markdown.Options) {
	if streaming {
		markdown.Stream(c, source, options).FillWidth()
	} else {
		markdown.View(c, source, options).FillWidth()
	}
}
