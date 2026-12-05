package desktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"chatmark/internal/provider"
)

func TestRecoveryStatusAndSavedReply(t *testing.T) {
	const prefix = "The report was interrupted. "
	var requests atomic.Int32
	continueResponse := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(continueResponse) }) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: {\"usage\":{\"cost\":0.001}}\n\n", prefix)
			return
		}
		select {
		case <-continueResponse:
		case <-r.Context().Done():
			return
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: {\"usage\":{\"cost\":0.002}}\n\ndata: [DONE]\n\n", prefix+"Here is the conclusion.")
	}))
	defer server.Close()
	defer release()
	a, tt, queue := testApp(t)
	a.config.Kind, a.config.BaseURL = "openrouter", server.URL
	a.draft = "Write a report"
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return a.status == provider.RestoringConnection })
	if !tt.HasText(provider.RestoringConnection) || a.live == nil || a.live.Content != prefix {
		t.Fatal("The chat did not show recovery next to the preserved partial answer")
	}
	release()
	pump(t, tt, queue, func() bool { return !a.busy() })
	file, err := a.store.Read(a.file.Path)
	if err != nil {
		t.Fatal(err)
	}
	reply := file.Document.Messages[1]
	if reply.Content != prefix+"Here is the conclusion." || reply.Cost == nil || *reply.Cost != 0.003 ||
		reply.Error != "" || reply.Interrupted || requests.Load() != 2 || !tt.HasText("$0.003") {
		t.Fatalf("Unexpected saved reply after recovery: %+v, requests %d", reply, requests.Load())
	}
}
