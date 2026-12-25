// Package chatmarkdown adapts existing Chatmark Markdown to the native view.
package chatmarkdown

import (
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui/markdown/parser"
)

// LeadingHeading returns the visible title of an opening ATX heading.
func LeadingHeading(source string) string {
	line, _, _ := strings.Cut(strings.TrimLeft(source, "\r\n"), "\n")
	if !strings.HasPrefix(strings.TrimLeft(line, " "), "#") {
		return ""
	}
	doc := parser.Parse(line)
	if doc.Len() < 2 || doc.Block(1).Kind != parser.Heading {
		return ""
	}
	return parser.PlainText(doc.Inlines(1))
}

// ConversationTitle uses the opening heading or the message's first 64 characters.
func ConversationTitle(source, fallback string) string {
	if heading := LeadingHeading(source); strings.TrimSpace(heading) != "" {
		source = heading
	}
	title := strings.Join(strings.Fields(source), " ")
	if title == "" {
		title = strings.TrimSpace(fallback)
	}
	characters := []rune(title)
	return string(characters[:min(64, len(characters))])
}

// Preview reuses the Markdown parses across successive versions of a preview.
type Preview struct {
	math, inlines *parser.Document
}

// Prepare only changes the preview. Edits, exports and the message copy button
// still use the original bytes.
func Prepare(source string) string {
	var preview Preview
	return preview.Prepare(source)
}

func (p *Preview) Prepare(source string) string {
	source = repairRustFences(source)
	if strings.Contains(source, "$") {
		if p.math == nil {
			p.math = parser.New(parser.Default &^ parser.ExtMath)
		}
		doc := p.math
		doc.Set(source)
		last := 0
		var out strings.Builder
		for i := 1; i < doc.Len(); i++ {
			block := doc.Block(i)
			if (block.Kind == parser.CodeBlock || block.Kind == parser.HTMLBlock) && block.Start >= last && block.End <= len(source) {
				out.WriteString(normalizeMath(source[last:block.Start]))
				out.WriteString(source[block.Start:block.End])
				last = block.End
			}
		}
		out.WriteString(normalizeMath(source[last:]))
		source = out.String()
	} else {
		p.math = nil
	}
	if !strings.Contains(source, "<") && !mayContainDashRun(source) {
		p.inlines = nil
		return source
	}
	if p.inlines == nil {
		p.inlines = parser.New(parser.Default)
	}
	p.inlines.Set(source)
	return prepareInlines(p.inlines)
}

var tableListTag = regexp.MustCompile(`(?i)^<(/?)(ul|li)\s*>$`)

// Display inline <br> mentions as text in prose. In tables, interpret <br>
// as a line break and convert HTML list items to bullets.
func prepareInlines(doc *parser.Document) string {
	source := doc.Source()
	var out strings.Builder
	last := 0
	for i := 1; i < doc.Len(); i++ {
		inTable := doc.Block(i).Kind == parser.TableCell
		bullet := false
		linkEnd := 0
		for index, inline := range doc.Inlines(i) {
			if inline.Kind == parser.Link || inline.Kind == parser.Image {
				linkEnd = max(linkEnd, inline.Next)
			}
			if inline.Start < last || inline.End > len(source) || inline.End <= inline.Start {
				continue
			}
			var replace string
			switch {
			case inline.Kind == parser.Text && index >= linkEnd:
				original := source[inline.Start:inline.End]
				replace = typographicDashes(original)
				if replace == original {
					continue
				}
			case inline.Kind == parser.HTML && inTable:
				tag := tableListTag.FindStringSubmatch(inline.Text)
				if tag == nil {
					continue
				}
				if tag[1] == "" && strings.EqualFold(tag[2], "li") {
					replace = "• "
					if bullet {
						replace = "<br>" + replace
					}
					bullet = true
				}
			case inline.Kind == parser.HTML:
				if breakPattern.FindString(inline.Text) != inline.Text || inline.Text == "" {
					continue
				}
				replace = "&lt;" + inline.Text[1:len(inline.Text)-1] + "&gt;"
			default:
				continue
			}
			out.WriteString(source[last:inline.Start])
			out.WriteString(replace)
			last = inline.End
		}
	}
	if last == 0 {
		return source
	}
	out.WriteString(source[last:])
	return out.String()
}
