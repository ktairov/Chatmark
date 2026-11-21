package chatmarkdown

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/markdown/parser"
)

func TestPrepareRecognizesMathWithoutRewritingCurrencyOrCode(t *testing.T) {
	source := "Price $5 or $10. Calculate $5 + 2 = 7$ and $5x$. Samples: `$9x$`.\n\n" +
		"\\[\n\\frac{1}{2} \\sqrt{x}\n\\]\n\n" +
		"    $3x$\n\n- Example:\n\n  ```txt\n  $8x$\n  ```\n"
	doc := parser.Parse(Prepare(source))
	var formulas, code []string
	display := 0
	for i := 1; i < doc.Len(); i++ {
		switch doc.Block(i).Kind {
		case parser.CodeBlock:
			code = append(code, doc.Lines(i))
		case parser.MathBlock:
			display++
		}
		for _, inline := range doc.Inlines(i) {
			if inline.Kind == parser.Math {
				formulas = append(formulas, inline.Text)
			}
		}
	}
	if strings.Join(formulas, "|") != "5 + 2 = 7|5x" || display != 1 || strings.Join(code, "|") != "$3x$\n|$8x$\n" {
		t.Fatalf("Unexpected math %v, display blocks %d, code %q", formulas, display, code)
	}
	if rendered := Prepare("Unfinished $\\frac{1}{"); rendered != "Unfinished $\\frac{1}{" {
		t.Fatalf("Unfinished formula was rewritten: %q", rendered)
	}
}

func TestPreparePreservesRustExampleAndTableFormatting(t *testing.T) {
	code := "let source = r#\"\n# Example\n```rust\nfn main() {}\n```\n\"#;\n"
	source := "```rust\n" + code + "```\n\n" +
		"| Key | Value |\n| --- | --- |\n| List | <ul><li>One</li><li>**Two**</li></ul><br><img src=x> |\n\nOutside <ul><li>literal</li></ul>.\n"
	result := Prepare(source)
	if !strings.Contains(result, "| List | • One<br>• **Two**<br><img src=x> |") || !strings.Contains(result, "Outside <ul><li>literal</li></ul>.") {
		t.Fatalf("Unexpected table normalization: %s", result)
	}
	doc := parser.Parse(result)
	codes, tables := 0, 0
	for i := 1; i < doc.Len(); i++ {
		switch doc.Block(i).Kind {
		case parser.CodeBlock:
			codes++
			if doc.Block(i).Language() != "rust" || doc.Lines(i) != code {
				t.Fatalf("Code block changed: %q", doc.Lines(i))
			}
		case parser.Table:
			tables++
		}
	}
	if codes != 1 || tables != 1 {
		t.Fatalf("Expected one code block and one table, got %d and %d", codes, tables)
	}
}
