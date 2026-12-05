package desktop

import (
	"encoding/json"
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
	"chatmark/internal/settings"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo/ui"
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
	a := &app{store: s, file: &f, drafts: map[string]composerDraft{}, dispatch: func(fn func()) { queue <- fn }, config: provider.Config{Kind: "openai", Model: "test-model"}}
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
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Ответ **Markdown** λ\"}}]}\n\ndata: {\"choices\":[],\"usage\":{\"completion_tokens\":7}}\n\ndata: [DONE]\n\n")
	}))
	defer s.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = s.URL
	a.config.ID = "test-provider"
	a.preferences.Providers = []settings.Provider{{
		ID: "test-provider", ModelNames: map[string]string{"test-model": "Friendly Test Model"},
	}}
	// An unrelated malformed document should not affect saving this reply.
	if err := os.WriteFile(filepath.Join(a.store.Root, "unrelated.md"), []byte("Invalid chat"), 0600); err != nil {
		t.Fatal(err)
	}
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
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.status != "Response saved" || len(a.file.Document.Messages) != 2 || a.draft != "" {
		t.Fatalf("Send: %s %+v", a.status, a.file)
	}
	if len(a.entries) != 1 || !a.file.Matches("Ответ **Markdown** λ") {
		t.Fatal("Saved reply was not indexed for search")
	}
	f, err := a.store.Read(a.file.Path)
	if err != nil || f.Document.Messages[1].Content != "Ответ **Markdown** λ" {
		t.Fatalf("Persisted reply: %v %v", f, err)
	}
	if !tt.HasText("Markdown") {
		t.Fatalf("Missing native Markdown: %v", tt.Texts())
	}
	reply := f.Document.Messages[1]
	if reply.Model != "test-model" || reply.ModelName != "Friendly Test Model" ||
		!tt.HasText("Friendly Test Model") || tt.HasText("test-model") {
		t.Fatalf("Unexpected message model metadata or label: %+v", reply)
	}
	if reply.OutputTokens == nil || *reply.OutputTokens != 7 || reply.TokensPerSecond == nil || *reply.TokensPerSecond <= 0 {
		t.Fatalf("Missing usage or speed in saved reply: %+v", reply)
	}
	if !tt.HasText(fmt.Sprintf("%.1f tok/s", *reply.TokensPerSecond)) {
		t.Fatalf("Missing generation speed: %v", tt.Texts())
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

func TestLegacyToolChatCanBeEditedAndContinued(t *testing.T) {
	requests := make(chan []provider.Message, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []provider.Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		requests <- payload.Messages
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"New answer\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = server.URL
	tool := conversation.NewMessage("tool", "Legacy tool output")
	file, err := a.store.Append(*a.file, conversation.NewMessage("user", "Old question"), tool, conversation.NewMessage("assistant", "Old answer"))
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.Frame()
	if !tt.HasText("Legacy tool output") {
		t.Fatal("Legacy tool result was missing from the chat")
	}
	a.startEdit(file.Document.Messages[0])
	a.editDraft = "Edited question"
	a.saveEdit()
	pump(t, tt, queue, func() bool { return !a.busy() })
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Follow-up")
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	select {
	case messages := <-requests:
		if len(messages) != 3 || messages[0].Content != "Edited question" || messages[1].Content != "Old answer" || messages[2].Content != "Follow-up" {
			t.Fatalf("Unexpected provider context: %+v", messages)
		}
	default:
		t.Fatal("Follow-up did not reach the provider")
	}
	saved, err := a.store.Read(file.Path)
	if err != nil || len(saved.Document.Messages) != 5 {
		t.Fatalf("Unexpected saved conversation: %+v, %v", saved.Document.Messages, err)
	}
	messages := saved.Document.Messages
	if messages[1].ID != tool.ID || messages[1].Role != "tool" || messages[1].Content != tool.Content || messages[4].Content != "New answer" {
		t.Fatalf("The tool result or the new answer was lost: %+v", messages)
	}
}

func TestStopPersistsPartialReply(t *testing.T) {
	nextChunk := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"usage\":{\"cost\":0.0036}}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"Partial λ\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-nextChunk:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\" streamed\"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	a, tt, queue := testApp(t)
	a.config.Kind = "openrouter"
	a.config.BaseURL = s.URL
	a.draft = "Question"
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return a.live != nil && a.live.Content == "Partial λ" })
	time.Sleep(35 * time.Millisecond) // The UI publishes at most once every 30 ms.
	close(nextChunk)
	pump(t, tt, queue, func() bool { return a.live != nil && a.live.TokensPerSecond != nil })
	if !tt.HasText(fmt.Sprintf("%.1f tok/s", *a.live.TokensPerSecond)) {
		t.Fatalf("Missing live generation speed: %v", tt.Texts())
	}
	if err := tt.Click("Stop"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	f, err := a.store.Read(a.file.Path)
	if err != nil || len(f.Document.Messages) != 2 {
		t.Fatalf("Stop save: %v", err)
	}
	last := f.Document.Messages[1]
	if last.Content != "Partial λ streamed" || !last.Interrupted || last.Error != "" || !last.StoppedByUser || last.TokensPerSecond == nil || last.Cost == nil || *last.Cost != 0.0036 {
		t.Fatalf("Lost partial response: %+v", last)
	}
	if a.status != "Response stopped" || tt.HasText("Generation failed:") {
		t.Fatalf("Stop became an error: %s", a.status)
	}
	if _, visible := tt.Find("Dismiss error"); visible {
		t.Fatal("Explicit stop displayed an error toast")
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
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.pending) != 1 || a.canClose() {
		t.Fatal("Lost pending reply or allowed unsafe close")
	}
	a.reloadPending()
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file.Document.Meta.Title != "External title" || len(a.pending) != 1 {
		t.Fatal("Reload lost disk changes or reply")
	}
	a.retry()
	pump(t, tt, queue, func() bool { return !a.busy() })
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
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.draft != "Do not lose this λ" || a.live != nil || !strings.Contains(a.status, "changed on disk") {
		t.Fatalf("Failed save lost draft or contacted provider: %s", a.status)
	}
}

func TestRenameEditUndoAndThinkingControls(t *testing.T) {
	a, tt, queue := testApp(t)
	m := conversation.NewMessage("user", "Original λ")
	reply := conversation.NewMessage("assistant", "Answer")
	reply.Reasoning = "Hidden reasoning λ"
	f, err := a.store.Append(*a.file, m, reply)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &f
	tt.Frame()
	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Cancel") {
		t.Fatal("Rename dialog is missing the Cancel button")
	}
	if err := tt.Click("Conversation title"); err != nil {
		t.Fatal(err)
	}
	tt.Command("selectAll")
	tt.Type("Renamed λ")
	confirm, found := tt.Find("Confirm")
	if err := tt.Click("Confirm"); err != nil {
		t.Fatal(err)
	}
	if pending, ok := tt.Find("Confirm"); !found || !a.busy() || !ok || pending != confirm {
		t.Fatal("The rename confirmation changed while saving")
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file.Document.Meta.Title != "Renamed λ" || !strings.HasPrefix(a.file.Path, "renamed_λ-or") {
		t.Fatal("The title and file name were not both saved")
	}
	a.undoLast()
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file.Document.Meta.Title != f.Document.Meta.Title || a.file.Path != f.Path || a.canUndoCurrent() {
		t.Fatal("Undo did not restore the title and file name")
	}
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Edit message"); err != nil {
		t.Fatal(err)
	}
	tt.Command("selectAll")
	tt.Type("Edited λ")
	save, found := tt.Find("Save edit")
	if err := tt.Click("Save edit"); err != nil {
		t.Fatal(err)
	}
	if pending, ok := tt.Find("Save edit"); !found || !a.busy() || !ok || pending != save {
		t.Fatal("The inline save action changed while editing the message")
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file.Document.Messages[0].Content != "Edited λ" {
		t.Fatal("Message edit not saved")
	}
	if !a.file.Document.Messages[1].Inconsistent || tt.HasText("Earlier messages changed; this answer may be outdated") {
		t.Fatal("An edited conversation should retain its metadata without a warning in the history")
	}
	if err := tt.Click("Conversation actions"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Undo change"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file.Document.Messages[0].Content != "Original λ" {
		t.Fatal("Undo failed")
	}
	if tt.HasText("Hidden reasoning λ") {
		t.Fatal("Thinking starts expanded")
	}
	if err := tt.Click("Thinking"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Hidden reasoning λ") {
		t.Fatal("Thinking did not expand")
	}
}

func TestInlineMessageEditorFocusesAndGrows(t *testing.T) {
	a, tt, _ := testApp(t)
	message := conversation.NewMessage("user", "Original text")
	file, err := a.store.Append(*a.file, message)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.Frame()
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	single, ok := tt.Find("Edit message")
	if !ok || single.H < 48 || single.H > 52 {
		t.Fatalf("Unexpected single-line editor size: %+v", single)
	}
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("Opening the message editor did not focus its field")
	}
	tt.Command("selectAll")
	tt.Type("First line")
	tt.Key(0, ui.KeyEnter)
	tt.Type("Second line")
	multiline, ok := tt.Find("Edit message")
	if !ok || multiline.H < single.H+20 || multiline.W != single.W {
		t.Fatalf("Editor did not grow with the draft: %+v -> %+v", single, multiline)
	}
	if err := tt.Click("Cancel edit"); err != nil {
		t.Fatal(err)
	}
	if a.editingID != "" || a.file.Document.Messages[0].Content != message.Content {
		t.Fatal("Cancel did not restore the message")
	}
}

func TestThinkingPickerOpensAboveComposer(t *testing.T) {
	a, tt, queue := testApp(t)
	a.config.ThinkingModes = []string{"low", "high"}
	tt.Frame()
	trigger, ok := tt.Find("Thinking mode")
	if !ok {
		t.Fatal("Thinking trigger is missing")
	}
	if err := tt.Click("Thinking mode"); err != nil {
		t.Fatal(err)
	}
	high, ok := tt.Find("High")
	if !ok || high.Y+high.H >= trigger.Y {
		t.Fatalf("Thinking options should open above the trigger: %+v, %+v", high, trigger)
	}
	if err := tt.Click("High"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file.Document.Meta.ThinkingMode != "high" || !tt.HasText("Thinking: High") {
		t.Fatal("Thinking selection was not saved and displayed")
	}
}

func TestRegenerateAndContinue(t *testing.T) {
	for _, mode := range []string{"regenerate", "continue"} {
		t.Run(mode, func(t *testing.T) {
			requests := make(chan []provider.Message, 1)
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload struct {
					Messages []provider.Message `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				requests <- payload.Messages
				content := "New answer λ"
				if mode == "continue" {
					content = " continued."
				}
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: {\"usage\":{\"cost\":0.002}}\n\ndata: [DONE]\n\n", content)
			}))
			defer s.Close()
			a, tt, queue := testApp(t)
			a.config.BaseURL = s.URL
			a.config.Kind = "openrouter"
			reply := conversation.NewMessage("assistant", "Old answer")
			reply.Provider, reply.Model = "openrouter", "test-model"
			reply.Cost = new(0.001)
			reply.Interrupted = mode == "continue"
			f, _ := a.store.Append(*a.file, conversation.NewMessage("user", "Question"), reply)
			a.file = &f
			tt.Frame()
			if _, visible := tt.Find("Continue"); visible != reply.Interrupted {
				t.Fatal("Continue must only appear on interrupted responses")
			}
			label := "Regenerate"
			if mode == "continue" {
				label = "Continue"
			}
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			pump(t, tt, queue, func() bool { return !a.busy() })
			if a.status != "Response saved" {
				t.Fatal(a.status)
			}
			messages := <-requests
			if mode == "regenerate" {
				if len(a.file.Document.Messages) != 3 || a.file.Document.Messages[1].State != "excluded" || len(messages) != 1 {
					t.Fatalf("Regenerate lost history or sent excluded response: %+v", messages)
				}
			} else {
				if len(a.file.Document.Messages) != 2 || a.file.Document.Messages[1].ID != reply.ID || a.file.Document.Messages[1].Content != "Old answer continued." || len(messages) != 3 {
					t.Fatal("Continue did not extend the original reply")
				}
			}
			if !tt.HasText("$0.003") {
				t.Fatalf("%s lost the original charge", mode)
			}
		})
	}
}

func TestMessageDeleteHidesMessageAndCanBeUndone(t *testing.T) {
	a, tt, queue := testApp(t)
	user := conversation.NewMessage("user", "Question to remove")
	reply := conversation.NewMessage("assistant", "Answer to keep")
	file, err := a.store.Append(*a.file, user, reply)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}

	click("Delete")
	pump(t, tt, queue, func() bool { return !a.busy() })
	saved, err := a.store.Read(file.Path)
	if err != nil {
		t.Fatal(err)
	}
	messages := saved.Document.Messages
	if len(messages) != 2 || messages[0].ID != user.ID || messages[0].State != "deleted" || !messages[1].Inconsistent {
		t.Fatalf("Unexpected saved messages after deletion: %+v", messages)
	}
	ctx, err := provider.Context(saved.Document)
	if err != nil || len(ctx) != 1 || ctx[0].Content != reply.Content {
		t.Fatalf("Deleted message was included in context: %+v, %v", ctx, err)
	}

	click("Conversation actions")
	click("Undo change")
	pump(t, tt, queue, func() bool { return !a.busy() })
	restored := a.file.Document.Messages
	if restored[0].State != "active" || restored[1].Inconsistent {
		t.Fatal("Undo did not restore the deleted message and the following reply")
	}
}

func TestContinueRejectsDifferentModel(t *testing.T) {
	a, _, _ := testApp(t)
	reply := conversation.NewMessage("assistant", "Original")
	reply.Model = "other-model"
	f, _ := a.store.Append(*a.file, reply)
	a.file = &f
	a.generate("continue", reply.ID)
	if a.busy() || !strings.Contains(a.status, "original provider and model") {
		t.Fatal("Mixed models in one response")
	}
}

func TestSendMenuAddsToChatWithoutGeneratingAndContinues(t *testing.T) {
	requests := make(chan struct{}, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- struct{}{}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Reply from the model\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config.Kind, a.config.BaseURL = "", server.URL
	a.draft = "Saved without a model"
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Send options")
	click("Add to chat")
	click("Add to chat")
	pump(t, tt, queue, func() bool { return !a.busy() })
	messages := a.file.Document.Messages
	if len(requests) != 0 || len(messages) != 1 || messages[0].Content != "Saved without a model" || a.draft != "" {
		t.Fatalf("Add to chat did not save just the draft: %+v", messages)
	}

	a.config.Kind = "openai"
	tt.Frame()
	click("Send options")
	click("Continue reply")
	click("Continue reply")
	pump(t, tt, queue, func() bool { return !a.busy() })
	messages = a.file.Document.Messages
	if len(requests) != 1 || len(messages) != 2 || messages[1].Content != "Reply from the model" {
		t.Fatalf("Continue reply did not answer the last user message: %+v", messages)
	}
}
