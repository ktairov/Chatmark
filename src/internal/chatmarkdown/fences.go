package chatmarkdown

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var fenceLine = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")
var rustCharacter = regexp.MustCompile(`^'(?:\\(?:u\{[^}]+\}|x[0-9a-fA-F]{2}|.)|[^'\\\r\n])'`)

type rustLex struct {
	rawEnd       string
	quoted       bool
	commentDepth int
}

func (s *rustLex) scan(line string) {
	for i := 0; i < len(line); {
		rest := line[i:]
		switch {
		case s.rawEnd != "":
			end := strings.Index(rest, s.rawEnd)
			if end == -1 {
				return
			}
			i += end + len(s.rawEnd)
			s.rawEnd = ""
		case s.commentDepth > 0:
			switch {
			case strings.HasPrefix(rest, "/*"):
				s.commentDepth++
				i += 2
			case strings.HasPrefix(rest, "*/"):
				s.commentDepth--
				i += 2
			default:
				i++
			}
		case s.quoted:
			if rest[0] == '\\' {
				i += 2
				continue
			}
			s.quoted = rest[0] != '"'
			i++
		case strings.HasPrefix(rest, "//"):
			return
		case strings.HasPrefix(rest, "/*"):
			s.commentDepth++
			i += 2
		case rest[0] == '"':
			s.quoted = true
			i++
		case rest[0] == '\'':
			if literal := rustCharacter.FindString(rest); literal != "" {
				i += len(literal)
			} else {
				i++
			}
		case rest[0] == 'r':
			index := i
			if index > 0 && (line[index-1] == 'b' || line[index-1] == 'c') {
				index--
			}
			before, _ := utf8.DecodeLastRuneInString(line[:index])
			if before == '_' || unicode.IsLetter(before) || unicode.IsDigit(before) {
				i++
				continue
			}
			hashes := len(rest[1:]) - len(strings.TrimLeft(rest[1:], "#"))
			if hashes <= 255 && hashes+1 < len(rest) && rest[hashes+1] == '"' {
				s.rawEnd = "\"" + rest[1:hashes+1]
				i += hashes + 2
			} else {
				i++
			}
		default:
			i++
		}
	}
}

// repairRustFences widens an enclosing backtick fence if a Rust raw
// string contains its own Markdown fence, retaining the full code body.
func repairRustFences(source string) string {
	if !strings.Contains(source, "```") || !strings.Contains(source, "r#") && !strings.Contains(source, `r"`) {
		return source
	}
	lines := strings.Split(source, "\n")
	var state rustLex
	var marker string
	start, inner := 0, 0
	rust := false
	finish := func(end int, closing string) {
		if inner < len(marker) {
			return
		}
		widen := func(line int, old string) {
			in := len(lines[line]) - len(strings.TrimLeft(lines[line], " "))
			lines[line] = lines[line][:in] + strings.Repeat("`", inner+1) + lines[line][in+len(old):]
		}
		widen(start, marker)
		if end >= 0 {
			widen(end, closing)
		}
	}
	for i, line := range lines {
		match := fenceLine.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
		if marker == "" {
			if len(match) == 0 || match[1][0] == '`' && strings.Contains(match[2], "`") {
				continue
			}
			start, marker, inner, state = i, match[1], 0, rustLex{}
			info := strings.Fields(strings.ToLower(match[2]))
			rust = marker[0] == '`' && len(info) > 0 && (info[0] == "rust" || info[0] == "rs")
			continue
		}
		if len(match) > 0 && match[1][0] == marker[0] && len(match[1]) >= len(marker) {
			if state.rawEnd == "" && strings.TrimSpace(match[2]) == "" {
				finish(i, match[1])
				marker = ""
				continue
			}
			if state.rawEnd != "" {
				inner = max(inner, len(match[1]))
			}
		}
		if rust {
			state.scan(line)
		}
	}
	if marker != "" {
		finish(-1, "")
	}
	return strings.Join(lines, "\n")
}
