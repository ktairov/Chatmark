package desktop

import (
	"fmt"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"unicode/utf8"

	"chatmark/internal/chatmarkdown"
	"chatmark/internal/conversation"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type chatFind struct {
	focus          bool
	open           bool
	query, indexed string
	current, total int
	rows           []findRow
	activeID       string
	activeHit      int
	reveal         bool
}

type findRow struct {
	id, content, source string
	hits                []findHit
	marked              string
	markedIndex         int
	digits              int
}

type findHit struct {
	block     int
	codeRange [2]int
	marks     [][2]int
}

func (a *app) openChatFind() {
	if a.file != nil && a.tasksPage == nil && (!a.file.IsProtected() || a.file.IsUnlocked()) && !a.modalOpen() {
		a.find.focus = true
		a.find.open = true
	}
}

// Search visible inline text as Plainmark does, so a phrase may cross emphasis
// or a link label without matching the link destination or Markdown delimiters.
func findMarkdown(source string, pattern *regexp.Regexp) []findHit {
	doc := parser.Parse(source)
	var hits []findHit
	type run struct {
		start, end, rawStart, rawEnd int
		exact                        bool
	}
	for i := 1; i < doc.Len(); i++ {
		b := doc.Block(i)
		var plain strings.Builder
		var runs []run
		switch b.Kind {
		case parser.CodeBlock, parser.MathBlock:
			plain.WriteString(doc.Lines(i))
		default:
			autoEnd := 0
			for j, n := range doc.Inlines(i) {
				if n.Kind == parser.Link && n.Auto {
					autoEnd = n.Next
				}
				start := plain.Len()
				switch n.Kind {
				case parser.Text, parser.Code, parser.Math:
					plain.WriteString(n.Text)
				case parser.SoftBreak, parser.LineBreak:
					plain.WriteByte(' ')
				default:
					continue
				}
				if j >= autoEnd && (n.Kind == parser.Text || n.Kind == parser.Code) && n.Start >= 0 && n.End <= len(source) && n.End > n.Start {
					runs = append(runs, run{start, plain.Len(), n.Start, n.End, n.Kind == parser.Text && source[n.Start:n.End] == n.Text})
				}
			}
		}
		block := i
		if b.Kind == parser.TableCell {
			block = doc.Block(b.Parent).Parent
		}
		first := 0
		for _, match := range pattern.FindAllStringIndex(plain.String(), -1) {
			hit := findHit{block: block}
			if b.Kind == parser.CodeBlock {
				hit.codeRange = [2]int{match[0], match[1]}
			}
			for first < len(runs) && runs[first].end <= match[0] {
				first++
			}
			for k := first; k < len(runs) && runs[k].start < match[1]; k++ {
				r := runs[k]
				from, to := r.rawStart, r.rawEnd
				if r.exact {
					from += max(0, match[0]-r.start)
					to -= max(0, r.end-match[1])
				}
				hit.marks = append(hit.marks, [2]int{from, to})
			}
			hits = append(hits, hit)
		}
	}
	return hits
}

func (r *findRow) highlight(current int) string {
	if r.marked != "" && r.markedIndex == current {
		return r.marked
	}
	var out strings.Builder
	at := 0
	for i, hit := range r.hits {
		for _, span := range hit.marks {
			if span[0] < at {
				continue
			}
			out.WriteString(r.source[at:span[0]])
			out.WriteString("<mark>")
			if i == current {
				out.WriteString("<u>")
			}
			out.WriteString(r.source[span[0]:span[1]])
			if i == current {
				out.WriteString("</u>")
			}
			out.WriteString("</mark>")
			at = span[1]
		}
	}
	out.WriteString(r.source[at:])
	r.marked, r.markedIndex = out.String(), current
	return r.marked
}

func (a *app) chatFindBar(c *ui.Context, messages []conversation.Message, contextDocked bool) {
	f := &a.find
	if !f.open {
		*f = chatFind{}
		return
	}
	queryChanged := f.indexed != f.query
	if queryChanged {
		f.rows, f.current, f.indexed = nil, 0, f.query
	}
	f.total = 0
	if len(f.rows) > len(messages) {
		clear(f.rows[len(messages):])
		f.rows = f.rows[:len(messages)]
	}
	var pattern *regexp.Regexp
	for i, m := range messages {
		if f.query == "" {
			break
		}
		if i >= len(f.rows) {
			f.rows = append(f.rows, findRow{})
		}
		row := &f.rows[i]
		if row.id != m.ID || row.content != m.Content {
			if pattern == nil {
				pattern, _ = regexp.Compile("(?i)" + regexp.QuoteMeta(f.query))
				if pattern == nil {
					break
				}
			}
			source := linkifyConversations(chatmarkdown.Prepare(m.Content), a.t("Open conversation"))
			var digits int
			if mayHaveOrderedList(source) {
				digits = orderedListDigits(parser.Parse(source))
			}
			*row = findRow{digits: digits, id: m.ID, content: m.Content, source: source, hits: findMarkdown(source, pattern)}
		}
		f.total += len(row.hits)
	}
	f.current = max(0, min(f.current, f.total-1))
	moved := a.findControls(c, contextDocked)
	if !f.open {
		*f = chatFind{}
		return
	}
	local := f.current
	for i := range f.rows {
		row := &f.rows[i]
		if local >= len(row.hits) {
			local -= len(row.hits)
			continue
		}
		if queryChanged || f.activeID != row.id || f.activeHit != local || moved {
			f.activeID, f.activeHit, f.reveal = row.id, local, true
			a.historyList.ScrollTo(i, ui.Start)
		}
		return
	}
	f.activeID = ""
}

const chatFindBarHeight = 42

func (a *app) findControls(c *ui.Context, contextDocked bool) bool {
	f, t := &a.find, c.Theme()
	step := 0
	gutter := float32(chatColumnPadding)
	right := gutter
	if a.contextOpen && contextDocked {
		right += contextPanelWidth
	}
	window, _ := c.Size()
	// Keep the buttons at their previous right inset when the pane is narrow.
	available := a.conversationPaneWidth(window) - gutter - right - 2
	endInset := max(0, scrollbarGutter(c)-max(0, (available-a.readingWidth())/2))
	ui.Row(c).Key("chat-find").Role(ui.RoleToolbar).Label(a.t("Find in Chat")).
		FillWidth().Height(chatFindBarHeight).Shrink(0).Padding(5, right, 5, gutter).
		Justify(ui.Center).AlignItems(ui.Center).Background(t.Surface).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).MaxWidth(a.readingWidth()).Padding(0, endInset, 0, composerLeadingInset).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Height(30).Padding(0, 8).Gap(6).AlignItems(ui.Center).
				Border(1, t.Border).Radius(6).Background(t.Background).Children(func() {
				ui.Icon(c, iconSearch).Size(15, 15).Shrink(0).TextColor(t.TextMuted)
				field := ui.TextInputBase(c, &f.query).Label(a.t("Find in Chat")).Placeholder(a.t("Find in Chat")).
					Grow(1).MinWidth(0).FontSize(14)
				if f.focus {
					field.Focus().SetTextSelection(0, utf8.RuneCountInString(f.query))
					f.focus = false
				}
				if field.Submitted() {
					step = 1
					if c.Modifiers()&ui.Shift != 0 {
						step = -1
					}
				}
			})
			if f.query != "" {
				status := a.t("No matches")
				if f.total > 0 {
					status = fmt.Sprintf(a.t("%d of %d"), f.current+1, f.total)
				}
				ui.Text(c, status).Role(ui.RoleStatus).FontSize(14).FontFeatures("tnum").TextColor(a.chromeMuted(c)).
					SingleLine().Ellipsis("…").MinWidth(0)
			}
			for _, direction := range []struct {
				label string
				icon  *ui.SVG
				delta int
			}{{"Previous match", iconChevronUp, -1}, {"Next match", iconChevronDown, 1}} {
				label := a.t(direction.label)
				button := ui.ButtonBase(c).Label(label).Tooltip(label).Size(32, 32).Shrink(0).
					Radius(8).Center().KeepFocus().Disabled(f.total == 0)
				if f.total > 0 && button.Hovered() {
					button.Background(t.SurfaceHover)
				}
				button.Children(func() {
					ink := t.Text
					if f.total == 0 {
						ink = t.TextMuted
					}
					ui.Icon(c, direction.icon).Size(17, 17).Shrink(0).TextColor(ink)
				})
				if button.Clicked() {
					step = direction.delta
				}
			}
			if quietButton(c, a.t("Done")).Shrink(0).Clicked() {
				f.open = false
			}
		})
	})
	if !a.modalOpen() {
		mods, key := ui.Modifiers(0), ui.KeyF3
		if runtime.GOOS == "darwin" {
			mods, key = ui.Cmd, ui.KeyG
		}
		if c.Shortcut(mods, key) {
			step = 1
		}
		if c.Shortcut(mods|ui.Shift, key) {
			step = -1
		}
	}
	if step == 0 || f.total == 0 {
		return false
	}
	f.current = (f.current + f.total + step) % f.total
	return true
}

func (a *app) findMessageMarkdown(c *ui.Context, card ui.Element, row *findRow, streaming bool) {
	f := &a.find
	current := -1
	if row.id == f.activeID {
		current = f.activeHit
	}
	options := ui.Local(card, "find-markdown", func() markdown.Options { return markdown.Options{} })
	copyMarkdownRendering(options, &a.markdownOptions)
	options.Block = func(c *ui.Context, doc *parser.Document, i int) bool {
		if current >= 0 && current < len(row.hits) && row.hits[current].block == i && row.hits[current].codeRange[1] == 0 {
			marker := ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Border(1, c.Theme().Accent).PassThrough()
			if f.reveal {
				marker.ScrollIntoView()
				f.reveal = false
			}
		}
		return false
	}
	options.CodeBlock = func(c *ui.Context, b *markdown.CodeBlockView) {
		row.renderFindCode(c, b, current, &f.reveal, options.Theme)
	}
	source := row.highlight(current)
	a.renderPreparedMessage(c, card, source, streaming, options, a.chatMessageWidth(c), row.digits)
}

// Keep code literal. Markup inserted inside a fence would be shown as code.
func (r *findRow) renderFindCode(c *ui.Context, b *markdown.CodeBlockView, current int, reveal *bool, theme *markdown.Theme) {
	first := sort.Search(len(r.hits), func(i int) bool { return r.hits[i].block >= b.Index })
	if first == len(r.hits) || r.hits[first].block != b.Index || r.hits[first].codeRange[1] == 0 {
		markdown.DefaultCodeBlock(c, b)
		return
	}
	ui.Column(c).FillWidth().Clip().Background(theme.CodeBlockBackground).Border(1, c.Theme().Border).Radius(6).Children(func() {
		ui.Row(c).Padding(4, 8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, b.Language).FontSize(12).TextColor(c.Theme().TextMuted)
			ui.Spacer(c)
			b.CopyButton(c)
		})
		ui.ScrollHorizontal(c).FillWidth().Children(func() {
			ui.Column(c).Shrink(0).Padding(6, 12).Font("monospace").FontSize(theme.FontSize * .875).Children(func() {
				offset, idx := 0, first
				for line := range strings.SplitSeq(strings.TrimSuffix(b.Code(), "\n"), "\n") {
					end := offset + len(line)
					at := offset
					active := false
					var spans []ui.Span
					for idx < len(r.hits) && r.hits[idx].block == b.Index {
						pos := r.hits[idx].codeRange
						if pos[0] >= end {
							break
						}
						if pos[0] < at || pos[1] > end {
							idx++
							continue
						}
						spans = append(spans, ui.Span{Text: line[at-offset : pos[0]-offset]}, ui.Span{Text: line[pos[0]-offset : pos[1]-offset], Background: c.Theme().Accent.Alpha(.32), Underline: idx == current})
						active = active || idx == current
						at = pos[1]
						idx++
					}
					spans = append(spans, ui.Span{Text: line[at-offset:]})
					el := ui.RichText(c, spans...).NoWrap()
					if active && *reveal {
						el.ScrollIntoView()
						*reveal = false
					}
					offset = end + 1
				}
			})
		})
	})
}
