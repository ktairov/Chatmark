package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
	"chatmark/internal/fileops"
)

func TestMoveRecoveryAtEveryPersistentBoundary(t *testing.T) {
	for _, phase := range []string{"prepared", "linked", "source-removed", "stage-removed", "lost-stage", "edited-source", "edited-target", "active-move", "invalid-journal", "retry"} {
		t.Run(phase, func(t *testing.T) {
			s, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			original, err := s.Create("Before move")
			if err != nil {
				t.Fatal(err)
			}
			doc, err := original.Document.Metadata(conversation.MetadataPatch{Title: conversation.String("After move")})
			if err != nil {
				t.Fatal(err)
			}
			root, err := s.openRoot()
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			target := "moved.md"
			stage, err := fileops.Stage(root, target, []byte(doc.Raw), 0600)
			if err != nil {
				t.Fatal(err)
			}
			intent, journal, err := s.prepareMove(root, original, target, stage, doc.Raw)
			if err != nil {
				t.Fatal(err)
			}
			if phase != "prepared" && phase != "lost-stage" {
				if err := root.Link(stage, target); err != nil {
					t.Fatal(err)
				}
			}
			if phase == "source-removed" || phase == "stage-removed" {
				if err := root.Remove(original.Path); err != nil {
					t.Fatal(err)
				}
			}
			if phase == "stage-removed" || phase == "lost-stage" {
				if err := root.Remove(stage); err != nil {
					t.Fatal(err)
				}
			}
			if phase == "edited-source" || phase == "edited-target" {
				path, raw := original.Path, original.Document.Raw
				if phase == "edited-target" {
					path, raw = target, doc.Raw
				}
				if err := root.WriteFile(path, []byte(raw+"\nExternal edit\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if phase == "retry" {
				if _, err := s.Organize(original, conversation.MetadataPatch{Title: conversation.String("Another destination")}); err == nil {
					t.Fatal("Retry continued from a stale source after recovering the earlier move")
				}
			}
			if phase == "active-move" {
				lease, err := s.taskLock(".moves.lock", false)
				if err != nil {
					t.Fatal(err)
				}
				active, err := Open(s.Root)
				if err != nil {
					t.Fatal(err)
				}
				_, lookupErr := active.Find(original.Document.Meta.ID)
				lease.Close()
				if lookupErr == nil || !strings.Contains(lookupErr.Error(), "Duplicate conversation ID") {
					t.Fatal("Recovery interfered with a process still holding the move lease")
				}
			}
			if phase == "invalid-journal" {
				intent.Source = filepath.Join("..", "outside.md")
				data, err := json.Marshal(intent)
				if err != nil {
					t.Fatal(err)
				}
				if err := root.WriteFile(journal, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			reopened, err := Open(s.Root)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(phase, "edited-") || phase == "invalid-journal" {
				if reopened.recoveryErr == nil {
					t.Fatal("Recovery silently chose between edited copies")
				}
				for _, name := range []string{original.Path, target, journal} {
					if _, err := root.Stat(name); err != nil {
						t.Fatal("Conflict recovery deleted evidence", err)
					}
				}
				return
			}
			if reopened.recoveryErr != nil {
				t.Fatal(reopened.recoveryErr)
			}
			file, err := reopened.Find(original.Document.Meta.ID)
			if err != nil {
				t.Fatal("Interrupted move left a duplicate or missing ID", err)
			}
			want := target
			if phase == "lost-stage" {
				want = original.Path
			}
			if file.Path != want {
				t.Fatalf("Recovered %s, expected %s", file.Path, want)
			}
			if _, err := root.Stat(journal); !os.IsNotExist(err) {
				t.Fatalf("Completed journal was not removed: %v", err)
			}
			again, err := Open(s.Root)
			if err != nil || again.recoveryErr != nil {
				t.Fatal("Recovery is not idempotent", err)
			}
		})
	}
}

func TestMoveRecoveryDoesNotTouchUnjournaledDuplicates(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	original, err := s.Create("Original")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Root, "external-copy.md"), []byte(original.Document.Raw), 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(s.Root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Find(original.Document.Meta.ID); err == nil || !strings.Contains(err.Error(), "Duplicate conversation ID") {
		t.Fatalf("Unrelated duplicate was silently deleted: %v", err)
	}
}
