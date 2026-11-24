package chatgptauth

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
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
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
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

func TestCredentialLockCanBeCanceledAndAcquiredAgain(t *testing.T) {
	root := t.TempDir()
	first, err := lock(t.Context(), root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	second, err := lock(ctx, root, "")
	if second != nil {
		second.Close()
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Contending on the same credential file did not wait for cancellation: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, release := context.WithTimeout(t.Context(), 2*time.Second)
	defer release()
	next, err := lock(ctx, root, "")
	if err != nil {
		t.Fatal(err)
	}
	next.Close()
}

func TestCredentialStorageRejectsHardLinkedFile(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target.json")
	if err := os.WriteFile(target, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(target, filepath.Join(root, "auth.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := read(root); err == nil {
		t.Fatal("Accepted a hard-linked credential file")
	}
}

func TestCredentialStorageRejectsLinkedLockDirectory(t *testing.T) {
	root, target := t.TempDir(), t.TempDir()
	if err := os.Symlink(target, filepath.Join(root, "chatgpt-auth")); err != nil {
		t.Skipf("Cannot create a directory symlink in the test environment: %v", err)
	}
	f, err := lock(t.Context(), root, "")
	if f != nil {
		f.Close()
	}
	if err == nil {
		t.Fatal("Accepted a linked credential lock directory")
	}
	if _, err := os.Stat(filepath.Join(target, "session.lock")); !os.IsNotExist(err) {
		t.Fatalf("Unexpected change to the target directory: %v", err)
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
