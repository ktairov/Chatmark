// Package chatmarkdown adapts existing Chatmark Markdown to the native view.
package chatmarkdown

import (
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui/markdown/parser"
)

// Prepare only changes the preview. Edits, exports and the message copy button
// still use the original bytes.
func Prepare(source string) string {
	source = repairRustFences(source)
	if strings.Contains(source, "$") {
		doc := parser.New(parser.Default &^ parser.ExtMath)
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
	}
	if !strings.Contains(source, "<") && !strings.Contains(source, "--") {
		return source
	}
	return prepareInlines(source)
}

var tableListTag = regexp.MustCompile(`(?i)^<(/?)(ul|li)\s*>$`)

// Like the Tauri view, display inline <br> mentions in prose and use <br>
// for line breaks inside tables. Translate legacy lists in table cells, too.
func prepareInlines(source string) string {
	doc := parser.Parse(source)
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
