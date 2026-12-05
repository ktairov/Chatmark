package provider

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestSSEFramingAndTerminalEvents(t *testing.T) {
	for _, ending := range []string{"\n\n", ""} {
		done := false
		var events []string
		err := readSSE(strings.NewReader(": heartbeat\r\n\r\ndata: first\r\ndata: second\r\n\r\ndata: [DONE]"+ending), func(raw string) error {
			events = append(events, raw)
			done = raw == "[DONE]"
			return nil
		}, &done)
		if err != nil || len(events) != 2 || events[0] != "first\nsecond" || !done {
			t.Fatalf("Unexpected SSE frames: %q, %v", events, err)
		}
	}
	done := false
	if err := readSSE(strings.NewReader("data: partial\n\n"), func(string) error { return nil }, &done); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("Unfinished stream returned %v", err)
	}
}

func TestSSERejectsOversizedMultilineEvent(t *testing.T) {
	done := false
	fragment := "data: " + strings.Repeat("a", 1024) + "\n"
	err := readSSE(strings.NewReader(strings.Repeat(fragment, maxStreamEventBytes/1024+1)), func(string) error {
		t.Fatal("An oversized event reached its consumer")
		return nil
	}, &done)
	if err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("Oversized event returned %v", err)
	}
}
