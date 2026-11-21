package chatgptauth

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSavedSessionAndSignOut(t *testing.T) {
	root := t.TempDir()
	id := "496b705f-d3cb-4ac6-b1a1-c5641e621fa4"
	err := updateAccount(t.Context(), root, id, func(file *authFile, account registration) error {
		return file.set(id, registration{Generation: "test-generation", ClientID: "oaiapp_test", Tokens: &tokens{
			Access: "fixture-token", Refresh: "fixture-refresh", Expiry: time.Now().Add(time.Hour).Unix(), Scopes: []string{planScope},
		}})
	})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := AccessToken(t.Context(), root, id)
	if err != nil || tok != "fixture-token" {
		t.Fatal("Existing registration did not authorize inference", err)
	}
	info, err := os.Stat(filepath.Join(root, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatal("Session is not owner-only")
	}
	if err := SignOut(t.Context(), root, id); err != nil {
		t.Fatal(err)
	}
	state, err := Status(t.Context(), root, id)
	if err != nil || !state.Registered || state.SignedIn {
		t.Fatalf("Unexpected sign-out state: %+v %v", state, err)
	}
}

func TestChatGPTCallbackRejectsAmbiguity(t *testing.T) {
	if _, _, err := parseCallback(url.Values{"code": {"one", "two"}, "client_id": {"oaiapp_fixture"}}, ""); err == nil {
		t.Fatal("Duplicate code was accepted")
	}
	if _, _, err := parseCallback(url.Values{"code": {"one"}, "client_id": {"oaiapp_other"}}, "oaiapp_fixture"); err == nil {
		t.Fatal("Wrong client ID was accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := SignIn(ctx, t.TempDir(), "invalid", func(string) error {
		t.Error("Invalid provider opened the browser")
		return nil
	})
	if err == nil {
		t.Fatal("Missing provider identity was accepted")
	}
}
