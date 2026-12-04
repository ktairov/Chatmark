package tasks

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/settings"
	"chatmark/internal/workspace"
)

const maxProgressBytes = 4 << 20

var progressRunID = regexp.MustCompile(`^[A-Za-z0-9-]{1,128}$`)

// TaskProgress is the per-run snapshot written by the task worker and read by the UI.
type TaskProgress struct {
	RunID            string         `json:"run_id"`
	Content          string         `json:"content"`
	Reasoning        string         `json:"reasoning"`
	Tools            []ProgressTool `json:"tools"`
	GenerationStatus string         `json:"generation_status"`
	StartedAt        string         `json:"started_at"`
	UpdatedAt        string         `json:"updated_at"`
}

type ProgressTool struct {
	CallID    string              `json:"call_id"`
	Name      string              `json:"name"`
	Target    string              `json:"target"`
	Status    provider.ToolStatus `json:"status"`
	Arguments json.RawMessage     `json:"arguments,omitempty"`
	Summary   string              `json:"summary,omitempty"`
	Error     string              `json:"error,omitempty"`
}

func progressPath(store *workspace.Store, task, run string) (string, error) {
	if !taskID.MatchString(task) || !progressRunID.MatchString(run) {
		return "", errors.New("Invalid task or run ID")
	}
	return taskPath(store, task, filepath.Join("progress", run+".json"))
}

func ReadProgress(store *workspace.Store, task, run string) (*TaskProgress, error) {
	path, err := progressPath(store, task, run)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxProgressBytes {
		return nil, errors.New("Invalid task progress file")
	}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxProgressBytes+1))
	if err != nil {
		return nil, err
	}
	var progress TaskProgress
	if len(data) > maxProgressBytes || json.Unmarshal(data, &progress) != nil || progress.RunID != run {
		return nil, errors.New("Invalid task progress record")
	}
	return &progress, nil
}

func RecordedProgress(run conversation.TaskRun) *TaskProgress {
	var progress TaskProgress
	if len(run.Progress) == 0 || json.Unmarshal(run.Progress, &progress) != nil || progress.RunID != run.ID {
		return nil
	}
	return &progress
}

// LiveRun checks the selected task's journal without loading the workspace catalog.
func LiveRun(store *workspace.Store, task string) (*conversation.TaskRun, error) {
	if !taskID.MatchString(task) {
		return nil, errors.New("Invalid task ID")
	}
	runs, err := activeRuns(store, task)
	if err != nil {
		return nil, err
	}
	var current *conversation.TaskRun
	for _, run := range runs {
		if run.FinishedAt == nil && (current == nil || runAfter(run, *current)) {
			current = &run
		}
	}
	if current == nil {
		return nil, nil
	}
	lock, err := store.LockTask(task)
	if err == nil {
		lock.Close()
		return nil, nil
	}
	if !errors.Is(err, workspace.ErrTaskBusy) {
		return nil, err
	}
	return current, nil
}

type progressRecorder struct {
	mu      sync.Mutex
	value   TaskProgress
	store   *workspace.Store
	task    string
	flushed time.Time
	dirty   bool
}

func (p *progressRecorder) update(d provider.Delta, reply conversation.Message) {
	if d.Content == "" && d.Reasoning == "" && d.TrimContent == 0 && d.Status == "" && !d.ClearStatus {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	first := p.value.Content == "" && p.value.Reasoning == ""
	p.value.Content, p.value.Reasoning = reply.Content, reply.Reasoning
	p.value.GenerationStatus = d.Status
	p.dirty = true
	p.flushLocked(first || d.Status != "" || d.ClearStatus)
}

func (p *progressRecorder) activity(event provider.ToolActivity) {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := strconv.Itoa(event.Index)
	index := slices.IndexFunc(p.value.Tools, func(tool ProgressTool) bool { return tool.CallID == id })
	if index < 0 {
		if event.Status != provider.ToolStarted || len(p.value.Tools) >= 25 {
			return
		}
		target, fields := provider.ToolArgumentsPreview(event.Name, event.Arguments)
		if target == "" {
			target = provider.ToolPreviewDefaultTarget(event.Name)
		}
		tool := ProgressTool{CallID: id, Name: event.Name, Target: target}
		if len(fields) > 0 {
			args := make(map[string]string, len(fields))
			for _, field := range fields {
				args[field.Field] = field.Value
			}
			tool.Arguments, _ = json.Marshal(args)
		}
		index = len(p.value.Tools)
		p.value.Tools = append(p.value.Tools, tool)
	}
	tool := &p.value.Tools[index]
	tool.Status, tool.Summary, tool.Error = event.Status, event.Summary, event.Error
	p.value.GenerationStatus = ""
	p.dirty = true
	p.flushLocked(true)
}

func (p *progressRecorder) flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.flushLocked(false)
}

func (p *progressRecorder) flushLocked(immediate bool) {
	now := time.Now()
	if !p.dirty || !immediate && now.Sub(p.flushed) < 250*time.Millisecond {
		return
	}
	p.flushed = now
	p.value.UpdatedAt = now.UTC().Format(time.RFC3339Nano)
	if p.store.CheckRoot() != nil {
		return
	}
	path, err := progressPath(p.store, p.task, p.value.RunID)
	if err != nil {
		return
	}
	if data, err := json.Marshal(p.value); err == nil {
		// The final report is saved separately even if a preview cannot be written.
		if settings.AtomicWrite(path, data) == nil {
			p.dirty = false
		}
	}
}
