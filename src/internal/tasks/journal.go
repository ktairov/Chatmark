package tasks

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/settings"
	"chatmark/internal/workspace"
)

// History includes terminal journal records that are still waiting for the
// conversation to become writable.
func History(store *workspace.Store, doc conversation.Document, task string) ([]conversation.TaskRun, error) {
	if !taskID.MatchString(task) {
		return nil, errors.New("Invalid task ID")
	}
	var runs []conversation.TaskRun
	seen := make(map[string]int)
	for _, run := range doc.TaskRuns {
		if run.TaskID == task {
			seen[run.ID] = len(runs)
			runs = append(runs, run)
		}
	}
	journal, err := activeRuns(store, task)
	if err != nil {
		return nil, err
	}
	for _, run := range journal {
		if i, exists := seen[run.ID]; !exists {
			runs = append(runs, withoutPending(run))
		} else if runs[i].FinishedAt == nil {
			runs[i] = withoutPending(run)
		}
	}
	slices.SortStableFunc(runs, func(a, b conversation.TaskRun) int {
		if runAfter(a, b) {
			return -1
		}
		if runAfter(b, a) {
			return 1
		}
		return 0
	})
	return runs, nil
}

func taskPath(store *workspace.Store, task, name string) (string, error) {
	path := store.Root
	for _, piece := range strings.Split(filepath.ToSlash(filepath.Join(".chatmark", "tasks", task, name)), "/") {
		path = filepath.Join(path, piece)
		if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("Task paths cannot contain symbolic links")
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	return path, nil
}

func writeActive(store *workspace.Store, run conversation.TaskRun) error {
	if _, err := os.Stat(store.Root); err != nil {
		return err
	}
	path, err := taskPath(store, run.TaskID, filepath.Join("runtime", run.ID+".json"))
	if err != nil {
		return err
	}
	run.TaskID = "" // Legacy runtime files identify their task by directory.
	data, err := json.Marshal(run)
	if err != nil {
		return err
	}
	return settings.AtomicWrite(path, data)
}

func activeRuns(store *workspace.Store, task string) ([]conversation.TaskRun, error) {
	path, err := taskPath(store, task, "runtime")
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var runs []conversation.TaskRun
	for _, file := range files {
		if !file.Type().IsRegular() || !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		info, err := file.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Size() > 4<<20 {
			return nil, errors.New("Task runtime record exceeds the size limit")
		}
		data, err := os.ReadFile(filepath.Join(path, file.Name()))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var run conversation.TaskRun
		if len(data) > 4<<20 || json.Unmarshal(data, &run) != nil || run.ID == "" || run.ID+".json" != file.Name() {
			return nil, errors.New("Invalid task runtime record")
		}
		run.TaskID = task
		runs = append(runs, run)
	}
	return runs, nil
}

func persist(store *workspace.Store, lease *workspace.TaskConversation, file workspace.File, run conversation.TaskRun, messages ...conversation.Message) (workspace.File, error) {
	if err := writeActive(store, run); err != nil {
		return file, err
	}
	next, err := lease.Mutate(file, func(d conversation.Document) (conversation.Document, error) {
		for _, previous := range d.TaskRuns {
			if previous.TaskID == run.TaskID && previous.ID == run.ID {
				return d, nil
			}
		}
		var err error
		if len(messages) > 0 {
			d, err = d.Append(messages...)
			if err != nil {
				return d, err
			}
		}
		return d.WithTaskRun(withoutPending(run))
	})
	if err != nil {
		return file, err
	}
	path, err := taskPath(store, run.TaskID, filepath.Join("runtime", run.ID+".json"))
	if err != nil {
		return next, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return next, err
	}
	if preview, err := progressPath(store, run.TaskID, run.ID); err == nil {
		_ = os.Remove(preview)
	}
	if stopRequested(store, run.TaskID, run.ID) {
		if stop, err := taskPath(store, run.TaskID, "stop.json"); err == nil {
			_ = os.Remove(stop)
		}
	}
	return next, nil
}

type pendingMessage struct {
	Message conversation.Message `json:"message"`
	Content string               `json:"content"`
}

type progress struct {
	TaskProgress
	Pending []pendingMessage `json:"native_pending_messages,omitempty"`
}

func saveResult(store *workspace.Store, lease *workspace.TaskConversation, file workspace.File, run *conversation.TaskRun, snapshot TaskProgress, messages []conversation.Message) error {
	snapshot.Content, snapshot.Reasoning, snapshot.GenerationStatus = "", "", ""
	snapshot.UpdatedAt = *run.FinishedAt
	state := progress{TaskProgress: snapshot}
	for _, message := range messages {
		state.Pending = append(state.Pending, pendingMessage{message, message.Content})
	}
	if len(messages) > 0 || len(snapshot.Tools) > 0 {
		run.Progress, _ = json.Marshal(state)
	}
	_, err := persist(store, lease, file, *run, messages...)
	if err == nil {
		*run = withoutPending(*run)
	}
	return err
}

func withoutPending(run conversation.TaskRun) conversation.TaskRun {
	if len(run.Progress) > 0 {
		var state progress
		if json.Unmarshal(run.Progress, &state) == nil && len(state.Pending) > 0 {
			state.Pending = nil
			run.Progress, _ = json.Marshal(state)
		}
	}
	return run
}

func recoveredMessages(doc conversation.Document, run conversation.TaskRun) []conversation.Message {
	var state progress
	if json.Unmarshal(run.Progress, &state) != nil {
		return nil
	}
	var messages []conversation.Message
	prefix := "task-" + run.TaskID + "-" + run.ID
	for _, pending := range state.Pending {
		message := pending.Message
		if message.TaskID != run.TaskID || message.RunID != run.ID ||
			message.Role != "user" && message.Role != "assistant" || message.ID != prefix+"-"+message.Role {
			continue
		}
		exists := false
		for _, current := range doc.Messages {
			if current.ID == message.ID {
				exists = true
				break
			}
		}
		if !exists {
			message.Content = pending.Content
			messages = append(messages, message)
		}
	}
	return messages
}

// Stop requests cancellation for this exact run. An old request cannot stop a
// subsequent run of the same task.
func Stop(store *workspace.Store, task, id string) error {
	if !taskID.MatchString(task) {
		return errors.New("Invalid task ID")
	}
	runs, err := activeRuns(store, task)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.ID != id || run.FinishedAt != nil {
			continue
		}
		path, err := taskPath(store, task, "stop.json")
		if err != nil {
			return err
		}
		data, err := json.Marshal(id)
		if err != nil {
			return err
		}
		return settings.AtomicWrite(path, data)
	}
	return errors.New("This run is no longer active")
}

func stopRequested(store *workspace.Store, task, id string) bool {
	path, err := taskPath(store, task, "stop.json")
	if err != nil {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 512 {
		return false
	}
	data, err := os.ReadFile(path)
	var target string
	return err == nil && json.Unmarshal(data, &target) == nil && target == id
}
