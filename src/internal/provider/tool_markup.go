package provider

import (
	"regexp"
	"strings"
)

var toolMarkup = regexp.MustCompile(`(?i)<\s*/?\s*[|｜]\s*DSML\s*[|｜]|<\s*/?\s*(?:tool_calls?|function_calls)\s*>|<\s*function\s*=`)

// leakedToolMarkup detects protocol text outside Markdown code examples.
func leakedToolMarkup(text string) int {
	offset, fenceLength := 0, 0
	var fence byte
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		run := 0
		if trimmed != "" && (trimmed[0] == '`' || trimmed[0] == '~') {
			run = delimiterLength(trimmed)
		}
		switch {
		case run >= 3:
			if fenceLength == 0 {
				fence, fenceLength = trimmed[0], run
			} else if trimmed[0] == fence && run >= fenceLength && strings.TrimSpace(trimmed[run:]) == "" {
				fenceLength = 0
			}
		case fenceLength == 0 && strings.Contains(line, "<"):
			for _, match := range toolMarkup.FindAllStringIndex(line, -1) {
				if !inInlineCode(line[:match[0]]) {
					return offset + match[0]
				}
			}
		}
		offset += len(line) + 1
	}
	return -1
}

func delimiterLength(text string) int {
	n := 1
	for n < len(text) && text[n] == text[0] {
		n++
	}
	return n
}

func inInlineCode(prefix string) bool {
	open := 0
	for {
		i := strings.IndexByte(prefix, '`')
		if i < 0 {
			return open != 0
		}
		length := delimiterLength(prefix[i:])
		if open == length {
			open = 0
		} else if open == 0 {
			open = length
		}
		prefix = prefix[i+length:]
	}
}
