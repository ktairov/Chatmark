package workspace

import (
	"chatmark/internal/conversation"
	"errors"
	"testing"
	"time"
)

func TestOppositeLockOrdersFailFastAndAllowProgress(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file, err := s.Create("Lock fixture")
	if err != nil {
		t.Fatal(err)
	}
	lease, err := s.LockTaskConversation(file.Document.Meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	s.mu.Lock()
	done := make(chan error, 1)
	go func() {
		_, err := lease.Mutate(file, func(d conversation.Document) (conversation.Document, error) {
			return d.Metadata(conversation.MetadataPatch{Pinned: conversation.Bool(true)})
		})
		done <- err
	}()
	attempted := make(chan error, 1)
	go func() {
		lock, err := s.taskLock(".workspace.lock", false)
		if lock != nil {
			lock.Close()
		}
		attempted <- err
	}()
	select {
	case err := <-attempted:
		s.mu.Unlock()
		if !errors.Is(err, ErrTaskBusy) {
			t.Fatalf("Conflicting lock did not fail fast: %v", err)
		}
	case <-time.After(time.Second):
		s.mu.Unlock()
		lease.Close()
		t.Fatal("A file-lock attempt blocked while another lease needed s.mu")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Lease holder could not make progress")
	}
}
