package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

type nativeStream struct {
	round *toolRound
	emit  func(Delta)
	usage Usage
	done  bool
}

func (s *nativeStream) addCall(id, name string, arguments json.RawMessage) error {
	if s.round == nil || len(s.round.definitions) == 0 {
		return errors.New("Provider requested unavailable tools")
	}
	trimmed := bytes.TrimSpace(arguments)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return errors.New("Tool arguments must be a JSON object")
	}
	index := len(s.round.calls)
	argumentString, err := json.Marshal(string(arguments))
	if err != nil {
		return err
	}
	w := wireCall{Index: &index, ID: id}
	w.Function.Name, w.Function.Arguments = name, argumentString
	return s.round.accept([]wireCall{w}, false)
}

func (s *nativeStream) preserve(raw json.RawMessage) {
	if s.round != nil {
		s.round.providerParts = append(s.round.providerParts, raw)
	}
}

func (s *nativeStream) finish() {
	if s.round != nil {
		s.round.terminal = true
	}
	s.publishUsage()
	s.done = true
}

func (s *nativeStream) publishUsage() {
	if s.usage.Input != nil || s.usage.Output != nil {
		s.emit(Delta{Usage: s.usage})
	}
}

func streamNative(ctx context.Context, cfg Config, messages []Message, round *toolRound, emit func(Delta)) error {
	s := nativeStream{round: round, emit: emit}
	var tools []Tool
	if round != nil {
		tools = round.definitions
	}
	if cfg.Kind == "chatgpt" {
		if err := authorizeChatGPT(ctx, &cfg); err != nil {
			return err
		}
		return streamChatGPTResponse(ctx, cfg, cfg.BaseURL+"/responses", chatGPTBody(cfg, messages, tools), &s, streamTimeout(cfg, 120*time.Second))
	}
	var endpoint string
	var body any
	var consume func(string) error
	var err error
	switch cfg.Kind {
	case "anthropic":
		endpoint, body, err = anthropicRequest(cfg, messages, tools)
		consume = anthropicEvents(&s)
	case "gemini":
		endpoint, body, err = geminiRequest(cfg, messages, tools)
		consume = geminiEvents(&s)
	}
	if err != nil {
		return err
	}
	response, err := streamRequest(ctx, cfg, endpoint, body)
	if err != nil {
		return err
	}
	defer response.Close()
	return readNativeSSE(response, consume, &s.done)
}

func readNativeSSE(reader io.Reader, consume func(string) error, done *bool) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), 8<<20)
	var event strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		if fragment, ok := strings.CutPrefix(line, "data:"); ok {
			if event.Len()+len(fragment)+1 > 8<<20 {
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

func mergeUsage(total, next Usage) Usage {
	return Usage{sumTokens(total.Input, next.Input), sumTokens(total.Output, next.Output)}
}

func sumTokens(first, second *uint64) *uint64 {
	if first == nil {
		return second
	}
	if second == nil {
		return first
	}
	combined := *first + *second
	if combined < *first {
		combined = ^uint64(0)
	}
	return &combined
}
