package desktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"chatmark/internal/conversation"
)

func TestChatErrorBannerAndExpandableNotification(t *testing.T) {
	a, tt, _ := testApp(t)
	message := conversation.NewMessage("assistant", "Partial response")
	message.Interrupted, message.Error = true, "Provider connection was lost."
	file, err := a.store.Append(*a.file, message)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &file
	a.reportProblem("Could not save the edit.\n" + strings.Repeat("The message file was changed on disk. ", 12))
	tt.Frame()
	if !tt.HasText("Generation failed: Provider connection was lost.") {
		t.Fatal("Missing generation warning in the message")
	}
	for _, label := range []string{"Details", "Less", "Dismiss error"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := tt.Find("Dismiss error"); ok {
		t.Fatal("Error notification was not dismissed")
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
	pump(t, tt, queue, func() bool { return !a.busy })
	reply := a.file.Document.Messages[1]
	if reply.StoppedByUser || reply.Error == "" {
		t.Fatalf("Unexpected cancellation was hidden: %+v", reply)
	}
	if _, visible := tt.Find("Dismiss error"); !visible {
		t.Fatal("Missing unexpected cancellation notification")
	}
}
