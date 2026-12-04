package provider

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

func (a *Antigravity) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reset()
}

func (a *Antigravity) reset() {
	if a.conn != nil {
		a.conn.close()
	}
	a.conn, a.chat, a.history = nil, "", nil
}

func (a *Antigravity) Stream(ctx context.Context, chat string, messages []Message, emit func(Delta)) error {
	if !a.mu.TryLock() {
		return errors.New("Antigravity is already responding in another conversation")
	}
	defer a.mu.Unlock()
	return a.stream(ctx, chat, messages, emit, connectAntigravity)
}

func acpMessageDigest(message Message) [sha256.Size]byte {
	// Hash the context so an idle session does not retain a second chat copy.
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	_ = encoder.Encode(message)
	_ = encoder.Encode(message.Images)
	var digest [sha256.Size]byte
	hash.Sum(digest[:0])
	return digest
}

func (a *Antigravity) stream(ctx context.Context, chat string, messages []Message, emit func(Delta), connect func(context.Context) (*acpConnection, error)) error {
	if len(messages) == 0 {
		return errors.New("Antigravity needs a visible message to respond to")
	}
	history := make([][sha256.Size]byte, len(messages), len(messages)+1)
	for i, message := range messages {
		history[i] = acpMessageDigest(message)
	}
	sent := len(a.history)
	if a.conn == nil || !a.conn.alive() || chat != a.chat || sent >= len(history) || !slices.Equal(a.history, history[:sent]) {
		a.reset()
	}
	if a.conn == nil {
		setup, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		conn, err := connect(setup)
		if err != nil {
			return err
		}
		a.conn, a.chat = conn, chat
	}
	conn := a.conn
	prompt, err := acpPrompt(messages[len(a.history):], conn.images)
	if err != nil {
		return err
	}
	var answer strings.Builder
	var result struct {
		Reason string `json:"stopReason"`
	}
	stream := func(delta Delta) {
		answer.WriteString(delta.Content)
		emit(delta)
	}
	send := func(prompt []acpContent) error {
		result.Reason = ""
		return conn.call(ctx, "session/prompt", map[string]any{"sessionId": conn.session, "prompt": prompt}, &result, stream)
	}
	if err := send(prompt); err != nil {
		a.reset()
		return err
	}
	if conn.permissionDenied && strings.TrimSpace(answer.String()) == "" && (result.Reason == "end_turn" || result.Reason == "cancelled") {
		// Antigravity can end the turn after a tool denial. Ask once for a
		// text response in the same session, keeping the denial in effect.
		if err := send([]acpContent{{Type: "text", Text: "The tool action was denied. Do not retry it or use any tools. Reply directly in chat to the previous request, or explain what you could not do."}}); err != nil {
			a.reset()
			return err
		}
		if conn.permissionDenied && strings.TrimSpace(answer.String()) == "" {
			a.reset()
			return errors.New("Antigravity requested a tool and did not return a text reply after permission was denied")
		}
	}
	switch result.Reason {
	case "end_turn":
		if strings.TrimSpace(answer.String()) != "" {
			a.history = append(history, acpMessageDigest(Message{Role: "assistant", Content: answer.String()}))
			return nil
		}
		err = errors.New("Antigravity returned no visible answer")
	case "cancelled":
		err = context.Canceled
	case "max_tokens", "max_turn_requests":
		err = errors.New("Antigravity reached its turn limit")
	case "refusal":
		err = errors.New("Antigravity declined this turn")
	default:
		err = errors.New("Antigravity returned an unknown stop reason")
	}
	a.reset()
	return err
}

func acpPrompt(messages []Message, imageSupport bool) ([]acpContent, error) {
	var prompt []acpContent
	for i, message := range messages {
		text := message.Content
		if i != len(messages)-1 || message.Role != "user" {
			text = "[" + message.Role + "]\n" + text
		}
		if text != "" {
			prompt = append(prompt, acpContent{Type: "text", Text: text})
		}
		for _, image := range message.Images {
			if !imageSupport {
				return nil, errors.New("This Antigravity session does not support image attachments")
			}
			prompt = append(prompt, acpContent{Type: "image", MIME: image.MIME, Data: image.Base64})
		}
	}
	if len(prompt) == 0 {
		return nil, errors.New("Antigravity needs a nonempty prompt")
	}
	return prompt, nil
}
