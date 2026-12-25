package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
)

func TestBranchTitlePreservesManualRenameAndHandlesLegacyAttachments(t *testing.T) {
	for _, tc := range []struct {
		name, title string
	}{
		{"manual title", "Manual title"},
		{"legacy attachment", "Question.txt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			parent, err := store.Create("Parent")
			if err != nil {
				t.Fatal(err)
			}
			fork := conversation.NewMessage("user", "Original question")
			parent, err = store.Append(parent, fork)
			if err != nil {
				t.Fatal(err)
			}
			branch, err := store.Branch(parent, fork.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "manual title" {
				branch, err = store.Organize(branch, conversation.MetadataPatch{Title: conversation.String(tc.title)})
			} else {
				raw := strings.Replace(branch.Document.Raw, "branch_title_pending: true\n", "", 1)
				if raw == branch.Document.Raw {
					t.Fatal("Missing branch title flag")
				}
				if err = os.WriteFile(filepath.Join(store.Root, branch.Path), []byte(raw), 0600); err == nil {
					branch, err = store.Read(branch.Path)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "Question.txt")
			if err := os.WriteFile(path, []byte("Attachment content"), 0600); err != nil {
				t.Fatal(err)
			}
			next, err := store.AppendWithAttachments(branch, conversation.NewMessage("user", ""), []string{path}, true, "", "")
			if err != nil {
				t.Fatal(err)
			}
			if next.Document.Meta.Title != tc.title || len(next.Document.Messages[1].Attachments) != 1 {
				t.Fatalf("Unexpected saved branch: %q, attachments: %v", next.Document.Meta.Title, next.Document.Messages[1].Attachments)
			}
		})
	}
}
