package provider

import (
	"context"
	"errors"
	"sync"
	"time"
)

var errChatGPTIdle = interruptedStreamError{"ChatGPT stream stopped making progress before completion."}

func streamChatGPTResponse(ctx context.Context, cfg Config, endpoint string, body any, stream *nativeStream, inactivity time.Duration) error {
	maximum, finish := context.WithTimeoutCause(ctx, 30*time.Minute, errors.New("ChatGPT stream exceeded its maximum duration."))
	defer finish()
	request, cancel := context.WithCancelCause(maximum)

	// Only decoded response progress extends this window. HTTP activity such
	// as heartbeats or an incomplete SSE event does not keep it alive.
	var mu sync.Mutex
	deadline := time.Now().Add(inactivity)
	var timer *time.Timer
	mu.Lock()
	timer = time.AfterFunc(inactivity, func() {
		mu.Lock()
		defer mu.Unlock()
		if request.Err() != nil {
			return
		}
		if remaining := time.Until(deadline); remaining > 0 {
			timer.Reset(remaining)
		} else {
			cancel(errChatGPTIdle)
		}
	})
	mu.Unlock()
	defer func() {
		mu.Lock()
		cancel(nil)
		timer.Stop()
		mu.Unlock()
	}()
	markProgress := func() {
		mu.Lock()
		deadline = time.Now().Add(inactivity)
		mu.Unlock()
	}

	status := ""
	setStatus := func(next string) {
		if status != next {
			status = next
			stream.emit(Delta{Status: next, ClearStatus: next == ""})
		}
	}
	defer setStatus("")

	response, err := streamRequest(request, cfg, endpoint, body)
	if err == nil {
		defer response.Close()
		markProgress() // Start the stream window once the headers arrive.
		err = readNativeSSE(response, chatGPTEvents(stream, markProgress, setStatus), &stream.done)
	}
	if cause := context.Cause(request); cause != nil {
		return cause
	}
	return err
}
