package provider

import (
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	maxStreamRetries     = 2
	RestoringConnection  = "Restoring connection…"
	CorrectingToolFormat = "Correcting tool-call format…"
	FinishingFromTools   = "Finishing answer from collected results…"
)

type streamRecovery struct {
	costs       requestCosts
	usage       Usage
	corrections int
	recovered   bool
}

func (r *streamRecovery) publish(emit func(Delta)) {
	if costs := r.costs.summary(); costs.Reported != nil {
		emit(Delta{Costs: costs})
	}
}

// turn retries the model request with fresh tool fragments. Completed calls and
// their results are already in messages and stay outside the retry loop.
func (r *streamRecovery) turn(ctx context.Context, cfg Config, messages []Message, tools []Tool, hasToolResults bool, emit func(Delta)) (*toolRound, string, error) {
	var content strings.Builder
	var correction string
	retries, corrected, finalOnly := 0, false, false
	for {
		if err := ctx.Err(); err != nil {
			return nil, content.String(), err
		}
		request := continuationRequest(messages, content.String(), correction)
		round := &toolRound{definitions: tools, calls: map[int]call{}}
		wireRound := round
		if len(tools) == 0 {
			wireRound = nil
		}
		var usage Usage
		var cost *float64
		start := content.Len()
		previous := content.String()
		var repeated strings.Builder
		write := func(value string) {
			if value != "" {
				content.WriteString(value)
				emit(Delta{Content: value})
			}
		}
		err := streamRound(ctx, cfg, request, wireRound, func(delta Delta) {
			if delta.Status != "" || delta.ClearStatus {
				emit(Delta{Status: delta.Status, ClearStatus: delta.ClearStatus})
			}
			if delta.Usage.Input != nil {
				usage.Input = delta.Usage.Input
			}
			if delta.Usage.Output != nil {
				usage.Output = delta.Usage.Output
			}
			if delta.Reasoning != "" {
				emit(Delta{Reasoning: delta.Reasoning})
			}
			if delta.Content == "" {
				return
			}
			if previous == "" {
				write(delta.Content)
				return
			}
			repeated.WriteString(delta.Content)
			if skip, pending := replayOverlap(previous, repeated.String()); !pending {
				write(repeated.String()[skip:])
				previous = ""
			}
		}, func(value float64) { cost = &value })
		if previous != "" {
			skip, pending := replayOverlap(previous, repeated.String())
			// If the retry also failed, an unfinished echo of the start adds no
			// new information. Retain ambiguous text from completed attempts.
			if !pending || err == nil || repeated.Len() < 12 || !strings.HasPrefix(previous, repeated.String()) {
				write(repeated.String()[skip:])
			}
		}
		r.costs.add(cost)
		r.usage = mergeUsage(r.usage, usage)
		if r.usage.Input != nil || r.usage.Output != nil {
			emit(Delta{Usage: r.usage})
		}
		offset := leakedToolMarkup(content.String())
		if offset >= 0 {
			clean := content.String()[:offset]
			emit(Delta{TrimContent: content.Len() - len(clean)})
			content.Reset()
			content.WriteString(clean)
		}
		if ctx.Err() != nil {
			return nil, content.String(), ctx.Err()
		}
		if err != nil && !transientStreamError(err) {
			return nil, content.String(), err
		}
		if err != nil && offset < 0 {
			if retries >= maxStreamRetries {
				return nil, content.String(), err
			}
			emit(Delta{Status: RestoringConnection})
			if err := waitForRetry(ctx, retryDelay("", time.Now(), retries)); err != nil {
				return nil, content.String(), err
			}
			retries++
			r.recovered = true
			continue
		}
		if offset < 0 {
			if (corrected || finalOnly || retries > 0 && start > 0) && len(round.calls) == 0 && strings.TrimSpace(content.String()[start:]) == "" {
				return nil, content.String(), errors.New("The model returned no new answer after recovery")
			}
			round.request = request
			return round, content.String()[start:], nil
		}
		if !corrected && r.corrections < 2 {
			correction = "Your previous response printed tool-call markup as text. The markup was not executed. Use the structured tool API if a new tool is necessary, or write the answer normally. Do not print tool-call markup."
			corrected = true
			r.corrections++
			r.recovered = true
			emit(Delta{Status: CorrectingToolFormat})
			continue
		}
		if hasToolResults && !finalOnly {
			finalOnly = true
			tools = nil
			correction = "Write the final answer from the existing tool results. No tools are available. Acknowledge any missing information without printing tool-call markup."
			r.recovered = true
			emit(Delta{Status: FinishingFromTools})
			continue
		}
		return nil, content.String(), errors.New("The model still returned tool-call markup after correction")
	}
}

func continuationRequest(messages []Message, partial, correction string) []Message {
	if partial == "" && correction == "" {
		return messages
	}
	request := slices.Clone(messages)
	instruction := correction
	if partial != "" {
		request = append(request, Message{Role: "assistant", Content: partial})
		instruction += "\nContinue exactly where the partial answer ends. Preserve its language and Markdown structure. Do not repeat the text already shown or mention this instruction."
	}
	instruction += "\nCompleted tool results remain valid. Do not repeat completed tool actions."
	return append(request, Message{Role: "user", Content: strings.TrimSpace(instruction)})
}

func transientStreamError(err error) bool {
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		return true
	}
	if errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) || errors.Is(err, syscall.EPIPE) {
		return true
	}
	var temporary interruptedStreamError
	if errors.As(err, &temporary) {
		return true
	}
	var network net.Error
	return errors.As(err, &network) && (network.Timeout() || network.Temporary())
}

type interruptedStreamError struct{ message string }

func (err interruptedStreamError) Error() string { return err.message }

func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

// replayOverlap removes a verbatim replay of the saved prose or its tail. Wait
// for more chunks only while the incoming text could still be a longer match.
func replayOverlap(previous, incoming string) (skip int, pending bool) {
	const minTailOverlap = 12
	if strings.HasPrefix(incoming, previous) {
		return len(previous), false
	}
	pending = strings.HasPrefix(previous, incoming)
	tail := previous[max(0, len(previous)-4096):]
	for i := 0; i+minTailOverlap <= len(tail); i++ {
		if !utf8.RuneStart(tail[i]) {
			continue
		}
		suffix := tail[i:]
		if strings.HasPrefix(suffix, incoming) && len(suffix) > len(incoming) {
			pending = true
		}
		if skip == 0 && strings.HasPrefix(incoming, suffix) {
			skip = len(suffix)
			break
		}
	}
	return skip, pending
}
