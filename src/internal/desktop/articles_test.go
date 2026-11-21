package desktop

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestArticlePermissionProducesLinkedArticleInOneResponse(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools    []json.RawMessage
			Messages []map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		found := false
		for _, tool := range body.Tools {
			if strings.Contains(string(tool), `"name":"create_article"`) {
				found = true
			}
		}
		step := requests.Add(1)
		if found != (step <= 2) {
			t.Errorf("Unexpected article permission on request %d", step)
		}
		if step == 1 {
			call := `{"index":0,"id":"article_call","function":{"name":"create_article","arguments":"{\"title\":\"Analysis λ\",\"content\":\"# Article text\",\"folder\":\"Articles\"}"}}`
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[%s]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", call)
			return
		}
		if step == 2 && body.Messages[len(body.Messages)-1]["role"] != "tool" {
			t.Error("Missing tool result")
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Finished\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config.BaseURL = server.URL
	if err := tt.Click("Workspace tools"); err != nil {
		t.Fatal(err)
	}
	if err := tt.RightClick("Workspace tools"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Allow article creation for next reply"); err != nil {
		t.Fatal(err)
	}
	a.draft = "Save this as an article"
	a.send()
	pump(t, tt, queue, func() bool { return !a.busy })
	if a.file == nil || len(a.file.Document.Messages) != 2 {
		t.Fatal(a.status)
	}
	response := a.file.Document.Messages[1]
	if response.Content != "Finished" || a.articleRequest != "" {
		t.Fatalf("Unexpected response: %+v", response)
	}
	articleCount := 0
	for _, entry := range a.entries {
		source := entry.ArticleSource
		if source == nil {
			continue
		}
		articleCount++
		if source.ConversationID != a.file.Document.Meta.ID || source.MessageID != response.ID || entry.Folder != "Articles" {
			t.Fatalf("Article provenance: %+v", entry)
		}
		file, err := a.store.Read(entry.Path)
		if err != nil {
			t.Fatal(err)
		}
		result, err := a.store.ExportArticle(file, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(result)
		if err != nil || string(data) != "# Article text\n" {
			t.Fatalf("External Markdown: %q %v", data, err)
		}
	}
	if articleCount != 1 {
		t.Fatal("Expected one article")
	}
	a.draft = "One more question"
	a.send()
	pump(t, tt, queue, func() bool { return !a.busy })
	if requests.Load() != 3 {
		t.Fatalf("Unexpected request count: %d", requests.Load())
	}
}
