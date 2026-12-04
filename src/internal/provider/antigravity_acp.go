package provider

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	AntigravityKind  = "antigravity"
	AntigravityModel = "cli-default"
)

type acpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type acpFrame struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *acpError       `json:"error,omitempty"`
}

type acpIncoming struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *acpError       `json:"error"`
}

type acpContent struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	MIME string `json:"mimeType,omitempty"`
	Data string `json:"data,omitempty"`
}

type acpConnection struct {
	in               io.WriteCloser
	frames           chan acpIncoming
	done             chan struct{}
	exited           chan struct{}
	cmd              *exec.Cmd
	dir, session     string
	images           bool
	permissionDenied bool
	nextID           int
}

// Antigravity keeps one active agent conversation per desktop instance.
type Antigravity struct {
	mu      sync.Mutex
	conn    *acpConnection
	chat    string
	history [][sha256.Size]byte
}

func antigravityExecutable() (string, error) {
	if name, err := exec.LookPath("agy"); err == nil && filepath.IsAbs(name) {
		return name, nil
	}
	var candidate string
	if runtime.GOOS == "windows" {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			candidate = filepath.Join(local, "agy", "bin", "agy.exe")
		}
	} else if home, err := os.UserHomeDir(); err == nil {
		candidate = filepath.Join(home, ".local", "bin", "agy")
	}
	if filepath.IsAbs(candidate) {
		if name, err := exec.LookPath(candidate); err == nil {
			return name, nil
		}
	}
	return "", errors.New("Install the official Antigravity CLI (agy) and sign in before connecting")
}

func startACP(cmd *exec.Cmd) (*acpConnection, error) {
	dir, err := os.MkdirTemp("", "chatmark-antigravity-")
	if err != nil {
		return nil, err
	}
	conn := &acpConnection{cmd: cmd, dir: dir, frames: make(chan acpIncoming, 16), done: make(chan struct{}), exited: make(chan struct{})}
	cmd.Dir = dir
	// Supply our own pipe so Wait can reap the process even if the reader is
	// still draining the last few frames.
	stdout, writer, err := os.Pipe()
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	defer writer.Close()
	cmd.Stdout = writer
	conn.in, err = cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		stdout.Close()
		if conn.in != nil {
			conn.in.Close()
		}
		os.RemoveAll(dir)
		return nil, fmt.Errorf("Start Antigravity CLI: %w", err)
	}
	go conn.read(stdout)
	go func() {
		_ = cmd.Wait()
		close(conn.exited)
	}()
	return conn, nil
}

func (c *acpConnection) read(stdout *os.File) {
	defer close(c.frames)
	defer stdout.Close()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), 8<<20)
	for scanner.Scan() {
		var frame acpIncoming
		if err := json.Unmarshal(scanner.Bytes(), &frame); err != nil {
			return
		}
		select {
		case c.frames <- frame:
		case <-c.done:
			return
		}
	}
}

func (c *acpConnection) close() {
	close(c.done)
	c.in.Close()
	_ = c.cmd.Process.Kill()
	<-c.exited
	_ = os.RemoveAll(c.dir)
}

func (c *acpConnection) alive() bool {
	select {
	case <-c.exited:
		return false
	default:
		return true
	}
}

func (c *acpConnection) send(ctx context.Context, frame acpFrame) error {
	frame.JSONRPC = "2.0"
	if err := ctx.Err(); err != nil {
		return err
	}
	written := make(chan error, 1)
	go func() { written <- json.NewEncoder(c.in).Encode(frame) }()
	select {
	case err := <-written:
		return err
	case <-ctx.Done():
		// Interrupt any write blocked on a CLI that stopped reading.
		_ = c.in.Close()
		return ctx.Err()
	}
}

func (c *acpConnection) call(ctx context.Context, method string, params any, result any, emit func(Delta)) error {
	c.permissionDenied = false
	c.nextID++
	id := json.RawMessage(fmt.Sprint(c.nextID))
	if err := c.send(ctx, acpFrame{ID: id, Method: method, Params: params}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			if method == "session/prompt" {
				c.cancelPrompt(id)
			}
			return ctx.Err()
		case frame, open := <-c.frames:
			if !open {
				return errors.New("Antigravity CLI closed the ACP connection. Check that agy acp is available and signed in")
			}
			switch {
			case frame.Method != "" && len(frame.ID) > 0 && string(frame.ID) != "null":
				if frame.Method == "session/request_permission" {
					c.permissionDenied = true
				}
				if err := c.respond(ctx, frame, false); err != nil {
					return err
				}
			case frame.Method == "session/update" && emit != nil:
				c.update(frame.Params, emit)
			case frame.Method == "" && string(frame.ID) == string(id):
				if frame.Error != nil {
					if frame.Error.Code == -32000 || strings.Contains(strings.ToLower(frame.Error.Message), "authentication required") {
						return errors.New("Antigravity sign-in required. Run agy acp --login in Terminal and try again")
					}
					return fmt.Errorf("Antigravity rejected %s (ACP error %d)", method, frame.Error.Code)
				}
				if err := json.Unmarshal(frame.Result, result); err != nil {
					return fmt.Errorf("Invalid Antigravity response to %s: %w", method, err)
				}
				return nil
			}
		}
	}
}

func (c *acpConnection) respond(ctx context.Context, frame acpIncoming, cancelling bool) error {
	response := acpFrame{ID: frame.ID}
	if frame.Method == "session/request_permission" {
		outcome := map[string]string{"outcome": "cancelled"}
		if !cancelling {
			var request struct {
				Options []struct {
					ID   string `json:"optionId"`
					Kind string `json:"kind"`
				} `json:"options"`
			}
			if json.Unmarshal(frame.Params, &request) == nil {
				for _, option := range request.Options {
					if option.Kind == "reject_once" && option.ID != "" {
						outcome = map[string]string{"outcome": "selected", "optionId": option.ID}
						break
					}
				}
			}
		}
		response.Result = map[string]any{"outcome": outcome}
	} else {
		response.Error = &acpError{Code: -32601, Message: "Unsupported client method"}
	}
	return c.send(ctx, response)
}

func (c *acpConnection) cancelPrompt(id json.RawMessage) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := c.send(ctx, acpFrame{Method: "session/cancel", Params: map[string]string{"sessionId": c.session}}); err != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case frame, open := <-c.frames:
			if !open || frame.Method == "" && string(frame.ID) == string(id) {
				return
			}
			if frame.Method != "" && len(frame.ID) > 0 && string(frame.ID) != "null" {
				if err := c.respond(ctx, frame, true); err != nil {
					return
				}
			}
		}
	}
}

func (c *acpConnection) update(params json.RawMessage, emit func(Delta)) {
	var event struct {
		Session string `json:"sessionId"`
		Update  struct {
			Kind    string     `json:"sessionUpdate"`
			Content acpContent `json:"content"`
		} `json:"update"`
	}
	if json.Unmarshal(params, &event) != nil || event.Session != c.session || event.Update.Content.Type != "text" {
		return
	}
	switch event.Update.Kind {
	case "agent_message_chunk":
		emit(Delta{Content: event.Update.Content.Text})
	case "agent_thought_chunk":
		emit(Delta{Reasoning: event.Update.Content.Text})
	}
}

func (c *acpConnection) initialize(ctx context.Context) error {
	var capabilities struct {
		Version int `json:"protocolVersion"`
		Agent   struct {
			Prompt struct {
				Image bool `json:"image"`
			} `json:"promptCapabilities"`
		} `json:"agentCapabilities"`
	}
	params := map[string]any{
		"protocolVersion": 1, "clientCapabilities": map[string]any{},
		"clientInfo": map[string]string{"name": "chatmark", "title": "Chatmark"},
	}
	if err := c.call(ctx, "initialize", params, &capabilities, nil); err != nil {
		return err
	}
	if capabilities.Version != 1 {
		return fmt.Errorf("Antigravity uses unsupported ACP version %d", capabilities.Version)
	}
	c.images = capabilities.Agent.Prompt.Image
	var session struct {
		ID string `json:"sessionId"`
	}
	if err := c.call(ctx, "session/new", map[string]any{"cwd": c.dir, "mcpServers": []any{}}, &session, nil); err != nil {
		return err
	}
	if session.ID == "" {
		return errors.New("Antigravity did not create an ACP session")
	}
	c.session = session.ID
	return nil
}

func connectAntigravity(ctx context.Context) (*acpConnection, error) {
	name, err := antigravityExecutable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(name, "acp", "--sandbox", "--disable-telemetry")
	// The ACP integration uses the official CLI's account instead of an
	// unrelated API key or a cloud credential exported in the shell.
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		switch strings.ToUpper(key) {
		case "GEMINI_API_KEY", "GOOGLE_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_GENAI_USE_VERTEXAI":
		default:
			cmd.Env = append(cmd.Env, value)
		}
	}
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

// CheckAntigravity verifies that the installed CLI can open a signed-in session.
func CheckAntigravity(ctx context.Context) error {
	c, err := connectAntigravity(ctx)
	if err != nil {
		return err
	}
	c.close()
	return nil
}
