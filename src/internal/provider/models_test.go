package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCatalogProtocolsUseConfiguredHeaders(t *testing.T) {
	for _, kind := range []string{"ollama", "openai", "openrouter", "openai_compatible"} {
		t.Run(kind, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				want := "/v1/models"
				if kind == "ollama" {
					want = "/api/tags"
				}
				if r.URL.Path != want || r.Header.Get("X-Test") != "custom" || r.Header.Get("Authorization") != "Bearer key" {
					t.Errorf("Wrong model request: %s", r.URL.Path)
				}
				if kind == "ollama" {
					fmt.Fprint(w, `{"models":[{"name":"b"},{"name":"a"},{"name":"a"}]}`)
				} else {
					fmt.Fprint(w, `{"data":[{"id":"b"},{"id":"a","name":"Friendly"}]}`)
				}
			}))
			defer s.Close()
			models, err := Models(context.Background(), Config{Kind: kind, BaseURL: s.URL + "/v1", APIKey: "key", Headers: map[string]string{"X-Test": "custom"}})
			if err != nil || len(models) != 2 || models[0].ID != "a" {
				t.Fatalf("Catalog: %+v %v", models, err)
			}
		})
	}
}
