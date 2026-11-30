package tasks

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"chatmark/internal/settings"
	"chatmark/internal/workspace"
)

// Tick dispatches the most recent eligible slot for tasks in known workspaces.
// A later tick can revisit a slot when the machine or its network is unavailable.
func Tick(ctx context.Context, config, onlyWorkspace string) error {
	if !Ready() {
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	config, err = filepath.Abs(config)
	if err != nil {
		return err
	}
	roots := []string{onlyWorkspace}
	if onlyWorkspace == "" {
		roots, err = schedulerWorkspaces(config)
		if err != nil {
			return err
		}
	} else if _, err := settings.Load(config); err != nil {
		return err
	}
	var problems []error
	visited := map[string]bool{}
	now := time.Now()
	for _, root := range roots {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if root == "" {
			continue
		}
		store, err := workspace.Open(root)
		if errors.Is(err, fs.ErrNotExist) && onlyWorkspace == "" {
			continue
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("Open workspace %s: %w", root, err))
			continue
		}
		if visited[store.Root] {
			continue
		}
		visited[store.Root] = true
		problems = append(problems, dispatchWorkspace(ctx, store, now, func(id string, slot time.Time) error {
			return startScheduledWorker(executable, config, store.Root, id, slot)
		}))
	}
	return errors.Join(problems...)
}

func schedulerWorkspaces(config string) ([]string, error) {
	prefs, err := settings.Load(config)
	if err != nil {
		return nil, err
	}
	state, err := settings.LoadState(filepath.Join(filepath.Dir(config), "native-state.json"))
	if err != nil {
		return nil, err
	}
	roots := append(slices.Clone(prefs.WorkspaceRoots), prefs.WorkspaceRoot, state.Workspace)
	for path := range state.Workspaces {
		roots = append(roots, path)
	}
	return roots, nil
}

func dispatchWorkspace(ctx context.Context, store *workspace.Store, now time.Time, start func(string, time.Time) error) error {
	entries, err := Catalog(store)
	if err != nil {
		return err
	}
	var problems []error
	for _, entry := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		task := entry.Task
		if entry.Err != nil {
			problems = append(problems, fmt.Errorf("Task %q: %w", task.ID, entry.Err))
			continue
		}
		slot := Slot(task.Schedule, now, false)
		if !task.Enabled || slot.IsZero() || !activeFor(task, slot) {
			continue
		}
		file, err := store.Read(entry.Path)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		id := SlotID(task.Schedule, slot)
		done := false
		for _, run := range file.Document.TaskRuns {
			if run.TaskID == task.ID && run.ID == id {
				done = true
				break
			}
		}
		if done {
			continue
		}
		lock, err := store.LockTask(task.ID)
		if errors.Is(err, workspace.ErrTaskBusy) {
			continue
		}
		if err == nil {
			// The worker takes this lock for the entire run and rechecks the slot.
			lock.Close()
			err = start(task.ID, slot)
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("Task %s: %w", task.ID, err))
		}
	}
	return errors.Join(problems...)
}

func startScheduledWorker(executable, config, root, id string, slot time.Time) error {
	cmd := exec.Command(executable, "run-task", "--workspace", root, "--task", id,
		"--config", config, "--scheduled", "--due-slot", strconv.FormatInt(slot.Unix(), 10))
	detachScheduledWorker(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func CurrentSlot(store *workspace.Store, id string, now time.Time) (time.Time, error) {
	entry, err := lookup(store, id)
	if err != nil {
		return time.Time{}, err
	}
	slot := Slot(entry.Task.Schedule, now, false)
	if slot.IsZero() || !entry.Task.Enabled || !activeFor(entry.Task, slot) {
		return time.Time{}, errors.New("No active schedule slot")
	}
	return slot, nil
}
