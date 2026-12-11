package desktop

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func tableAwareMarkdown(c *ui.Context, source string, streaming bool, options *markdown.Options, width float32) {
	viewport := ui.Column(c).FillWidth().MinWidth(0)
	actual := viewport.LayoutBounds().W
	if actual > 0 {
		width = min(width, actual)
	}
	// Bounds are from the preceding layout. Refit after resize or when a
	// parent such as a split gives the markdown less space than estimated.
	services := c.Services()
	viewport.Draw(func(_ *ui.Painter, bounds ui.Rect) {
		if bounds.W > 0 && (bounds.W < actual-.5 || bounds.W > actual+.5) {
			services.Invalidate()
		}
	})
	view := ui.Local(viewport, "table-markdown", func() markdown.Options { return markdown.Options{} })
	copyMarkdownRendering(view, options)
	view.Block = func(c *ui.Context, doc *parser.Document, index int) bool {
		if options.Block != nil && options.Block(c, doc, index) {
			return true
		}
		block := doc.Block(index)
		if block.Kind != parser.Table || block.Parent != 0 {
			return false
		}
		return renderFittedTable(c, doc, index, width, options)
	}
	viewport.Children(func() { renderMarkdown(c, source, streaming, view) })
}

// Options owns a cache. Only forward the settings used by conversation Markdown.
func copyMarkdownRendering(dst, src *markdown.Options) {
	dst.Block, dst.CodeBlock = src.Block, src.CodeBlock
	dst.Theme, dst.Extensions = src.Theme, src.Extensions
	dst.OnLink, dst.Math, dst.InlineMath, dst.Reveal = src.OnLink, src.Math, src.InlineMath, src.Reveal
}

func renderFittedTable(c *ui.Context, doc *parser.Document, index int, width float32, options *markdown.Options) bool {
	block := doc.Block(index)
	fontSize := options.Theme.FontSize
	pad := options.Theme.TableCellPadding[0]
	if pad == 0 {
		pad = .6
	}
	// Leave room for the table's outer border and rounding on each column.
	budget := width - 3 - float32(len(block.Align))*(2*pad*fontSize+2)
	minColumn := fontSize * 3
	if budget <= 0 || len(block.Align) == 0 {
		return false
	}
	natural := make([]float32, len(block.Align))
	for row := range doc.Children(index) {
		column := 0
		for cell := range doc.Children(row) {
			measured, ok := measureTableCell(c, doc, cell, doc.Block(row).Header, options.Theme)
			if !ok {
				// The built-in view resolves document-wide references and footnotes.
				return false
			}
			natural[column] = max(natural[column], measured)
			column++
		}
	}
	minimum := float32(0)
	for _, col := range natural {
		minimum += min(minColumn, col)
	}
	if budget < minimum {
		return false
	}
	limit := tableColumnLimit(natural, budget)
	theme := *options.Theme
	theme.TableMaxColumn = limit / fontSize
	// MyGo keeps open tables' previous column widths while rows arrive.
	// A lower cap must start a fresh layout for this specific table.
	key := struct {
		start           int
		limit, fontSize float32
	}{block.Start, limit, fontSize}
	host := ui.Column(c).Key(key).FillWidth().MinWidth(0)
	table := ui.Local(host, "standalone-table", func() markdown.Options { return markdown.Options{} })
	copyMarkdownRendering(table, options)
	table.Theme = &theme
	table.Block = nil // The outer document owns the search target.
	host.Children(func() {
		// The outer parser already withholds incomplete rows. Let the native
		// table shrink columns as later rows change how much space they need.
		markdown.View(c, doc.Source()[block.Start:block.End], table).FillWidth()
	})
	return true
}

// tableColumnLimit leaves narrow columns at their measured width. The
// remaining columns share the space available for wrapping their text.
func tableColumnLimit(natural []float32, budget float32) float32 {
	slices.Sort(natural)
	for i, width := range natural {
		share := budget / float32(len(natural)-i)
		if width >= share {
			return share
		}
		budget -= width
	}
	return natural[len(natural)-1]
}

func measureTableCell(c *ui.Context, doc *parser.Document, cell int, header bool, theme *markdown.Theme) (float32, bool) {
	base := ui.Span{Font: theme.Font, Size: theme.FontSize}
	strong := theme.StrongWeight
	if strong == 0 {
		strong = 600
	}
	if header {
		base.Weight = strong
	}
	inlines := doc.Inlines(cell)
	var spans []ui.Span
	type styledRun struct {
		end   int
		style ui.Span
	}
	var runs []styledRun
	for i, inline := range inlines {
		for len(runs) != 0 && runs[len(runs)-1].end <= i {
			runs = runs[:len(runs)-1]
		}
		style := base
		if len(runs) != 0 {
			style = runs[len(runs)-1].style
		}
		add := style
		switch inline.Kind {
		case parser.FootnoteRef, parser.Image, parser.Math:
			return 0, false
		case parser.Link:
			// Reference links can depend on definitions outside the table.
			if !inline.Auto && !strings.Contains(doc.Source()[inline.Start:inline.End], "](") {
				return 0, false
			}
		case parser.Strong:
			style.Weight = strong
			runs = append(runs, styledRun{inline.Next, style})
		case parser.Emphasis:
			style.Italic = true
			runs = append(runs, styledRun{inline.Next, style})
		case parser.Text:
			add.Text = inline.Text
		case parser.Code:
			add.Text, add.Font = inline.Text, theme.CodeFont
			if add.Font == "" {
				add.Font = "monospace"
			}
			size := theme.CodeSize
			if size == 0 {
				size = .875
			}
			add.Size *= size
		case parser.SoftBreak:
			add.Text = " "
		case parser.LineBreak:
			add.Text = "\n"
		case parser.HTML:
			switch strings.ToLower(inline.Text) {
			case "<br>", "<br/>", "<br />":
				add.Text = "\n"
			}
		}
		if add.Text != "" {
			spans = append(spans, add)
		}
	}
	width, _ := c.MeasureText(0, spans...)
	return width, true
}
