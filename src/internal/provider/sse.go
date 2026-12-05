package provider

import (
	"bufio"
	"errors"
	"io"
	"strings"
)

const maxStreamEventBytes = 8 << 20

// readSSE owns framing and size limits. Protocol consumers decide which event
// confirms completion; a transport EOF alone never confirms a complete response.
func readSSE(reader io.Reader, consume func(string) error, done *bool) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), maxStreamEventBytes)
	var event strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		if fragment, ok := strings.CutPrefix(line, "data:"); ok {
			if event.Len()+len(fragment)+1 > maxStreamEventBytes {
				return errors.New("Provider event exceeds the stream size limit")
			}
			if event.Len() > 0 {
				event.WriteByte('\n')
			}
			event.WriteString(strings.TrimPrefix(fragment, " "))
		} else if line == "" && event.Len() > 0 {
			if err := consume(event.String()); err != nil {
				return err
			}
			event.Reset()
			if *done {
				return nil
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if event.Len() > 0 {
		if err := consume(event.String()); err != nil {
			return err
		}
	}
	if !*done {
		return io.ErrUnexpectedEOF
	}
	return nil
}
