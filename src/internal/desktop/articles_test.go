package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"chatmark/internal/conversation"
	"github.com/egoist/mygo/ui"
)

func TestOpenedArticleShowsSourceLinkAndKeepsExportInMenu(t *testing.T) {
	a, tt, queue := testApp(t)
	message := conversation.NewMessage("assistant", "The article is ready.")
	source, err := a.store.Append(*a.file, message)
	if err != nil {
		t.Fatal(err)
	}
	article, err := a.store.CreateArticle(context.Background(), source, message.ID,
		"An article with detailed findings, examples and references", "# Article text", nil, "test", "test-model")
	if err != nil {
		t.Fatal(err)
	}
	a.entries, err = a.store.ListAll()
	if err != nil {
		t.Fatal(err)
	}
	opened, err := a.store.Read(article.Path)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &opened
	tt.Frame()
	link, hasLink := tt.Find("Source conversation")
	prompt, hasPrompt := tt.Find("System prompt")
	if !hasLink || !hasPrompt || link.H != 27 || link.X != prompt.X || link.Y+link.H != prompt.Y {
		t.Fatalf("Unexpected article metadata layout: source %+v, prompt %+v", link, prompt)
	}
	if tt.HasText("Export article Markdown") {
		t.Fatal("The header still shows an export button")
	}
	if err := tt.Click("Conversation actions"); err != nil {
		t.Fatal(err)
	}
	if _, visible := tt.Find("Export article Markdown"); !visible {
		t.Fatal("The article menu is missing Markdown export")
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("Source conversation"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() && a.openingChat == nil })
	if a.file.Document.Meta.ID != source.Document.Meta.ID {
		t.Fatal("The source link opened the wrong conversation")
	}
}

func TestToolsCreateAndShowLinkedArticleDuringReply(t *testing.T) {
	var requests atomic.Int32
	finish := make(chan struct{})
	content := "# Article text\n\n" + strings.Repeat("Substantive details and supporting sources.\n", 4000)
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
			args, _ := json.Marshal(map[string]string{"title": "Analysis λ", "content": content, "folder": "Articles"})
			call, _ := json.Marshal(map[string]any{
				"index": 0, "id": "article_call",
				"function": map[string]string{"name": "create_article", "arguments": string(args)},
			})
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[%s]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", call)
			return
		}
		if step == 2 && body.Messages[len(body.Messages)-1]["role"] != "tool" {
			t.Error("Missing tool result")
		}
		if step == 2 {
			select {
			case <-finish:
			case <-r.Context().Done():
				return
			}
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Finished\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	defer server.CloseClientConnections()
	a, tt, queue := testApp(t)
	a.config.Kind = "openrouter"
	a.config.BaseURL = server.URL
	if err := tt.Click("Workspace tools"); err != nil {
		t.Fatal(err)
	}
	a.draft = "Save this as an article"
	a.send()
	pump(t, tt, queue, func() bool {
		_, visible := tt.Find("Open article")
		return visible
	})
	if a.live == nil || !tt.HasText("Create article") || !tt.HasText("Articles") {
		t.Fatal("The live response did not show the article card and tool call")
	}
	close(finish)
	pump(t, tt, queue, func() bool { return !a.busy() })
	if a.file == nil || len(a.file.Document.Messages) != 2 {
		t.Fatal(a.status)
	}
	response := a.file.Document.Messages[1]
	if response.Content != "Finished" {
		t.Fatalf("Unexpected response: %+v", response)
	}
	articleCount := 0
	for _, entry := range a.entries {
		source := entry.ArticleSource
		if source == nil {
			continue
		}
		articleCount++
		if source.ConversationID != a.file.Document.Meta.ID || source.MessageID != response.ID || entry.Folder != "Articles" ||
			!strings.HasPrefix(filepath.Base(entry.Path), "analysis_λ-or") {
			t.Fatalf("Article provenance: %+v", entry)
		}
		file, err := a.store.Read(entry.Path)
		if err != nil {
			t.Fatal(err)
		}
		exportDir := t.TempDir()
		result, err := a.store.ExportArticle(file, exportDir)
		if err != nil || filepath.Base(result) != "analysis_λ.md" {
			t.Fatalf("Unexpected export path %q: %v", result, err)
		}
		if next, err := a.store.ExportArticle(file, exportDir); err != nil || filepath.Base(next) != "analysis_λ_2.md" {
			t.Fatalf("Unexpected name for repeated export %q: %v", next, err)
		}
		data, err := os.ReadFile(result)
		if err != nil || string(data) != content {
			t.Fatalf("External Markdown length: %d, error: %v", len(data), err)
		}
	}
	if articleCount != 1 {
		t.Fatal("Expected one article")
	}
	a.setToolsEnabled(false)
	a.draft = "One more question"
	a.send()
	pump(t, tt, queue, func() bool { return !a.busy() })
	if requests.Load() != 3 {
		t.Fatalf("Unexpected request count: %d", requests.Load())
	}
}
