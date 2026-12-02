package desktop

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func (p *previewText) updateListMarkers(extensions parser.Extensions, streaming bool) {
	p.listMarkerDigits = 0
	if !mayHaveOrderedList(p.rendered) {
		p.listDocument = nil
		return
	}
	if extensions == 0 {
		extensions = parser.Default
	}
	doc := p.listDocument
	if doc == nil || doc.Extensions() != extensions {
		doc = parser.New(extensions)
	}
	doc.SetStreaming(streaming)
	doc.Set(p.rendered)
	p.listMarkerDigits = orderedListDigits(doc)
	if streaming {
		p.listDocument = doc
	} else {
		p.listDocument = nil
	}
}

// A CommonMark ordered marker has an ASCII digit before its delimiter.
func mayHaveOrderedList(source string) bool {
	for i := 1; i < len(source); i++ {
		if (source[i] == '.' || source[i] == ')') && source[i-1] >= '0' && source[i-1] <= '9' {
			return true
		}
	}
	return false
}

func orderedListDigits(doc *parser.Document) int {
	digits := 0
	for i := 1; i < doc.Len(); i++ {
		list := doc.Block(i)
		if list.Kind != parser.List || !list.Ordered {
			continue
		}
		count := 0
		for range doc.Children(i) {
			count++
		}
		digits = max(digits, len(strconv.Itoa(list.Number+max(0, count-1))))
	}
	return digits
}

func fitListMarkers(c *ui.Context, theme *markdown.Theme, digits int) {
	if theme.FontSize <= 0 {
		return
	}
	// As in Plainmark, measure the tabular digits MyGo paints and account
	// for the gap removed from the marker column and layout rounding.
	const defaultIndent = 1.6
	for _, delimiter := range []string{".", ")"} {
		width, _ := c.MeasureText(0, ui.Span{Text: strings.Repeat("9", digits) + delimiter,
			Font: theme.Font, Size: theme.FontSize, Features: "tnum"})
		indent := (width+1)/theme.FontSize + 0.4
		if indent > defaultIndent && indent > theme.ListIndent {
			theme.ListIndent = indent
		}
	}
}
