package desktop

import (
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func testApp(t *testing.T) (*app, *ui.Tester, chan func()) {
	t.Helper()
	s, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.Create("Native test λ")
	if err != nil {
		t.Fatal(err)
	}
	queue := make(chan func(), 256)
	a := &app{store: s, file: &f, drafts: map[string]string{}, previews: map[string]*markdown.Options{}, dispatch: func(fn func()) { queue <- fn }, config: provider.Config{Kind: "openai", Model: "test-model"}}
	tt := ui.NewTester(a.view, 1120, 800)
	tt.Frame()
	return a, tt, queue
}

func pump(t *testing.T, tt *ui.Tester, queue chan func(), done func() bool) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for !done() {
		select {
		case fn := <-queue:
			fn()
			tt.Frame()
		case <-deadline:
			t.Fatal("Timed out waiting for UI worker")
		}
	}
}

func TestNativeComposerStreamAndReopen(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Ответ **Markdown** λ\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer s.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = s.URL
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Привет λ")
	if a.draft != "Привет λ" {
		t.Fatalf("Unicode input: %q", a.draft)
	}
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy })
	if a.status != "Response saved" || len(a.file.Document.Messages) != 2 || a.draft != "" {
		t.Fatalf("Send: %s %+v", a.status, a.file)
	}
	f, err := a.store.Read(a.file.Path)
	if err != nil || f.Document.Messages[1].Content != "Ответ **Markdown** λ" {
		t.Fatalf("Persisted reply: %v %v", f, err)
	}
	if !tt.HasText("Markdown") {
		t.Fatalf("Missing native Markdown: %v", tt.Texts())
	}
	if path := os.Getenv("CHATMARK_NATIVE_SCREENSHOT"); path != "" {
		out, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(out, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := out.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStopPersistsPartialReply(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Partial λ\"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = s.URL
	a.draft = "Question"
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return a.live != nil && a.live.Content == "Partial λ" })
	if err := tt.Click("Stop"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy })
	f, err := a.store.Read(a.file.Path)
	if err != nil || len(f.Document.Messages) != 2 {
		t.Fatalf("Stop save: %v", err)
	}
	last := f.Document.Messages[1]
	if last.Content != "Partial λ" || !last.Interrupted || last.Error == "" {
		t.Fatalf("Lost partial response: %+v", last)
	}
}

func TestConflictRetainsReplyUntilReviewedAndRetried(t *testing.T) {
	a, tt, queue := testApp(t)
	a.pending = []conversation.Message{conversation.NewMessage("assistant", "Pending λ")}
	full := filepath.Join(a.store.Root, a.file.Path)
	external := strings.Replace(a.file.Document.Raw, "Native test λ", "External title", 1)
	if err := os.WriteFile(full, []byte(external), 0600); err != nil {
		t.Fatal(err)
	}
	a.retry()
	pump(t, tt, queue, func() bool { return !a.busy })
	if len(a.pending) != 1 || a.canClose() {
		t.Fatal("Lost pending reply or allowed unsafe close")
	}
	a.reloadPending()
	pump(t, tt, queue, func() bool { return !a.busy })
	if a.file.Document.Meta.Title != "External title" || len(a.pending) != 1 {
		t.Fatal("Reload lost disk changes or reply")
	}
	a.retry()
	pump(t, tt, queue, func() bool { return !a.busy })
	if len(a.pending) != 0 || len(a.file.Document.Messages) != 1 || a.file.Document.Meta.Title != "External title" {
		t.Fatal("Retry failed to preserve both edits")
	}
}

func TestFailedUserSaveKeepsDraftAndNeverCallsProvider(t *testing.T) {
	a, tt, queue := testApp(t)
	a.draft = "Do not lose this λ"
	a.config.BaseURL = "http://127.0.0.1:1"
	full := filepath.Join(a.store.Root, a.file.Path)
	if err := os.WriteFile(full, []byte(strings.Replace(a.file.Document.Raw, "Native test λ", "External edit", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	a.send()
	pump(t, tt, queue, func() bool { return !a.busy })
	if a.draft != "Do not lose this λ" || a.live != nil || !strings.Contains(a.status, "changed on disk") {
		t.Fatalf("Failed save lost draft or contacted provider: %s", a.status)
	}
}
