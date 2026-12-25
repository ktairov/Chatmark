package desktop

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"chatmark/internal/provider"
)

func TestChatGPTPlanThinkingPickerPersistsCatalogMode(t *testing.T) {
	a, tt, queue := testApp(t)
	a.config = provider.Config{ID: "plan", Kind: "chatgpt", Model: "new-model"}
	a.modelProfiles = map[modelProfileKey]*modelProfileView{
		modelKey(a.config): {
			profile: provider.ModelProfile{ThinkingModes: []string{"low", "max"}},
			expires: time.Now().Add(time.Minute),
		},
	}
	tt.Frame()
	if err := tt.Click("Thinking mode"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Low") || !tt.HasText("Maximum") || tt.HasText("Off") || tt.HasText("Extra high") {
		t.Fatalf("Unexpected Thinking menu: %v", tt.Texts())
	}
	if err := tt.Click("Maximum"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	file, err := a.store.Read(a.file.Path)
	if err != nil || file.Document.Meta.ThinkingMode != "max" || !tt.HasText("Thinking: Maximum") {
		t.Fatalf("The selected Thinking mode did not persist: %q, %v", file.Document.Meta.ThinkingMode, err)
	}
}

func TestOpenRouterUsesDiscoveredThinkingModeInRequest(t *testing.T) {
	efforts := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/model/vendor/fixture":
			fmt.Fprint(w, `{"data":{"reasoning":{"mandatory":true,"supported_efforts":["xhigh"]}}}`)
		case "/chat/completions":
			var body struct{ Reasoning struct{ Effort string } }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			efforts <- body.Reasoning.Effort
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Response\"}}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config = provider.Config{ID: "router", Kind: "openrouter", BaseURL: server.URL, Model: "vendor/fixture"}
	tt.Frame()
	pump(t, tt, queue, func() bool {
		entry := a.modelProfiles[modelKey(a.config)]
		return entry != nil && !entry.loading
	})
	if err := tt.Click("Thinking mode"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Extra high") || tt.HasText("Off") {
		t.Fatal("Thinking did not use the model's mandatory effort settings")
	}
	if err := tt.Click("Extra high"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	a.draft = "Run with the verified mode"
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.busy() })
	select {
	case effort := <-efforts:
		if effort != "xhigh" {
			t.Fatalf("Discovered effort was not sent: %q", effort)
		}
	default:
		t.Fatal("No request was sent")
	}
}

func TestOllamaContextShowsAllocatedLimitWhenAvailable(t *testing.T) {
	var loaded atomic.Bool
	loaded.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/show":
			var request struct{ Model string }
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			if request.Model == "other" {
				fmt.Fprint(w, `{"capabilities":["completion"],"model_info":{"other.context_length":65536}}`)
				return
			}
			fmt.Fprint(w, `{"thinking":{"values":[false,true]},"model_info":{"gemma.context_length":262144}}`)
		case "/api/ps":
			if loaded.Load() {
				fmt.Fprint(w, `{"models":[{"name":"other","context_length":64},{"name":"fixture","context_length":32768}]}`)
			} else {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	a, tt, queue := testApp(t)
	a.config = provider.Config{ID: "local", Kind: "ollama", BaseURL: server.URL + "/v1", Model: "fixture"}
	a.contextOpen = true
	tt.Frame()
	wait := func() {
		pump(t, tt, queue, func() bool {
			entry := a.modelProfiles[modelKey(a.config)]
			return entry != nil && !entry.loading && !entry.checkingAllocation
		})
	}
	wait()
	if !tt.HasText("Context window: allocated by Ollama") || !tt.HasText("Model capability: up to 262,144 tokens") {
		t.Fatalf("Missing actual and model limits: %v", tt.Texts())
	}
	loaded.Store(false)
	if err := tt.Click("Refresh context"); err != nil {
		t.Fatal(err)
	}
	wait()
	if !tt.HasText("Context window: unknown") {
		t.Fatal("The limit was not marked unknown when Ollama process metadata was unavailable")
	}
	a.config.Model = "other"
	tt.Frame()
	wait()
	if !tt.HasText("Model capability: up to 65,536 tokens") || !tt.HasText("Context window: unknown") || tt.HasText("Model capability: up to 262,144 tokens") {
		t.Fatalf("Changing models did not replace the displayed limits: %v", tt.Texts())
	}
}
