package desktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
	"github.com/egoist/mygo/ui"
)

func TestRecordedConversationCostSurvivesReopen(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Completed report.\"}}]}\n\ndata: {\"usage\":{\"cost\":0.0036}}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config.Kind, a.config.BaseURL = "openrouter", server.URL
	original := conversation.NewMessage("assistant", "Previous answer")
	original.State = "compacted"
	summary := conversation.NewMessage("summary", "Previous summary")
	doc, err := a.file.Document.Append(original, summary)
	if err != nil {
		t.Fatal(err)
	}
	// Use the cost values that Tauri writes in each Markdown message frame.
	raw := strings.Replace(doc.Raw, `"state":"compacted"`, `"state":"compacted","cost":0.0012`, 1)
	raw = strings.Replace(raw, `"state":"active"`, `"state":"active","cost":0.0024`, 1)
	if err := os.WriteFile(filepath.Join(a.store.Root, a.file.Path), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := a.store.Read(a.file.Path)
	if err != nil {
		t.Fatal(err)
	}
	a.file = &reopened
	tt.Frame()
	if !tt.HasText("$0.004") {
		t.Fatal("Tauri charges, including a compacted answer, are missing")
	}
	a.draft = "Finish the report"
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy })
	reopened, err = a.store.Read(a.file.Path)
	if err != nil {
		t.Fatal(err)
	}
	reply := reopened.Document.Messages[len(reopened.Document.Messages)-1]
	if reply.Cost == nil || *reply.Cost != 0.0036 {
		t.Fatalf("Lost the exact saved charge: %+v", reply)
	}
	restarted := &app{store: a.store, file: &reopened}
	view := ui.NewTester(restarted.view, 1120, 800)
	view.Frame()
	if !view.HasText("$0.007") {
		t.Fatal("The conversation subtotal is missing after reopening")
	}
}

func TestFormatCostMatchesTauriRoundingAndLocale(t *testing.T) {
	if got := formatCost(0.0005, false); got != "$0.001" {
		t.Fatalf("Half-up rounding: %q", got)
	}
	if got := formatCost(1234.5675, true); got != "1\u00a0234,568\u00a0$" {
		t.Fatalf("Russian price format: %q", got)
	}
}
