package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"chatmark/internal/conversation"
	"chatmark/internal/fileops"
)

var lockID = regexp.MustCompile(`^[A-Za-z0-9-]{1,200}$`)

var ErrTaskBusy = errors.New("Another operation is using this task or conversation")

// Task leases are always try-locks. Some paths hold a lease before s.mu, while
// bulk mutations hold s.mu before trying a lease. An unavailable file lock must
// return ErrTaskBusy immediately so its caller can release s.mu. Replacing
// tryTaskLock with a blocking flock would introduce a lock-order deadlock.
func (s *Store) taskLock(name string, shared bool) (*os.File, error) {
	name = filepath.Join(".chatmark", "tasks", name)
	full, err := s.safe(name)
	if err != nil {
		return nil, err
	}
	root, err := s.openRoot()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := fileops.MkdirAllRoot(root, filepath.Dir(name), 0700); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(full); err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("Expected a regular task lock file")
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := tryTaskLock(f, shared); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (s *Store) LockTask(id string) (*os.File, error) {
	if !lockID.MatchString(id) {
		return nil, errors.New("Invalid task lock ID")
	}
	return s.taskLock(filepath.Join(id, ".run.lock"), false)
}

type TaskConversation struct {
	store           *Store
	id              string
	workspace, chat *os.File
}

func (s *Store) LockTaskConversation(id string) (*TaskConversation, error) {
	if !lockID.MatchString(id) {
		return nil, errors.New("Invalid conversation lock ID")
	}
	workspace, err := s.taskLock(".workspace.lock", true)
	if err != nil {
		return nil, err
	}
	chat, err := s.taskLock(filepath.Join(".chat-locks", id+".lock"), false)
	if err != nil {
		workspace.Close()
		return nil, err
	}
	return &TaskConversation{s, id, workspace, chat}, nil
}

func (l *TaskConversation) Close() {
	l.chat.Close()
	l.workspace.Close()
}

func (l *TaskConversation) Mutate(file File, change func(conversation.Document) (conversation.Document, error)) (File, error) {
	if file.Document.Meta.ID != l.id {
		return file, errors.New("Task lock belongs to a different conversation")
	}
	return l.store.mutate(file, false, change)
}

func (s *Store) lockIfScheduled(file File) (func(), error) {
	if len(file.Document.Meta.Tasks) == 0 {
		return func() {}, nil
	}
	lease, err := s.LockTaskConversation(file.Document.Meta.ID)
	if err != nil {
		return nil, err
	}
	return lease.Close, nil
}

func (s *Store) lockWorkspaceTasks(entries []Entry) (*os.File, error) {
	for _, entry := range entries {
		if entry.HasTasks {
			return s.taskLock(".workspace.lock", false)
		}
	}
	return nil, nil
}
