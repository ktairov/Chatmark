package tasks

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"time"

	"chatmark/internal/settings"
	"chatmark/internal/workspace"
)

// Tick runs the most recent eligible slot for tasks in known workspaces.
// A later tick can revisit a slot when the machine or its network is unavailable.
func Tick(ctx context.Context, config, onlyWorkspace string) error {
	if !Ready() {
		return nil
	}
	prefs, err := settings.Load(config)
	if err != nil {
		return err
	}
	roots := []string{onlyWorkspace}
	if onlyWorkspace == "" {
		state, err := settings.LoadState(filepath.Join(filepath.Dir(config), "native-state.json"))
		if err != nil {
			return err
		}
		roots = append(slices.Clone(prefs.WorkspaceRoots), prefs.WorkspaceRoot, state.Workspace)
		for path := range state.Workspaces {
			roots = append(roots, path)
		}
	}
	var problems []error
	visited := map[string]bool{}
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
		problems = append(problems, tickWorkspace(ctx, store, prefs))
	}
	return errors.Join(problems...)
}

func tickWorkspace(ctx context.Context, store *workspace.Store, prefs settings.Settings) error {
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
		slot := Slot(task.Schedule, time.Now(), false)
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
		if !Ready() {
			break
		}
		if _, err := Run(ctx, store, prefs, task.ID, slot); err != nil && !errors.Is(err, workspace.ErrTaskBusy) {
			problems = append(problems, fmt.Errorf("Task %s: %w", task.ID, err))
		}
	}
	return errors.Join(problems...)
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
