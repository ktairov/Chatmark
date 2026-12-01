package tasks

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"chatmark/internal/conversation"
	"chatmark/internal/settings"
	"chatmark/internal/workspace"
)

var taskID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var errScheduleChanged = errors.New("This schedule changed on disk. Reopen the editor to review the latest settings.")

const MaxContextReferences = 20

type Entry struct {
	Task         conversation.Task
	Path         string
	Err          error
	Last         *conversation.TaskRun
	UnreadRun    string
	UnreadFailed bool
}

func ForDocument(d conversation.Document) []Entry {
	if d.Meta.Encrypted || d.Meta.Archived {
		return nil
	}
	var entries []Entry
	for _, node := range d.Meta.Tasks {
		var task conversation.Task
		err := node.Decode(&task)
		if err == nil {
			err = validate(task, d.Meta.ID)
		}
		entry := Entry{Task: task, Err: err}
		var latest time.Time
		for _, run := range d.TaskRuns {
			start, _ := time.Parse(time.RFC3339Nano, run.StartedAt)
			if run.TaskID == task.ID && (entry.Last == nil || !start.Before(latest)) {
				entry.Last, latest = &run, start
			}
		}
		if run := latestReport(d, task.ID); run != nil && settings.Value(task.SeenRunID) != run.ID {
			entry.UnreadRun = run.ID
			entry.UnreadFailed = run.Status == "failed"
		}
		entries = append(entries, entry)
	}
	return entries
}

func latestReport(d conversation.Document, id string) *conversation.TaskRun {
	var latest *conversation.TaskRun
	for _, run := range d.TaskRuns {
		if run.TaskID == id && run.FinishedAt != nil && (run.Status == "completed" || run.Status == "failed") &&
			(latest == nil || !runAfter(*latest, run)) {
			latest = &run
		}
	}
	return latest
}

func MarkRead(store *workspace.Store, path, id, runID string) error {
	file, err := store.Read(path)
	if err != nil {
		return err
	}
	lease, err := store.LockTaskConversation(file.Document.Meta.ID)
	if err != nil {
		return err
	}
	defer lease.Close()
	file, err = store.Read(path)
	if err != nil {
		return err
	}
	_, err = lease.Mutate(file, func(d conversation.Document) (conversation.Document, error) {
		latest := latestReport(d, id)
		if latest == nil || latest.ID != runID {
			return d, nil
		}
		for _, entry := range ForDocument(d) {
			if entry.Task.ID == id && entry.UnreadRun == runID {
				task := entry.Task
				task.SeenRunID = &runID
				return d.WithTask(id, &task)
			}
		}
		return d, nil
	})
	return err
}

func Catalog(store *workspace.Store) ([]Entry, error) {
	chats, err := store.ListMetadata()
	if err != nil && len(chats) == 0 {
		return nil, err
	}
	var entries []Entry
	var unreadable []error
	seen := map[string]int{}
	for _, chat := range chats {
		if chat.Encrypted {
			continue
		}
		if !chat.HasTasks {
			continue
		}
		file, err := store.Read(chat.Path)
		if err != nil {
			unreadable = append(unreadable, fmt.Errorf("%s: %w", chat.Path, err))
			continue
		}
		for _, entry := range ForDocument(file.Document) {
			entry.Path = chat.Path
			if entry.Err == nil {
				runs, err := activeRuns(store, entry.Task.ID)
				if err != nil {
					entry.Err = err
				} else {
					for _, run := range runs {
						if entry.Last != nil && !runAfter(run, *entry.Last) {
							continue
						}
						entry.Last = &run
					}
					if entry.Last != nil && entry.Last.FinishedAt == nil {
						lock, err := store.LockTask(entry.Task.ID)
						if err == nil {
							lock.Close()
							preview := *entry.Last
							preview.Status = "failed"
							preview.FinishedAt = conversation.String(conversation.Now())
							preview.Error = conversation.String("Previous process stopped. Run explicitly to retry")
							entry.Last = &preview
						}
					}
				}
			}
			if previous, exists := seen[strings.ToLower(entry.Task.ID)]; exists {
				entry.Err = errors.New("Duplicate task ID in workspace")
				entries[previous].Err = entry.Err
			} else {
				seen[strings.ToLower(entry.Task.ID)] = len(entries)
			}
			entries = append(entries, entry)
		}
	}
	if len(chats) == len(unreadable) {
		return nil, errors.Join(err, errors.Join(unreadable...))
	}
	return entries, nil
}

func lookup(store *workspace.Store, id string) (Entry, error) {
	entries, err := Catalog(store)
	if err != nil {
		return Entry{}, err
	}
	for _, entry := range entries {
		if entry.Task.ID == id {
			return entry, entry.Err
		}
	}
	return Entry{}, errors.New("Task not found in an active unencrypted conversation")
}

func validate(task conversation.Task, owner string) error {
	if !taskID.MatchString(task.ID) || task.ConversationID != owner {
		return errors.New("Invalid task ID or conversation owner")
	}
	if strings.TrimSpace(task.Name) == "" || strings.TrimSpace(task.Prompt) == "" || strings.TrimSpace(task.Model) == "" || strings.TrimSpace(task.ProviderID) == "" {
		return errors.New("Task name, instruction, provider and model are required")
	}
	if utf8.RuneCountInString(task.Name) > 200 || len(task.Prompt) > 100000 {
		return errors.New("Task name or instruction exceeds the size limit")
	}
	if task.ResultMode != "" && task.ResultMode != "report" && task.ResultMode != "monitor" {
		return errors.New("Unknown task result mode")
	}
	return ValidateSchedule(task.Schedule)
}

func Save(store *workspace.Store, file workspace.File, task conversation.Task) (workspace.File, error) {
	lease, err := store.LockTaskConversation(file.Document.Meta.ID)
	if err != nil {
		return file, err
	}
	defer lease.Close()
	original := taskDefinition(file.Document, task.ID)
	current := file
	if !file.IsDraft() {
		// Reports and read markers can advance the chat revision while the editor
		// is open. Apply the schedule to the latest document under the lease.
		current, err = store.Read(file.Path)
		if err != nil {
			return file, err
		}
	}
	return lease.Mutate(current, func(d conversation.Document) (conversation.Document, error) {
		if d.Meta.Encrypted || d.Meta.Archived {
			return d, errors.New("Only active unencrypted conversations can be scheduled")
		}
		old := taskDefinition(d, task.ID)
		if (original == nil) != (old == nil) || (original != nil && original.UpdatedAt != old.UpdatedAt) {
			return d, errScheduleChanged
		}
		now := conversation.Now()
		task.Name, task.Prompt = strings.TrimSpace(task.Name), strings.TrimSpace(task.Prompt)
		task.ConversationID, task.UpdatedAt = d.Meta.ID, now
		if task.ID == "" {
			task.ID, task.CreatedAt = conversation.ID(), now
		}
		if err := validate(task, d.Meta.ID); err != nil {
			return d, err
		}
		if len(task.ContextReferences) > MaxContextReferences {
			return d, errors.New("Choose at most 20 context references.")
		}
		for _, node := range task.ContextReferences {
			var reference workspace.Attachment
			if err := node.Decode(&reference); err != nil {
				return d, err
			}
			if _, _, err := reference.ReferenceTarget(); err != nil {
				return d, err
			}
			if reference.Copied {
				return d, errors.New("Task context must reference a conversation or message.")
			}
		}
		if task.SourceMessageIDs == nil {
			ids := make([]string, 0)
			for _, message := range d.Messages {
				if sourceEligible(d, task, message) {
					ids = append(ids, message.ID)
				}
			}
			task.SourceMessageIDs = &ids
		}
		if old != nil {
			task.SeenRunID = old.SeenRunID
		}
		if task.Enabled && (old == nil || !old.Enabled || !sameSchedule(old.Schedule, task.Schedule)) {
			task.ScheduledAfter = &now
		}
		return d.WithTask(task.ID, &task)
	})
}

func taskDefinition(d conversation.Document, id string) *conversation.Task {
	if id != "" {
		for _, node := range d.Meta.Tasks {
			var task conversation.Task
			if node.Decode(&task) == nil && task.ID == id {
				return &task
			}
		}
	}
	return nil
}

func Remove(store *workspace.Store, file workspace.File, id string) (workspace.File, error) {
	lease, err := store.LockTaskConversation(file.Document.Meta.ID)
	if err != nil {
		return file, err
	}
	defer lease.Close()
	return lease.Mutate(file, func(d conversation.Document) (conversation.Document, error) { return d.WithTask(id, nil) })
}

func sameSchedule(a, b conversation.Schedule) bool {
	return a.Frequency == b.Frequency && a.Time == b.Time && slices.Equal(a.Days, b.Days) &&
		(a.IntervalMinutes == nil && b.IntervalMinutes == nil || a.IntervalMinutes != nil && b.IntervalMinutes != nil && *a.IntervalMinutes == *b.IntervalMinutes)
}

func sourceEligible(d conversation.Document, task conversation.Task, m conversation.Message) bool {
	if m.TaskID != "" || m.RunID != "" || strings.HasPrefix(m.ID, "task-") || m.State != "" && m.State != "active" || slices.Contains(d.Context.Excluded, m.ID) {
		return false
	}
	if m.Role != "user" && m.Role != "assistant" && (m.Role != "summary" || !d.Context.IncludeSummaries) {
		return false
	}
	if task.SourceMessageIDs != nil {
		return slices.Contains(*task.SourceMessageIDs, m.ID)
	}
	cutoff, err := time.Parse(time.RFC3339Nano, task.CreatedAt)
	date, dateErr := time.Parse(time.RFC3339Nano, m.CreatedAt)
	return err != nil || dateErr == nil && !date.After(cutoff)
}

func configured(prefs settings.Settings, id string) (settings.Provider, error) {
	for _, p := range prefs.Providers {
		if p.ID == id {
			return p, nil
		}
	}
	return settings.Provider{}, fmt.Errorf("Task provider %q is missing from Settings", id)
}

func runAfter(a, b conversation.TaskRun) bool {
	first, _ := time.Parse(time.RFC3339Nano, a.StartedAt)
	second, _ := time.Parse(time.RFC3339Nano, b.StartedAt)
	return first.After(second)
}
