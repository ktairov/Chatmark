package localtools

import (
	"math"
	"slices"
	"strings"
	"unicode"
)

func words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

type chunk struct {
	text                  string
	name                  string
	start, end            int
	line, column, endLine int
	pages                 int
	score                 float64
}

func rank(chunks []chunk, query string) []chunk {
	terms := map[string]int{}
	for _, term := range words(query) {
		if len(terms) < 64 {
			terms[term] = 0
		}
	}
	counters := make([]map[string]int, len(chunks))
	lengths := make([]int, len(chunks))
	total := 0
	for i, c := range chunks {
		tokens := words(c.text)
		lengths[i] = len(tokens)
		total += len(tokens)
		counts := map[string]int{}
		for _, token := range tokens {
			if _, ok := terms[token]; ok {
				counts[token]++
			}
		}
		for term := range counts {
			terms[term]++
		}
		counters[i] = counts
	}
	if total == 0 {
		return nil
	}
	average := float64(total) / float64(len(chunks))
	var matches []chunk
	for i, c := range chunks {
		normalization := 1.2 * (.25 + .75*float64(lengths[i])/average)
		for term, count := range counters[i] {
			df, tf := float64(terms[term]), float64(count)
			idf := math.Log1p((float64(len(chunks)) - df + .5) / (df + .5))
			c.score += idf * (tf * 2.2) / (tf + normalization)
		}
		if c.score > 0 {
			matches = append(matches, c)
		}
	}
	slices.SortStableFunc(matches, func(a, b chunk) int {
		if a.score > b.score {
			return -1
		}
		if a.score < b.score {
			return 1
		}
		return 0
	})
	return matches
}

// Chunks retain character offsets and source line ranges, including when a
// single long line spans multiple chunks.
func textChunks(text, name string, pages int) []chunk {
	runes := []rune(text)
	var result []chunk
	line, column := 1, 1
	for start := 0; start < len(runes); {
		end := min(start+1600, len(runes))
		if end < len(runes) {
			for i := end - 1; i > start+800; i-- {
				if unicode.IsSpace(runes[i]) {
					end = i + 1
					break
				}
			}
		}
		nextLine, nextColumn := line, column
		endLine := line
		for _, r := range runes[start:end] {
			endLine = nextLine
			if r == '\n' {
				nextLine++
				nextColumn = 1
			} else {
				nextColumn++
			}
		}
		result = append(result, chunk{text: string(runes[start:end]), name: name, start: start, end: end, line: line, column: column, endLine: endLine, pages: pages})
		start, line, column = end, nextLine, nextColumn
	}
	return result
}
