package desktop

import (
	"slices"
	"testing"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"github.com/egoist/mygo/ui"
)

func TestContextPreviewTogglesAssistantReply(t *testing.T) {
	for _, width := range []int{800, 1120} {
		a, _, queue := testApp(t)
		user := conversation.NewMessage("user", "Review the draft.")
		reply := conversation.NewMessage("assistant", "The draft needs two more examples.")
		summary := conversation.NewMessage("summary", "The draft needs more detail.")
		file, err := a.store.Append(*a.file, user, reply, summary)
		if err != nil {
			t.Fatal(err)
		}
		a.file = &file
		tt := ui.NewTester(a.view, width, 700)
		tt.Frame()
		if err := tt.Click("Context"); err != nil {
			t.Fatal(err)
		}
		before := a.contextEstimate()
		for _, step := range []struct {
			label    string
			excluded bool
		}{
			{"Assistant · Included — " + reply.Content, true},
			{"Assistant · Excluded — " + reply.Content, false},
		} {
			if err := tt.Click(step.label); err != nil {
				t.Fatal(err)
			}
			pump(t, tt, queue, func() bool { return !a.busy() })
			stored, err := a.store.Read(file.Path)
			if err != nil {
				t.Fatal(err)
			}
			if slices.Contains(stored.Document.Context.Excluded, reply.ID) != step.excluded {
				t.Fatalf("width %d: context membership was not saved", width)
			}
			messages, err := provider.Context(stored.Document)
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(messages, func(m provider.Message) bool { return m.Content == reply.Content }) == step.excluded {
				t.Fatalf("width %d: provider context disagrees with the preview", width)
			}
			if (a.contextEstimate() < before) != step.excluded {
				t.Fatalf("width %d: estimated context did not update", width)
			}
			if a.revealMessage != "" || !a.contextOpen {
				t.Fatalf("width %d: toggling context unexpectedly navigated away", width)
			}
		}
		if err := tt.Click("Summaries"); err != nil {
			t.Fatal(err)
		}
		pump(t, tt, queue, func() bool { return !a.busy() })
		if a.file.Document.Context.IncludeSummaries || a.contextEstimate() >= before {
			t.Fatalf("width %d: disabling summaries did not update context", width)
		}
	}
}
