package chatmarkdown

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	hyphen            = "\u2010"
	nonbreakingHyphen = "\u2011"
)

var dashRun = regexp.MustCompile(`[-\x{2010}\x{2011}]{2,}`)

func mayContainDashRun(text string) bool {
	return strings.Contains(text, "--") || strings.ContainsAny(text, hyphen+nonbreakingHyphen)
}

func typographicDashes(text string) string {
	if !mayContainDashRun(text) {
		return text
	}
	var out strings.Builder
	last := 0
	for _, match := range dashRun.FindAllStringIndex(text, -1) {
		start, end := match[0], match[1]
		run := text[start:end]
		count := utf8.RuneCountInString(run)
		if count > 3 || escapedDash(text, start) {
			continue
		}
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, size := utf8.DecodeRuneInString(text[end:])
		afterSuffix, _ := utf8.DecodeRuneInString(text[end+size:])
		replacement := "–"
		switch {
		case before >= '0' && before <= '9' && (after == 'х' || after == 'Х') &&
			!unicode.IsLetter(afterSuffix) && !unicode.IsDigit(afterSuffix):
			replacement = "-"
			if strings.Contains(run, nonbreakingHyphen) {
				replacement = nonbreakingHyphen
			} else if strings.Contains(run, hyphen) {
				replacement = hyphen
			}
		case len(run) != count:
			// Unicode hyphens are not TeX-style dash shorthand.
			continue
		case count == 3:
			replacement = "—"
		case (start == 0 || unicode.IsSpace(before) || strings.ContainsRune("([{", before)) &&
			(unicode.IsLetter(after) || unicode.IsDigit(after)):
			// A bare option such as --help is still common in Markdown prose.
			continue
		}
		out.WriteString(text[last:start])
		out.WriteString(replacement)
		last = end
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

func escapedDash(text string, start int) bool {
	i := start
	for i > 0 && text[i-1] == '\\' {
		i--
	}
	return (start-i)%2 != 0
}
