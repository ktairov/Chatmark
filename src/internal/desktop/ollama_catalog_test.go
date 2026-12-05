package desktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"chatmark/internal/settings"
	"github.com/egoist/mygo/ui"
)

func TestOllamaCatalogRefreshesWhenOpeningModelPicker(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			t.Errorf("Unexpected catalog route: %v", r.URL.Path)
		}
		fmt.Fprintf(w, `{"models":[{"name":"discovered-%d"}]}`, requests.Add(1))
	}))
	defer server.Close()

	a, tt, queue := testApp(t)
	a.preferences = settings.Defaults()
	p := &a.preferences.Providers[0]
	p.BaseURL, p.Models = server.URL, []string{"saved-model"}
	a.selectProvider(p.ID)

	a.refreshOllamaCatalogs(tt.Now())
	pump(t, tt, queue, func() bool { return !a.ollamaDiscovery })
	if models := a.settingsProviderCatalog(*p); len(models) != 1 || models[0].ID != "discovered-1" {
		t.Fatalf("Initial catalog missing: %+v", models)
	}
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	if a.ollamaDiscovery || requests.Load() != 1 {
		t.Fatal("Opening the picker during the cooldown started another request")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(6 * time.Second)
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	if !a.ollamaDiscovery {
		t.Fatal("Reopening the picker did not refresh Ollama")
	}
	pump(t, tt, queue, func() bool { return !a.ollamaDiscovery })
	if tt.HasText("discovered-2") || !tt.HasText("saved-model") {
		t.Fatalf("Discovery changed the composer's enabled models: %v", tt.Texts())
	}
	tt.Advance(6 * time.Second)
	if requests.Load() != 2 {
		t.Fatal("An open picker refreshed again without being reopened")
	}
	tt.Key(0, ui.KeyEscape)
	a.openSettingsSection("Providers")
	pump(t, tt, queue, func() bool { return !a.busy() })
	if !tt.HasText("discovered-2") || tt.HasText("discovered-1") {
		t.Fatalf("Providers did not show the updated catalog: %v", tt.Texts())
	}
	if err := tt.Click("Refresh model catalog"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, queue, func() bool { return !a.catalogBusy })
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	a.openSettingsSection("Providers")
	pump(t, tt, queue, func() bool { return !a.busy() })
	if !tt.HasText("discovered-3") {
		t.Fatal("The manually refreshed catalog disappeared after reopening Settings")
	}
	p.BaseURL += "/different"
	if models := a.settingsProviderCatalog(*p); len(models) != 0 {
		t.Fatalf("Catalog remained visible after changing the endpoint: %+v", models)
	}
}
