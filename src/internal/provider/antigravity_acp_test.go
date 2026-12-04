package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAntigravityStreamsAndReusesSessionForSameHistory(t *testing.T) {
	var agent Antigravity
	t.Cleanup(agent.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	connections := 0
	connect := func(ctx context.Context) (*acpConnection, error) {
		connections++
		return connectFakeAntigravity(ctx)
	}
	first := Message{Role: "user", Content: "First"}
	next := Message{Role: "user", Content: "Second"}
	tests := []struct {
		chat     string
		messages []Message
		want     string
		connects int
	}{
		{"one", []Message{first}, "Reply 1: First", 1},
		{"one", []Message{first, {Role: "assistant", Content: "Reply 1: First"}, next}, "Reply 2: Second", 1},
		{"one", []Message{{Role: "user", Content: "Edited"}}, "Reply 1: Edited", 2},
		{"another", []Message{first}, "Reply 1: First", 3},
		{"denied", []Message{{Role: "user", Content: "Tool stops"}}, "Text reply after denial", 4},
	}
	for _, test := range tests {
		var answer, thinking strings.Builder
		err := agent.stream(ctx, test.chat, test.messages, func(delta Delta) {
			answer.WriteString(delta.Content)
			thinking.WriteString(delta.Reasoning)
		}, connect)
		if err != nil || answer.String() != test.want || thinking.String() != "Thinking" || connections != test.connects {
			t.Fatalf("Got answer %q, thinking %q, %d connections, err %v", answer.String(), thinking.String(), connections, err)
		}
	}
}

func TestAntigravityCancellationDiscardsSession(t *testing.T) {
	var agent Antigravity
	t.Cleanup(agent.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := agent.stream(ctx, "one", []Message{{Role: "user", Content: "Wait"}}, func(delta Delta) {
		if delta.Content == "Partial" {
			cancel()
		}
	}, connectFakeAntigravity)
	if !errors.Is(err, context.Canceled) || agent.conn != nil {
		t.Fatalf("Expected cancelled session to be discarded, got %v", err)
	}
}

func TestAntigravityPromptImages(t *testing.T) {
	messages := []Message{{Role: "system", Content: "Context"}, {Role: "user", Images: []ImageInput{{MIME: "image/png", Base64: "aW1hZ2U="}}}}
	if _, err := acpPrompt(messages, false); err == nil {
		t.Fatal("An unsupported image was silently discarded")
	}
	prompt, err := acpPrompt(messages, true)
	if err != nil || !slices.Equal(prompt, []acpContent{{Type: "text", Text: "[system]\nContext"}, {Type: "image", MIME: "image/png", Data: "aW1hZ2U="}}) {
		t.Fatalf("Unexpected prompt: %+v, %v", prompt, err)
	}
}

func connectFakeAntigravity(ctx context.Context) (*acpConnection, error) {
	binary, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(binary, "-test.run=^TestAntigravityAgentProcess$")
	cmd.Env = append(os.Environ(), "CHATMARK_TEST_ACP_AGENT=1")
	conn, err := startACP(cmd)
	if err != nil {
		return nil, err
	}
	if err := conn.initialize(ctx); err != nil {
		conn.close()
		return nil, err
	}
	return conn, nil
}

func TestAntigravityAgentProcess(t *testing.T) {
	if os.Getenv("CHATMARK_TEST_ACP_AGENT") != "1" {
		return
	}
	const session = "fake-session"
	scanner := bufio.NewScanner(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	send := func(frame acpFrame) {
		frame.JSONRPC = "2.0"
		if err := encoder.Encode(frame); err != nil {
			os.Exit(1)
		}
	}
	update := func(kind, text string) {
		send(acpFrame{Method: "session/update", Params: map[string]any{
			"sessionId": session,
			"update":    map[string]any{"sessionUpdate": kind, "content": acpContent{Type: "text", Text: text}},
		}})
	}
	var pending json.RawMessage
	var reply string
	turn := 0
	for scanner.Scan() {
		var frame acpIncoming
		if err := json.Unmarshal(scanner.Bytes(), &frame); err != nil {
			os.Exit(2)
		}
		switch frame.Method {
		case "initialize":
			send(acpFrame{ID: frame.ID, Result: map[string]int{"protocolVersion": 1}})
		case "session/new":
			send(acpFrame{ID: frame.ID, Result: map[string]string{"sessionId": session}})
		case "session/prompt":
			var params struct {
				Session string       `json:"sessionId"`
				Prompt  []acpContent `json:"prompt"`
			}
			if err := json.Unmarshal(frame.Params, &params); err != nil || params.Session != session || len(params.Prompt) != 1 {
				os.Exit(3)
			}
			pending = frame.ID
			if params.Prompt[0].Text == "Wait" {
				update("agent_message_chunk", "Partial")
				continue
			}
			if strings.HasPrefix(params.Prompt[0].Text, "The tool action was denied.") {
				update("agent_thought_chunk", "Thinking")
				update("agent_message_chunk", "Text reply after denial")
				send(acpFrame{ID: pending, Result: map[string]string{"stopReason": "end_turn"}})
				continue
			}
			turn++
			reply = fmt.Sprintf("Reply %d: %s", turn, params.Prompt[0].Text)
			if params.Prompt[0].Text == "Tool stops" {
				reply = ""
			}
			send(acpFrame{ID: json.RawMessage(`"permission-1"`), Method: "session/request_permission", Params: map[string]any{
				"sessionId": session,
				"options": []map[string]string{
					{"optionId": "allow", "kind": "allow_once"},
					{"optionId": "reject", "kind": "reject_once"},
				},
			}})
		case "":
			var result struct {
				Outcome struct {
					Outcome string `json:"outcome"`
					Option  string `json:"optionId"`
				} `json:"outcome"`
			}
			if string(frame.ID) != `"permission-1"` || json.Unmarshal(frame.Result, &result) != nil || result.Outcome.Outcome != "selected" || result.Outcome.Option != "reject" {
				os.Exit(4)
			}
			if reply != "" {
				update("agent_thought_chunk", "Thinking")
				update("agent_message_chunk", reply[:7])
				update("agent_message_chunk", reply[7:])
			}
			send(acpFrame{ID: pending, Result: map[string]string{"stopReason": "end_turn"}})
		case "session/cancel":
			send(acpFrame{ID: pending, Result: map[string]string{"stopReason": "cancelled"}})
		default:
			os.Exit(5)
		}
	}
	os.Exit(0)
}
