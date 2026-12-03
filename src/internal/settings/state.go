package settings

import (
	"encoding/json"
	"errors"
	"os"
	"sync"
)

type Navigation struct {
	ChatID   string `json:"chat_id"`
	ChatPath string `json:"chat_path"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}
type State struct {
	TaskSort            string                     `json:"task_sort,omitempty"`
	ComposerHeight      float32                    `json:"composer_height,omitempty"`
	MessageEditorHeight float32                    `json:"message_editor_height,omitempty"`
	SystemPromptHeight  float32                    `json:"system_prompt_height,omitempty"`
	SidebarWidth        float32                    `json:"sidebar_width,omitempty"`
	SidebarHidden       bool                       `json:"sidebar_hidden,omitempty"`
	Tools               map[string]map[string]bool `json:"tools,omitempty"`
	Workspace           string                     `json:"workspace"`
	Workspaces          map[string]Navigation      `json:"workspaces"`
}

func LoadState(path string) (State, error) {
	s := State{Workspaces: map[string]Navigation{}}
	if err := rejectLink(path); err != nil {
		return s, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, errors.New("Native navigation JSON is invalid")
	}
	if s.Workspaces == nil {
		s.Workspaces = map[string]Navigation{}
	}
	return s, nil
}

type stateWrite struct {
	data   []byte
	result chan error
}

// StateWriter serializes navigation snapshots. Each request is acknowledged only
// after replacement on disk; Close drains all queued writes before returning.
type StateWriter struct {
	mu     sync.Mutex
	queue  chan stateWrite
	done   chan struct{}
	closed bool
	err    error
}

func NewStateWriter(path string) *StateWriter {
	w := &StateWriter{queue: make(chan stateWrite, 32), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		for req := range w.queue {
			err := AtomicWrite(path, req.data)
			w.err = err
			req.result <- err
			close(req.result)
		}
	}()
	return w
}
func (w *StateWriter) Write(s State) <-chan error {
	result := make(chan error, 1)
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		result <- err
		close(result)
		return result
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		result <- errors.New("Navigation writer is closed")
		close(result)
		return result
	}
	w.queue <- stateWrite{append(data, '\n'), result}
	return result
}
func (w *StateWriter) Close() error {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		close(w.queue)
	}
	w.mu.Unlock()
	<-w.done
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}
