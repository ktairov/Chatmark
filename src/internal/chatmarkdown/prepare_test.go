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

func TestPrepareOnlyTreatsInlineBreakTagsAsBreaksInTables(t *testing.T) {
	source := "4. Таблица с переносами строк (используя <br>)\n" +
		"5. Another spelling (<BR />).\n\n" +
		"First line.  \nSecond line. Code: `<br>`. Escaped: &lt;br&gt;.\n\n" +
		"| Question |\n| --- |\n| First?<br>Second?<BR />Third? |\n\n" +
		"```html\nExample <br>\n```\n"
	want := strings.Replace(source, "(используя <br>)", "(используя &lt;br&gt;)", 1)
	want = strings.Replace(want, "(<BR />)", "(&lt;BR /&gt;)", 1)
	if got := Prepare(source); got != want {
		t.Fatalf("Unexpected break-tag rendering input:\n%s", got)
	}
}

func TestPrepareAppliesTypographicDashesToProse(t *testing.T) {
	tests := []struct{ source, want string }{
		{"# Реформы 1990--х годов", "# Реформы 1990-х годов"},
		{"### Как могла выглядеть «правильная» программа реформ 1990\u2011\u2011х годов", "### Как могла выглядеть «правильная» программа реформ 1990\u2011х годов"},
		{"1990-\u2011х, 1990\u2010\u2010Х и 1990\u2011х", "1990\u2011х, 1990\u2010Х и 1990\u2011х"},
		{"Keep a\u2011\u2011b and `1990\u2011\u2011х`.", "Keep a\u2011\u2011b and `1990\u2011\u2011х`."},
		{"1990--2000, **a---b** and (a -- b).", "1990–2000, **a—b** and (a – b)."},
		{"Already – and —, &ndash; and &mdash;; A -- B.", "Already – and —, &ndash; and &mdash;; A – B."},
		{"Say \\--- literally, or use --help; A --- B.", "Say \\--- literally, or use --help; A — B."},
		{"Plain ---- stays put.", "Plain ---- stays put."},
		{"First --- line\nSecond -- line\n\n---\n\nHeading\n---\n", "First — line\nSecond – line\n\n---\n\nHeading\n---\n"},
		{"| A | B |\n| --- | :---: |\n| 1--2 | First<br>Second --- conclusion |", "| A | B |\n| --- | :---: |\n| 1–2 | First<br>Second — conclusion |"},
		{"`a--b` and $a---b$ and x --- y\n\n```sh\ncommand --help\n```", "`a--b` and \\(a---b\\) and x — y\n\n```sh\ncommand --help\n```"},
		{"[a--b](https://example.test/a---b), https://example.test/a--b, <https://example.test/a---b>, a--b@example.test, a -- b.",
			"[a--b](https://example.test/a---b), https://example.test/a--b, <https://example.test/a---b>, a--b@example.test, a – b."},
		{"[a--b]\n\n[a--b]: https://example.test/a--b", "[a--b]\n\n[a--b]: https://example.test/a--b"},
	}
	for _, tt := range tests {
		if got := Prepare(tt.source); got != tt.want {
			t.Errorf("Prepare(%q) = %q, want %q", tt.source, got, tt.want)
		}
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

func TestPreviewMatchesFreshPreparationAsMarkdownChanges(t *testing.T) {
	var preview Preview
	base := "The price is $15 and the formula is $x^2$. The period is 1990--х.\n\n"
	table := "| A | B |\n| --- | --- |\n| a | one<br>two |\n\n"
	last := "[a -- b][ref] and `keep -- literal`\n\n"
	for _, source := range []string{
		base,
		base + table[:len(table)-6],
		base + table,
		base + table + last,
		base + table + last + "[ref]: https://example.com\n",
		base + table,
		"Replacement without formatting.",
		table,
	} {
		if got, want := preview.Prepare(source), Prepare(source); got != want {
			t.Fatalf("Preview mismatch for %q\ngot  %q\nwant %q", source, got, want)
		}
	}
}
