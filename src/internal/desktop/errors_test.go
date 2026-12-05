package desktop

import (
	"context"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
)

func TestSimpleProblemHasNoEmptyDisclosure(t *testing.T) {
	a, tt, _ := testApp(t)
	a.reportProblem("Enter a model ID first")
	tt.Frame()
	if _, found := tt.Find("Details"); found {
		t.Fatal("Minimal error has an empty disclosure")
	}
	if _, found := tt.Find("Copy diagnostics"); found {
		t.Fatal("Minimal error exposes an empty diagnostics action")
	}
	if err := tt.Click("Dismiss error"); err != nil {
		t.Fatal(err)
	}
}

func TestExpandableNotificationKeepsWidthAndCopiesDiagnostics(t *testing.T) {
	a, tt, _ := testApp(t)
	a.config.APIKey = "private-api-key"
	a.reportProblem("Could not save the edit.\nRequest to https://user:password@example.com/path?token=hidden failed: private-api-key")
	tt.Frame()
	before, found := tt.Find("Could not save the edit.")
	if !found {
		t.Fatal("Missing concise error heading")
	}
	if err := tt.Click("Details"); err != nil {
		t.Fatal(err)
	}
	after, found := tt.Find("Could not save the edit.")
	if !found || before.W != after.W {
		t.Fatalf("Disclosure changed notification width: %v -> %v", before, after)
	}
	if err := tt.Click("Copy diagnostics"); err != nil {
		t.Fatal(err)
	}
	diagnostic := tt.Clipboard()
	if !strings.Contains(diagnostic, "https://example.com/path") || strings.Contains(diagnostic, "password") || strings.Contains(diagnostic, "hidden") || strings.Contains(diagnostic, "private-api-key") {
		t.Fatalf("Unsafe or incomplete diagnostics: %q", diagnostic)
	}
	for _, label := range []string{"Less", "Dismiss error"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if _, found := tt.Find("Dismiss error"); found {
		t.Fatal("Notification was not dismissed")
	}
}

func TestResponseErrorShowsContextBesideTheResponse(t *testing.T) {
	a, tt, _ := testApp(t)
	message := conversation.NewMessage("assistant", "Partial response")
	message.Interrupted, message.Error, message.Provider, message.Model = true, "Provider returned HTTP 503", "openai", "test-model"
	file, err := a.store.Append(*a.file, message)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.Frame()
	if !tt.HasText("The provider is temporarily unavailable") {
		t.Fatal("Missing readable failure heading")
	}
	if err := tt.Click("Details"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Operation: Generating response", "Provider: openai", "Model: test-model", "Result: The partial response is saved.", "Provider returned HTTP 503"} {
		if !tt.HasText(text) {
			t.Fatalf("Missing detail %q", text)
		}
	}
	if _, found := tt.Find("Dismiss error"); found {
		t.Fatal("Response failure duplicated a global toast")
	}
	if path := os.Getenv("CHATMARK_ERROR_SCREENSHOT"); path != "" {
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

func TestUnexpectedCancellationRemainsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Partial\"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = server.URL
	a.draft = "Question"
	a.send()
	pump(t, tt, queue, func() bool { return a.live != nil && a.live.Content == "Partial" })
	a.cancel() // An internal cancellation must not be mistaken for an explicit Stop.
	pump(t, tt, queue, func() bool { return !a.busy() })
	reply := a.file.Document.Messages[1]
	if reply.StoppedByUser || reply.Error == "" {
		t.Fatalf("Unexpected cancellation was hidden: %+v", reply)
	}
	if !tt.HasText("The request was cancelled unexpectedly") {
		t.Fatal("Unexpected cancellation has no local explanation")
	}
	if _, visible := tt.Find("Dismiss error"); visible {
		t.Fatal("Persisted response error was duplicated in a toast")
	}
}

func TestResponseErrorContinueActionClearsTheFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\" continued\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = server.URL
	message := conversation.NewMessage("assistant", "Partial response")
	message.Interrupted, message.Error, message.Provider, message.Model = true, "Provider returned HTTP 503", "openai", "test-model"
	file, err := a.store.Append(*a.file, conversation.NewMessage("user", "Question"), message)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	tt.Frame()
	if err := tt.Click("Continue response"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	reply := a.file.Document.Messages[1]
	if reply.Error != "" || reply.Interrupted || reply.Content != "Partial response continued" {
		t.Fatalf("Continue did not recover the response: %+v", reply)
	}
}

func TestSaveFailureOffersRetryAndClosesAfterSaving(t *testing.T) {
	a, tt, queue := testApp(t)
	a.pending = []conversation.Message{conversation.NewMessage("assistant", "Unsaved reply")}
	a.reportReplySaveError(os.ErrPermission, nil)
	tt.Frame()
	if !tt.HasText("Could not save the response") {
		t.Fatal("Missing persistence error")
	}
	if err := tt.Click("Details"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("The reply is kept in memory. It has not been saved to disk.") {
		t.Fatal("Missing accurate save result")
	}
	if err := tt.Click("Retry saving"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.pending) != 0 || a.file.Document.Messages[0].Content != "Unsaved reply" {
		t.Fatal("Retry did not save the pending reply")
	}
	if _, found := tt.Find("Dismiss error"); found {
		t.Fatal("Resolved save error remained visible")
	}
}

func TestErrorDescriptionsPreserveUnknownFailures(t *testing.T) {
	for _, text := range []string{"Enter a model ID first", "A very specific custom error"} {
		n := describeError(errors.New(text))
		if n.title != text || n.hasDetails() || n.reason != "" {
			t.Fatalf("Invented details for %q: %+v", text, n)
		}
	}
	if n := describeError(fmt.Errorf("request: %w", context.DeadlineExceeded)); n.title != "The operation timed out" || n.technical == "" {
		t.Fatalf("Missing timeout explanation: %+v", n)
	}
	if n := describeError(fmt.Errorf("request: %w", provider.HTTPError{Status: 429})); n.title != "The provider limit was reached" || !n.hasDetails() {
		t.Fatalf("Missing quota explanation: %+v", n)
	}
}

func TestStoppedReplySaveFailureIsStillReported(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Partial\"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = server.URL
	a.draft = "Question"
	a.send()
	pump(t, tt, queue, func() bool { return a.live != nil && a.live.Content == "Partial" })
	raw := strings.Replace(a.file.Document.Raw, "Native test λ", "External title", 1)
	if err := os.WriteFile(filepath.Join(a.store.Root, a.file.Path), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Stop"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.pending) != 1 || !a.pending[0].StoppedByUser {
		t.Fatal("Partial reply was not retained")
	}
	if !tt.HasText("Could not save the response") {
		t.Fatal("Explicit Stop hid a persistence failure")
	}
	if _, found := tt.Find("Dismiss error"); !found {
		t.Fatal("Missing persistent save failure notification")
	}
}

func TestLocalizedDarkErrorNotification(t *testing.T) {
	a, tt, _ := testApp(t)
	a.preferences.Language, a.preferences.ColorMode = "ru", "dark"
	a.pending = []conversation.Message{conversation.NewMessage("assistant", "Unsaved reply")}
	a.reportReplySaveError(os.ErrPermission, nil)
	tt.Frame()
	if !tt.HasText("Не удалось сохранить ответ") {
		t.Fatal("Missing translated error heading")
	}
	if err := tt.Click("Подробнее"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Операция: Сохранение ответа") || !tt.HasText("Ответ сохранён в памяти. На диск он пока не записан.") {
		t.Fatal("Missing translated diagnostic context")
	}
	if err := tt.Click("Копировать диагностику"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tt.Clipboard(), "permission denied") {
		t.Fatal("Original technical error was lost")
	}
	if path := os.Getenv("CHATMARK_ERROR_TOAST_SCREENSHOT"); path != "" {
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

func TestCatalogHTTPErrorIsClassifiedThroughWrapping(t *testing.T) {
	for _, kind := range []string{"catalog", "metadata", ""} {
		err := fmt.Errorf("discovery: %w", provider.HTTPError{Status: 503, Kind: kind})
		if notice := describeError(err); notice.title != "The provider is temporarily unavailable" {
			t.Fatalf("HTTP error lost classification: %+v", notice)
		}
	}
}
