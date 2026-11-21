package chatmarkdown

import (
	"regexp"
	"strings"
)

var (
	amountPattern   = regexp.MustCompile(`^\$\d[\d,.]*`)
	numericVariable = regexp.MustCompile(`^[a-zA-Z]+\$`)
	parenPattern    = regexp.MustCompile(`^\(([^)\n]*)\)([^\n]*)`)
	mathOperators   = regexp.MustCompile(`[+*/=^_\\]`)
	breakPattern    = regexp.MustCompile(`(?i)^<br\s*/?\s*>`)
)

func escaped(s string, i int) bool {
	n := 0
	for j := i - 1; j >= 0 && s[j] == '\\'; j-- {
		n++
	}
	return n%2 == 1
}

func currency(s string, i int) bool {
	if escaped(s, i) || (i > 0 && s[i-1] == '$') {
		return false
	}
	amount := amountPattern.FindString(s[i:])
	if amount == "" {
		return false
	}
	rest := s[i+len(amount):]
	if strings.HasPrefix(rest, "$") || numericVariable.MatchString(rest) {
		return false
	}
	next := strings.TrimLeft(rest, " \t\r\n")
	if strings.HasPrefix(next, "(") {
		m := parenPattern.FindStringSubmatch(next)
		if len(m) > 0 && strings.Contains(m[2], "$") && (strings.HasPrefix(strings.TrimSpace(m[2]), "$") || mathOperators.MatchString(m[1])) {
			return false
		}
	} else if len(next) > 0 && strings.ContainsRune("+-*/=^_{}\\[%", rune(next[0])) {
		return false
	}
	if len(next) > 0 && (next[0] == '<' || next[0] == '>') && !breakPattern.MatchString(next) {
		return false
	}
	return true
}

// normalizeMath follows Plainmark's distinction between prices and
// numeric inline math. The text is already outside Markdown code blocks.
func normalizeMath(s string) string {
	var out strings.Builder
	ticks := 0
	for i := 0; i < len(s); {
		if s[i] == '`' && (ticks != 0 || !escaped(s, i)) {
			j := i + 1
			for j < len(s) && s[j] == '`' {
				j++
			}
			n := j - i
			if ticks == 0 {
				ticks = n
			} else if ticks == n {
				ticks = 0
			}
			out.WriteString(s[i:j])
			i = j
			continue
		}
		if ticks == 0 && s[i] == '\\' && i+1 < len(s) && !escaped(s, i) && (s[i+1] == '(' || s[i+1] == '[') {
			close := `\)`
			if s[i+1] == '[' {
				close = `\]`
			}
			if end := strings.Index(s[i+2:], close); end >= 0 {
				end += i + 4
				out.WriteString(s[i:end])
				i = end
				continue
			}
		}
		if ticks == 0 && s[i] == '$' && !escaped(s, i) {
			if currency(s, i) {
				out.WriteString(`\$`)
				i++
				continue
			}
			width := 1
			for i+width < len(s) && s[i+width] == '$' {
				width++
			}
			end := -1
			for j := i + width; j < min(len(s), i+4096); j++ {
				if width == 1 && (s[j] == '`' || s[j] == '\n') {
					break
				}
				if s[j] != '$' || escaped(s, j) {
					continue
				}
				z := j + 1
				for z < len(s) && s[z] == '$' {
					z++
				}
				if z-j == width && (width != 1 || !currency(s, j)) {
					end = j
					break
				}
				j = z - 1
			}
			if end > i+width && strings.TrimSpace(s[i+width:end]) != "" {
				if width == 1 {
					out.WriteString(`\(`)
					out.WriteString(s[i+1 : end])
					out.WriteString(`\)`)
				} else {
					out.WriteString(s[i : end+width])
				}
				i = end + width
				continue
			}
			out.WriteString(s[i : i+width])
			i += width
			continue
		}
		out.WriteByte(s[i])
		i++
	}
	return out.String()
}
