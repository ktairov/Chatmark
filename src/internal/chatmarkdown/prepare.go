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
	if !strings.Contains(source, "|") || !strings.Contains(source, "<") {
		return source
	}
	return tableLists(source)
}

// MyGo already lays out tables, formatting and <br>. Translate the legacy
// list shorthand in table cells into bullet lines without interpreting HTML.
var tableListTag = regexp.MustCompile(`(?i)^<(/?)(ul|li)\s*>$`)

func tableLists(source string) string {
	doc := parser.Parse(source)
	var out strings.Builder
	last := 0
	for i := 1; i < doc.Len(); i++ {
		if doc.Block(i).Kind != parser.TableCell {
			continue
		}
		bullet := false
		for _, inline := range doc.Inlines(i) {
			if inline.Kind != parser.HTML {
				continue
			}
			tag := tableListTag.FindStringSubmatch(inline.Text)
			if tag == nil {
				continue
			}
			replace := ""
			if tag[1] == "" && strings.EqualFold(tag[2], "li") {
				replace = "• "
				if bullet {
					replace = "<br>" + replace
				}
				bullet = true
			}
			if inline.Start < last || inline.End > len(source) {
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
