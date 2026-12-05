package desktop

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"chatmark/internal/conversation"
	"chatmark/internal/provider"
)

func TestOpenRouterShowsToolActivityInTheReply(t *testing.T) {
	finish := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []provider.Message
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) == 0 {
			t.Errorf("Missing request messages: %v", err)
			return
		}
		last := request.Messages[len(request.Messages)-1]
		if last.Content == "Follow-up without tools" {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Follow-up response\"}}]}\n\ndata: [DONE]\n\n")
			return
		}
		if last.Role != "tool" {
			fmt.Fprintln(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"clock","function":{"name":"get_current_datetime","arguments":"{}"}},{"index":1,"id":"file","function":{"name":"read_file","arguments":"{\"path\":\"missing.md\"}"}}]},"finish_reason":"tool_calls"}]}`)
			fmt.Fprint(w, "\ndata: [DONE]\n\n")
			return
		}
		select {
		case <-finish:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Tool round finished\"}}]}\n\ndata: [DONE]\n\n")
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer server.CloseClientConnections()
	a, tt, queue := testApp(t)
	a.config = provider.Config{Kind: "openrouter", BaseURL: server.URL, Model: "fixture"}
	a.setToolsEnabled(true)
	a.draft = "Use the workspace tools."
	id := a.file.Document.Meta.ID
	a.send()
	pump(t, tt, queue, func() bool {
		if a.live == nil {
			return false
		}
		rows := a.toolActivities[id][a.live.ID]
		return len(rows) == 2 && rows[1].status == provider.ToolFailed
	})
	responseID := a.live.ID
	if a.toolActivities[id][responseID][0].status != provider.ToolCompleted ||
		!tt.HasText("Current date and time") || !tt.HasText("missing.md") {
		t.Fatalf("Missing tool activity in the live reply: %v", tt.Texts())
	}
	close(finish)
	pump(t, tt, queue, func() bool { return !a.busy() })
	if !tt.HasText("Tool round finished") || tt.HasText("Current date and time") {
		t.Fatal("Tool activity did not collapse after generation")
	}
	if err := tt.Click("Tool activity"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Read file"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Failed") || !tt.HasText("path") {
		t.Fatalf("Missing outcome or argument after expanding tool details: %v", tt.Texts())
	}
	a.setToolsEnabled(false)
	a.draft = "Follow-up without tools"
	a.send()
	pump(t, tt, queue, func() bool { return !a.busy() })
	if len(a.toolActivities[id][responseID]) != 2 {
		t.Fatal("The next reply removed the earlier response's tool calls")
	}
}

func TestToolDetailsOmitURLCredentialsAndPayloads(t *testing.T) {
	page := displayToolActivity(provider.ToolActivity{
		Name: "read_web_page", Arguments: json.RawMessage(`{"url":"https://user:secret@example.com/path?token=secret#fragment"}`),
	})
	if page.target != "https://example.com/path" || len(page.args) != 1 || page.args[0].Value != page.target {
		t.Fatalf("Unexpected visible URL details: %+v", page)
	}
	file := displayToolActivity(provider.ToolActivity{
		Name: "write_file", Arguments: json.RawMessage(`{"path":"outputs/file.md","content":"private body"}`),
	})
	if file.target != "outputs/file.md" || len(file.args) != 1 || file.args[0].Field != "path" {
		t.Fatalf("Unexpected visible file details: %+v", file)
	}
}

func TestChatGPTPreparationStatusInChat(t *testing.T) {
	a, tt, _ := testApp(t)
	a.preferences.Language = "ru"
	reply := conversation.NewMessage("assistant", "")
	a.ioBusy, a.live = true, &reply
	a.status = provider.PreparingArticle + " · 4096 characters"
	tt.Frame()
	if !tt.HasText("Подготовка статьи… · 4096 символов") {
		t.Fatalf("Missing localized preparation progress: %v", tt.Texts())
	}
	a.status = "Receiving response…"
	tt.Frame()
	if tt.HasText("Подготовка статьи…") {
		t.Fatal("Preparation progress remained after the status cleared")
	}
}
