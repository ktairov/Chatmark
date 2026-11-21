package desktop

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestFileChangePermissionExpiresAfterOneReply(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools []struct {
				Function struct{ Name string }
			}
			Messages []map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		step := requests.Add(1)
		found := false
		for _, tool := range body.Tools {
			found = found || tool.Function.Name == "write_file"
		}
		if found != (step == 2 || step == 3) {
			t.Errorf("Unexpected write permission on request %d", step)
		}
		if step == 2 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"write\",\"function\":{\"name\":\"write_file\",\"arguments\":\"{\\\"path\\\":\\\"note.txt\\\",\\\"content\\\":\\\"test output\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		if step == 3 && body.Messages[len(body.Messages)-1]["role"] != "tool" {
			t.Error("Missing write result")
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Finished\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = server.URL
	if err := tt.Click("Workspace tools"); err != nil {
		t.Fatal(err)
	}
	send := func(prompt string) {
		t.Helper()
		a.draft = prompt
		a.send()
		pump(t, tt, queue, func() bool { return !a.busy })
		if err := a.file.Document.Messages[len(a.file.Document.Messages)-1].Error; err != "" {
			t.Fatal(err)
		}
	}
	send("Hello")
	if err := tt.RightClick("Workspace tools"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Allow file and memory changes for next reply"); err != nil {
		t.Fatal(err)
	}
	send("Save note.txt")
	output, err := os.ReadFile(filepath.Join(a.store.Root, ".chatmark", "outputs", "note.txt"))
	if err != nil || string(output) != "test output" || a.toolChangesRequest != "" {
		t.Fatalf("Unexpected write result: %q, %v", output, err)
	}
	send("Continue")
	if requests.Load() != 4 {
		t.Fatalf("Unexpected request count: %d", requests.Load())
	}
}
