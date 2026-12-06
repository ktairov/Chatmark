// Package timestamps compares persisted RFC3339 timestamps by instant.
package timestamps

import (
	"strings"
	"time"
)

// Compare orders valid timestamps chronologically. Invalid values sort before
// valid values, with a deterministic lexical order among invalid values.
func Compare(a, b string) int {
	left, leftErr := time.Parse(time.RFC3339Nano, a)
	right, rightErr := time.Parse(time.RFC3339Nano, b)
	switch {
	case leftErr == nil && rightErr == nil:
		return left.Compare(right)
	case leftErr == nil:
		return 1
	case rightErr == nil:
		return -1
	default:
		return strings.Compare(a, b)
	}
}
