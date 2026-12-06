package chatgptauth

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCredentialLockCleansOnlyAbandonedPrivateTemps(t *testing.T) {
	root := t.TempDir()
	if err := write(root, authFile{HostID: "keep-current", Registrations: map[string]json.RawMessage{}}); err != nil {
		t.Fatal(err)
	}
	stale := ".chatgpt-auth-" + rand.Text()
	temp, err := privateFile(filepath.Join(root, stale), os.O_RDWR|os.O_CREATE|os.O_EXCL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := temp.WriteString("old plaintext token"); err != nil {
		t.Fatal(err)
	}
	temp.Close()
	unrelated := ".chatgpt-auth-user-note"
	if err := os.WriteFile(filepath.Join(root, unrelated), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	directory := ".chatgpt-auth-" + rand.Text()
	if err := os.Mkdir(filepath.Join(root, directory), 0700); err != nil {
		t.Fatal(err)
	}
	providerLock, err := lock(context.Background(), root, "12345678-1234-1234-1234-123456789abc")
	if err != nil {
		t.Fatal(err)
	}
	providerLock.Close()
	if _, err := os.Stat(filepath.Join(root, stale)); err != nil {
		t.Fatal("Provider lock removed a potentially active global writer's temp", err)
	}
	global, err := lock(context.Background(), root, "")
	if err != nil {
		t.Fatal(err)
	}
	global.Close()
	if _, err := os.Stat(filepath.Join(root, stale)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Abandoned token file survived: %v", err)
	}
	for _, name := range []string{unrelated, directory} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatal("Cleanup removed an unrelated entry", err)
		}
	}
	current, err := read(root)
	if err != nil || current.HostID != "keep-current" {
		t.Fatalf("Cleanup changed auth.json: %+v, %v", current, err)
	}
}
