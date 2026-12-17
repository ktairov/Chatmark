// Copyright (c) the go-tex/math authors.
// SPDX-License-Identifier: BSD-3-Clause

package math

import (
	"fmt"
	"strconv"
	"strings"
)

// ── tokens ──────────────────────────────────────────────────────────────────

type tokenKind uint8

const (
	tChar   tokenKind = iota // a single rune
	tCtrl                    // a control sequence \name (or control symbol)
	tSup                     // ^
	tSub                     // _
	tLBrace                  // {
	tRBrace                  // }
	tAmp                     // & (matrix column separator)
	tPrime                   // ' (prime)
)

type token struct {
	kind tokenKind
	text string
	r    rune
}

func tokenize(s string) []token {
	var out []token
	rs := []rune(s)
	// Text-mode spans. amstext.sty typesets \text's argument in an \hbox in TEXT mode,
	// where a space is interword glue (an hbox keeps it, leading and trailing too);
	// maths mode discards it. This layer reads \text as an alphabet switch, so the
	// tokenizer is where the span is known: inside the braces that follow \text, \mbox,
	// \hbox, \textrm or \textnormal a run of blanks becomes ONE control space — the 6mu
	// (a third of an em) that is cmr10's interword space — except between a pair of $,
	// which is maths again.
	var (
		pendingText bool // the last control word was a text wrapper; its { is next
		textDepth   int  // brace depth at which the open text span closes; 0 = none
		depth       int
		mathIn      bool // inside a nested $…$ of a text span
		lastSpace   bool // the previous token was the space this span emitted
	)
	for i := 0; i < len(rs); {
		c := rs[i]
		if c != ' ' && c != '\t' && c != '\n' {
			lastSpace = false
			if c != '{' && c != '\\' && c != '%' {
				pendingText = false
			}
		}
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			// A blank after a control WORD ends the word and is not a space (TeXbook ch. 8).
			afterWord := len(out) > 0 && out[len(out)-1].kind == tCtrl && isCtrlLetter([]rune(out[len(out)-1].text)[0])
			if textDepth > 0 && !mathIn && !lastSpace && !afterWord {
				out = append(out, token{kind: tCtrl, text: " "})
				lastSpace = true
			}
			i++
			continue
		case c == '%':
			// latex.ltx:153 is \catcode`\%=14 — % is a COMMENT, to the end of the line.
			//
			// ⛔ It was being TYPESET, comment text and all: "a%commentaire\nb" measured
			// 237.00 wide against "ab"'s 35.00 at 32px. Two hundred points of wrong ink
			// with nothing dropped, so no channel could report it — the same blind spot a
			// bare $ sat in. A literal percent is \%, which the symbol table serves.
			//
			// TeX also swallows the newline and any leading whitespace on the next line;
			// here the spaces are skipped above anyway, so stopping at the newline is
			// enough.
			for i < len(rs) && rs[i] != '\n' {
				i++
			}
		case c == '~':
			// latex.ltx:306 is \catcode`\~=\active, and the active ~ is \nobreakspace
			// (latex.ltx:6621) — a non-breaking INTERWORD SPACE, not a tilde.
			//
			// ⛔ It was set as a tilde glyph: "a~b" measured 53.00 against "ab"'s 35.00.
			// Emitting the control space makes it the 6mu the space table already gives
			// \␣, which is what an interword space is in maths. A literal tilde is
			// \textasciitilde or \sim, neither of which this touches.
			out = append(out, token{kind: tCtrl, text: " "})
			i++
		case c == '^':
			out = append(out, token{kind: tSup})
			i++
		case c == '_':
			out = append(out, token{kind: tSub})
			i++
		case c == '{':
			depth++
			if pendingText && textDepth == 0 {
				textDepth = depth
			}
			pendingText = false
			out = append(out, token{kind: tLBrace})
			i++
		case c == '}':
			if depth == textDepth {
				textDepth, mathIn = 0, false
			}
			depth--
			out = append(out, token{kind: tRBrace})
			i++
		case c == '&':
			out = append(out, token{kind: tAmp})
			i++
		case c == '\'':
			out = append(out, token{kind: tPrime})
			i++
		case c == '\\':
			i++
			start := i
			wasText := pendingText // \text\bgroup … \egroup: \bgroup IS the brace
			pendingText = false
			if i < len(rs) && !isCtrlLetter(rs[i]) { // control symbol like \{ \\ \, \|
				i++
				out = append(out, token{kind: tCtrl, text: string(rs[start:i])})
				continue
			}
			for i < len(rs) && isCtrlLetter(rs[i]) {
				i++
			}
			// latex.ltx:115 is a single line: \let\bgroup={ \let\egroup=}. They are
			// not macros that expand to braces, they ARE the brace tokens — an
			// implicit character token, indistinguishable from { and } everywhere a
			// group is read. So they belong here, in the scanner, and not in the
			// symbol table or the macro list: emitting the brace token is what \let
			// does, and every construct that reads a group then works unchanged.
			//
			// 446 equations over 3 papers of a 999-paper census refused on \bgroup
			// alone (go-tex/engine#466). A paper writes them where a brace would be
			// eaten by an argument scan — \hbox\bgroup … \egroup — and one unknown
			// command drops the whole formula.
			switch string(rs[start:i]) {
			case "bgroup":
				depth++
				if wasText && textDepth == 0 {
					textDepth = depth
				}
				out = append(out, token{kind: tLBrace})
				i = skipBlanks(rs, i) // a blank after a control word ends the word
				continue
			case "egroup":
				if depth == textDepth {
					textDepth, mathIn = 0, false
				}
				depth--
				out = append(out, token{kind: tRBrace})
				i = skipBlanks(rs, i)
				continue
			case "text", "textrm", "textnormal", "mbox", "hbox":
				pendingText = true
			}
			out = append(out, token{kind: tCtrl, text: string(rs[start:i])})
		default:
			if c == '$' && textDepth > 0 {
				mathIn = !mathIn
			}
			out = append(out, token{kind: tChar, text: string(c), r: c})
			i++
		}
	}
	return out
}

// skipBlanks returns the index of the first rune at or after i that is not a blank.
func skipBlanks(rs []rune, i int) int {
	for i < len(rs) && (rs[i] == ' ' || rs[i] == '\t' || rs[i] == '\n') {
		i++
	}
	return i
}

// isCtrlLetter reports whether r may appear in a control WORD. TeX reads a control
// word as a run of category-11 letters, and LaTeX makes @ a letter in package and
// class code (\makeatletter) — so \the@inst and \@ifundefined are ONE control
// sequence each, and a caller that resolves macros by name (go-tex/engine) can only
// find them if they arrive whole. Splitting \the@inst into \the and @inst reported
// an unknown \the, which no macro table has.
//
// A caller writes every control sequence with a trailing space (that is what this
// package's own source strings do), so a name never bleeds into what follows it:
// "\\@ x" stays \@ then x.
func isCtrlLetter(r rune) bool { return isLetter(r) || r == '@' }

func isLetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// resolveConditionals evaluates \ifmmode at the token level. This renderer is
// always in math mode, so \ifmmode is always true: keep the true branch, drop the
// \else branch, and remove the \ifmmode/\else/\fi markers (handling nesting). A
// stray \else/\fi is dropped. Dual text/math macros reach the math source through
// the engine's macro resolver — e.g. \ensuremath's \ifmmode#1\else$#1$\fi — and
// without this go-tex/math would fail on the unknown \ifmmode and drop the whole
// equation.
func resolveConditionals(toks []token) []token {
	out := make([]token, 0, len(toks))
	for i := 0; i < len(toks); {
		t := toks[i]
		if t.kind == tCtrl && t.text == "ifmmode" {
			depth, elseAt, fiAt := 0, -1, -1
			for j := i + 1; j < len(toks); j++ {
				if toks[j].kind != tCtrl {
					continue
				}
				switch toks[j].text {
				case "ifmmode":
					depth++
				case "else":
					if depth == 0 && elseAt == -1 {
						elseAt = j
					}
				case "fi":
					if depth > 0 {
						depth--
					} else {
						fiAt = j
					}
				}
				if fiAt != -1 {
					break
				}
			}
			trueEnd := fiAt
			if elseAt != -1 {
				trueEnd = elseAt
			}
			if trueEnd < 0 {
				trueEnd = len(toks) // unterminated: take the rest as the true branch
			}
			out = append(out, resolveConditionals(toks[i+1:trueEnd])...)
			if fiAt >= 0 {
				i = fiAt + 1
			} else {
				i = len(toks)
			}
			continue
		}
		if t.kind == tCtrl && (t.text == "else" || t.text == "fi") {
			i++ // stray conditional marker
			continue
		}
		out = append(out, t)
		i++
	}
	return out
}

func tokenText(t token) string {
	switch t.kind {
	case tCtrl:
		return "\\" + t.text
	case tRBrace:
		return "}"
	case tSup:
		return "^"
	case tSub:
		return "_"
	case tAmp:
		return "&"
	case tPrime:
		return "'"
	default:
		return t.text
	}
}

// ── parsing ─────────────────────────────────────────────────────────────────

type stopMode uint8

const (
	stopEnd      stopMode = iota // only end of input
	stopBrace                    // stop at }
	stopRight                    // stop at \right
	stopCell                     // stop at & \\ or \end (matrix cell)
	stopStackRow                 // stop at \\ or } (a \substack line)
	stopOver                     // stop at \over (\buildrel's delimited argument)
)

// atStop reports whether toks begins with a terminator for the given mode.
func atStop(toks []token, stop stopMode) bool {
	if len(toks) == 0 {
		return true
	}
	t := toks[0]
	switch stop {
	case stopBrace:
		return t.kind == tRBrace
	case stopRight:
		return t.kind == tCtrl && t.text == "right"
	case stopOver:
		return t.kind == tCtrl && t.text == "over"
	case stopCell:
		return t.kind == tAmp || (t.kind == tCtrl && (t.text == `\` || t.text == "end"))
	case stopStackRow:
		return t.kind == tRBrace || (t.kind == tCtrl && t.text == `\`)
	default:
		return false
	}
}

// parseList lays out a run of atoms (each with optional scripts/limits/primes)
// into an hlist, stopping (without consuming) at the terminator for stop.
func (e *engine) parseList(toks []token, sty style, stop stopMode) (*box, []token, error) {
	var items []*box
	// A maths-mode DELIMITER met inside a maths source — a bare $, or \( \) \[ \] —
	// is not an atom. It is there because the engine lifted TEXT-mode content into a
	// string this layer reads as maths: \scalebox{0.5}{$a+b$} and
	// \raisebox{-2pt}{\text{\tiny$\bm\rightarrow$}} are both real corpus forms, and in
	// the document the wrapper's argument genuinely IS text mode, where $ opens maths.
	//
	// latex.ltx says so exactly: \( is \relax\ifmmode\@badmath\else$\fi (11298) and
	// \[ is the same with $$ (11302). Outside maths they open maths; inside, LaTeX
	// errors. Here the source has already entered maths, so the delimiter is redundant
	// and consuming it is what keeps the content.
	//
	// ⛔ Two things were wrong before, and only one of them was reported:
	//
	//	\( reached the layer as an unknown COMMAND and dropped the formula — 112
	//	equations over 10 papers of a 999-paper census (go-tex/engine#466), 10 of the 10
	//	writing it in their own .tex.
	//
	//	a bare $ was typeset as a DOLLAR GLYPH. $a+b$ measured 104.22 wide against
	//	a+b's 72.22 — 32pt of spurious ink, silently, which no census can see because
	//	nothing was dropped. A literal dollar is \$, which the symbol table already
	//	serves.
	//
	// textAlpha carries the text alphabet across a nested pair: \text is an ALPHABET
	// switch in this layer, not a mode escape, so a $ inside one must return to maths
	// for its span and the closing $ must put the alphabet back. \text{a$b$c} sets a
	// and c in the text face and b in maths italic, which is what the document means.
	var textAlpha func(rune) rune
	for {
		// The terminator is tested BEFORE the control-word switch below, because
		// \over appears in both: as stopOver's delimiter and as the infix fraction
		// operator. Tested after, the fraction case would fire first and swallow
		// \buildrel's delimiter — which is why this check is here and not only at
		// the foot of the loop.
		if stop == stopOver && atStop(toks, stop) {
			return e.hlist(items, sty), toks, nil
		}
		// A nested maths delimiter: consume it, and swap the alphabet as described above.
		if len(toks) > 0 {
			isDelim := false
			if toks[0].kind == tChar && toks[0].r == '$' {
				isDelim = true
			} else if toks[0].kind == tCtrl {
				switch toks[0].text {
				case "(", ")", "[", "]":
					isDelim = true
				}
			}
			if isDelim {
				if sty.alpha != nil {
					textAlpha, sty.alpha = sty.alpha, nil
				} else if textAlpha != nil {
					sty.alpha, textAlpha = textAlpha, nil
				}
				toks = toks[1:]
				continue
			}
		}
		// style switches apply to the remainder of the list.
		if len(toks) > 0 && toks[0].kind == tCtrl {
			switch toks[0].text {
			case "displaystyle":
				sty.display, sty.spacious, toks = true, true, toks[1:]
				continue
			case "textstyle":
				sty.display, toks = false, toks[1:]
				continue
			case "scriptstyle":
				sty.px, sty.display, sty.spacious, toks = e.scriptSize(sty.px), false, false, toks[1:]
				// \scriptstyle IS script style: its glyphs are the ssty alternates.
				if sty.level < 1 {
					sty.level = 1
				}
				continue
			case "limits", "nolimits", "displaylimits",
				"normalfont", "rmfamily", "sffamily", "ttfamily", "bfseries", "mdseries",
				"itshape", "slshape", "scshape", "upshape", "em", "normalcolor",
				"normalsize", "small", "footnotesize", "scriptsize", "tiny",
				"large", "Large", "LARGE", "huge", "Huge",
				"par", "relax", "protect", "leavevmode", "noindent", "ignorespaces":
				// Text-mode font/size/mode switches, paragraph no-ops and
				// script-placement modifiers that reach the maths layer through macro
				// expansion. They carry no glyph and take no argument, so they must be
				// transparent — an unrecognised one used to drop the whole equation
				// (arXiv census: \normalfont 127, \par 55 dropped groups).
				//
				// ⛔ They USED to be handled in parseControl, returning
				// newBox(clsOrd) — and an empty ORDINARY ATOM is not nothing. The
				// spacing machinery counts it, so all ten of \relax, \protect,
				// \leavevmode, \noindent, \ignorespaces, \par, \normalfont,
				// \normalcolor, \limits and \nolimits made "a+X b" set differently
				// from "a+b": Bin followed by an empty Ord instead of Bin followed by
				// b. Those equations rendered, with the wrong inter-atom space, which
				// is why no test and no page count had ever objected.
				//
				// Found by the byte-equality test written for the penalties below,
				// which caught the same mistake in its own first draft.
				toks = toks[1:]
				continue
			case "mathchoice":
				// ⛔ A selected branch that is EMPTY must produce no atom at all, not an
				// empty one: the spacing machinery counts an empty Ord, which is the same
				// defect the penalties below carry a long comment about. And empty
				// branches are the common case, not an edge one — amsmath's own \intkern@
				// is \mathchoice{\mkern-3mu}{}{}{} and a corpus paper writes
				// \mathchoice{}{}{\mskip-0.5mu}{\mskip-1mu}, so three of four branches
				// are empty in each.
				//
				// Only the empty case is handled here. A non-empty branch falls through to
				// parseControl so that a following script still attaches to it —
				// \mathchoice{a}{b}{c}{d}^2 puts the 2 on the chosen body.
				if rest, empty := e.mathchoiceEmptyBranch(toks[1:], sty); empty {
					toks = rest
					continue
				}
			case "allowbreak", "nobreak", "break":
				// latex.ltx:598-600, three consecutive lines, all pure penalties:
				//
				//   \def\break{\penalty-\@M}      forced      (-10000)
				//   \def\nobreak{\penalty \@M}    forbidden   (+10000)
				//   \def\allowbreak{\penalty \z@} permitted   (0)
				//
				// A penalty carries no ink and no width; it is a hint to the line
				// breaker. THIS LAYER DOES NOT BREAK FORMULAS — it lays one
				// horizontal list into one SVG — so a penalty is not something it
				// discards, it is something it cannot express.
				//
				// ⛔ It belongs HERE and not among parseControl's transparent
				// commands, which return newBox(clsOrd): an empty ORDINARY ATOM is
				// not nothing. The spacing machinery counts it, so "a+\allowbreak b"
				// came out different from "a+b" — Bin followed by an empty Ord
				// instead of Bin followed by b. Consuming the token and continuing
				// emits no atom at all, which is byte-identical by construction, and
				// a test asserts exactly that.
				//
				// If formula breaking is ever added, these three become real
				// breakpoints and this case must go, not grow.
				//
				// \allowbreak alone is 274 equations over 15 papers of a 999-paper
				// census (go-tex/engine#466), and unusually for that census all 15
				// write it in their OWN .tex rather than inherit it from a class. The
				// other two are not in the census; they are here because they are the
				// same fact on the two neighbouring lines of the same file.
				toks = toks[1:]
				continue
			case "rm", "bf", "it", "sf", "tt", "cal", "sl":
				// Declarative, group-scoped font switches (\rm, \bf, …): they alter
				// the active alphabet for the REST of the current {…} group, unlike
				// \mathrm{…} which takes a single argument. Because parseList runs
				// afresh for each brace group and receives its style by value, the
				// switch neither leaks past the closing brace nor into sibling
				// groups — exactly TeX's scoping. \sl (slanted) has no dedicated
				// Unicode math alphabet in the MATH font, so it is approximated by
				// math italic.
				sty.alpha, toks = fontSwitch[toks[0].text], toks[1:]
				continue
			case "over", "atop", "choose":
				// Plain-TeX infix fraction operators: everything already parsed in this
				// group is the numerator, everything after (to the group's end) the
				// denominator. \over has a rule, \atop none, \choose is \atop in parens.
				num := e.hlist(items, sty)
				den, rest, err := e.parseList(toks[1:], sty, stop)
				if err != nil {
					return nil, nil, err
				}
				var b *box
				switch toks[0].text {
				case "over":
					b = e.fraction(num, den, sty)
				case "atop":
					b = e.binom(num, den, sty)
				default: // choose
					b = e.fracDelimited(e.binom(num, den, sty), '(', ')', sty)
				}
				return b, rest, nil
			}
		}
		if atStop(toks, stop) {
			return e.hlist(items, sty), toks, nil
		}
		var nuc *box
		var cls atomClass
		var isOp bool
		if k := toks[0].kind; k == tSup || k == tSub || k == tPrime {
			// A script or prime with no preceding nucleus — e.g. $^1$ (a footnote or
			// citation mark) or a leading prime. TeX attaches it to an empty nucleus
			// rather than erroring; the script loop below consumes the ^/_/' tokens.
			nuc, cls, isOp = newBox(clsOrd), clsOrd, false
		} else if c, ok := collapsedGroup(toks); ok {
			// tex.web §1186 (math_group): a group whose list is one ord noad with
			// empty scripts is replaced by that noad's nucleus, so the scripts
			// that follow {I} take the character rule (shift_up = 0), not the
			// composite one that applies sup_drop. Done here, for a nucleus
			// that carries scripts, because that is where the rule is visible.
			nuc, cls = e.mustGlyphIn(mapAlpha(mathChar(c), sty), sty, clsOrd), clsOrd
			toks = toks[3:]
		} else {
			var rest []token
			var err error
			nuc, cls, isOp, rest, err = e.parseAtom(toks, sty)
			if err != nil {
				return nil, nil, err
			}
			toks = rest
		}
		nuc.cls = cls

		// scripts and primes
		var sup, sub *box
		nprime := 0
		for len(toks) > 0 && (toks[0].kind == tSup || toks[0].kind == tSub || toks[0].kind == tPrime) {
			switch toks[0].kind {
			case tPrime:
				nprime++
				toks = toks[1:]
			case tSup:
				b, r, err := e.parseGroupArg(toks[1:], sty.script(e))
				if err != nil {
					return nil, nil, err
				}
				sup, toks = b, r
			case tSub:
				b, r, err := e.parseGroupArg(toks[1:], sty.script(e))
				if err != nil {
					return nil, nil, err
				}
				sub, toks = b, r
			}
		}
		if nprime > 0 {
			pb := e.primeBox(nprime, sty.script(e))
			if sup == nil {
				sup = pb
			} else {
				sup = e.hlist([]*box{pb, sup}, sty.script(e))
			}
		}
		if sup != nil || sub != nil {
			if isOp && sty.display {
				nuc = e.attachLimits(nuc, sup, sub, sty)
			} else {
				nuc = e.attachScripts(nuc, sup, sub, sty)
			}
		}
		items = append(items, nuc)
	}
}

// collapsedGroup reports the character of a {c} group that is followed by a
// script or prime, the case tex.web §1186 turns into the bare character.
func collapsedGroup(toks []token) (rune, bool) {
	if len(toks) >= 4 && toks[0].kind == tLBrace && toks[1].kind == tChar && toks[2].kind == tRBrace &&
		charClass(toks[1].r) == clsOrd {
		if k := toks[3].kind; k == tSup || k == tSub || k == tPrime {
			return toks[1].r, true
		}
	}
	return 0, false
}

// parseGroupArg parses one atom or {group} as an argument (for scripts, \frac,
// accents, …), returning its box.
func (e *engine) parseGroupArg(toks []token, sty style) (*box, []token, error) {
	b, _, _, rest, err := e.parseAtom(toks, sty)
	return b, rest, err
}

// parseAtom parses one nucleus and returns (box, class, isBigOp, remaining).
func (e *engine) parseAtom(toks []token, sty style) (*box, atomClass, bool, []token, error) {
	if len(toks) == 0 {
		return nil, 0, false, nil, fmt.Errorf("texmath: expected an atom")
	}
	t := toks[0]
	switch t.kind {
	case tLBrace:
		b, rest, err := e.parseList(toks[1:], sty, stopBrace)
		if err != nil {
			return nil, 0, false, nil, err
		}
		if len(rest) == 0 || rest[0].kind != tRBrace {
			return nil, 0, false, nil, fmt.Errorf("texmath: missing }")
		}
		return b, clsOrd, false, rest[1:], nil
	case tRBrace, tSup, tSub, tAmp, tPrime:
		return nil, 0, false, nil, fmt.Errorf("texmath: unexpected %q", tokenText(t))
	case tCtrl:
		return e.parseControl(t.text, toks[1:], sty)
	default: // tChar
		r := mapAlpha(mathChar(t.r), sty)
		b := e.mustGlyphIn(r, sty, clsOrd)
		return b, charClass(t.r), false, toks[1:], nil
	}
}

// parseControl handles a control sequence (name already stripped of backslash).
func (e *engine) parseControl(name string, toks []token, sty style) (*box, atomClass, bool, []token, error) {
	switch name {
	case "frac", "tfrac", "dfrac":
		fsty := sty
		if name == "dfrac" {
			fsty.display = true
		} else if name == "tfrac" {
			fsty.display = false
		}
		num, r1, err := e.parseGroupArg(toks, fsty.fracInner(e))
		if err != nil {
			return nil, 0, false, nil, err
		}
		den, r2, err := e.parseGroupArg(r1, fsty.fracInner(e))
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.fraction(num, den, fsty), clsInner, false, r2, nil
	case "sqrt":
		var index *box
		rest := toks
		if len(rest) > 0 && rest[0].kind == tChar && rest[0].r == '[' {
			// The degree is set in scriptSCRIPT style, not script:
			// "\setbox\rootbox\hbox{$\m@th\scriptscriptstyle{#1}$}" (latex.ltx:11187).
			ib, r, err := e.parseUntilBracket(rest[1:], sty.scriptScript(e))
			if err != nil {
				return nil, 0, false, nil, err
			}
			index, rest = ib, r
		}
		body, r, err := e.parseGroupArg(rest, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.radical(body, index, sty), clsOrd, false, r, nil
	case "xrightarrow", "xleftarrow", "xleftrightarrow", "xRightarrow", "xLeftarrow",
		"xLeftrightarrow", "xhookrightarrow", "xhookleftarrow", "xmapsto",
		"xrightharpoonup", "xrightharpoondown", "xleftharpoonup", "xleftharpoondown":
		// Extensible arrow \xxx[under]{over}: a shaft stretched to the labels, the
		// required {over} above and the optional [under] below, both at script size.
		leftHead, rightHead, hooked, mapsto, _ := xArrowSpec(name)
		ssty := sty.script(e)
		var sub *box
		rest := toks
		if len(rest) > 0 && rest[0].kind == tChar && rest[0].r == '[' {
			ub, r, err := e.parseUntilBracket(rest[1:], ssty)
			if err != nil {
				return nil, 0, false, nil, err
			}
			sub, rest = ub, r
		}
		sup, r, err := e.parseGroupArg(rest, ssty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.xArrow(sup, sub, leftHead, rightHead, hooked, mapsto, ssty), clsRel, false, r, nil
	case "left":
		open, rest, err := e.readDelim(toks)
		if err != nil {
			return nil, 0, false, nil, err
		}
		inner, r1, err := e.parseList(rest, sty, stopRight)
		if err != nil {
			return nil, 0, false, nil, err
		}
		if len(r1) == 0 {
			return nil, 0, false, nil, fmt.Errorf(`texmath: \left without \right`)
		}
		close, r2, err := e.readDelim(r1[1:]) // skip \right
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.delimited(inner, open, close, sty), clsInner, false, r2, nil
	case "middle":
		// \middle<delim> inside \left…\right renders a delimiter sized to the fence.
		// Exact fence-matching would need the surrounding height (a second pass); a
		// fixed \Big-scale stretch keeps the equation rendering instead of dropping
		// the whole \left…\middle…\right expression (a common set-builder failure).
		d, rest, err := e.readDelim(toks)
		if err != nil {
			return nil, 0, false, nil, err
		}
		b := e.axisCentre(e.stretchVertical(d, 1.8*float64(sty.px), sty.px, clsRel), sty.px)
		return b, clsRel, false, rest, nil
	case "overline":
		b, r, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.overline(b, sty), clsOrd, false, r, nil
	case "underline":
		b, r, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.underline(b, sty), clsOrd, false, r, nil
	case "overrightarrow", "overleftarrow", "overleftrightarrow", "vv":
		// stretchy arrow accent (vector notation); \vv is esvect's \overrightarrow.
		b, r, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		left := name == "overleftarrow" || name == "overleftrightarrow"
		right := name != "overleftarrow"
		return e.overArrow(b, left, right, sty), clsOrd, false, r, nil
	case "text", "textrm", "textnormal", "mbox", "hbox", "mathrm", "mathbf", "mathbb", "mathds", "mathbbm", "mathbbmss", "mathbbb", "amsmathbb", "mathcal", "mathscr", "EuScript", "mathfrak", "mathsf", "mathtt", "mathit", "boldsymbol", "bm",
		"mathbfit", "mathbold", "mathsfit", "mathsans", "mathsfbfit", "mathboldsans":
		asty := sty
		asty.alpha = alphabetFor(name)
		switch name {
		case "boldsymbol", "bm":
			// Only these switch the bold math version (amsbsy.dtx \mathversion{bold},
			// bm.dtx); \mathbfit and \mathbold are isomath alphabets.
			asty.bold = boldVersion
		case "mathbfit", "mathbold":
			asty.bold = boldItalicAlphabet
		case "mathrm":
			// In the bold math version \mathrm is bold roman (bm.dtx: \bm{\mathrm{g}}).
			if sty.bold == boldVersion {
				asty.alpha = alphabetFor("mathbf")
			}
		}
		b, r, err := e.parseGroupArg(toks, asty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return b, clsOrd, false, r, nil
	case "ensuremath":
		// \ensuremath{x}: this renderer is always in math, so just typeset x.
		b, r, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return b, clsOrd, false, r, nil
	case "mathbin", "mathrel", "mathord", "mathop", "mathopen", "mathclose", "mathpunct", "mathinner":
		// atom-class wrappers: typeset the argument, forcing its spacing class.
		b, r, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return b, mathClassFor(name), name == "mathop" && sty.display, r, nil
	case "boxed":
		b, r, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.boxed(b, sty), clsOrd, false, r, nil
	case "underbrace", "overbrace":
		b, r, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.brace(b, name == "overbrace", sty), clsOp, false, r, nil
	case "mathchoice":
		return e.parseMathchoice(toks, sty)
	case "ooalign":
		return e.parseOoalign(toks, sty)
	case "hidewidth":
		// \hskip\hideskip = −1000pt plus 1fill (latex.ltx:492,615). Outside an alignment it
		// has no meaning this layer can give it: the negative width is absorbed by the
		// infinite stretch against the column's edge, and there is no column here. It is
		// CONSUMED rather than turned into a −1000pt kern, which would move the rest of the
		// formula a foot to the left. Inside \ooalign it is read by stripHidewidth, which
		// never lets it reach this case.
		return newBox(clsOrd), clsOrd, false, toks, nil
	case "mkern", "mskip":
		return e.parseMuKern(name, toks, sty)
	case "raisebox":
		return e.parseRaisebox(toks, sty)
	case "vcenter":
		b, r, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.vcenter(b, sty.px), clsOrd, false, r, nil
	case "rule":
		return e.parseRule(toks, sty)
	case "phantom", "hphantom", "vphantom":
		b, r, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.phantom(b, name), clsOrd, false, r, nil
	case "mathstrut":
		// latex.ltx:11200: \DeclareRobustCommand\mathstrut{\vphantom(}. Not a no-op
		// — a phantom ( has the height and depth of a parenthesis and zero width, so
		// it sets a minimum vertical extent for the list it sits in. Dropping it
		// would be invisible on a single symbol and wrong wherever it does its job.
		//
		// 45 equations over 2 papers. It takes no argument, unlike \vphantom, which
		// is why it cannot simply join the case below.
		return e.phantom(e.mustGlyph('(', sty.px, clsOrd), "vphantom"), clsOrd, false, toks, nil
	case "smash", "smashoperator":
		// \smash[t|b]{x} typesets x with its height and/or depth suppressed. The
		// vertical trim is not modelled here, but the CONTENT must render rather than
		// be dropped (census: \smash 32). Skip an optional [t]/[b], keep the body.
		rest := toks
		if len(rest) > 0 && rest[0].kind == tChar && rest[0].r == '[' {
			_, r, err := e.parseUntilBracket(rest[1:], sty)
			if err != nil {
				return nil, 0, false, nil, err
			}
			rest = r
		}
		b, r, err := e.parseGroupArg(rest, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return b, clsOrd, false, r, nil
	case "ket", "bra", "braket", "norm", "abs", "Set", "set", "abs*", "norm*":
		// braket / physics notation (used via package, so unresolved by the engine's
		// macro pass): wrap the argument in the standard delimiters.
		a, r, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		open, close := braketDelims(name)
		return e.braWrap(open, close, a, sty), clsInner, false, r, nil
	case "ketbra":
		x, r1, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		y, r2, err := e.parseGroupArg(r1, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.hlist([]*box{e.braWrap('|', '⟩', x, sty), e.braWrap('⟨', '|', y, sty)}, sty), clsInner, false, r2, nil
	case "begin":
		return e.parseEnv(toks, sty)
	case "operatorname":
		// \operatorname{name} sets name upright with operator spacing; the starred
		// form \operatorname*{name} sets sub/superscripts as limits in display.
		star := false
		if len(toks) > 0 && toks[0].kind == tChar && toks[0].r == '*' {
			star, toks = true, toks[1:]
		}
		name, rest, err := readOpName(toks)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.opName(name, clsOp, sty), clsOp, star && sty.display, rest, nil
	case "bmod":
		// Binary "mod" operator (\bmod): "mod" set upright with binary spacing.
		return e.opName("mod", clsBin, sty), clsBin, false, toks, nil
	case "pmod":
		n, rest, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.modBox('(', ')', "mod", n, sty), clsOrd, false, rest, nil
	case "mod":
		n, rest, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.modBox(0, 0, "mod", n, sty), clsOrd, false, rest, nil
	case "pod":
		n, rest, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.modBox('(', ')', "", n, sty), clsOrd, false, rest, nil
	case "genfrac":
		// \genfrac{left}{right}{thickness}{style}{num}{den} (amsmath.sty:245-250):
		//
		//	\edef\@tempb{\@nx\@genfrac\@mathstyle{#4}%
		//	  \csname @@\ifx @#3@over\else above\fi
		//	  \ifx\@tempa\@empty \else withdelims\fi\endcsname}
		//
		// so an EMPTY thickness means \over — the font's own rule — and any other
		// means \above that thickness, 0pt being no rule at all. That is how \binom
		// itself is defined: \genfrac()\z@{} (amsmath.sty:240). The style argument is
		// TeX's digit — 0 display, 1 text, 2 script, 3 scriptscript — and empty keeps
		// the style in force.
		//
		// A non-zero explicit thickness draws the font's rule rather than that exact
		// width: the rule is drawn by fraction(), which takes its thickness from the
		// font's MATH table.
		left, r1, err := e.readOptionalDelim(toks)
		if err != nil {
			return nil, 0, false, nil, err
		}
		right, r2, err := e.readOptionalDelim(r1)
		if err != nil {
			return nil, 0, false, nil, err
		}
		thick, r3 := readArgText(r2)
		mstyle, r4 := readArgText(r3)
		fsty := sty
		switch mstyle {
		case "0":
			fsty.display = true
		case "1":
			fsty.display = false
		case "2", "3":
			fsty = fsty.script(e)
		}
		num, r5, err := e.parseGroupArg(r4, fsty.fracInner(e))
		if err != nil {
			return nil, 0, false, nil, err
		}
		den, r6, err := e.parseGroupArg(r5, fsty.fracInner(e))
		if err != nil {
			return nil, 0, false, nil, err
		}
		var inner *box
		if isZeroThickness(thick) {
			inner = e.binom(num, den, fsty)
		} else {
			inner = e.fraction(num, den, fsty)
		}
		if left != 0 || right != 0 {
			inner = e.fracDelimited(inner, left, right, fsty)
		}
		return inner, clsInner, false, r6, nil
	case "binom", "dbinom", "tbinom", "choose":
		fsty := sty
		if name == "dbinom" {
			fsty.display = true
		} else if name == "tbinom" {
			fsty.display = false
		}
		num, r1, err := e.parseGroupArg(toks, fsty.fracInner(e))
		if err != nil {
			return nil, 0, false, nil, err
		}
		den, r2, err := e.parseGroupArg(r1, fsty.fracInner(e))
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.fracDelimited(e.binom(num, den, fsty), '(', ')', fsty), clsInner, false, r2, nil
	case "overset", "underset", "stackrel":
		// \overset{top}{base} (and \stackrel) put a small box above the base;
		// \underset{bottom}{base} below it.
		extra, r1, err := e.parseGroupArg(toks, sty.script(e))
		if err != nil {
			return nil, 0, false, nil, err
		}
		base, r2, err := e.parseGroupArg(r1, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		cls := clsOrd
		if name == "stackrel" {
			cls = clsRel
		}
		return e.overUnder(base, extra, name != "underset", sty), cls, false, r2, nil
	case "buildrel":
		// \buildrel <top> \over <base> — plain TeX's spelling of \stackrel, with the
		// top argument delimited by \over instead of braced
		// (latex.ltx:11228, \def\buildrel#1\over#2{\mathrel{\mathop{\kern\z@#2}\limits^{#1}}}).
		//
		// Implemented HERE as a primitive rather than as a TeX macro in the engine's
		// substrate. A parameter delimited by a control word cannot be matched by an
		// expander that pairs a parameter text against source TEXT, which is how a
		// \textcolor definition with a brace-delimited parameter dropped 86 equations
		// (go-tex/engine#452). For a command the maths layer has to traverse, a
		// primitive beats a macro.
		//
		// Worth 9 equations on the arXiv census, all in one paper, which the page count
		// does not notice.
		// parseList and not a bare parseAtom loop: the classic idiom is
		// \buildrel \rm def \over =, and \rm is a declarative font switch that only
		// parseList honours. A first version scanned atoms directly and refused that
		// very form.
		extra, r1, err := e.parseList(toks, sty.script(e), stopOver)
		if err != nil {
			return nil, 0, false, nil, err
		}
		if len(r1) == 0 || !(r1[0].kind == tCtrl && r1[0].text == "over") {
			return nil, 0, false, nil, fmt.Errorf(`texmath: \buildrel without \over`)
		}
		r1 = r1[1:]
		base, r2, err := e.parseGroupArg(r1, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		// clsRel, as \mathrel in the definition says: \buildrel builds a RELATION, so
		// it takes thick space on both sides and not the nothing an Ord would take.
		return e.overUnder(base, extra, true, sty), clsRel, false, r2, nil
	case "lefteqn":
		// \lefteqn{X}: X set in DISPLAY style with ZERO width, so it overhangs to the
		// right and the following material sets over it — eqnarray's way of starting a
		// long left-hand side (latex.ltx:11392,
		// \def\lefteqn#1{\rlap{$\displaystyle #1$}}).
		//
		// The display style is not decoration: \lefteqn exists to be used inside
		// eqnarray, whose cells are display style, and dropping to text style would
		// shrink the fractions it is usually wrapped around.
		dsty := sty
		dsty.display, dsty.spacious = true, true
		b, r, err := e.parseGroupArg(toks, dsty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		b.w = 0
		return b, clsOrd, false, r, nil
	case "scalebox", "reflectbox":
		// graphics.sty:519-538. \reflectbox is \Gscale@box-1[1], a horizontal mirror, so
		// both go through one path.
		h, v := -1.0, 1.0
		rest := toks
		if name == "scalebox" {
			f, r, err := readScaleFactor(toks)
			if err != nil {
				return nil, 0, false, nil, err
			}
			h, v, rest = f, f, r
			// The optional [v]; without it the vertical factor IS the horizontal one,
			// which is what \scalebox's own \@ifnextchar branch passes.
			if g, r2, ok := readOptScaleFactor(rest); ok {
				v, rest = g, r2
			}
		}
		b, r3, err := e.parseGroupArg(rest, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		// The class is the CONTENT's: scaling changes a box's size, not what kind of atom
		// it is, so the spacing around it must not change either.
		return e.scaleBox(b, h, v), b.cls, false, r3, nil
	case "substack":
		// \substack{a \\ b \\ c}: script-size lines stacked and centred, used as a
		// multi-line sub/superscript under a big operator.
		if len(toks) == 0 || toks[0].kind != tLBrace {
			return nil, 0, false, nil, fmt.Errorf(`texmath: \substack needs {…}`)
		}
		ssty := sty.script(e)
		rest := toks[1:]
		var rows [][]*box
		for {
			cell, r, err := e.parseList(rest, ssty, stopStackRow)
			if err != nil {
				return nil, 0, false, nil, err
			}
			rows = append(rows, []*box{cell})
			rest = r
			if len(rest) == 0 {
				return nil, 0, false, nil, fmt.Errorf(`texmath: \substack without closing }`)
			}
			if rest[0].kind == tRBrace {
				rest = rest[1:]
				break
			}
			rest = rest[1:] // consume \\
		}
		return e.gridLayout(rows, gridOpts{lead: flatLeading{rowGap: float64(ssty.px) * 0.18}}, ssty), clsOrd, false, rest, nil
	case "not":
		// \not X overlays a negation slash on the following atom (e.g. \not= ⇒ ≠,
		// \not\subset ⇒ ⊄), keeping that atom's class.
		b, cls, _, rest, err := e.parseAtom(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.negate(b, sty), cls, false, rest, nil
	case "char":
		// \char<code> — the TeX primitive that typesets the character at a code
		// point: `<c> or `\<sym> (that character's own code), "<hex>, or a decimal
		// run. It reaches the math layer mostly through macro expansion (e.g.
		// \char`\^ for a literal ^); without it the whole formula was dropped, in
		// 11 of the 200 arXiv reference papers.
		code, rest, ok := parseCharCode(toks)
		if !ok {
			return nil, 0, false, nil, fmt.Errorf(`texmath: \char needs a character code`)
		}
		return e.mustGlyphIn(rune(code), sty, clsOrd), clsOrd, false, rest, nil
	}
	// \big \Big \bigg \Bigg (and the l/r/m variants) size the FOLLOWING delimiter to
	// a fixed height instead of stretching it to surrounding content.
	if f, ok := bigDelimFactor(name); ok {
		d, rest, err := e.readDelim(toks)
		if err != nil {
			return nil, 0, false, nil, err
		}
		cls := bigDelimClass(name)
		// The family's size is the NOMINAL one, not "at least": a face's size-f
		// variant can run a hair under f em (Latin Modern Math's third parenleft is
		// 2.3992 em), and demanding f em exactly skipped it for the next, larger one.
		// A 1% slack takes the nominal variant and still never the previous size.
		b := e.axisCentre(e.stretchVertical(d, 0.99*f*float64(sty.px), sty.px, cls), sty.px)
		return b, cls, false, rest, nil
	}
	// named operators (\log \sin \lim …): upright name, operator class/spacing.
	// The limit-taking members set sub/superscripts above/below in display.
	if op, ok := namedOps[name]; ok {
		return e.opName(op.text, clsOp, sty), clsOp, op.limits, toks, nil
	}
	// accents
	if acc, ok := accents[name]; ok {
		b, r, err := e.parseGroupArg(toks, sty)
		if err != nil {
			return nil, 0, false, nil, err
		}
		return e.accent(b, acc, sty), clsOrd, false, r, nil
	}
	// explicit spacing
	if mu, ok := spaces[name]; ok {
		return e.kern(float64(sty.px) * mu / 18), clsOrd, false, toks, nil
	}
	// symbols
	if s, ok := symbols[name]; ok {
		s.r = symbolRuneFor(s.r, sty.bold, func(r rune) bool {
			_, ok := e.font.GlyphIndex(r)
			return ok
		})
		b := e.mustGlyphIn(s.r, sty, s.cls)
		if s.cls == clsOp {
			// tex.web §749: make_op turns the nucleus into a sub_box, so §756
			// applies sup_drop to it and it is not a character nucleus.
			b.ch = false
			if sty.display {
				b = e.displayOperator(s.r, sty.px, s.cls, b)
			}
		}
		return b, s.cls, opLimits[name], toks, nil
	}
	return nil, 0, false, nil, fmt.Errorf(`texmath: unknown command \%s`, name)
}

// parseEnv handles \begin{env}…\end{env} matrix-like environments.
func (e *engine) parseEnv(toks []token, sty style) (*box, atomClass, bool, []token, error) {
	if len(toks) < 3 || toks[0].kind != tLBrace {
		return nil, 0, false, nil, fmt.Errorf(`texmath: \begin needs {env}`)
	}
	// read env name up to }
	env := ""
	i := 1
	for i < len(toks) && toks[i].kind != tRBrace {
		env += tokenText(toks[i])
		i++
	}
	if i >= len(toks) {
		return nil, 0, false, nil, fmt.Errorf(`texmath: \begin{ unterminated`)
	}
	toks = toks[i+1:]
	info, ok := envTable[env]
	if !ok {
		return nil, 0, false, nil, fmt.Errorf("texmath: unknown environment %q", env)
	}
	// array reads a {lcr|…} column specification before its body. A missing or
	// unterminated spec falls back to all-centred columns rather than erroring.
	var aligns []colAlign
	var vrules []int
	if info.kind == kindArray {
		aligns, vrules, toks = readColSpec(toks)
	}
	// smallmatrix typesets its cells at script size; other envs use text style.
	csty := sty.inner()
	if info.kind == kindSmall {
		csty.px = e.scriptSize(csty.px)
	}
	var rows [][]*box
	var row []*box
	var skips []float64 // skips[i]: the \\[<dimen>] after row i
	for {
		cell, rest, err := e.parseList(toks, csty, stopCell)
		if err != nil {
			return nil, 0, false, nil, err
		}
		// A row that has just begun (right after a \\) and reaches \end with no cell
		// content is the \crcr that \end{array} supplies: tex.web §785 (align_peek)
		// ignores a \crcr that follows a \cr, so no empty row is typeset.
		if len(row) == 0 && len(rows) > 0 && len(rest) > 0 &&
			rest[0].kind == tCtrl && rest[0].text == "end" && len(toks) == len(rest) {
			r, err := e.consumeEnd(rest[1:], env)
			if err != nil {
				return nil, 0, false, nil, err
			}
			b := e.finishEnv(info, rows, skips, aligns, vrules, csty.px, sty)
			return b, b.cls, false, r, nil
		}
		row = append(row, cell)
		toks = rest
		if len(toks) == 0 {
			return nil, 0, false, nil, fmt.Errorf(`texmath: \begin{%s} without \end`, env)
		}
		switch {
		case toks[0].kind == tAmp:
			toks = toks[1:]
		case toks[0].kind == tCtrl && toks[0].text == `\`:
			rows = append(rows, row)
			row = nil
			toks = toks[1:]
			// \\[<dimen>] (amsmath.sty \@xargcr, latex.ltx \@argdef) adds that much
			// space BELOW the row. Left in the stream it was typeset as the text
			// "[5pt]" at the start of the next row.
			skip := 0.0
			if len(toks) > 0 && toks[0].kind == tChar && toks[0].r == '[' {
				if s, rest2, ok := readToBracket(toks[1:]); ok {
					skip = e.dimen(s, csty)
					toks = rest2
				}
			}
			skips = append(skips, skip)
		case toks[0].kind == tCtrl && toks[0].text == "end":
			rows = append(rows, row)
			// consume \end{env}
			r, err := e.consumeEnd(toks[1:], env)
			if err != nil {
				return nil, 0, false, nil, err
			}
			// The class is the BOX's, not a second decision made here. Every
			// environment but smallmatrix still yields clsInner (gridLayout and
			// delimited both set it); smallmatrix is an Ord, measured at its edges
			// rather than assumed — see finishEnv.
			b := e.finishEnv(info, rows, skips, aligns, vrules, csty.px, sty)
			return b, b.cls, false, r, nil
		}
	}
}

// readColSpec parses an array column specification such as {|c|c|} or {lcr}.
// It returns the per-column alignments, the gap indices (0..ncol) carrying a
// vertical rule, and the remaining tokens. If no brace group follows, all
// columns default to centred (aligns nil) — a sensible fallback. Paragraph
// columns p{…}/m{…}/b{…} are NOT supported: their width is ignored and they are
// treated as flush-left. Unknown column letters fall back to centred.
func readColSpec(toks []token) (aligns []colAlign, vrules []int, rest []token) {
	if len(toks) == 0 || toks[0].kind != tLBrace {
		return nil, nil, toks // no spec: fall back to all-centred columns
	}
	// collect the tokens between the outer braces (nested braces included).
	depth := 1
	i := 1
	var spec []token
	for ; i < len(toks); i++ {
		t := toks[i]
		switch t.kind {
		case tLBrace:
			depth++
		case tRBrace:
			depth--
			if depth == 0 {
				i++ // consume the closing brace
				goto interpret
			}
		}
		spec = append(spec, t)
	}
interpret:
	col := 0
	for j := 0; j < len(spec); j++ {
		t := spec[j]
		if t.kind != tChar {
			continue // ignore stray control sequences / braces
		}
		switch t.r {
		case '|':
			vrules = append(vrules, col)
		case 'l':
			aligns = append(aligns, alignL)
			col++
		case 'c':
			aligns = append(aligns, alignC)
			col++
		case 'r':
			aligns = append(aligns, alignR)
			col++
		case 'p', 'm', 'b':
			// paragraph/vertically-aligned column: width unsupported → treat as l.
			aligns = append(aligns, alignL)
			col++
			if j+1 < len(spec) && spec[j+1].kind == tLBrace { // skip the {width} group
				d := 0
				for j++; j < len(spec); j++ {
					if spec[j].kind == tLBrace {
						d++
					} else if spec[j].kind == tRBrace {
						if d--; d == 0 {
							break
						}
					}
				}
			}
		default:
			if isLetter(t.r) { // unknown column letter → sensible fallback: centred
				aligns = append(aligns, alignC)
				col++
			}
			// other punctuation (spaces, @, *) is ignored.
		}
	}
	return aligns, vrules, toks[i:]
}

func (e *engine) consumeEnd(toks []token, env string) ([]token, error) {
	if len(toks) < 2 || toks[0].kind != tLBrace {
		return nil, fmt.Errorf(`texmath: \end needs {env}`)
	}
	name := ""
	i := 1
	for i < len(toks) && toks[i].kind != tRBrace {
		name += tokenText(toks[i])
		i++
	}
	if i >= len(toks) {
		return nil, fmt.Errorf(`texmath: \end{ unterminated`)
	}
	if name != env {
		return nil, fmt.Errorf("texmath: \\begin{%s} closed by \\end{%s}", env, name)
	}
	return toks[i+1:], nil
}

// parseUntilBracket parses tokens up to a literal ']' (for \sqrt's optional
// index), returning the laid-out box.
func (e *engine) parseUntilBracket(toks []token, sty style) (*box, []token, error) {
	var items []*box
	for len(toks) > 0 && !(toks[0].kind == tChar && toks[0].r == ']') {
		b, _, _, rest, err := e.parseAtom(toks, sty)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, b)
		toks = rest
	}
	if len(toks) == 0 {
		return nil, nil, fmt.Errorf("texmath: missing ] after [")
	}
	return e.hlist(items, sty), toks[1:], nil
}

// bigDelimFactor reports the fixed delimiter-height multiple (of the em size) for
// the \big family — \big/\bigl/\bigr/\bigm, \Big…, \bigg…, \Bigg… — and false for
// any other command name.
func bigDelimFactor(name string) (float64, bool) {
	base := strings.TrimRight(name, "lrm")
	switch base {
	case "big":
		return 1.2, true
	case "Big":
		return 1.8, true
	case "bigg":
		return 2.4, true
	case "Bigg":
		return 3.0, true
	}
	return 0, false
}

// braketDelims returns the (open, close) delimiter runes for a braket/physics
// notation command.
func braketDelims(name string) (rune, rune) {
	switch name {
	case "ket":
		return '|', '⟩'
	case "bra":
		return '⟨', '|'
	case "braket":
		return '⟨', '⟩'
	case "norm", "norm*":
		return '‖', '‖'
	case "Set", "set":
		return '{', '}'
	}
	return '|', '|' // abs / abs*
}

// mathClassFor maps an atom-class wrapper command to the class it forces.
func mathClassFor(name string) atomClass {
	switch name {
	case "mathbin":
		return clsBin
	case "mathrel":
		return clsRel
	case "mathop":
		return clsOp
	case "mathopen":
		return clsOpen
	case "mathclose":
		return clsClose
	case "mathpunct":
		return clsPunct
	case "mathinner":
		return clsInner
	}
	return clsOrd // mathord
}

// bigDelimClass maps a \big-family suffix to its atom class: l→open, r→close,
// m→relation, none→ordinary.
func bigDelimClass(name string) atomClass {
	switch name[len(name)-1] {
	case 'l':
		return clsOpen
	case 'r':
		return clsClose
	case 'm':
		return clsRel
	}
	return clsOrd
}

// readDelim reads a delimiter token for \left / \right (a char like ( [ | ., or
// a control symbol like \{ \langle), returning its rune (0 for '.').
func (e *engine) readDelim(toks []token) (rune, []token, error) {
	if len(toks) == 0 {
		return 0, nil, fmt.Errorf(`texmath: \left/\right needs a delimiter`)
	}
	t := toks[0]
	switch t.kind {
	case tChar:
		if t.r == '.' {
			return 0, toks[1:], nil
		}
		return t.r, toks[1:], nil
	case tCtrl:
		if s, ok := symbols[t.text]; ok { // includes \{ \} \langle \lfloor …
			return s.r, toks[1:], nil
		}
	}
	return 0, nil, fmt.Errorf("texmath: bad delimiter %q", tokenText(t))
}

// readOptionalDelim reads a \genfrac delimiter argument: a braced group (possibly
// empty, {} meaning none), or a single token as TeX takes it when the braces are
// left off — \genfrac[]{0pt}{}{n}{k} passes [ and ] that way.
func (e *engine) readOptionalDelim(toks []token) (rune, []token, error) {
	if len(toks) == 0 {
		return 0, nil, fmt.Errorf(`texmath: \genfrac needs its six arguments`)
	}
	if toks[0].kind != tLBrace {
		return e.readDelim(toks)
	}
	if len(toks) > 1 && toks[1].kind == tRBrace {
		return 0, toks[2:], nil // {} — no delimiter on this side
	}
	r, rest, err := e.readDelim(toks[1:])
	if err != nil {
		return 0, nil, err
	}
	if len(rest) == 0 || rest[0].kind != tRBrace {
		return 0, nil, fmt.Errorf(`texmath: \genfrac delimiter is not one token`)
	}
	return r, rest[1:], nil
}

// readArgText reads one argument as plain text — a braced group's characters, or a
// single token — for the arguments that are a dimension or a digit rather than
// maths: \genfrac's thickness and style.
func readArgText(toks []token) (string, []token) {
	if len(toks) == 0 {
		return "", nil
	}
	if toks[0].kind != tLBrace {
		// \z@ is one control word here (isCtrlLetter), which is what amsmath's own
		// spelling of zero has to be: \binom passes it (\genfrac()\z@{},
		// amsmath.sty:240), and read as \z alone it would draw a rule where the
		// binomial wants none.
		return tokenText(toks[0]), toks[1:]
	}
	var sb strings.Builder
	depth := 1
	for i := 1; i < len(toks); i++ {
		switch t := toks[i]; t.kind {
		case tLBrace:
			depth++
		case tRBrace:
			if depth--; depth == 0 {
				return sb.String(), toks[i+1:]
			}
		default:
			sb.WriteString(tokenText(t))
		}
	}
	return sb.String(), nil
}

// isZeroThickness reports whether a \genfrac thickness argument asks for NO rule.
// An empty argument is \over — the font's rule — and every other spelling of zero
// (0pt, 0, \z@, 0.0pt) is \above 0pt, which draws nothing.
func isZeroThickness(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false // empty means "the font's own rule", not "no rule"
	}
	if s == `\z@` {
		return true
	}
	num := strings.TrimRight(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ ")
	v, err := strconv.ParseFloat(strings.TrimSpace(num), 64)
	return err == nil && v == 0
}

// kern returns a zero-glyph box of the given width.
func (e *engine) kern(w float64) *box { b := newBox(clsOrd); b.w = w; return b }

// primeBox builds n stacked prime glyphs (′ ″ ‴ …).
func (e *engine) primeBox(n int, sty style) *box {
	var items []*box
	for i := 0; i < n; i++ {
		if b, ok := e.glyphBox('′', sty.px, clsOrd); ok {
			items = append(items, b)
		}
	}
	return e.hlist(items, sty)
}

// parseCharCode reads the character-code number that follows \char and returns it
// with the remaining tokens. It accepts the TeX number forms that reach math:
// `<char> or `\<sym> (the code point of that one character — the tokenizer turns a
// control symbol like \^ into a tCtrl whose text is that character), "<hex>, and a
// plain decimal run. ok is false when no number follows.
func parseCharCode(toks []token) (code int, rest []token, ok bool) {
	if len(toks) == 0 {
		return 0, toks, false
	}
	// `<char> / `\<sym>: the following character's own code point.
	if toks[0].kind == tChar && toks[0].r == '`' {
		toks = toks[1:]
		if len(toks) == 0 {
			return 0, toks, false
		}
		switch toks[0].kind {
		case tCtrl:
			if rs := []rune(toks[0].text); len(rs) > 0 {
				return int(rs[0]), toks[1:], true
			}
			return 0, toks, false
		case tChar:
			return int(toks[0].r), toks[1:], true
		default:
			return 0, toks, false
		}
	}
	base := 10
	if toks[0].kind == tChar && toks[0].r == '"' {
		base, toks = 16, toks[1:]
	}
	var digits []rune
	for len(toks) > 0 && toks[0].kind == tChar && isBaseDigit(toks[0].r, base) {
		digits = append(digits, toks[0].r)
		toks = toks[1:]
	}
	if len(digits) == 0 {
		return 0, toks, false
	}
	v, err := strconv.ParseInt(string(digits), base, 32)
	if err != nil || v < 0 || v > 0x10FFFF {
		return 0, toks, false
	}
	return int(v), toks, true
}

// isBaseDigit reports whether r is a digit in base 10 or 16.
func isBaseDigit(r rune, base int) bool {
	switch {
	case r >= '0' && r <= '9':
		return true
	case base == 16 && (r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F'):
		return true
	}
	return false
}

// mustGlyph returns a glyph box, or a zero-width empty box if the font lacks the
// rune.
func (e *engine) mustGlyph(r rune, px float64, cls atomClass) *box {
	return e.mustGlyphLevel(r, px, 0, cls)
}

// mustGlyphIn is mustGlyph for the style sty: its script level selects the
// font's script-style alternate (glyphBoxLevel).
func (e *engine) mustGlyphIn(r rune, sty style, cls atomClass) *box {
	return e.mustGlyphLevel(r, sty.px, sty.level, cls)
}

func (e *engine) mustGlyphLevel(r rune, px float64, level int, cls atomClass) *box {
	if b, ok := e.glyphBoxLevel(r, px, level, cls); ok {
		return b
	}
	return newBox(cls)
}

// opName typesets s as an upright operator name (roman glyphs, no math-italic
// mapping and no inter-atom spacing between the letters). A space in s becomes a
// thin (3mu) kern — used by "lim sup"/"lim inf". The returned box carries class
// cls (clsOp for operators, clsBin for \bmod).
func (e *engine) opName(s string, cls atomClass, sty style) *box {
	var items []*box
	for _, r := range s {
		if r == ' ' {
			items = append(items, e.kern(float64(sty.px)*3/18))
			continue
		}
		items = append(items, e.mustGlyphIn(r, sty, clsOrd))
	}
	b := e.hlist(items, style{px: sty.px})
	b.cls = cls
	return b
}

// modBox builds the parenthesised/unparenthesised modular annotations produced
// by \pmod{n} → "(mod n)", \mod{n} → "mod n" and \pod{n} → "(n)". A quad space
// (18mu) always precedes, as in plain TeX. open/close are 0 for the unbracketed
// \mod form, and label is "" for \pod.
func (e *engine) modBox(open, close rune, label string, n *box, sty style) *box {
	items := []*box{e.kern(float64(sty.px))} // leading \quad
	if open != 0 {
		items = append(items, e.mustGlyph(open, sty.px, clsOrd))
	}
	if label != "" {
		items = append(items, e.opName(label, clsOrd, sty), e.kern(float64(sty.px)*3/18))
	}
	if n != nil {
		items = append(items, n)
	}
	if close != 0 {
		items = append(items, e.mustGlyph(close, sty.px, clsOrd))
	}
	b := e.hlist(items, style{px: sty.px})
	b.cls = clsOrd
	return b
}

// readOpName reads the {name} argument of \operatorname, returning the plain
// text between the (possibly nested) braces. tChar tokens contribute their rune;
// thin/med spacing control symbols (\, \: \; \ ) become a space; other control
// sequences are ignored. It errors on a missing or unterminated brace group.
func readOpName(toks []token) (string, []token, error) {
	if len(toks) == 0 || toks[0].kind != tLBrace {
		return "", nil, fmt.Errorf(`texmath: \operatorname needs {name}`)
	}
	var sb strings.Builder
	depth := 1
	for i := 1; i < len(toks); i++ {
		switch t := toks[i]; t.kind {
		case tLBrace:
			depth++
		case tRBrace:
			if depth--; depth == 0 {
				return sb.String(), toks[i+1:], nil
			}
		case tChar:
			sb.WriteString(t.text)
		case tCtrl:
			switch t.text {
			case ",", ":", ";", " ":
				sb.WriteByte(' ')
			}
		}
	}
	return "", nil, fmt.Errorf(`texmath: \operatorname unterminated {name}`)
}

// ── character classes & alphabets ───────────────────────────────────────────

// charClass gives a source character its maths class. fontmath.ltx spells the
// whole ASCII table out, one \DeclareMathSymbol per character (lines 149-158,
// 168-169, 171):
//
//	{*}{\mathbin}   {+}{\mathbin}   {-}{\mathbin}
//	{=}{\mathrel}   {<}{\mathrel}   {>}{\mathrel}   {:}{\mathrel}
//	{,}{\mathpunct} {;}{\mathpunct}
//	{!}{\mathclose} {?}{\mathclose}
//	{.}{\mathord}   {/}{\mathord}
//
// Two of those cost real space, because Appendix G's table (tex.web:15062) puts
// none between two Ord atoms and a medium space around a Bin:
//
//   - `/` is ORD, not Bin: `a/b` sets tight, as one word. Setting it as a binary
//     operator added 8mu that the reference does not have.
//   - `:` is REL, not Ord: `a:b` takes a thick space each side, and `:=` sets
//     tight because Rel-Rel is 0.
//
// `!` and `?` are Close rather than Ord. The two rows of the spacing table are
// identical, so nothing moves after them; the columns are not (Op-Ord is thin
// where Op-Close is 0), so `\lim ?` tightens.
func charClass(r rune) atomClass {
	switch r {
	case '+', '-', '*':
		return clsBin
	case '=', '<', '>', ':':
		return clsRel
	case '(', '[':
		return clsOpen
	case ')', ']', '!', '?':
		return clsClose
	case ',', ';':
		return clsPunct
	default: // '.', '/', letters, digits
		return clsOrd
	}
}

// mathChar maps a source character to the glyph maths mode sets for it, where the
// two differ. Only two entries of that same table name a glyph other than the
// character typed, and both point into family "symbols" — cmsy:
//
//	\DeclareMathSymbol{*}{\mathbin}{symbols}{"03} % \ast   fontmath.ltx:150
//	\DeclareMathSymbol{-}{\mathbin}{symbols}{"00}          fontmath.ltx:153
//
// cmsy slot 0 is MINUS SIGN and slot 3 ASTERISK OPERATOR: U+2212 and U+2217, the
// glyphs an OpenType math font carries. Set from the ASCII characters instead, a
// formula gets a text HYPHEN — at 10pt in the default font 3.0pt wide and 2.83pt
// tall, against 7.0pt and a bar on the maths axis for `+` — and a raised
// typographic asterisk (6.89pt tall) where \ast sits on the axis (4.82pt).
func mathChar(r rune) rune {
	switch r {
	case '-':
		return '\u2212' // MINUS SIGN
	case '*':
		return '\u2217' // ASTERISK OPERATOR
	default:
		return r
	}
}

// mapAlpha maps a source rune to its glyph rune given the active alphabet.
func mapAlpha(r rune, sty style) rune {
	if sty.alpha != nil {
		return sty.alpha(r)
	}
	return mathItalic(r)
}

// mathItalic maps ASCII letters to Unicode mathematical-italic code points.
func mathItalic(r rune) rune {
	switch {
	case r == 'h':
		return 0x210E
	case r >= 'a' && r <= 'z':
		return 0x1D44E + (r - 'a')
	case r >= 'A' && r <= 'Z':
		return 0x1D434 + (r - 'A')
	default:
		return r
	}
}

// alphabetFor returns the letter-mapping function for a \math… alphabet command.
func alphabetFor(name string) func(rune) rune {
	switch name {
	case "text", "mathrm", "hbox", "mbox", "textrm", "textnormal":
		return func(r rune) rune { return r } // upright, unchanged
	case "mathscr", "EuScript":
		// Script — the MATH font renders the Unicode script block (shared with
		// \mathcal here); a distinct roundhand face is not available.
		return blockMapper(0x1D49C, 0x1D4B6, 0, calHoles)
	case "mathbf":
		return blockMapper(0x1D400, 0x1D41A, 0x1D7CE, nil)
	case "mathit":
		return mathItalic
	case "boldsymbol", "bm", "mathbfit", "mathbold":
		// \mathbfit is unicode-math's name for bold italic and isomath's alphabet for
		// vectors and matrices (isomath.sty:184); \mathbold is the fixmath alias
		// isomath keeps (:189). \boldsymbol maps to the same Unicode block, so the
		// three share one mapping rather than three copies of it.
		//
		// Bold italic has no digits in Unicode, so they fall back to BOLD digits — the
		// same fallback \boldsymbol already used.
		return blockMapper(0x1D468, 0x1D482, 0x1D7CE, nil)
	case "mathsfit", "mathsans":
		// Sans-serif italic. isomath declares it only under its OMLmathsfit option
		// (isomath.sty:200) but unicode-math defines it always, and the alphabet is a
		// mapping rather than a package, so it lives here unconditionally.
		return blockMapper(0x1D608, 0x1D622, 0x1D7E2, nil)
	case "mathsfbfit", "mathboldsans":
		// Sans-serif BOLD italic — ISO 80000-2's face for tensors, which is what
		// isomath's \tensorsym selects (isomath.sty:218 and :284).
		return blockMapper(0x1D63C, 0x1D656, 0x1D7EC, nil)
	case "mathsf":
		return blockMapper(0x1D5A0, 0x1D5BA, 0x1D7E2, nil)
	case "mathtt":
		return blockMapper(0x1D670, 0x1D68A, 0x1D7F6, nil)
	case "mathbb", "mathds", "mathbbm", "mathbbmss", "mathbbb", "amsmathbb":
		// \mathds (dsfont), \mathbbm (bbm), \mathbbmss (bbm sans) and \mathbbb (bbold)
		// are all double-struck fonts — we approximate every one with the same Unicode
		// blackboard block as \mathbb. This makes the ubiquitous \mathbbm{1} indicator
		// (𝟙) render instead of dropping the whole equation.
		//
		// \amsmathbb is NOT an approximation: a paper declares it with
		// \DeclareSymbolFontAlphabet{\amsmathbb}{AMSb}, and AMSb IS the AMS
		// blackboard-bold font — the same alphabet \mathbb names. 251 equations over
		// one paper of a 999-paper census (go-tex/engine#466), which is the largest
		// single entry that needed no new glyph at all.
		//
		// It is a paper-chosen NAME for a standard alphabet, so the general fix is the
		// engine honouring \DeclareSymbolFontAlphabet; this entry serves the name
		// meanwhile and costs nothing if that lands.
		return blockMapper(0x1D538, 0x1D552, 0x1D7D8, bbHoles)
	case "mathcal":
		return blockMapper(0x1D49C, 0x1D4B6, 0, calHoles)
	case "mathfrak":
		return blockMapper(0x1D504, 0x1D51E, 0, frakHoles)
	default:
		return nil
	}
}

// boldKind is how the active bold form reaches the symbol table.
type boldKind uint8

const (
	boldNone           boldKind = iota
	boldVersion                 // \boldsymbol, \bm: the bold math version
	boldItalicAlphabet          // \mathbfit, \mathbold: isomath's bold italic alphabet
)

// symbolRuneFor is the rune a symbol-table entry is drawn with under the bold
// kind k. A font without the bold glyph (has reports false) keeps the light
// rune, rather than dropping the symbol.
func symbolRuneFor(r rune, k boldKind, has func(rune) bool) rune {
	if k == boldNone {
		return r
	}
	if br := boldSymbolRune(r, k == boldItalicAlphabet); has(br) {
		return br
	}
	return r
}

// boldSymbolRune is the bold form of a symbol-table rune. In the bold math
// version bm.dtx makes a \mathchar symbol take the bold family's slot, so the
// lowercase Greek letters and \partial become bold ITALIC (U+1D736..U+1D755) and
// the capitals and \nabla bold UPRIGHT (U+1D6A8.., U+1D6C1). With italic set (the
// \mathbfit alphabet) the capitals and \nabla are bold italic too (U+1D71C..,
// U+1D735). Any other rune, an operator or a relation, has no bold form and is
// returned unchanged.
func boldSymbolRune(r rune, italic bool) rune {
	switch {
	case r >= 0x3B1 && r <= 0x3C9: // alpha..omega, with final sigma
		return 0x1D736 + (r - 0x3B1)
	case r >= 0x391 && r <= 0x3A9: // Alpha..Omega
		if italic {
			return 0x1D71C + (r - 0x391)
		}
		return 0x1D6A8 + (r - 0x391)
	}
	switch r {
	case '∂':
		return 0x1D74F
	case '∇':
		if italic {
			return 0x1D735
		}
		return 0x1D6C1
	case 'ϵ': // \epsilon, the lunate form
		return 0x1D750
	case 'ϑ':
		return 0x1D751
	case 'ϰ':
		return 0x1D752
	case 'ϕ':
		return 0x1D753
	case 'ϱ':
		return 0x1D754
	case 'ϖ':
		return 0x1D755
	}
	return r
}

// blockMapper builds a letter/digit mapper into the given Unicode base points,
// consulting a holes table for reserved code points that live elsewhere.
func blockMapper(ucBase, lcBase, digBase rune, holes map[rune]rune) func(rune) rune {
	return func(r rune) rune {
		if h, ok := holes[r]; ok {
			return h
		}
		switch {
		case r >= 'A' && r <= 'Z':
			return ucBase + (r - 'A')
		case r >= 'a' && r <= 'z':
			return lcBase + (r - 'a')
		case r >= '0' && r <= '9' && digBase != 0:
			return digBase + (r - '0')
		default:
			return r
		}
	}
}

var bbHoles = map[rune]rune{'C': 0x2102, 'H': 0x210D, 'N': 0x2115, 'P': 0x2119, 'Q': 0x211A, 'R': 0x211D, 'Z': 0x2124}
var calHoles = map[rune]rune{'B': 0x212C, 'E': 0x2130, 'F': 0x2131, 'H': 0x210B, 'I': 0x2110, 'L': 0x2112, 'M': 0x2133, 'R': 0x211B, 'e': 0x212F, 'g': 0x210A, 'o': 0x2134}
var frakHoles = map[rune]rune{'C': 0x212D, 'H': 0x210C, 'I': 0x2111, 'R': 0x211C, 'Z': 0x2128}

// ── tables ──────────────────────────────────────────────────────────────────

type sym struct {
	r   rune
	cls atomClass
}

// accents maps an accent command to the SPACING modifier letter that draws it — U+02C6
// and not the combining U+0302, because a combining character has no width and cannot be
// placed; accent() positions the glyph itself.
//
// ⛔ The wide forms are NOT stretched. \widehat and \widetilde have always taken the same
// fixed glyph as \hat and \tilde, and \widecheck joins them on those terms rather than
// introducing a second kind of approximation. What that costs is measurable, and was
// measured on the two corpus papers that write it (90 occurrences):
//
//	one character   84.4%  }  91% — a fixed accent is EXACT here, there is
//	bare argument    6.7%  }        nothing to stretch over
//	2 characters     5.6%  \
//	7-8 characters   3.3%  /  9% — \widecheck{S\cup Z}, {CM}, {HM}: the caron is
//	                               centred and narrower than the nucleus
//
// So 97 equations over 2 papers (go-tex/engine#466) render, 91% of the uses exactly, and
// the rest with an accent the same shape as the one \widehat already draws. Stretching the
// whole wide family is a separate piece of work, and it is the family's problem rather
// than this entry's.
var accents = map[string]rune{
	"hat": 'ˆ', "widehat": 'ˆ', "bar": '¯', "vec": '⃗',
	"tilde": '˜', "widetilde": '˜', "dot": '˙', "ddot": '¨',
	"check": 'ˇ', "widecheck": 'ˇ', "breve": '˘', "acute": '´', "grave": '`',
	"mathring": '˚',
}

// spaces maps a spacing command to its width in mu (em/18).
var spaces = map[string]float64{
	",": 3, ":": 4, ";": 5, "!": -3, "quad": 18, "qquad": 36, " ": 6,
}

// opLimits marks the big-operator SYMBOLS (\sum, \prod, …) that set
// sub/superscripts as limits in display. Named operators (\lim, \max, …) carry
// their own limit flag via namedOps.
var opLimits = map[string]bool{
	"sum": true, "prod": true, "coprod": true, "bigcup": true, "bigcap": true,
	"bigvee": true, "bigwedge": true, "bigoplus": true, "bigotimes": true,
	"bigodot": true, "biguplus": true, "bigsqcup": true,
}

// fontSwitch maps a declarative two-letter font command to the alphabet it makes
// active for the rest of the current group (see parseList).
var fontSwitch = map[string]func(rune) rune{
	"rm":  alphabetFor("mathrm"),
	"bf":  alphabetFor("mathbf"),
	"it":  alphabetFor("mathit"),
	"sf":  alphabetFor("mathsf"),
	"tt":  alphabetFor("mathtt"),
	"cal": alphabetFor("mathcal"),
	"sl":  alphabetFor("mathit"), // no slanted math alphabet → approximate with italic
}

// opInfo describes a named operator: the upright text to typeset and whether it
// takes limits (sub/superscripts stacked above/below in display style).
type opInfo struct {
	text   string
	limits bool
}

// namedOps are the log-like operators (\log, \sin, …). limits members follow
// plain TeX: \lim, \liminf, \limsup, \max, \min, \sup, \inf, \det, \gcd and \Pr
// set limits in display; the rest use ordinary scripts.
var namedOps = map[string]opInfo{
	"log": {"log", false}, "ln": {"ln", false}, "lg": {"lg", false}, "exp": {"exp", false},
	"sin": {"sin", false}, "cos": {"cos", false}, "tan": {"tan", false}, "cot": {"cot", false},
	"sec": {"sec", false}, "csc": {"csc", false},
	"sinh": {"sinh", false}, "cosh": {"cosh", false}, "tanh": {"tanh", false}, "coth": {"coth", false},
	"arcsin": {"arcsin", false}, "arccos": {"arccos", false}, "arctan": {"arctan", false},
	"min": {"min", true}, "max": {"max", true}, "inf": {"inf", true}, "sup": {"sup", true},
	"lim": {"lim", true}, "limsup": {"lim sup", true}, "liminf": {"lim inf", true},
	"det": {"det", true}, "gcd": {"gcd", true}, "Pr": {"Pr", true},
	"dim": {"dim", false}, "ker": {"ker", false}, "deg": {"deg", false},
	"hom": {"hom", false}, "arg": {"arg", false},
}

// envKind selects how a math environment is laid out.
type envKind uint8

const (
	kindMatrix   envKind = iota // centred columns, optional stretchy delimiters
	kindArray                   // per-column l/c/r alignment with | vertical rules
	kindAligned                 // alternating right/left columns (aligned/split)
	kindGathered                // each row a single centred block
	kindSmall                   // matrix at script size, no delimiters
)

// envInfo describes a supported \begin…\end environment.
type envInfo struct {
	kind        envKind
	open, close rune // outer delimiters (kindMatrix only)
	// stretch is \arraystretch, which scales the row strut. amsmath sets it for
	// cases and nothing else: amsmath.sty:1106 is
	// \left\lbrace \def\arraystretch{1.2} \array{@{}l@{\quad}l@{}}.
	// Zero means 1.0.
	stretch float64
}

// Named fields, not positional: adding stretch to envInfo broke all twelve of
// these literals at once, which is a cost every future field would pay again.
var envTable = map[string]envInfo{
	"matrix":      {kind: kindMatrix},
	"pmatrix":     {kind: kindMatrix, open: '(', close: ')'},
	"bmatrix":     {kind: kindMatrix, open: '[', close: ']'},
	"Bmatrix":     {kind: kindMatrix, open: '{', close: '}'},
	"vmatrix":     {kind: kindMatrix, open: '|', close: '|'},
	"Vmatrix":     {kind: kindMatrix, open: '‖', close: '‖'},
	"cases":       {kind: kindMatrix, open: '{', stretch: 1.2},
	"array":       {kind: kindArray},
	"aligned":     {kind: kindAligned},
	"split":       {kind: kindAligned},
	"gathered":    {kind: kindGathered},
	"smallmatrix": {kind: kindSmall},
}

// symbols maps a control-sequence name to its glyph and atom class.
var symbols = map[string]sym{
	// greek lower
	"alpha": {'α', clsOrd}, "beta": {'β', clsOrd}, "gamma": {'γ', clsOrd}, "delta": {'δ', clsOrd},
	// \epsilon is the LUNATE one and \varepsilon the rounded one, not the other way
	// round: fontmath.ltx:179 puts \epsilon at cmmi slot "0F and :198 \varepsilon at
	// "22, and unicode-math-table.tex reads U+03F5 "greek lunate varepsilon symbol"
	// for \epsilon against U+03B5 "rounded small varepsilon" for \varepsilon. This
	// table had the pair the wrong way up, and so had \phi/\varphi below.
	"epsilon": {'ϵ', clsOrd}, "varepsilon": {'ε', clsOrd}, "zeta": {'ζ', clsOrd}, "eta": {'η', clsOrd},
	"theta": {'θ', clsOrd}, "vartheta": {'ϑ', clsOrd}, "iota": {'ι', clsOrd}, "kappa": {'κ', clsOrd},
	"varkappa": {'ϰ', clsOrd}, "digamma": {'ϝ', clsOrd}, // AMS (amssymb) lowercase-greek variants
	"lambda": {'λ', clsOrd}, "mu": {'μ', clsOrd}, "nu": {'ν', clsOrd}, "xi": {'ξ', clsOrd},
	"pi": {'π', clsOrd}, "varpi": {'ϖ', clsOrd}, "rho": {'ρ', clsOrd}, "varrho": {'ϱ', clsOrd},
	"sigma": {'σ', clsOrd}, "varsigma": {'ς', clsOrd}, "tau": {'τ', clsOrd}, "upsilon": {'υ', clsOrd},
	// unicode-math-table.tex: U+03D5 "/straightphi - small phi" is \phi, U+03C6
	// "curly or open small phi" is \varphi (fontmath.ltx:194 and :203).
	"phi": {'ϕ', clsOrd}, "varphi": {'φ', clsOrd}, "chi": {'χ', clsOrd}, "psi": {'ψ', clsOrd}, "omega": {'ω', clsOrd},
	// greek upper
	"Gamma": {'Γ', clsOrd}, "Delta": {'Δ', clsOrd}, "Theta": {'Θ', clsOrd}, "Lambda": {'Λ', clsOrd},
	"Xi": {'Ξ', clsOrd}, "Pi": {'Π', clsOrd}, "Sigma": {'Σ', clsOrd}, "Upsilon": {'Υ', clsOrd},
	"Phi": {'Φ', clsOrd}, "Psi": {'Ψ', clsOrd}, "Omega": {'Ω', clsOrd},
	// big operators
	"sum": {'∑', clsOp}, "prod": {'∏', clsOp}, "coprod": {'∐', clsOp}, "int": {'∫', clsOp},
	"oint": {'∮', clsOp}, "iint": {'∬', clsOp}, "iiint": {'∭', clsOp},
	"bigcup": {'⋃', clsOp}, "bigcap": {'⋂', clsOp}, "bigvee": {'⋁', clsOp}, "bigwedge": {'⋀', clsOp},
	"bigoplus": {'⨁', clsOp}, "bigotimes": {'⨂', clsOp}, "bigodot": {'⨀', clsOp}, "bigsqcup": {'⨆', clsOp},
	"biguplus": {'⨄', clsOp}, // named operators (\lim, \max, …) live in namedOps, not here.
	// binary operators
	"times": {'×', clsBin}, "div": {'÷', clsBin}, "pm": {'±', clsBin}, "mp": {'∓', clsBin},
	"cdot": {'⋅', clsBin}, "ast": {'∗', clsBin}, "star": {'⋆', clsBin}, "circ": {'∘', clsBin},
	"bullet": {'∙', clsBin}, "oplus": {'⊕', clsBin}, "ominus": {'⊖', clsBin}, "otimes": {'⊗', clsBin},
	"oslash": {'⊘', clsBin}, "odot": {'⊙', clsBin}, "cup": {'∪', clsBin}, "cap": {'∩', clsBin},
	"uplus": {'⊎', clsBin}, "sqcup": {'⊔', clsBin}, "sqcap": {'⊓', clsBin}, "vee": {'∨', clsBin},
	"wedge": {'∧', clsBin}, "setminus": {'∖', clsBin}, "wr": {'≀', clsBin}, "diamond": {'⋄', clsBin},
	"bigtriangleup": {'△', clsBin}, "bigtriangledown": {'▽', clsBin},
	// unicode-math-table.tex:694/704 gives both as \mathbin at U+25B7/U+25C1,
	// as does fontmath.ltx:264-265 (\DeclareMathSymbol …{\mathbin}{letters}).
	// The ⊲ ⊳ of \vartriangleleft/right below are amssymb's RELATIONS, not these.
	"triangleleft": {'◁', clsBin}, "triangleright": {'▷', clsBin},
	"intercal": {'⊺', clsBin}, "dotplus": {'∔', clsBin},
	// relations
	"leq": {'≤', clsRel}, "le": {'≤', clsRel}, "geq": {'≥', clsRel}, "ge": {'≥', clsRel},
	"neq": {'≠', clsRel}, "ne": {'≠', clsRel}, "equiv": {'≡', clsRel}, "approx": {'≈', clsRel},
	"cong": {'≅', clsRel}, "simeq": {'≃', clsRel}, "sim": {'∼', clsRel}, "propto": {'∝', clsRel},
	"ll": {'≪', clsRel}, "gg": {'≫', clsRel}, "doteq": {'≐', clsRel}, "asymp": {'≍', clsRel},
	"in": {'∈', clsRel}, "notin": {'∉', clsRel}, "ni": {'∋', clsRel}, "subset": {'⊂', clsRel},
	"supset": {'⊃', clsRel}, "subseteq": {'⊆', clsRel}, "supseteq": {'⊇', clsRel},
	"sqsubseteq": {'⊑', clsRel}, "sqsupseteq": {'⊒', clsRel}, "prec": {'≺', clsRel}, "succ": {'≻', clsRel},
	"preceq": {'⪯', clsRel}, "succeq": {'⪰', clsRel}, "models": {'⊨', clsRel}, "vdash": {'⊢', clsRel},
	"dashv": {'⊣', clsRel}, "perp": {'⊥', clsRel}, "mid": {'∣', clsRel}, "parallel": {'∥', clsRel},
	"doteqdot": {'≑', clsRel}, "bowtie": {'⋈', clsRel},
	// more relations (amssymb / stmaryrd / mathtools), from the corpus census
	"Coloneqq": {'⩴', clsRel}, "Coloneq": {'⩴', clsRel},
	"vDash": {'⊨', clsRel}, "Vdash": {'⊩', clsRel}, "Vvdash": {'⊪', clsRel}, "nsim": {'≁', clsRel},
	"sqsubset": {'⊏', clsRel}, "sqsupset": {'⊐', clsRel},
	"vartriangleleft": {'⊲', clsRel}, "vartriangleright": {'⊳', clsRel},
	"preccurlyeq": {'≼', clsRel}, "succcurlyeq": {'≽', clsRel},
	"between": {'≬', clsRel}, "pitchfork": {'⋔', clsRel}, "therefore": {'∴', clsRel}, "because": {'∵', clsRel},
	"rightsquigarrow": {'⇝', clsRel}, "leadsto": {'⇝', clsRel},
	"twoheadrightarrow": {'↠', clsRel}, "twoheadleftarrow": {'↞', clsRel},
	"rightrightarrows": {'⇉', clsRel}, "leftleftarrows": {'⇇', clsRel},
	"curvearrowright": {'↷', clsRel}, "curvearrowleft": {'↶', clsRel},
	"circlearrowright": {'↻', clsRel}, "circlearrowleft": {'↺', clsRel},
	// binary-operator and bracket aliases
	"land": {'∧', clsBin}, "lor": {'∨', clsBin}, "rtimes": {'⋊', clsBin}, "ltimes": {'⋉', clsBin},
	"amalg":   {'⨿', clsBin},
	"boxplus": {'⊞', clsBin}, "boxtimes": {'⊠', clsBin}, "boxminus": {'⊟', clsBin}, "boxdot": {'⊡', clsBin},
	"llbracket": {'⟦', clsOpen}, "rrbracket": {'⟧', clsClose},
	// dots and misc ordinary
	"hdots": {'⋯', clsInner}, "dotsc": {'…', clsInner}, "dotsb": {'⋯', clsInner}, "dotsm": {'⋯', clsInner}, "dotsi": {'⋯', clsInner},
	"hslash": {'ℏ', clsOrd}, "bigstar": {'★', clsOrd},
	// arrows
	"leftarrow": {'←', clsRel}, "gets": {'←', clsRel}, "rightarrow": {'→', clsRel}, "to": {'→', clsRel},
	"leftrightarrow": {'↔', clsRel}, "Leftarrow": {'⇐', clsRel}, "Rightarrow": {'⇒', clsRel},
	"Leftrightarrow": {'⇔', clsRel}, "iff": {'⇔', clsRel}, "mapsto": {'↦', clsRel},
	"longrightarrow": {'⟶', clsRel}, "longleftarrow": {'⟵', clsRel}, "implies": {'⟹', clsRel},
	"Longrightarrow": {'⟹', clsRel}, "Longleftarrow": {'⟸', clsRel}, "Longleftrightarrow": {'⟺', clsRel},
	"longmapsto": {'⟼', clsRel},
	"uparrow":    {'↑', clsRel}, "downarrow": {'↓', clsRel}, "updownarrow": {'↕', clsRel},
	"nearrow": {'↗', clsRel}, "searrow": {'↘', clsRel}, "swarrow": {'↙', clsRel}, "nwarrow": {'↖', clsRel},
	"hookrightarrow": {'↪', clsRel}, "hookleftarrow": {'↩', clsRel},
	// misc ordinary / symbols
	"infty": {'∞', clsOrd}, "partial": {'∂', clsOrd}, "nabla": {'∇', clsOrd}, "forall": {'∀', clsOrd},
	"exists": {'∃', clsOrd}, "nexists": {'∄', clsOrd}, "emptyset": {'∅', clsOrd}, "varnothing": {'∅', clsOrd},
	"neg": {'¬', clsOrd}, "lnot": {'¬', clsOrd}, "top": {'⊤', clsOrd}, "bot": {'⊥', clsOrd},
	"aleph": {'ℵ', clsOrd}, "beth": {'ℶ', clsOrd}, "gimel": {'ℷ', clsOrd}, "daleth": {'ℸ', clsOrd}, // AMS Hebrew
	"hbar": {'ℏ', clsOrd}, "ell": {'ℓ', clsOrd}, "wp": {'℘', clsOrd},
	"Re": {'ℜ', clsOrd}, "Im": {'ℑ', clsOrd}, "angle": {'∠', clsOrd}, "triangle": {'△', clsOrd},
	"backslash": {'\\', clsOrd}, "prime": {'′', clsOrd}, "surd": {'√', clsOrd},
	"clubsuit": {'♣', clsOrd}, "diamondsuit": {'♢', clsOrd}, "heartsuit": {'♡', clsOrd}, "spadesuit": {'♠', clsOrd},
	"flat": {'♭', clsOrd}, "natural": {'♮', clsOrd}, "sharp": {'♯', clsOrd},
	"dagger": {'†', clsOrd}, "ddagger": {'‡', clsOrd}, "S": {'§', clsOrd}, "P": {'¶', clsOrd},
	"cdots": {'⋯', clsOrd}, "ldots": {'…', clsOrd}, "vdots": {'⋮', clsOrd}, "ddots": {'⋱', clsOrd},
	"dots": {'…', clsOrd}, "sqrt": {'√', clsOrd},
	// delimiters (also used by \left \right)
	"langle": {'⟨', clsOpen}, "rangle": {'⟩', clsClose}, "lceil": {'⌈', clsOpen}, "rceil": {'⌉', clsClose},
	"lfloor": {'⌊', clsOpen}, "rfloor": {'⌋', clsClose}, "vert": {'|', clsOrd}, "Vert": {'‖', clsOrd},
	"lbrace": {'{', clsOpen}, "rbrace": {'}', clsClose}, "|": {'‖', clsOrd},
	// amsmath paired delimiters (\lvert…\rvert = |x|, \lVert…\rVert = ‖x‖): the
	// bodies \abs and \norm expand to, and used directly.
	"lvert": {'|', clsOpen}, "rvert": {'|', clsClose},
	"lVert": {'‖', clsOpen}, "rVert": {'‖', clsClose},
	"lgroup": {'⟮', clsOpen}, "rgroup": {'⟯', clsClose},
	// amsmath colon-relations and negated / slanted relations
	"colon": {':', clsPunct}, "coloneqq": {'≔', clsRel}, "coloneq": {'≔', clsRel},
	"eqqcolon": {'≕', clsRel}, "eqcolon": {'≕', clsRel},
	"nmid": {'∤', clsRel}, "nparallel": {'∦', clsRel},
	"subsetneq": {'⊊', clsRel}, "supsetneq": {'⊋', clsRel},
	"subsetneqq": {'⫋', clsRel}, "supsetneqq": {'⫌', clsRel},
	"leqslant": {'⩽', clsRel}, "geqslant": {'⩾', clsRel},
	"lesssim": {'≲', clsRel}, "gtrsim": {'≳', clsRel},
	"lessgtr": {'≶', clsRel}, "gtrless": {'≷', clsRel},
	"trianglelefteq": {'⊴', clsRel}, "trianglerighteq": {'⊵', clsRel},
	"vartriangle": {'△', clsRel}, "triangleq": {'≜', clsRel},
	// amssymb ordinaries seen in the corpus
	"Diamond": {'◇', clsOrd}, "Box": {'□', clsOrd}, "square": {'□', clsOrd},
	"blacksquare": {'■', clsOrd}, "lozenge": {'◊', clsOrd}, "complement": {'∁', clsOrd},
	"circledast": {'⊛', clsBin}, "circledcirc": {'⊚', clsBin},
	// control symbols
	"{": {'{', clsOpen}, "}": {'}', clsClose},
	// escaped specials: \% \# \& \_ \$ render the literal glyph (common in real
	// papers — a percent, a literal underscore, an ampersand, a dollar in math).
	"%": {'%', clsOrd}, "#": {'#', clsOrd}, "&": {'&', clsOrd},
	"_": {'_', clsOrd}, "$": {'$', clsOrd},
	// mathtools relation-punctuation seen in the corpus
	"vcentcolon": {'∶', clsRel}, "dblcolon": {'∷', clsRel},
	// upgreek: the UPRIGHT Greek alphabet, one \DeclareMathSymbol per name in
	// upgreek.sty. Each takes the same character as its italic counterpart above —
	// this table already keys \mu on U+03BC, the upright codepoint, so \upmu is the
	// same rune and the face decides. Added as a family: a paper that writes \upmu
	// writes \upsigma on the next line, and an unknown one drops the whole formula.
	"upalpha": {'α', clsOrd}, "upbeta": {'β', clsOrd}, "upchi": {'χ', clsOrd}, "updelta": {'δ', clsOrd},
	"upepsilon": {'ϵ', clsOrd}, "upeta": {'η', clsOrd}, "upgamma": {'γ', clsOrd}, "upiota": {'ι', clsOrd},
	"upkappa": {'κ', clsOrd}, "uplambda": {'λ', clsOrd}, "upmu": {'μ', clsOrd}, "upnu": {'ν', clsOrd},
	"upomega": {'ω', clsOrd}, "upphi": {'ϕ', clsOrd}, "uppi": {'π', clsOrd}, "uppsi": {'ψ', clsOrd},
	"uprho": {'ρ', clsOrd}, "upsigma": {'σ', clsOrd}, "uptau": {'τ', clsOrd}, "uptheta": {'θ', clsOrd},
	"upupsilon": {'υ', clsOrd}, "upvarepsilon": {'ε', clsOrd}, "upvarphi": {'φ', clsOrd}, "upvarpi": {'ϖ', clsOrd},
	"upvartheta": {'ϑ', clsOrd}, "upxi": {'ξ', clsOrd}, "upzeta": {'ζ', clsOrd},
	"Updelta": {'Δ', clsOrd}, "Upgamma": {'Γ', clsOrd}, "Uplambda": {'Λ', clsOrd}, "Upomega": {'Ω', clsOrd},
	"Upphi": {'Φ', clsOrd}, "Uppi": {'Π', clsOrd}, "Uppsi": {'Ψ', clsOrd}, "Upsigma": {'Σ', clsOrd},
	"Uptheta": {'Θ', clsOrd}, "Upupsilon": {'Υ', clsOrd}, "Upxi": {'Ξ', clsOrd},
	// amssymb / wasysym / fontmath ordinaries and relations the corpus drops on.
	// Codepoints read from unicode-math-table.tex and confirmed against
	// UnicodeData.txt, not from the AMS font slot, which is an encoding not a
	// character:
	//   U+2713 CHECK MARK                 \checkmark      amssymb AMSa "58
	//   U+21E2 RIGHTWARDS DASHED ARROW    \dashrightarrow unicode-math \rightdasharrow
	//   U+22E1 DOES NOT SUCCEED OR EQUAL  \nsucceq        amssymb AMSb "0F
	//   U+00A7 SECTION SIGN               \mathsection    fontmath.ltx
	//   U+2394                            \hexagon        wasysym
	"checkmark": {'✓', clsOrd}, "mathsection": {'§', clsOrd},
	"dashrightarrow": {'⇢', clsRel}, "nsucceq": {'⋡', clsRel},
	"hexagon": {'\u2394', clsOrd},
	// \varTheta is amsmath's, and it is NOT U+03F4: amsmath.sty:388 declares it at
	// cmmi slot "02, the same slot \Theta occupies in the letters family, so it is
	// the ITALIC capital theta — the upright U+03F4 "greek capital theta symbol"
	// would be a different letter.
	"varTheta": {'Θ', clsOrd},
	// \mathellipsis is not a glyph at all: fontmath.ltx:512 defines it as
	// \mathinner{\ldotp\ldotp\ldotp}, so it sets exactly as \ldots.
	"mathellipsis": {'…', clsOrd},
	// dotless letters and angle ordinaries (amssymb) seen in the corpus
	"imath": {'ı', clsOrd}, "jmath": {'ȷ', clsOrd},
	"measuredangle": {'∡', clsOrd}, "sphericalangle": {'∢', clsOrd},
	// ── 57 symbols the dropped-equation census named, each sourced before it was
	// added. go-tex/engine#466: these are the entries a 999-paper census of the arXiv
	// corpus reports as the first unknown command of an equation the maths layer
	// refused, and together they account for 1930 of the 11292 equations it drops.
	//
	// The CODEPOINT comes from unicode-math-table.tex. The CLASS comes from the
	// package that actually declares the command — amssymb, amsfonts, fontmath.ltx,
	// latexsym or stmaryrd — because that is what a document loading it compiles
	// with, and only from unicode-math where none of them defines it. Where the two
	// disagree the line says so; it is not a typo. Reading the sources first changed
	// four entries a plausible guess would have got wrong:
	//
	//   \blacktriangleleft is the LARGE triangle U+25C0, not the small U+25C2, while
	//   \blacktriangle IS the small U+25B4 — the up/down pair and the left/right pair
	//   take different sizes (unicode-math-table.tex:691,703).
	//
	//   \triangledown is U+25BF, the SMALL open triangle; U+25BD is \bigtriangledown,
	//   which this table already holds. Mapping both to U+25BD would have made two
	//   amssymb symbols identical.
	//
	//   \blacktriangleleft/right are amssymb RELATIONS (amssymb.sty:120-121), which
	//   unicode-math classes as ordinary. \Join is a relation too (latexsym.sty:60),
	//   not the n-ary operator unicode-math gives it.
	//
	//   \smallsetminus takes U+2216, which is also this table's \setminus. Unicode has
	//   no small variant; unicode-math resolves the clash by moving \setminus to
	//   U+29F5, which we do not do because U+2216 is what LaTeX's \setminus means. So
	//   the two render alike — right in meaning, one size too large.
	//
	// Four census entries are deliberately NOT here: \widecheck (97 equations),
	// \underrightarrow (39), \underleftarrow (1) and \dddot (1) are stretchy or
	// combining ACCENTS, and a combining character standing alone in a symbol table
	// is a defect, not a symbol. They need the accent machinery.
	//
	// Every rune below has a glyph in the embedded font, asserted for the whole table
	// by TestEverySymbolHasAGlyphInTheEmbeddedFont — a rune without one is typeset as
	// .notdef, which looks like content and is worse than the drop it replaced.
	"blacktriangleleft": {'◀', clsRel},   // U+25C0 (large) left triangle, filled — amssymb.sty:121 [202 eq; u-m says mathord]
	"Bbbk":              {'𝕜', clsOrd},   // U+1D55C mathematical double-struck small k — amssymb.sty:261 [188 eq; u-m says mathalpha]
	"restriction":       {'↾', clsRel},   // U+21BE up harpoon-right — amssymb.sty:68 (\let\restriction\upharpoonright) [165 eq]
	"lrcorner":          {'⌟', clsClose}, // U+231F lower right corner — amsfonts.sty:77 [152 eq]
	"blacktriangle":     {'▴', clsOrd},   // U+25B4 up triangle, filled — amssymb.sty:123 [139 eq]
	// ── The CLOSING half of three pairs, added because the 57 above SURFACED them. A
	// paper writing \llparenthesis x \rrparenthesis failed on the opener, so the
	// census only ever named the opener; supplying it moved the failure one command to
	// the right. Measured, not guessed: \rrparenthesis appeared with 31 equations,
	// \urcorner with 11 and \rbrack with 1 in the A/B that added the others.
	//
	// \llcorner is deliberately still absent. If any paper wrote it, IT would be the
	// first unknown and the census would name it — the absence is in the place that
	// answers the question, which is why this is not the same argument as the three
	// above.
	// ── 9 more the census named, and the reason they were missed the first time is a
	// defect in my own sweep: it looked unicode-math-table.tex up BY NAME, and
	// unicode-math uses DIFFERENT names for glyphs amssymb already had. So \rhd,
	// \bigcirc and \blacklozenge all reported "no codepoint exists" when the
	// codepoint was in the table under \vartriangleright, \mdlgwhtcircle and
	// \mdlgblklozenge. Each entry below is verified twice: by the Unicode character
	// NAME, and by unicode-math's own entry at that codepoint.
	//
	// Four of them are amsfonts' \mathbin ALIASES of glyphs this table already holds
	// as \mathrel — the documented amssymb pair, declared on four consecutive lines
	// (amsfonts.sty:157-160). The class is the only difference and it is the whole
	// point: \lhd is a binary operation, \vartriangleleft a relation, and they take
	// different spacing. \unrhd is not in the census; it is here because it is the
	// fourth line of the same declaration.
	// MnSymbol's own two, verified by Unicode name and by unicode-math's entry at each
	// codepoint. 159 equations over 2 papers.
	//
	// ⛔ The paper carrying 157 of them redeclares \medsquare as \mathrel in its own
	// modalops.sty, while MnSymbol.sty:998 says \mathbin. MnSymbol wins here because it
	// is the package of record — and the choice is UNOBSERVABLE in that paper anyway: it
	// writes \boxmodal{\medsquare}, which wraps the symbol in
	// \modalop{\text{\raisebox{\scalebox{\ensuremath{…}}}}}, so an outer class governs.
	//
	// The paper's five other names — \medsquaredot, \medsquareminus, \medsquarevert,
	// \medsquareplus, \medsquaretimes — are NOT MnSymbol commands, they are declared in
	// that paper's own .sty. They are deliberately absent: a general table is not the
	// place for one paper's names, and the fix that serves them is the engine honouring
	// a paper's \DeclareMathSymbol. Each is used exactly ONCE in the body, against 480
	// uses of \medsquare and 93 of \medsquaredot, so almost nothing rests on them.
	//
	// And \medsquarevert could not be served in any case: Unicode has no squared
	// vertical bar, and in a paper whose subject is telling seven modalities apart, a
	// substituted glyph would merge two of them.
	"medsquare":  {'◻', clsBin}, // U+25FB WHITE MEDIUM SQUARE — MnSymbol.sty:998 [157 eq]
	"meddiamond": {'◇', clsBin}, // U+25C7 WHITE DIAMOND — MnSymbol.sty:1005 [2 eq]
	"lhd":        {'⊲', clsBin}, // U+22B2 NORMAL SUBGROUP OF — amsfonts.sty:157 [87 eq]
	"rhd":        {'⊳', clsBin}, // U+22B3 CONTAINS AS NORMAL SUBGROUP — amsfonts.sty:159 [92 eq]
	"unlhd":      {'⊴', clsBin}, // U+22B4 NORMAL SUBGROUP OF OR EQUAL TO — amsfonts.sty:158 [2 eq]
	"unrhd":      {'⊵', clsBin}, // U+22B5 CONTAINS AS NORMAL SUBGROUP OR EQUAL — amsfonts.sty:160
	// \bigcirc is NOT \circ: U+25CB is the WHITE CIRCLE, U+2218 the much smaller RING
	// OPERATOR this table already holds as \circ. Here fontmath and unicode-math agree
	// on the class for once.
	"bigcirc": {'○', clsBin}, // U+25CB WHITE CIRCLE — fontmath.ltx:294 [70 eq]
	// amssymb says \mathord where unicode-math's \mdlgblklozenge says mathbin; the
	// package that declares the command wins, as everywhere in this table.
	"blacklozenge": {'⧫', clsOrd}, // U+29EB BLACK LOZENGE — amssymb.sty:51 [62 eq]
	// stmaryrd says \mathord where unicode-math's \downzigzagarrow says mathrel.
	"lightning": {'↯', clsOrd}, // U+21AF DOWNWARDS ZIGZAG ARROW — stmaryrd.sty:122 [14 eq]
	// AMS's small variants. Unicode has no small smile or frown, exactly as it has no
	// small set minus, so these take the same codepoints as \smile and \frown and set
	// alike — right in meaning, one size too large. Stated rather than hidden.
	"smallsmile": {'⌣', clsRel}, // U+2323 — amssymb.sty:140, renders as \smile [3 eq]
	"smallfrown": {'⌢', clsRel}, // U+2322 — amssymb.sty:141, renders as \frown [2 eq]
	// \intop is \int with \displaylimits (fontmath.ltx:253); same glyph, and clsOp is
	// what puts the limits where \nolimits/\limits then move them.
	"intop": {'∫', clsOp}, // U+222B — fontmath.ltx:253 [2 eq]
	//
	// ⛔ LEFT OUT, and each for the reason \llceil is out — no codepoint carries the
	// meaning, and a wrong character on a display is worse than a reported drop:
	//
	//   \moo (52 eq) and \fatsemi (1) are stmaryrd's own glyphs in the stmry font.
	//   \lhook (3) is a Computer Modern PIECE of \hookrightarrow, not a character.
	//   \nsubseteqq (1) has no precomposed negation: U+2AC5 is \subseteqq ITSELF,
	//   which is what my first proposal got wrong until the Unicode name was checked.
	"rrparenthesis":      {'\u2988', clsClose}, // z notation right image bracket — stmaryrd.sty:170 [31 eq]
	"urcorner":           {'\u231D', clsClose}, // upper right corner — amsfonts.sty:75 [11 eq]
	"rbrack":             {']', clsClose},      // latex.ltx:565 is \def\rbrack{]} — literally the character [1 eq]
	"Lbag":               {'⟅', clsOpen},       // U+27C5 left s-shaped bag delimiter (Unicode name) — stmaryrd.sty:166 [109 eq]
	"triangledown":       {'▿', clsOrd},        // U+25BF down triangle, open — amssymb.sty:124 [103 eq]
	"smallsetminus":      {'∖', clsBin},        // U+2216 small set minus (cf. reverse solidus) — amssymb.sty:251 [85 eq]
	"blacktriangleright": {'▶', clsRel},        // U+25B6 (large) right triangle, filled — amssymb.sty:120 [74 eq; u-m says mathord]
	"rightharpoonup":     {'⇀', clsRel},        // U+21C0 right harpoon-up — fontmath.ltx:351 [67 eq]
	"blacktriangledown":  {'▾', clsOrd},        // U+25BE down triangle, filled — amssymb.sty:119 [59 eq]
	"longleftrightarrow": {'⟷', clsRel},        // U+27F7 long left right arrow — unicode-math-table.tex:865 [56 eq]
	"upharpoonright":     {'↾', clsRel},        // U+21BE /upharpoonright /restriction a: up harpoon-right — amssymb.sty:67 [56 eq]
	"Downarrow":          {'⇓', clsRel},        // U+21D3 down double arrow — fontmath.ltx:479 [55 eq]
	"frown":              {'⌢', clsRel},        // U+2322 down curve — fontmath.ltx:348 [40 eq]
	"Uparrow":            {'⇑', clsRel},        // U+21D1 up double arrow — fontmath.ltx:477 [38 eq]
	"looparrowright":     {'↬', clsRel},        // U+21AC right arrow-looped — amssymb.sty:81 [38 eq]
	"eqdef":              {'≝', clsRel},        // U+225D equals by definition — unicode-math-table.tex:421 [30 eq]
	"llparenthesis":      {'⦇', clsOpen},       // U+2987 z notation left image bracket — stmaryrd.sty:169 [28 eq]
	"rightleftharpoons":  {'⇌', clsRel},        // U+21CC right harpoon over left — amssymb.sty:55 [24 eq]
	"nrightarrow":        {'↛', clsRel},        // U+219B not right arrow — amssymb.sty:228 [22 eq]
	"sslash":             {'⫽', clsBin},        // U+2AFD double solidus operator — stmaryrd.sty:102 [22 eq]
	"backsim":            {'∽', clsRel},        // U+223D reverse similar — amssymb.sty:163 [18 eq]
	"bigsqcap":           {'⨅', clsOp},         // U+2A05 n-ary square intersection operator — stmaryrd.sty:196 [17 eq]
	"mho":                {'℧', clsOrd},        // U+2127 conductance — amssymb.sty:239 [14 eq]
	"rightleftarrows":    {'⇄', clsRel},        // U+21C4 right arrow over left arrow — amssymb.sty:75 [12 eq]
	"ulcorner":           {'⌜', clsOpen},       // U+231C upper left corner — amsfonts.sty:74 [11 eq]
	"succsim":            {'≿', clsRel},        // U+227F succeeds, similar — amssymb.sty:83 [8 eq]
	"nsubseteq":          {'⊈', clsRel},        // U+2288 not subset, equals — amssymb.sty:213 [7 eq]
	"Cup":                {'⋓', clsBin},        // U+22D3 /cup /doublecup b: double union — amssymb.sty:144 [6 eq]
	"geqq":               {'≧', clsRel},        // U+2267 greater, double equals — amssymb.sty:107 [6 eq]
	"multimap":           {'⊸', clsRel},        // U+22B8 /multimap a: — amssymb.sty:86 [6 eq]
	"rightarrowtail":     {'↣', clsRel},        // U+21A3 right arrow-tailed — amssymb.sty:72 [6 eq]
	"Join":               {'⨝', clsRel},        // U+2A1D join — latexsym.sty:60 [5 eq; u-m says mathop]
	"Rbag":               {'⟆', clsClose},      // U+27C6 right s-shaped bag delimiter (Unicode name) — stmaryrd.sty:167 [5 eq]
	"dotminus":           {'∸', clsBin},        // U+2238 minus sign, dot above — unicode-math-table.tex:382 [5 eq]
	"mapsfrom":           {'↤', clsRel},        // U+21A4 maps to, leftward — unicode-math-table.tex:242 [5 eq]
	"nleq":               {'≰', clsRel},        // U+2270 not less-than-or-equal — amssymb.sty:173 [5 eq]
	"nvDash":             {'⊭', clsRel},        // U+22AD not vertical, double dash — amssymb.sty:221 [5 eq]
	"leftrightarrows":    {'⇆', clsRel},        // U+21C6 left arrow over right arrow — amssymb.sty:74 [4 eq]
	"leqq":               {'≦', clsRel},        // U+2266 less, double equals — amssymb.sty:100 [4 eq]
	"nprec":              {'⊀', clsRel},        // U+2280 not precedes — amssymb.sty:177 [4 eq]
	"Subset":             {'⋐', clsRel},        // U+22D0 double subset — amssymb.sty:142 [3 eq]
	"lll":                {'⋘', clsRel},        // U+22D8 /ll /lll /llless r: triple less-than — amssymb.sty:156 [3 eq]
	"nRightarrow":        {'⇏', clsRel},        // U+21CF not implies — amssymb.sty:230 [3 eq]
	"precneqq":           {'⪵', clsRel},        // U+2AB5 precedes above not equal to — amssymb.sty:193 [3 eq]
	"leftrightharpoons":  {'⇋', clsRel},        // U+21CB left harpoon over right — amssymb.sty:56 [2 eq]
	"smile":              {'⌣', clsRel},        // U+2323 up curve — fontmath.ltx:347 [2 eq]
	"approxeq":           {'≊', clsRel},        // U+224A approximate, equals — amssymb.sty:254 [1 eq]
	"fint":               {'⨏', clsOp},         // U+2A0F integral average with slash — unicode-math-table.tex:1145 [1 eq]
	"gtrapprox":          {'⪆', clsRel},        // U+2A86 greater-than or approximate — amssymb.sty:85 [1 eq]
	"gtreqqless":         {'⪌', clsRel},        // U+2A8C greater-than above double-line equal above less-than — amssymb.sty:129 [1 eq]
	"lbrack":             {'[', clsOpen},       // U+005B left square bracket — unicode-math-table.tex:22 [1 eq]
	"lessapprox":         {'⪅', clsRel},        // U+2A85 less-than or approximate — amssymb.sty:94 [1 eq]
	"lneq":               {'⪇', clsRel},        // U+2A87 less-than and single-line not equal to — amssymb.sty:183 [1 eq]
	"lnsim":              {'⋦', clsRel},        // U+22E6 less, not similar — amssymb.sty:189 [1 eq]
	"ncong":              {'≇', clsRel},        // U+2247 not congruent with — amssymb.sty:200 [1 eq]
}
