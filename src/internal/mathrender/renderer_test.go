package mathrender

import (
	"strings"
	"testing"
)

func TestBaselineAndBoundedCache(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	f, err := r.Render(`\frac{x_i}{2}`, 18, false)
	if err != nil {
		t.Fatal(err)
	}
	if f.Width <= 0 || f.Height <= 0 || f.Depth <= 0 {
		t.Fatalf("invalid inline metrics: %+v", f)
	}
	w, h := f.SVG.Size()
	if abs(w-f.Width) > .01 || abs(h-f.Height-f.Depth) > .01 {
		t.Fatal("SVG does not match baseline metrics")
	}
	again, err := r.Render(`\frac{x_i}{2}`, 18, false)
	if err != nil {
		t.Fatal(err)
	}
	if again.SVG != f.SVG {
		t.Fatal("cache did not reuse geometry")
	}
	r.capacity = 2
	for _, src := range []string{"a", "b", "c"} {
		if _, err = r.Render(src, 18, false); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.cache) != 2 || r.order.Len() != 2 {
		t.Fatal("cache is not bounded")
	}
}

func abs(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}

func TestModelFormulasAndOversizedInput(t *testing.T) {
	renderer, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{
		`\text{D}`,
		`5(x+1)`,
		`\int_a^b f(x)\,dx = F(b)-F(a)`,
		`\text{Price: \$7.35}`,
		`\begin{pmatrix}a&b\\c&d\end{pmatrix}`,
	} {
		preview, err := renderer.Render(source, 18, true)
		if err != nil || preview.SVG == nil || preview.Width <= 0 || preview.Height <= 0 {
			t.Fatalf("Formula %q did not render: %+v, %v", source, preview, err)
		}
	}
	if _, err := renderer.Render(strings.Repeat("x", 4097), 18, true); err == nil {
		t.Fatal("Accepted an oversized formula")
	}
}

func TestContinuedFractionsAndCaseRowSpacing(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, display := range []bool{false, true} {
		f, err := r.Render(`\sqrt{2}=1+\cfrac{1}{2+\cfrac{1}{2+\cfrac{1}{2+\cdots}}}`, 18, display)
		if err != nil || f.SVG == nil {
			t.Fatalf("Continued fraction did not render (display %v): %v", display, err)
		}
	}
	base, err := r.Render(`F(x)=\begin{cases}0 & x<0 \\ 1 & x\ge0\end{cases}`, 18, true)
	if err != nil {
		t.Fatal(err)
	}
	spaced, err := r.Render(`F(x)=\begin{cases}0 & x<0 \\[6pt] 1 & x\ge0\end{cases}`, 18, true)
	if err != nil {
		t.Fatal(err)
	}
	// A taller brace can be slightly wider, but the length must not become text.
	if abs(base.Width-spaced.Width) > 2 || abs((spaced.Height+spaced.Depth)-(base.Height+base.Depth)-6) > 0.1 {
		t.Fatalf("Expected six extra points of vertical spacing: base %v, spaced %v", base, spaced)
	}
}
