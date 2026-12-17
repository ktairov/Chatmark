// Copyright (c) the go-tex/math authors.
// SPDX-License-Identifier: BSD-3-Clause

// Package math is a pure-Go TeX math-mode typesetter: it parses a broad subset
// of TeX math syntax and lays it out to a self-contained SVG using the OpenType
// MATH table (via go-opentype) for metrics and vector glyph outlines — no TeX
// engine, no server, no cgo. It compiles to GOOS=js/wasm for offline math
// preview.
//
// Supported: math-italic variables and a large named-symbol table with proper
// atom-class spacing (Appendix G); superscripts/subscripts and big-operator
// limits; fractions; radicals (\sqrt, \sqrt[n]); stretchy delimiters
// (\left…\right); accents (\hat, \vec, \bar, …); \overline/\underline; math
// alphabets (\mathbb, \mathcal, \mathfrak, \mathrm, \mathbf, \mathsf, \mathtt,
// \mathit); \text; matrices (matrix/pmatrix/bmatrix/vmatrix/Vmatrix/cases),
// array (with an l/c/r + | column spec), aligned/split, gathered and
// smallmatrix; primes; spacing commands; \displaystyle/\textstyle; declarative
// in-math font switches (\rm \bf \it \sf \tt \cal \sl); named operators (\log,
// \sin, \lim, …) and \operatorname / \operatorname*; and the modular
// annotations \bmod, \pmod, \mod and \pod.
package math

import (
	"fmt"
	gomath "math"
	"strings"
	"sync"

	"github.com/go-opentype/opentype"
)

// Renderer typesets TeX math with a single MATH-table font.
type Renderer struct {
	font *opentype.Font
	gc   *glyphCache
	// scriptSpace is \scriptspace in the unit of the sizePx a formula is rendered
	// at (points when sizePx is the point size). tex.web §247 declares it a dimen
	// parameter; plain TeX and LaTeX set it to 0.5pt, an ABSOLUTE length that does
	// not follow the font size.
	scriptSpace float64
}

// DefaultScriptSpace is \scriptspace in plain TeX and LaTeX: 0.5pt.
const DefaultScriptSpace = 0.5

// WithScriptSpace returns a Renderer that adds ss after every subscript and
// superscript box (tex.web §757-§759, make_scripts), in the unit of sizePx — points
// when sizePx is the point size, as the engine passes it. \scriptspace=0pt is 0.
// The copy shares the receiver's glyph cache, so it costs nothing to make per
// document; the receiver is unchanged.
func (r *Renderer) WithScriptSpace(ss float64) *Renderer {
	c := *r
	c.scriptSpace = ss
	return &c
}

// glyphKey identifies one glyph at one pixel size — the only two things a glyph's
// outline work depends on.
type glyphKey struct {
	gid opentype.GlyphIndex
	px  float64
}

// glyphCache memoises the per-size Face and the per-(glyph,size) outline results.
//
// It lives on the RENDERER, not the engine, because an engine is built per FORMULA
// (see renderM) while a document sets thousands of formulas from the same handful of
// glyphs and sizes. Without it, face() built a fresh Face on every call — including
// from mc/axis/scriptSize — and every occurrence of every glyph re-ran the outline
// interpreter: measured from go-tex/engine on a 198-page thesis, gidBox and
// gidVExtent together accounted for ~900 MB of the render's allocation.
//
// The mutex is deliberate. A Renderer used to be immutable and therefore safe to
// share between goroutines; caching would have taken that away silently. The lock is
// held only around a map access, which is nothing beside running the CFF interpreter
// it avoids.
type glyphCache struct {
	mu    sync.Mutex
	faces map[float64]*opentype.Face
	paths map[glyphKey]string
	vext  map[glyphKey][2]float64
}

// New builds a Renderer from an OpenType font carrying a MATH table.
func New(fontBytes []byte) (*Renderer, error) {
	f, err := opentype.Parse(fontBytes)
	if err != nil {
		return nil, err
	}
	if !f.HasMath() {
		return nil, fmt.Errorf("texmath: font has no MATH table")
	}
	return &Renderer{font: f, gc: &glyphCache{
		faces: map[float64]*opentype.Face{},
		paths: map[glyphKey]string{},
		vext:  map[glyphKey][2]float64{},
	}, scriptSpace: DefaultScriptSpace}, nil
}

// RenderSVG typesets tex at the given base pixel size (inline/text style) and
// returns a complete, self-contained <svg> document.
func (r *Renderer) RenderSVG(tex string, sizePx int) (string, error) {
	return r.render(tex, sizePx, false)
}

// RenderDisplaySVG is like RenderSVG but in display style (larger operators,
// limits set above/below).
func (r *Renderer) RenderDisplaySVG(tex string, sizePx int) (string, error) {
	return r.render(tex, sizePx, true)
}

// Metrics describes a rendered math box in pixels. Width is the advance width;
// Height the extent above the baseline; Depth the extent below it. In the SVG
// returned alongside these metrics the baseline sits at y=Height, and the box
// spans [0,Width]×[0,Height+Depth] with no padding — so a caller can align the
// math baseline with its surrounding text baseline exactly (place the SVG's top
// edge Height above the baseline), which RenderSVG's padded, baseline-agnostic
// output does not permit.
type Metrics struct {
	Width, Height, Depth float64
}

// RenderSVGMetrics typesets tex at inline/text style like RenderSVG, but returns
// a tightly-cropped SVG together with its exact box Metrics (advance width,
// height above the baseline, depth below). This is the baseline-aware form: the
// caller can place the box so the math baseline meets the text baseline instead
// of guessing from the overall height.
func (r *Renderer) RenderSVGMetrics(tex string, sizePx int) (string, Metrics, error) {
	return r.renderM(tex, sizePx, false)
}

// RenderDisplaySVGMetrics is RenderSVGMetrics in display style.
func (r *Renderer) RenderDisplaySVGMetrics(tex string, sizePx int) (string, Metrics, error) {
	return r.renderM(tex, sizePx, true)
}

func (r *Renderer) renderM(tex string, sizePx int, display bool) (string, Metrics, error) {
	return r.renderMS(tex, Sizes{Text: float64(sizePx)}, display)
}

// Sizes is the explicit set of math sizes of one formula, in the unit RenderSVG's
// sizePx has (points when sizePx is the point size). In TeX these are the sizes of
// \textfont, \scriptfont and \scriptscriptfont (tex.web §699-§703), which LaTeX sets
// per class size with \DeclareMathSizes (fontmath.ltx): 10/7/5 at 10pt,
// 10.95/8/6 at 11pt, 12/8/6 at 12pt.
//
// Text may be fractional. A zero Script or ScriptScript is derived from Text with
// the font's MATH constants ScriptPercentScaleDown and ScriptScriptPercentScaleDown,
// which is what RenderSVG has always done, so Sizes{Text: n} sets what RenderSVG(n)
// sets.
type Sizes struct {
	Text, Script, ScriptScript float64
}

// RenderSVGMetricsSizes is RenderSVGMetrics with an explicit size triple.
func (r *Renderer) RenderSVGMetricsSizes(tex string, s Sizes) (string, Metrics, error) {
	return r.renderMS(tex, s, false)
}

// RenderDisplaySVGMetricsSizes is RenderDisplaySVGMetrics with an explicit size triple.
func (r *Renderer) RenderDisplaySVGMetricsSizes(tex string, s Sizes) (string, Metrics, error) {
	return r.renderMS(tex, s, true)
}

func (r *Renderer) renderMS(tex string, sz Sizes, display bool) (string, Metrics, error) {
	if sz.Text <= 0 {
		sz.Text = 40
	}
	e := &engine{font: r.font, upem: float64(r.font.UnitsPerEm()), gc: r.gc, scriptSpace: r.scriptSpace, sizes: sz}
	b, _, err := e.parseList(expandMacros(resolveConditionals(tokenize(tex))), style{px: sz.Text, display: display, spacious: true}, stopEnd)
	if err != nil {
		return "", Metrics{}, err
	}
	return e.documentTight(b), Metrics{Width: b.w, Height: b.h, Depth: b.d}, nil
}

func (r *Renderer) render(tex string, sizePx int, display bool) (string, error) {
	if sizePx <= 0 {
		sizePx = 40
	}
	e := &engine{font: r.font, upem: float64(r.font.UnitsPerEm()), gc: r.gc, scriptSpace: r.scriptSpace, sizes: Sizes{Text: float64(sizePx)}}
	b, _, err := e.parseList(expandMacros(resolveConditionals(tokenize(tex))), style{px: float64(sizePx), display: display, spacious: true}, stopEnd)
	if err != nil {
		return "", err
	}
	return e.document(b), nil
}

// ── style ───────────────────────────────────────────────────────────────────

// style carries the current typesetting context down the layout.
type style struct {
	px       float64         // pixel size at this level
	display  bool            // display style (limits above/below, larger stacks)
	spacious bool            // apply inter-atom spacing (off inside scripts)
	alpha    func(rune) rune // active letter alphabet (nil = math italic)
	// bold says how the symbol table's Greek, \partial and \nabla follow the
	// alphabet: boldVersion is the bold math version (\boldsymbol, \bm; amsbsy.dtx,
	// bm.dtx), boldItalicAlphabet the isomath alphabets \mathbfit and \mathbold.
	bold boldKind
	// level counts the SCRIPT nesting: 0 for display or text style, 1 for script, 2
	// and beyond for scriptscript. px shrinks with it but cannot replace it, because
	// nothing here records the base size to compare against — which is why \mathchoice
	// could not be implemented before.
	//
	// TeX has eight styles (D D' T T' S S' SS SS') and \mathchoice picks by FOUR, the
	// cramped variants choosing as their uncramped partner does, so a count of script
	// levels plus the display flag is the whole of what it needs.
	level int
}

// script returns the style for scripts of the current level.
func (s style) script(e *engine) style {
	return style{px: e.scriptSize(s.px), spacious: false, alpha: s.alpha, bold: s.bold, level: s.level + 1}
}

// scriptScript returns the style of a SECOND-order script — what a radical's
// degree is set in: "\setbox\rootbox\hbox{$\m@th\scriptscriptstyle{#1}$}"
// (latex.ltx:11187).
func (s style) scriptScript(e *engine) style {
	return style{px: e.scriptScriptSize(s.px), spacious: false, alpha: s.alpha, bold: s.bold, level: s.level + 2}
}

// inner returns the text-style context for matrix cells and the like.
func (s style) inner() style {
	return style{px: s.px, spacious: s.spacious, alpha: s.alpha, bold: s.bold, level: s.level}
}

// fracInner returns the style a fraction's numerator and denominator are set in.
// TeX (Appendix G, rule 15b) moves them ONE style down: a display-style fraction
// sets its parts in text style — same size — while a TEXT-style fraction sets
// them in SCRIPT style, at script size. Keeping them at text size makes an inline
// fraction nearly as tall as a displayed one, which no longer fits inside a
// baseline distance: the host engine then falls back to \lineskip and every line
// carrying one is set ~27% further apart than its neighbours.
func (s style) fracInner(e *engine) style {
	if s.display {
		return style{px: s.px, spacious: s.spacious, alpha: s.alpha, bold: s.bold, level: s.level}
	}
	// Appendix G rule 15b moves a TEXT-style fraction's parts one style down, which is
	// one script level; a display-style one stays put.
	return style{px: e.scriptSize(s.px), spacious: s.spacious, alpha: s.alpha, bold: s.bold, level: s.level + 1}
}

// ── atom classes & boxes ────────────────────────────────────────────────────

type atomClass uint8

const (
	clsOrd atomClass = iota
	clsOp
	clsBin
	clsRel
	clsOpen
	clsClose
	clsPunct
	clsInner
)

// box is a laid-out fragment in SVG coordinates (Y down), baseline at y=0, left
// edge at x=0. h is the extent above the baseline, d the depth below, w the
// advance width — all in pixels. cls is the atom class for spacing.
type box struct {
	svg  strings.Builder
	w    float64
	h, d float64
	cls  atomClass
	// ch marks a box that is one character: a script on it is raised from the
	// font's own superscript shift alone, as in tex.web §756, where a character
	// nucleus has shift_up = 0 and only a composite one is measured against sup_drop.
	ch bool
}

func (b *box) String() string { return b.svg.String() }

func newBox(cls atomClass) *box { return &box{cls: cls} }

// place appends src into dst translated by (dx, dy).
func place(dst, src *box, dx, dy float64) {
	fmt.Fprintf(&dst.svg, `<g transform="translate(%s,%s)">%s</g>`, ftoa(dx), ftoa(dy), src.String())
}

// rule appends a filled rectangle (x,y,w,h) to dst.
func rule(dst *box, x, y, w, h float64) {
	fmt.Fprintf(&dst.svg, `<rect x="%s" y="%s" width="%s" height="%s"/>`, ftoa(x), ftoa(y), ftoa(w), ftoa(h))
}

// ── engine ──────────────────────────────────────────────────────────────────

type engine struct {
	font *opentype.Font
	upem float64
	gc   *glyphCache // shared across formulas; see glyphCache
	// scriptSpace is \scriptspace, added to the width of each script box (§757-§759).
	scriptSpace float64
	// sizes is the size triple of this formula (see Sizes).
	sizes Sizes
}

func (e *engine) face(px float64) *opentype.Face {
	e.gc.mu.Lock()
	defer e.gc.mu.Unlock()
	if f, ok := e.gc.faces[px]; ok {
		return f
	}
	f := e.font.NewFaceAt(px)
	e.gc.faces[px] = f
	return f
}

// gidPath is GlyphSVGPath memoised per (glyph, size).
func (e *engine) gidPath(gid opentype.GlyphIndex, px float64) string {
	k := glyphKey{gid, px}
	e.gc.mu.Lock()
	d, ok := e.gc.paths[k]
	e.gc.mu.Unlock()
	if ok {
		return d
	}
	d, _ = e.face(px).GlyphSVGPath(gid)
	e.gc.mu.Lock()
	e.gc.paths[k] = d
	e.gc.mu.Unlock()
	return d
}

// mc reads a MATH constant scaled to px, UNROUNDED. MathConstant rounds to a whole
// pixel, and the formulas lay out at px = the point size, so every constant was
// rounded to the nearest point: AxisHeight 250/1000 em at 10pt is 2.5, not 3, and
// the reference (tectonic) centres fractions and relations on 2.5. The OpenType MATH
// table stores MathConstants in design units (FWORD / MathValueRecord) and implies
// no rounding. The percentage constants come back verbatim from either form.
func (e *engine) mc(which opentype.MathConstant, px float64) float64 {
	return e.face(px).MathConstantUnits(which)
}

func (e *engine) axis(px float64) float64 { return e.mc(opentype.AxisHeight, px) }

func (e *engine) scriptSize(px float64) float64 {
	// TeX has three sizes, each its own font: the script of the text size is the
	// script font, the script of a script is the scriptscript font.
	if e.sizes.Script > 0 && px == e.sizes.Text {
		return e.sizes.Script
	}
	if e.sizes.ScriptScript > 0 && px == e.sizes.Script {
		return e.sizes.ScriptScript
	}
	return e.derivedSize(px, opentype.ScriptPercentScaleDown)
}

// derivedSize is the size the MATH table's percentage constant gives. A whole size
// truncates to a whole size, as it always has; a fractional one is exact.
func (e *engine) derivedSize(px float64, which opentype.MathConstant) float64 {
	pct := e.face(px).MathConstant(which)
	var s float64
	if px == gomath.Trunc(px) {
		s = float64(int(px) * pct / 100)
	} else {
		s = px * float64(pct) / 100
	}
	if s < 1 {
		s = 1
	}
	return s
}

// scriptScriptSize is the size of a SECOND-order script. TeX has three sizes, not
// a ladder: \scriptscriptfont is its own font, so scriptscript is a fraction of the
// TEXT size and not the script size scaled again. The MATH table says the same with
// a second constant, and 0.5 is not 0.7 x 0.7.
func (e *engine) scriptScriptSize(px float64) float64 {
	if e.sizes.ScriptScript > 0 && px == e.sizes.Text {
		return e.sizes.ScriptScript
	}
	return e.derivedSize(px, opentype.ScriptScriptPercentScaleDown)
}

// scale returns px-per-font-unit at size px.
func (e *engine) scale(px float64) float64 { return float64(px) / e.upem }

// glyphBox lays out a single rune as a box of the given class.
func (e *engine) glyphBox(r rune, px float64, cls atomClass) (*box, bool) {
	return e.glyphBoxLevel(r, px, 0, cls)
}

// glyphBoxLevel is glyphBox for a glyph set at script nesting level (style.level):
// from level 1 up it sets the font's 'ssty' alternate, as the OpenType registered
// features chapter (features_pt, 'ssty') asks of a math layout engine: the first
// alternate for scripts, the second for scripts of scripts, and the plain glyph for
// a rune the feature does not cover. The font drew those forms for scriptPercent
// ScaleDown, so they are wider per em than the text glyph: Latin Modern Math's k is
// 528 units at text size and 600 at script size, where Computer Modern's cmmi7 is
// 631. Scaling the text glyph to 70% sets every script letter too narrow.
func (e *engine) glyphBoxLevel(r rune, px float64, level int, cls atomClass) (*box, bool) {
	gid, ok := e.font.GlyphIndex(r)
	if !ok {
		return nil, false
	}
	if level > 0 {
		if s := e.face(px).ShapeAlternate(string(r), level-1, "ssty"); len(s) == 1 && s[0] != 0 {
			gid = s[0]
		}
	}
	b := e.gidBox(gid, px, cls)
	b.ch = true
	return b, true
}

// gidBox builds a box for an already-resolved glyph index.
func (e *engine) gidBox(gid opentype.GlyphIndex, px float64, cls atomClass) *box {
	fc := e.face(px)
	d := e.gidPath(gid, px)
	h, dp := e.gidVExtent(gid, px)
	// AdvanceIndexUnits is in DESIGN units, not pixels: scale it.
	b := &box{w: fc.AdvanceIndexUnits(gid) * e.scale(px), h: h, d: dp, cls: cls}
	if d != "" {
		fmt.Fprintf(&b.svg, `<path d="%s"/>`, d)
	}
	return b
}

// gidVExtent returns a glyph's ink extent above (h) and below (d) the baseline,
// in pixels (SVG Y-down). Both are clamped at zero: a box always contains its own
// baseline, which is what a box's h/d mean. When you need where the ink ACTUALLY
// is — an accent's is entirely above the baseline, so its d is 0 and says nothing
// about how high its lowest ink sits — use gidInk.
func (e *engine) gidVExtent(gid opentype.GlyphIndex, px float64) (h, d float64) {
	top, bot := e.gidInk(gid, px)
	if top < 0 {
		top = 0
	}
	if bot > 0 {
		bot = 0
	}
	return top, -bot
}

// segPoints is how many of a Segment's fixed [2]Point array each operation
// actually uses. A table rather than a switch: the font at hand may never emit
// one of the operations, and a branch no glyph reaches is a branch no test can
// honestly cover.
var segPoints = [...]int{
	opentype.SegMoveTo: 1,
	opentype.SegLineTo: 1,
	opentype.SegQuadTo: 2,
	opentype.SegClose:  0,
}

// gidInk returns the glyph's highest and lowest ink above the baseline, in pixels
// and positive-up, NEITHER clamped to zero. For a combining accent both are
// positive: the glyph is drawn well above its own baseline, and the lower value is
// what has to be lined up with the top of an accented nucleus.
func (e *engine) gidInk(gid opentype.GlyphIndex, px float64) (top, bot float64) {
	k := glyphKey{gid, px}
	e.gc.mu.Lock()
	v, ok := e.gc.vext[k]
	e.gc.mu.Unlock()
	if ok {
		return v[0], v[1]
	}
	defer func() {
		e.gc.mu.Lock()
		e.gc.vext[k] = [2]float64{top, bot}
		e.gc.mu.Unlock()
	}()
	segs, _ := e.face(px).GlyphOutline(gid)
	s := e.scale(px)
	first := true
	for _, sg := range segs {
		// Only the points the operation actually uses (segPoints): Segment.P is a
		// fixed [2]Point, so a MoveTo/LineTo leaves P[1] and a Close leaves both at
		// the ZERO point. Reading them all dragged every glyph's ink box down to the
		// baseline, which the old clamp then hid — an accent's ink appeared to start
		// at y=0 when it really starts near the top of the em.
		for _, p := range sg.P[:segPoints[sg.Op]] {
			y := float64(p.Y) * s
			if first {
				top, bot, first = y, y, false
				continue
			}
			if y > top {
				top = y
			}
			if y < bot {
				bot = y
			}
		}
	}
	return top, bot
}

// interAtom returns the space (px) inserted between two adjacent atom classes,
// per TeX's Appendix G table (thin=3mu, med=4mu, thick=5mu; mu = em/18).
func interAtom(l, r atomClass, px float64) float64 {
	// tex.web §764: thin_mu_skip is 3mu, med_mu_skip 4mu, thick_mu_skip 5mu — the
	// values plain.tex assigns and IniTeX's defaults. They were 1, 2 and 3 here, an
	// iota's worth apiece, so every inter-atom space in every formula was short by
	// exactly 2mu: 1.1111pt at 10pt, on both sides of every binary operator and
	// every relation.
	//
	// Measured off tectonic at 10pt, six subjects against a braced control that
	// neutralises the glyph (`aXb` minus `a{X}b`, so what is left is the junctions):
	//
	//	class            subject         tectonic    before
	//	Punct (thin)     `,`  `;`          3.00mu    1.00mu
	//	Bin   (med)      `+`  \times       8.00mu    4.00mu
	//	Rel   (thick)    `=`  \in         10.00mu    6.00mu
	//
	// Bin and Rel are charged on both sides, Punct on one (Ord-Punct is 0).
	const (
		thin  = 3
		med   = 4
		thick = 5
	)
	table := [8][8]int{
		clsOrd:   {clsOp: thin, clsBin: med, clsRel: thick, clsInner: thin},
		clsOp:    {clsOrd: thin, clsOp: thin, clsRel: thick, clsInner: thin},
		clsBin:   {clsOrd: med, clsOp: med, clsOpen: med, clsInner: med},
		clsRel:   {clsOrd: thick, clsOp: thick, clsOpen: thick, clsInner: thick},
		clsClose: {clsOp: thin, clsBin: med, clsRel: thick, clsInner: thin},
		clsPunct: {clsOrd: thin, clsOp: thin, clsRel: thin, clsOpen: thin, clsClose: thin, clsPunct: thin, clsInner: thin},
		clsInner: {clsOrd: thin, clsOp: thin, clsBin: med, clsRel: thick, clsOpen: thin, clsPunct: thin, clsInner: thin},
	}
	mu := float64(px) / 18
	return float64(table[l][r]) * mu
}

// hlist lays boxes left to right on a shared baseline, inserting inter-atom
// spacing when sty.spacious, and resolving Bin→Ord where a binary operator
// cannot stand.
func (e *engine) hlist(items []*box, sty style) *box {
	out := newBox(clsOrd)
	if len(items) == 0 {
		return out
	}
	for i, b := range items {
		if b.cls != clsBin {
			continue
		}
		prev := clsOpen
		if i > 0 {
			prev = items[i-1].cls
		}
		if i == 0 || prev == clsBin || prev == clsOp || prev == clsRel || prev == clsOpen || prev == clsPunct {
			b.cls = clsOrd
		}
	}
	x := 0.0
	for i, it := range items {
		if i > 0 && sty.spacious {
			x += interAtom(items[i-1].cls, it.cls, sty.px)
		}
		place(out, it, x, 0)
		x += it.w
		if it.h > out.h {
			out.h = it.h
		}
		if it.d > out.d {
			out.d = it.d
		}
	}
	out.w = x
	if len(items) == 1 {
		out.cls = items[0].cls
	}
	return out
}

// subOneEm is TeX's sub1 in em (cmsy10 fontdimen16 = 1.5pt at 10pt).
const subOneEm = 0.15

// attachScripts places a superscript and/or subscript on a nucleus.
func (e *engine) attachScripts(nuc, sup, sub *box, sty style) *box {
	out := newBox(nuc.cls)
	place(out, nuc, 0, 0)
	out.w, out.h, out.d = nuc.w, nuc.h, nuc.d
	x := nuc.w
	if sup != nil {
		shift := e.mc(opentype.SuperscriptShiftUp, sty.px)
		if !nuc.ch {
			shift = gomath.Max(shift, nuc.h-e.mc(opentype.SuperscriptBaselineDropMax, sty.px))
		}
		place(out, sup, x, -shift)
		if t := shift + sup.h; t > out.h {
			out.h = t
		}
		if r := x + sup.w + e.scriptSpace; r > out.w {
			out.w = r
		}
	}
	if sub != nil {
		shift := gomath.Max(e.mc(opentype.SubscriptShiftDown, sty.px), nuc.d)
		if sup == nil {
			// tex.web §757: a lone subscript drops by sub1 (cmsy10 fontdimen16, 0.15em:
			// tectonic 0.17.0 measures t_{c} at depth 1.49998 at 10pt), or enough to
			// keep its top within 4/5 x-height of the baseline. SubscriptShiftDown is
			// sub2, which §759 applies only when a superscript is present too.
			shift = gomath.Max(gomath.Max(subOneEm*float64(sty.px), sub.h-e.mc(opentype.SubscriptTopMax, sty.px)), nuc.d)
		}
		place(out, sub, x, shift)
		if b := shift + sub.d; b > out.d {
			out.d = b
		}
		if r := x + sub.w + e.scriptSpace; r > out.w {
			out.w = r
		}
	}
	return out
}

// attachLimits stacks a lower and/or upper limit centred over/under a big
// operator (display style).
func (e *engine) attachLimits(op, over, under *box, sty style) *box {
	w := op.w
	if over != nil && over.w > w {
		w = over.w
	}
	if under != nil && under.w > w {
		w = under.w
	}
	out := newBox(clsOp)
	out.w = w
	place(out, op, (w-op.w)/2, 0)
	out.h, out.d = op.h, op.d
	if over != nil {
		base := op.h + e.mc(opentype.UpperLimitGapMin, sty.px) + over.d
		place(out, over, (w-over.w)/2, -base)
		out.h = base + over.h
	}
	if under != nil {
		base := op.d + e.mc(opentype.LowerLimitGapMin, sty.px) + under.h
		place(out, under, (w-under.w)/2, base)
		out.d = base + under.d
	}
	return out
}

// fraction stacks num over den with a rule on the math axis.
func (e *engine) fraction(num, den *box, sty style) *box {
	px := sty.px
	axis := e.axis(px)
	rt := e.mc(opentype.FractionRuleThickness, px)
	gapN := e.mc(opentype.FractionNumeratorGapMin, px)
	gapD := e.mc(opentype.FractionDenominatorGapMin, px)
	if sty.display {
		gapN = e.mc(opentype.FractionNumDisplayStyleGapMin, px)
		gapD = e.mc(opentype.FractionDenomDisplayStyleGapMin, px)
	}
	// pad is \nulldelimiterspace (1.2pt at 10pt, so 0.12em). TeX flanks the
	// fraction with the two delimiters named in the noad, and \frac names none:
	// var_delimiter then returns an EMPTY box, "use this width if no delimiter was
	// found" (tex.web:13930), and those two boxes are hpacked OUTSIDE the vlist
	// that carries the rule. The rule is a node INSIDE that vlist, so it takes the
	// vlist's width — width(x), "this also equals width(z)", the equalised
	// numerator/denominator width (tex.web, "Construct a vlist box for the
	// fraction"). The bar therefore spans max(num, den) and NOT the padding.
	//
	// Drawing it across the full box overhung it by 2.4pt at 10pt, which is
	// invisible on a wide fraction and enormous on a narrow one: measured against
	// tectonic at 600dpi, \frac{a}{b} was 59% too wide (70px against 44) where
	// \frac{a+b}{c+d} was 3.9% (188 against 181).
	pad := float64(px) * 0.12
	inner := gomath.Max(num.w, den.w)
	w := inner + 2*pad
	out := newBox(clsInner)
	out.w = w
	// make_fraction (tex.web §743-§744, §746): the numerator and denominator
	// START at shift_up / shift_down (OpenType FractionNumerator[DisplayStyle]ShiftUp
	// and FractionDenominator[DisplayStyle]ShiftDown, the MATH table's num2/num1 and
	// denom2/denom1) and are pushed further apart only when the clearance to the
	// rule falls short of the minimum gap (delta1, delta2 of §746).
	shiftUp := e.mc(opentype.FractionNumeratorShiftUp, px)
	shiftDown := e.mc(opentype.FractionDenominatorShiftDown, px)
	if sty.display {
		shiftUp = e.mc(opentype.FractionNumeratorDisplayStyleShiftUp, px)
		shiftDown = e.mc(opentype.FractionDenominatorDisplayStyleShiftDown, px)
	}
	if d1 := gapN - ((shiftUp - num.d) - (axis + rt/2)); d1 > 0 {
		shiftUp += d1
	}
	if d2 := gapD - ((axis - rt/2) - (den.h - shiftDown)); d2 > 0 {
		shiftDown += d2
	}
	numBase := -shiftUp
	place(out, num, (w-num.w)/2, numBase)
	denBase := shiftDown
	place(out, den, (w-den.w)/2, denBase)
	rule(out, pad, -axis-rt/2, inner, rt)
	out.h = -numBase + num.h
	out.d = denBase + den.d
	return out
}

// binom stacks num over den with NO rule (the body of \binom, wrapped in
// parentheses by the caller): make_fraction with thickness 0, tex.web §743
// (shift_up = num3, shift_down = denom2, in display style denom1 unchanged) and
// §745 (clearance 3*rule, 7*rule in display style, split evenly). The OpenType
// MATH constants are StackTop[DisplayStyle]ShiftUp, StackBottom[DisplayStyle]
// ShiftDown and Stack[DisplayStyle]GapMin (the table's own 3x / 7x rule values).
func (e *engine) binom(num, den *box, sty style) *box {
	px := sty.px
	shiftUp := e.mc(opentype.StackTopShiftUp, px)
	shiftDown := e.mc(opentype.StackBottomShiftDown, px)
	gap := e.mc(opentype.StackGapMin, px)
	if sty.display {
		shiftUp = e.mc(opentype.StackTopDisplayStyleShiftUp, px)
		shiftDown = e.mc(opentype.StackBottomDisplayStyleShiftDown, px)
		gap = e.mc(opentype.StackDisplayStyleGapMin, px)
	}
	// §745: delta = half(clr - ((shift_up - depth(x)) - (height(z) - shift_down))).
	if delta := (gap - ((shiftUp - num.d) - (den.h - shiftDown))) / 2; delta > 0 {
		shiftUp += delta
		shiftDown += delta
	}
	pad := float64(px) * 0.12
	w := gomath.Max(num.w, den.w) + 2*pad
	out := newBox(clsInner)
	out.w = w
	numBase := -shiftUp
	place(out, num, (w-num.w)/2, numBase)
	denBase := shiftDown
	place(out, den, (w-den.w)/2, denBase)
	out.h = -numBase + num.h
	out.d = denBase + den.d
	return out
}

// xArrow builds an extensible horizontal arrow (\xrightarrow, \xleftarrow,
// \xleftrightarrow, \xhookrightarrow, \xhookleftarrow, \xmapsto) stretched to the
// width of its labels: the required superscript label sits above the shaft and
// the optional subscript label below it, both at script size. leftHead/rightHead
// select the arrowheads, hooked adds a small tail hook and mapsto a tail bar. The
// arrow is centred on the math axis and carries relation class. sup/sub may be nil.
func (e *engine) xArrow(sup, sub *box, leftHead, rightHead, hooked, mapsto bool, sty style) *box {
	px := sty.px
	axisY := -e.axis(px)
	rt := gomath.Max(e.mc(opentype.FractionRuleThickness, px), float64(px)*0.045)
	headLen := float64(px) * 0.42
	headHW := float64(px) * 0.24
	pad := float64(px) * 0.30
	minLen := float64(px) * 1.4

	labelW := 0.0
	if sup != nil && sup.w > labelW {
		labelW = sup.w
	}
	if sub != nil && sub.w > labelW {
		labelW = sub.w
	}
	W := labelW + 2*pad
	if W < minLen {
		W = minLen
	}

	out := newBox(clsRel)
	out.w = W

	// Shaft, trimmed at whichever ends carry an arrowhead.
	x0, x1 := 0.0, W
	if leftHead || mapsto {
		x0 = headLen
	}
	if rightHead {
		x1 = W - headLen
	}
	rule(out, x0, axisY-rt/2, x1-x0, rt)

	head := func(tipX, backX float64) {
		fmt.Fprintf(&out.svg, `<path d="M%s %s L%s %s L%s %s Z"/>`,
			ftoa(tipX), ftoa(axisY),
			ftoa(backX), ftoa(axisY-headHW),
			ftoa(backX), ftoa(axisY+headHW))
	}
	if rightHead {
		head(W, W-headLen)
	}
	if leftHead {
		head(0, headLen)
	}
	if mapsto {
		// \xmapsto: a vertical tail bar at the left end.
		rule(out, 0, axisY-headHW, rt, 2*headHW)
	}
	if hooked {
		// A small quarter-circle hook at the tail (the end without the head).
		hr := headHW * 0.85
		if rightHead {
			fmt.Fprintf(&out.svg, `<path d="M%s %s a%s %s 0 0 0 %s %s" fill="none" stroke="currentColor" stroke-width="%s"/>`,
				ftoa(headLen), ftoa(axisY), ftoa(hr), ftoa(hr), ftoa(0), ftoa(2*hr), ftoa(rt))
		} else {
			fmt.Fprintf(&out.svg, `<path d="M%s %s a%s %s 0 0 1 %s %s" fill="none" stroke="currentColor" stroke-width="%s"/>`,
				ftoa(W-headLen), ftoa(axisY), ftoa(hr), ftoa(hr), ftoa(0), ftoa(2*hr), ftoa(rt))
		}
	}

	arrowTopY := axisY - headHW
	arrowBotY := axisY + headHW
	out.h = -arrowTopY
	out.d = arrowBotY
	gap := float64(px) * 0.12
	if sup != nil {
		by := arrowTopY - gap - sup.d
		place(out, sup, (W-sup.w)/2, by)
		if t := -by + sup.h; t > out.h {
			out.h = t
		}
	}
	if sub != nil {
		by := arrowBotY + gap + sub.h
		place(out, sub, (W-sub.w)/2, by)
		if bt := by + sub.d; bt > out.d {
			out.d = bt
		}
	}
	if out.d < 0 {
		out.d = 0
	}
	return out
}

// xArrowSpec reports, for an extensible-arrow command name, whether it is one and
// the arrowhead/decoration configuration to pass to xArrow.
func xArrowSpec(name string) (leftHead, rightHead, hooked, mapsto, ok bool) {
	switch name {
	case "xrightarrow", "xRightarrow", "xrightharpoonup", "xrightharpoondown":
		return false, true, false, false, true
	case "xleftarrow", "xLeftarrow", "xleftharpoonup", "xleftharpoondown":
		return true, false, false, false, true
	case "xleftrightarrow", "xLeftrightarrow":
		return true, true, false, false, true
	case "xhookrightarrow":
		return false, true, true, false, true
	case "xhookleftarrow":
		return true, false, true, false, true
	case "xmapsto":
		return false, true, false, true, true
	}
	return false, false, false, false, false
}

// overUnder centres a small box above (over) or below (under) a base box, as
// \overset/\underset/\stackrel do.
func (e *engine) overUnder(base, extra *box, over bool, sty style) *box {
	out := newBox(base.cls)
	out.w = gomath.Max(base.w, extra.w)
	gap := float64(sty.px) * 0.1
	place(out, base, (out.w-base.w)/2, 0)
	if over {
		ty := -(base.h + gap + extra.d)
		place(out, extra, (out.w-extra.w)/2, ty)
		out.h = -ty + extra.h
		out.d = base.d
	} else {
		ty := base.d + gap + extra.h
		place(out, extra, (out.w-extra.w)/2, ty)
		out.h = base.h
		out.d = ty + extra.d
	}
	return out
}

// boxed draws a rectangular frame around the content (\boxed).
func (e *engine) boxed(b *box, sty style) *box {
	pad := float64(sty.px) * 0.15
	rt := gomath.Max(e.mc(opentype.FractionRuleThickness, sty.px), float64(sty.px)*0.05)
	out := newBox(clsOrd)
	out.w = b.w + 2*pad
	place(out, b, pad, 0)
	top, bot := -(b.h + pad), b.d+pad
	out.h, out.d = b.h+pad, b.d+pad
	rule(out, 0, top, out.w, rt)          // top
	rule(out, 0, bot-rt, out.w, rt)       // bottom
	rule(out, 0, top, rt, bot-top)        // left
	rule(out, out.w-rt, top, rt, bot-top) // right
	return out
}

// brace approximates \overbrace/\underbrace with a rule above/below the content
// (the exact curly brace is not modelled); a following sub/superscript labels it.
func (e *engine) brace(b *box, over bool, sty style) *box {
	if over {
		return e.overline(b, sty)
	}
	return e.underline(b, sty)
}

// phantom reserves the argument's dimensions without drawing it (\phantom), or
// only its width (\hphantom) / only its height+depth (\vphantom).
func (e *engine) phantom(b *box, name string) *box {
	out := newBox(clsOrd)
	switch name {
	case "hphantom":
		out.w = b.w
	case "vphantom":
		out.h, out.d = b.h, b.d
	default:
		out.w, out.h, out.d = b.w, b.h, b.d
	}
	return out
}

// braWrap wraps a box in fixed-size open/close delimiter glyphs (braket/physics
// notation: \ket, \bra, \norm, …).
func (e *engine) braWrap(open, close rune, arg *box, sty style) *box {
	return e.hlist([]*box{
		e.mustGlyph(open, sty.px, clsOpen),
		arg,
		e.mustGlyph(close, sty.px, clsClose),
	}, sty)
}

// negate overlays a slash on a box, centred on its ink, for \not.
func (e *engine) negate(b *box, sty style) *box {
	out := newBox(b.cls)
	out.w, out.h, out.d = b.w, b.h, b.d
	place(out, b, 0, 0)
	sl := e.mustGlyph('/', sty.px, clsOrd)
	dx := (b.w - sl.w) / 2
	dy := (b.d-b.h)/2 - (sl.d-sl.h)/2 // align the slash's mid-height with the atom's
	place(out, sl, dx, dy)
	if t := -dy + sl.h; t > out.h {
		out.h = t
	}
	if bt := dy + sl.d; bt > out.d {
		out.d = bt
	}
	return out
}

// overline / underline draw a rule above / below the content.
func (e *engine) overline(b *box, sty style) *box {
	gap := e.mc(opentype.OverbarVerticalGap, sty.px)
	rt := e.mc(opentype.OverbarRuleThickness, sty.px)
	asc := e.mc(opentype.OverbarExtraAscender, sty.px)
	out := newBox(clsOrd)
	out.w, out.d = b.w, b.d
	place(out, b, 0, 0)
	top := b.h + gap
	rule(out, 0, -(top + rt), b.w, rt)
	out.h = top + rt + asc
	return out
}

func (e *engine) underline(b *box, sty style) *box {
	gap := e.mc(opentype.UnderbarVerticalGap, sty.px)
	rt := e.mc(opentype.UnderbarRuleThickness, sty.px)
	desc := e.mc(opentype.UnderbarExtraDescender, sty.px)
	out := newBox(clsOrd)
	out.w, out.h = b.w, b.h
	place(out, b, 0, 0)
	bot := b.d + gap
	rule(out, 0, bot, b.w, rt)
	out.d = bot + rt + desc
	return out
}

// overArrow stacks a stretchy arrow over the nucleus, spanning its full width —
// \overrightarrow{AB} (vector), \overleftarrow, \overleftrightarrow. The shaft runs
// the whole width and each requested end carries a triangular head that overlays it,
// so the geometry needs no width-dependent guard.
func (e *engine) overArrow(b *box, left, right bool, sty style) *box {
	px := sty.px
	gap := e.mc(opentype.OverbarVerticalGap, px)
	rt := gomath.Max(e.mc(opentype.OverbarRuleThickness, px), float64(px)*0.045)
	asc := e.mc(opentype.OverbarExtraAscender, px)
	headLen := float64(px) * 0.42
	headHW := float64(px) * 0.24
	out := newBox(clsOrd)
	out.w, out.d = b.w, b.d
	place(out, b, 0, 0)
	top := b.h + gap
	y := -(top + headHW) // arrow centreline, clear of the nucleus
	rule(out, 0, y-rt/2, b.w, rt)
	head := func(tipX, backX float64) {
		fmt.Fprintf(&out.svg, `<path d="M%s %s L%s %s L%s %s Z"/>`,
			ftoa(tipX), ftoa(y), ftoa(backX), ftoa(y-headHW), ftoa(backX), ftoa(y+headHW))
	}
	if right {
		head(b.w, b.w-headLen)
	}
	if left {
		head(0, headLen)
	}
	out.h = top + 2*headHW + asc
	return out
}

// accent places an accent glyph centred over the nucleus.
func (e *engine) accent(nuc *box, acc rune, sty style) *box {
	ab := e.mustGlyph(acc, sty.px, clsOrd)
	out := newBox(nuc.cls)
	out.w, out.d = nuc.w, nuc.d
	place(out, nuc, 0, 0)
	ax := (nuc.w - ab.w) / 2
	gap := float64(sty.px) * 0.04
	// The accent's ink bottom sits just above the nucleus. That is what the code
	// always meant to do, but it used the accent's DEPTH, which is zero for a glyph
	// drawn entirely above its own baseline — so it lined up the accent's BASELINE
	// with the top of the nucleus and the ink then floated a whole accent-height
	// higher. At 11pt that made $\hat{x}$ a 13.2pt box over a 5.4pt letter, tall
	// enough that a host engine could no longer fit the line in a 13.6pt baseline
	// distance and fell back to \lineskip.
	gid, hasGID := e.font.GlyphIndex(acc)
	inkBot := 0.0
	if hasGID {
		_, inkBot = e.gidInk(gid, sty.px)
	}
	ty := -(nuc.h + gap) + inkBot
	place(out, ab, ax, ty)
	out.h = -ty + ab.h
	return out
}

// radical typesets \sqrt{body} (index may be nil) with a stretchy radical sign.
func (e *engine) radical(body, index *box, sty style) *box {
	px := sty.px
	rt := e.mc(opentype.RadicalRuleThickness, px)
	gap := e.mc(opentype.RadicalVerticalGap, px)
	if sty.display {
		gap = e.mc(opentype.RadicalDisplayStyleVerticalGap, px)
	}
	asc := e.mc(opentype.RadicalExtraAscender, px)
	target := body.h + body.d + gap + rt
	sign := e.stretchVertical('√', target, px, clsOrd)
	out := newBox(clsOrd)
	ruleY := -(body.h + gap + rt)
	x := 0.0
	degreeTop := 0.0
	if index != nil {
		// The degree of a radical is placed by three MATH constants:
		// RadicalDegreeBottomRaisePercent is "height of the bottom of the radical
		// degree, if such be present, in proportion to the ASCENDER of the radical
		// sign", with RadicalKernBeforeDegree before it and a NEGATIVE
		// RadicalKernAfterDegree after. plain.tex says the same in its own terms:
		// \r@@t raises the degree by .6(\ht0-\dp0) of the radical box and brackets
		// it with \mskip5mu / \mskip-10mu.
		//
		// The degree therefore sits INSIDE the sign's vertical extent, which is why
		// the reference sets \sqrt[3]{x} to exactly the height of \sqrt{x}. Placing
		// it with its BASELINE at the rule — as this did — floats it entirely above
		// the sign and, because out.h did not count it, above the box as well: 136px
		// against tectonic's 83 at 600dpi, +64%.
		x += e.mc(opentype.RadicalKernBeforeDegree, px)
		ascender := -ruleY // the sign's ink top, above the baseline
		raise := e.mc(opentype.RadicalDegreeBottomRaisePercent, px) / 100 * ascender
		place(out, index, x, -(raise + index.d))
		degreeTop = raise + index.d + index.h
		x = gomath.Max(x+index.w+e.mc(opentype.RadicalKernAfterDegree, px), 0)
	}
	// Place the sign so its ink top meets the rule; its tick then reaches down to
	// (about) the body's depth.
	ty := ruleY + sign.h
	place(out, sign, x, ty)
	x += sign.w
	place(out, body, x, 0)
	rule(out, x, ruleY, body.w, rt)
	out.w = x + body.w
	out.h = gomath.Max(-ruleY+rt+asc, degreeTop)
	out.d = gomath.Max(body.d, ty+sign.d)
	return out
}

// stretchVertical returns the natural box (baseline-relative, not re-centred)
// for rune r grown to at least target height, from the face's MATH size variants
// and, when those run out, from its glyph ASSEMBLY.
//
// Taking the largest variant as the fallback is a cap, and the cap was absolute: a
// brace's depth stopped at 16.105 for every content height from 24pt to 200pt, so a
// \left\lbrace over 200pt of material was set with a brace about a fifth of the
// height it was meant to embrace (#36). A five-row cases is already past it.
func (e *engine) stretchVertical(r rune, target float64, px float64, cls atomClass) *box {
	gid, _ := e.font.GlyphIndex(r) // 0 (notdef) if absent
	best := gid
	variants, asm := e.face(px).MathVariantsUnits(gid, true)
	for _, v := range variants {
		best = v.Glyph
		if v.Advance >= target {
			return e.gidBox(best, px, cls)
		}
	}
	// The variants did not reach it. An assembly is a recipe, so it can reach any
	// target; without one the largest variant remains all the face offers.
	if b := e.assembleVertical(asm, target, px, cls); b != nil {
		return b
	}
	return e.gidBox(best, px, cls)
}

// assembleVertical stacks an assembly's parts until they cover target, repeating
// the Extender parts, and returns nil when the recipe cannot be used.
//
// The OpenType MATH table lists vertical parts from bottom to top.
//
// Overlap is SOLVED for, not fixed. Each joint may overlap anywhere between
// MinConnectorOverlap and min(EndConnector, StartConnector) of the two parts it
// joins, so a given part count spans a RANGE of sizes: the recipe is a continuous
// control inside that range, not a fixed size.
//
// Taking the minimum overlap throughout — which a first version of this did, on the
// reasoning that it reaches furthest per repetition — produces the LARGEST size for
// each count, which is the worst choice at the bottom of the range. The brace's five
// parts advance 65.00 with four joints: at minimum overlap that is 61.00, and with
// this face's 5/5/5/6 connectors it can be as little as 44.00. The library jumped
// from a 38.00 variant to 61.00 where the reference gives 42.50, and three measured
// environments regressed. So: the smallest part count that can REACH the target at
// minimum overlap, then overlap spread uniformly to land as close to it as the
// joints allow.
func (e *engine) assembleVertical(asm *opentype.MathAssemblyUnits, target float64, px float64, cls atomClass) *box {
	if asm == nil || len(asm.Parts) == 0 {
		return nil
	}
	minOv := asm.MinConnectorOverlap
	// The tightest joint decides how far the stack can be compressed, the overlap here
	// being uniform. Joints are between consecutive parts in the recipe's own order,
	// and an extender repeated n times also joins ITSELF — which the pairwise loop
	// never sees.
	maxOv := gomath.Inf(1)
	for i := 0; i+1 < len(asm.Parts); i++ {
		if o := gomath.Min(asm.Parts[i].EndConnector,
			asm.Parts[i+1].StartConnector); o < maxOv {
			maxOv = o
		}
	}
	for _, p := range asm.Parts {
		if !p.Extender {
			continue
		}
		if o := gomath.Min(p.EndConnector, p.StartConnector); o < maxOv {
			maxOv = o
		}
	}
	if gomath.IsInf(maxOv, 1) || maxOv < minOv {
		maxOv = minOv
	}
	fixed, ext := 0.0, 0.0
	nFixed, nExt := 0, 0
	for _, p := range asm.Parts {
		if p.Extender {
			ext += p.FullAdvance
			nExt++
			continue
		}
		fixed += p.FullAdvance
		nFixed++
	}
	if nExt == 0 || ext <= minOv*float64(nExt) {
		// No extender, or an extender that adds nothing once its overlap is paid: the
		// recipe cannot grow, and looping on it would not terminate.
		return nil
	}
	// The smallest repetition count that can REACH the target, judged at minimum
	// overlap because that is the largest a given count can be.
	n := 0
	k := nFixed
	adv := fixed
	for n < 64 && adv-minOv*float64(k-1) < target {
		n++
		k = nFixed + n*nExt
		adv = fixed + float64(n)*ext
	}
	// Then the uniform overlap that lands closest to the target from above. A count
	// that cannot compress far enough stays at maxOv and overshoots; that residue is
	// the face's granularity and not a choice made here.
	ov := minOv
	if k > 1 {
		ov = gomath.Max(minOv, gomath.Min(maxOv, (adv-target)/float64(k-1)))
	}
	out := newBox(cls)
	y := 0.0 // SVG Y-down: parts are laid from the BOTTOM up, so y decreases
	first := true
	w := 0.0
	for _, p := range asm.Parts {
		reps := 1
		if p.Extender {
			reps = n
		}
		for range reps {
			g := e.gidBox(p.Glyph, px, cls)
			if !first {
				y += ov
			}
			first = false
			// Place the glyph at the current origin before advancing upward.
			place(out, g, 0, y)
			y -= p.FullAdvance
			if g.w > w {
				w = g.w
			}
		}
	}
	// The stack was built upward from the baseline, so its whole extent is above it:
	// height is what it reached, depth zero. axisCentre then puts it on the axis, as
	// it does for a single variant, and that is where the depth comes from.
	out.w = w
	out.h = -y
	out.d = 0
	return out
}

// axisCentre re-positions a box so its vertical midpoint sits on the math axis
// (used for stretchy delimiters, which straddle the axis).
func (e *engine) axisCentre(b *box, px float64) *box {
	dy := (b.h-b.d)/2 - e.axis(px)
	out := newBox(b.cls)
	out.w = b.w
	place(out, b, 0, dy)
	out.h = b.h - dy
	// Centring puts the depth at (h+d)/2 - axis, which is positive for any real
	// delimiter; the floor is kept for a glyph smaller than twice the axis, and
	// written without a branch because no glyph in a math font reaches it.
	out.d = gomath.Max(b.d+dy, 0)
	return out
}

// delimiterFactor and delimiterShortfall are plain.tex's \delimiterfactor=901 and
// \delimitershortfall=5pt (ltplain.dtx:847, :881), both inherited by LaTeX.
const (
	delimiterFactor    = 901
	delimiterShortfall = 5.0 // pt; the engine's px is the point size
)

// delimiterTarget is the size \left...\right asks of its delimiters, tex.web §762
// (make_left_right): delta1 is the distance of the content's farthest edge from the
// axis, and the target is the larger of delta1/500*\delimiterfactor and
// 2*delta1 - \delimitershortfall. So a delimiter may fall up to 5pt (or 9.9%) SHORT
// of the content, and the first variant of height+depth >= that is taken.
//
// This was not needed while every variant's advance was rounded to a whole point:
// a 11.87 variant read 12 and reached a 12.36 target by luck. With the unrounded
// advances it does not, and without the shortfall a one-row pmatrix took the next
// variant (14.27) where tectonic keeps 11.87 (total 12.00).
func delimiterTarget(delta1 float64) float64 {
	return gomath.Max(delta1/500*delimiterFactor, 2*delta1-delimiterShortfall)
}

// delimited wraps content in stretchy left/right delimiters (0 rune = none).
func (e *engine) delimited(inner *box, open, close rune, sty style) *box {
	return e.delimitedTo(inner, open, close, delimiterTarget(gomath.Max(inner.h-e.axis(sty.px), inner.d+e.axis(sty.px))), sty)
}

// Fraction delimiter sizes, in em. TeX does not size the delimiters of
// \atopwithdelims / \overwithdelims / \abovewithdelims (hence \binom, \choose and
// \genfrac with delimiters) from the fraction: make_fraction, "Put the fraction
// into a box with its delimiters" (tex.web:14656-14661, §748), takes
//
//	if cur_style<text_style then delta:=delim1(cur_size) else delta:=delim2(cur_size);
//	x:=var_delimiter(left_delimiter(q), cur_size, delta)
//
// delim1/delim2 being fontdimens 20/21 of the math-symbols font (tex.web:13829-
// 13831; TeXbook appendix G, rule 15e). var_delimiter takes the first variant
// whose height+depth reaches delta, else the largest (tex.web:13952-13969) — that
// is stretchVertical's rule with target = delta, and the content plays no part.
//
// The values are cmsy10's, the fixed constants of the TeX math font the reference
// sets maths in: 23.9pt and 10.1pt at 10pt. They are NOT derived from the face. For
// an OpenType MATH font XeTeX maps delim1 to DelimitedSubFormulaMinHeight and
// delim2 to min(1.5em, delim1) (tectonic crates/engine_xetex/xetex/
// xetex-XeTeXOTMath.cpp:110 and :123-125, "XXX not sure what OT parameter we
// should use here"); Latin Modern Math gives 1.3em for both, so \binom{n}{k} in
// text would take the 1.8em paren where tectonic, setting CM, takes 1.2em — the
// OT mapping measures further from the reference than the content-sized rule it
// would replace, which is why the CM constants are used. They are what the
// reference's cmsy10 carries, and Latin Modern Math is standing in for CM.
const (
	fracDelim1 = 2.39 // em, display style
	fracDelim2 = 1.01 // em, text and script styles
)

// fracDelimited is the box of §748: a fraction between delimiters sized by delim1
// (display) or delim2 (otherwise), whatever the fraction holds.
func (e *engine) fracDelimited(inner *box, open, close rune, sty style) *box {
	d := fracDelim2
	if sty.display {
		d = fracDelim1
	}
	return e.delimitedTo(inner, open, close, d*float64(sty.px), sty)
}

// delimitedTo is delimited with the stretch target given: the total
// height+depth each delimiter must reach.
func (e *engine) delimitedTo(inner *box, open, close rune, target float64, sty style) *box {
	out := newBox(clsInner)
	x := 0.0
	grow := func(b *box) {
		if b.h > out.h {
			out.h = b.h
		}
		if b.d > out.d {
			out.d = b.d
		}
	}
	if open != 0 {
		l := e.axisCentre(e.stretchVertical(open, target, sty.px, clsOpen), sty.px)
		place(out, l, x, 0)
		x += l.w
		grow(l)
	}
	place(out, inner, x, 0)
	grow(inner)
	x += inner.w
	if close != 0 {
		rr := e.axisCentre(e.stretchVertical(close, target, sty.px, clsClose), sty.px)
		place(out, rr, x, 0)
		x += rr.w
		grow(rr)
	}
	out.w = x
	return out
}

// colAlign selects a matrix/array column's horizontal alignment.
type colAlign uint8

const (
	alignC colAlign = iota // centred (matrix default; zero value)
	alignL                 // flush left
	alignR                 // flush right
)

// gridOpts parameterises the generic grid layout.
type gridOpts struct {
	aligns []colAlign // per-column alignment; short/nil → remaining cols centred
	gaps   []float64  // per-column right gap (len ncol-1); nil → uniform colGap
	colGap float64    // uniform inter-column gap (also the edge margin for vrules)
	vrules []int      // gap indices 0..ncol at which to draw a vertical rule
	// lead is the VERTICAL model: which strut every row gets and what goes between
	// them. It is an interface and not a set of numbers because the three models
	// differ in kind and one of them shipped in place of another — see leading.go.
	//
	// It is REQUIRED. There is no nil default: a grid whose leading was not chosen
	// is the defect this type exists to prevent, and a fallback would let a call
	// site forget to choose and still render.
	lead leading
	// skips[i] is extra space below row i, from \\[<dimen>].
	skips []float64
	// skipInDepth: the array model of \\[<dim>] (see gridLayout), not the additive one.
	skipInDepth bool
}

// gridLayout lays rows/cols on a grid centred on the math axis, with per-column
// alignment and optional vertical rules between columns. It is the common core
// for matrix, array, aligned, gathered and smallmatrix.
func (e *engine) gridLayout(rows [][]*box, o gridOpts, sty style) *box {
	ncol := 0
	for _, r := range rows {
		if len(r) > ncol {
			ncol = len(r)
		}
	}
	align := func(j int) colAlign {
		if j < len(o.aligns) {
			return o.aligns[j]
		}
		return alignC
	}
	gap := func(j int) float64 { // gap to the right of column j
		if j < len(o.gaps) {
			return o.gaps[j]
		}
		return o.colGap
	}
	colW := make([]float64, ncol)
	rowH := make([]float64, len(rows))
	rowD := make([]float64, len(rows))
	for i, r := range rows {
		for j, c := range r {
			if c.w > colW[j] {
				colW[j] = c.w
			}
			if c.h > rowH[i] {
				rowH[i] = c.h
			}
			if c.d > rowD[i] {
				rowD[i] = c.d
			}
		}
	}
	// TeX's vertical model for anything built on \array, which is every matrix and
	// cases: \@arstrut puts a rule of .7\baselineskip by .3\baselineskip in every
	// row (latex.ltx:12103) and the rows then stack on a baseline grid, so the pitch
	// has a FLOOR of \baselineskip and opens up only for a row that exceeds it.
	//
	// A gap proportional to the point size cannot reproduce that, and the reason is
	// that the error changes SIGN. Measured against tectonic at 10pt, \ht+\dp of a
	// pmatrix when a third row is added to two rows of x:
	//
	//	added row                    tectonic   with rowGap=p*0.4
	//	flat (x)                       12.00          9.58   too tight
	//	tall (\frac{\frac{a}{b}}{c})    13.95         16.74   too loose
	//
	// Raising rowGap to fix the first makes the second worse. See go-tex/math#25.
	sh, sd := o.lead.strut()
	contentD := append([]float64(nil), rowD...) // before the strut raises them
	for i := range rows {
		if rowH[i] < sh {
			rowH[i] = sh
		}
		if rowD[i] < sd {
			rowD[i] = sd
		}
	}
	// \\[<dim>] in an \array (array.sty \@argarraycr, \@xargarraycr) puts a \vrule of
	// depth \dp\@arstrutbox + <dim> into the row, so the row's depth becomes the
	// MAX of its own and that — not its own plus <dim>. The strut's own depth does
	// not count with it: tectonic gives a row 3.0pt SHORTER for \\[-3pt]. amsmath's aligned and
	// gathered (\math@cr, a \vadjust) add <dim> to the pitch instead; they leave
	// skipInDepth false.
	if o.skipInDepth {
		for i, s := range o.skips {
			if i < len(rows) && s != 0 {
				rowD[i] = gomath.Max(contentD[i], sd+s)
			}
		}
	}
	// rowSep[i] separates row i from row i+1, and the model decides what that is:
	// \jot for the strutted grid (the struts already carry the pitch), TeX's §679
	// interline glue for smallmatrix, a flat gap where no reference measurement has
	// been made. The struts above are applied FIRST, because §679 reads the extents
	// it is given and the strutted model has none to read.
	rowSep := make([]float64, 0, len(rows))
	for i := 0; i+1 < len(rows); i++ {
		g := o.lead.gap(rowD[i], rowH[i+1])
		if i < len(o.skips) && !o.skipInDepth {
			g += o.skips[i]
		}
		rowSep = append(rowSep, g)
	}
	totalH := 0.0
	for i := range rows {
		totalH += rowH[i] + rowD[i]
		if i > 0 {
			totalH += rowSep[i-1]
		}
	}
	// vertical-rule bookkeeping and left margin.
	hasRule := func(g int) bool {
		for _, v := range o.vrules {
			if v == g {
				return true
			}
		}
		return false
	}
	x0 := 0.0
	if hasRule(0) {
		x0 = o.colGap // room for a left-edge rule
	}
	// column start positions and the right edge.
	colStart := make([]float64, ncol)
	x := x0
	for j := 0; j < ncol; j++ {
		colStart[j] = x
		x += colW[j]
		if j < ncol-1 {
			x += gap(j)
		}
	}
	rightEnd := x
	grid := newBox(clsInner)
	axis := e.axis(sty.px)
	grid.h = totalH/2 + axis
	grid.d = totalH/2 - axis
	// draw vertical rules first (behind the cells).
	if len(o.vrules) > 0 {
		rt := e.mc(opentype.FractionRuleThickness, sty.px)
		for _, g := range o.vrules {
			var rx float64
			switch {
			case g <= 0:
				rx = x0 / 2
			case g >= ncol:
				rx = rightEnd + o.colGap/2
			default:
				rx = colStart[g] - gap(g-1)/2
			}
			rule(grid, rx-rt/2, -grid.h, rt, grid.h+grid.d)
		}
	}
	y := -(totalH / 2) - axis
	for i, r := range rows {
		y += rowH[i]
		for j := 0; j < ncol; j++ {
			if j < len(r) && r[j] != nil {
				var off float64
				switch align(j) {
				case alignR:
					off = colW[j] - r[j].w
				case alignC:
					off = (colW[j] - r[j].w) / 2
				}
				place(grid, r[j], colStart[j]+off, y)
			}
		}
		y += rowD[i]
		if i+1 < len(rows) {
			y += rowSep[i]
		}
	}
	gw := rightEnd
	if hasRule(ncol) {
		gw += o.colGap
	}
	grid.w = gw
	return grid
}

// alignedAligns returns the alternating right/left column alignments used by the
// aligned/split environments (rl pairs joined on &).
func alignedAligns(ncol int) []colAlign {
	a := make([]colAlign, ncol)
	for j := range a {
		if j%2 == 0 {
			a[j] = alignR
		} else {
			a[j] = alignL
		}
	}
	return a
}

// alignedGaps gives tight gaps inside each rl pair and wider gaps between pairs.
func alignedGaps(ncol int, px float64) []float64 {
	if ncol <= 1 {
		return nil
	}
	g := make([]float64, ncol-1)
	for j := range g {
		if j%2 == 0 { // between the right and left halves of a pair
			g[j] = float64(px) * 0.17
		} else { // between two pairs
			g[j] = float64(px) * 0.9
		}
	}
	return g
}

// finishEnv lays out a parsed environment's rows according to its kind.
// bl is \baselineskip for cells set at p pixels. This library
// is handed a size and not a leading, so the ratio LaTeX's own size files state for
// \normalsize is used: size10.clo sets \@setfontsize\normalsize\@xpt{12}, i.e.
// 1.2, and \lineskip is 1pt at 10pt. A matrix inside a \footnotesize block has a
// smaller leading than this assumes; correcting that needs the caller to pass one.
func bl(p float64) float64 { return 1.2 * p }

// jot is \jot, the extra leading \openup puts between the rows of a multi-line
// display: 3pt at 10pt (plain TeX's \jot=3pt, used by amsmath's aligned/gathered).
func jot(p float64) float64 { return 0.3 * p }

// cellPx is the pixel size cells were typeset at (script size for smallmatrix).
//
// skips[i] is the \\[<dimen>] after row i, added to the space below that row.
func (e *engine) finishEnv(info envInfo, rows [][]*box, skips []float64, aligns []colAlign, vrules []int, cellPx float64, sty style) *box {
	gridLayout := func(rows [][]*box, o gridOpts, sty style) *box {
		o.skips = skips
		return e.gridLayout(rows, o, sty)
	}
	ncol := 0
	for _, r := range rows {
		if len(r) > ncol {
			ncol = len(r)
		}
	}
	p := float64(cellPx)
	switch info.kind {
	case kindArray:
		return gridLayout(rows, gridOpts{aligns: aligns, colGap: p * 0.5,
			lead: strutLeading{baselineskip: bl(p)}, vrules: vrules, skipInDepth: true}, sty)
	// aligned and gathered take the same grid PLUS \jot: amsmath's \openup\jotlet
	// opens every row of a multi-line display by \jot, 3pt at 10pt (amsmath.sty,
	// \jot is 3pt in plain TeX). Measured against tectonic, both want one row of
	// 12.00pt — the plain strut — and a pitch of 15.00pt, which is 12 + 3 exactly.
	case kindAligned:
		return gridLayout(rows, gridOpts{aligns: alignedAligns(ncol), gaps: alignedGaps(ncol, cellPx),
			colGap: p * 0.5, lead: strutLeading{baselineskip: bl(p), jot: jot(p)}}, sty)
	case kindGathered:
		return gridLayout(rows, gridOpts{colGap: p * 0.6,
			lead: strutLeading{baselineskip: bl(p), jot: jot(p)}}, sty)
	// smallmatrix is the one environment here with NO strut: it sets its own
	// leading in \ex@ and takes §679 interline glue (amsmath.sty:1045-1047,
	// \baselineskip6\ex@ \lineskip1.5\ex@ \lineskiplimit\lineskip).
	//
	// \ex@ is computed at the size in force where the environment opens — the
	// OUTER size, sty.px — and not at the script size its cells are set in: the
	// three \ex@ assignments run before \ialign, and \scriptstyle applies only
	// inside each cell.
	case kindSmall:
		ex := exAt(float64(sty.px))
		// Both horizontal quantities are mu, and mu is 1/18 of the OUTER size, not
		// of the script size the cells are set in — the template's \thickspace and
		// the two \, sit outside the $\m@th\scriptstyle##$ that each cell is.
		// Measured: the gap is 2.7770 and 5/18 x 10 = 2.7778, where 5/18 x 7 would
		// be 1.9444. See #31.
		mu := float64(sty.px) / 18
		grid := gridLayout(rows, gridOpts{colGap: 5 * mu,
			lead: glueLeading{baselineskip: 6 * ex, lineskip: 1.5 * ex, lineskiplimit: 1.5 * ex}}, sty)
		// The environment is an ORD atom on both sides, measured rather than recalled:
		// \ht+\dp is not the witness here, the WIDTH of a neighbourhood is. With
		// \rule{1pt}{1pt} cells, tectonic gives 4.3332 for the environment alone and
		// 5.3332 with a rule set against it on either side — the rule's own 1.0000 and
		// nothing more, so no inter-atom space is inserted at either edge.
		//
		// gridLayout returns clsInner, which is right for a \left…\right subformula
		// and wrong here: \vcenter is an Ord for spacing purposes, and hlist would
		// otherwise charge thin space between each \, and the grid.
		grid.cls = clsOrd
		// \null\, before and \, after (amsmath.sty:1045 and :1052). \null is
		// empty and zero-wide, so what reaches the page is 3mu on each side.
		return e.hlist([]*box{e.kern(3 * mu), grid, e.kern(3 * mu)}, sty)
	default: // matrix family
		grid := gridLayout(rows, gridOpts{colGap: p * 0.6,
			lead: strutLeading{baselineskip: bl(p), stretch: info.stretch}, skipInDepth: true}, sty)
		if info.open == 0 && info.close == 0 {
			return grid
		}
		return e.delimited(grid, info.open, info.close, sty)
	}
}

// document wraps a laid-out box in a padded, baseline-shifted SVG root.
func (e *engine) document(b *box) string {
	pad := 6.0
	w := b.w + 2*pad
	h := b.h + b.d + 2*pad
	var s strings.Builder
	fmt.Fprintf(&s, `<svg xmlns="http://www.w3.org/2000/svg" width="%s" height="%s" viewBox="0 0 %s %s">`,
		ftoa(w), ftoa(h), ftoa(w), ftoa(h))
	fmt.Fprintf(&s, `<g fill="currentColor" transform="translate(%s,%s)">%s</g>`,
		ftoa(pad), ftoa(pad+b.h), b.String())
	s.WriteString(`</svg>`)
	return s.String()
}

// documentTight is document without the cosmetic padding: the baseline sits at
// y=b.h, the viewBox is exactly the box's advance width × (height+depth). It
// backs RenderSVGMetrics so callers get a box whose reported Metrics match the
// SVG one-to-one and whose baseline can be aligned with surrounding text.
func (e *engine) documentTight(b *box) string {
	w, h := b.w, b.h+b.d
	var s strings.Builder
	fmt.Fprintf(&s, `<svg xmlns="http://www.w3.org/2000/svg" width="%s" height="%s" viewBox="0 0 %s %s">`,
		ftoa(w), ftoa(h), ftoa(w), ftoa(h))
	fmt.Fprintf(&s, `<g fill="currentColor" transform="translate(%s,%s)">%s</g>`,
		ftoa(0), ftoa(b.h), b.String())
	s.WriteString(`</svg>`)
	return s.String()
}

// ftoa formats a float with up to three decimals and no trailing zeros.
func ftoa(v float64) string {
	if v == 0 {
		return "0"
	}
	s := strings.TrimRight(fmt.Sprintf("%.3f", v), "0")
	return strings.TrimSuffix(s, ".")
}

// displayOperator grows a large operator for display style. TeX does it by walking
// one step up the font's charlist:
//
//	if (cur_style<text_style)and(char_tag(cur_i)=list_tag) then {make it larger}
//	  begin c:=rem_byte(cur_i); …; character(nucleus(q)):=c; end   tex.web:14685-14691
//
// An OpenType MATH font says the same thing with two pieces: the glyph's vertical
// MathVariants, and MathConstants' DisplayOperatorMinHeight — "the minimum height
// required for a glyph in display style to be considered a display-style large
// operator". So the variant to take is the first one that reaches that height.
//
// Without this a display \int was set at its inline size: measured against tectonic
// on \[ \int_0^\infty e^{-x^2}\,dx \], the integral sign came out 28px tall at 200dpi
// where the reference sets it at 62px — less than half (go-tex/math#…, reported from
// the go-tex playground).
//
// An operator that ALREADY reaches that height is left alone: it qualifies as a
// display-style large operator as it stands, so hunting a variant could only
// return a different glyph for no reason. The same test covers a MATH table that
// omits the constant — MathConstant then reports 0, and no box has a negative
// height, so the base is kept rather than swapped for the first variant.
func (e *engine) displayOperator(r rune, px float64, cls atomClass, base *box) *box {
	target := e.mc(opentype.DisplayOperatorMinHeight, px)
	if base.h+base.d >= target {
		return base
	}
	return e.stretchVertical(r, target, px, cls)
}
