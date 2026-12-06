package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
		endpoint, err := cfg.Endpoint("/responses")
		if err != nil {
			return err
		}
		return streamChatGPTResponse(ctx, cfg, endpoint.String(), chatGPTBody(cfg, messages, tools), &s, streamTimeout(cfg, 120*time.Second))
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
	return readSSE(response, withStreamProgress(response, consume), &s.done)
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
