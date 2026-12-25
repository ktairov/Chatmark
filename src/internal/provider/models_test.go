package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestChatGPTPlanCatalogUsesSubscriptionModelFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("Unexpected ChatGPT Plan catalog request")
		}
		if r.Header.Get("X-Test") != "" {
			t.Error("ChatGPT Plan catalog must use the OAuth connection's headers")
		}
		fmt.Fprint(w, `{"models":[
			{"slug":" z-model ","display_name":" Model Z ","visibility":"list"},
			{"slug":"hidden","display_name":"Hidden","visibility":"hide"},
			{"slug":"unknown-visibility"},
			{"slug":"a-model","display_name":"  ","visibility":"list",
			 "supported_reasoning_levels":[{"effort":"high"},{"effort":"none"},{"effort":"high"},{"effort":"persistent"},{"effort":"ultra"}]},
			{"slug":"z-model","display_name":"Duplicate","visibility":"list"},
			{"slug":" ","visibility":"list"},
			{"slug":12,"visibility":"list"},
			{"slug":"n-model","display_name":null,"visibility":"list","supported_reasoning_levels":"unexpected"}
		]}`)
	}))
	defer server.Close()
	cfg := Config{Kind: "chatgpt", APIKey: "fixture", Headers: map[string]string{"X-Test": "custom"}}
	got, err := readChatGPTCatalog(t.Context(), server.Client(), cfg, server.URL+"/v1/models")
	want := []Model{{ID: "z-model", Name: "Model Z"}, {ID: "a-model", Name: "a-model"}, {ID: "n-model", Name: "n-model"}}
	if err != nil || !slices.EqualFunc(got, want, func(a, b Model) bool { return a.ID == b.ID && a.Name == b.Name }) {
		t.Fatalf("Unexpected subscription catalog: %v, %v", got, err)
	}
	if got[0].Profile != nil || got[2].Profile != nil || got[1].Profile == nil ||
		!slices.Equal(got[1].Profile.ThinkingModes, []string{"high", "off"}) {
		t.Fatalf("Unexpected reasoning capabilities: %+v", got)
	}
}

func TestChatGPTPlanCatalogDistinguishesEmptyFromMissing(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"empty", `{"models":[]}`, true},
		{"missing", `{"data":[]}`, false},
		{"wrong type", `{"models":{}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			got, err := readChatGPTCatalog(t.Context(), server.Client(), Config{Kind: "chatgpt"}, server.URL)
			if (err == nil) != tc.valid || len(got) != 0 {
				t.Fatalf("Unexpected catalog result: %v, %v", got, err)
			}
		})
	}
}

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
