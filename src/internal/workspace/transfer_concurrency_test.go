package workspace

import (
	"chatmark/internal/conversation"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTransfersDoNotHoldStoreMutexDuringPreparation(t *testing.T) {
	for _, operation := range []string{"import", "export"} {
		t.Run(operation, func(t *testing.T) {
			source, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			file, err := source.Create("Transfer fixture")
			if err != nil {
				t.Fatal(err)
			}
			asset := filepath.Join(t.TempDir(), "asset.txt")
			if err := os.WriteFile(asset, []byte("snapshot data"), 0600); err != nil {
				t.Fatal(err)
			}
			file, err = source.AppendWithAttachments(file, conversation.NewMessage("user", "body"), []string{asset}, true, "", "")
			if err != nil {
				t.Fatal(err)
			}
			bundle, err := source.Export(file, t.TempDir(), false)
			if err != nil {
				t.Fatal(err)
			}
			store := source
			if operation == "import" {
				store, err = Open(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
			}
			entered, release := make(chan struct{}), make(chan struct{})
			store.transferReady = func() { close(entered); <-release }
			done := make(chan error, 1)
			output := t.TempDir()
			go func() {
				if operation == "import" {
					_, err := store.Import(bundle)
					done <- err
				} else {
					_, err := store.Export(file, output, false)
					done <- err
				}
			}()
			<-entered
			write := make(chan error, 1)
			go func() { _, err := store.Create("Unrelated chat"); write <- err }()
			select {
			case err := <-write:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				close(release)
				t.Fatal("Transfer held the global store mutex")
			}
			close(release)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestExportSnapshotPinsAssetsAcrossProtectionChanges(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.Create("Snapshot")
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "asset.txt")
	if err := os.WriteFile(source, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err = s.AppendWithAttachments(f, conversation.NewMessage("user", "body"), []string{source}, true, "", "")
	if err != nil {
		t.Fatal(err)
	}
	doc, assets, closeAssets, err := s.exportSnapshot(f, false)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAssets()
	if _, err := s.Protect(f, "password"); err != nil {
		t.Fatal(err)
	}
	data, err := assets[0].read()
	if err != nil || string(data) != "original" || doc.Meta.Encrypted {
		t.Fatalf("Snapshot mixed protection versions: %q, %v", data, err)
	}
}

func TestEncryptedImportValidatesTheBytesActuallyStaged(t *testing.T) {
	source, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f, err := source.Create("Protected import")
	if err != nil {
		t.Fatal(err)
	}
	attachment := filepath.Join(t.TempDir(), "asset.txt")
	if err := os.WriteFile(attachment, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err = source.AppendWithAttachments(f, conversation.NewMessage("user", "body"), []string{attachment}, true, "", "")
	if err != nil {
		t.Fatal(err)
	}
	f, err = source.Protect(f, "password")
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := source.Export(f, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(bundle), "assets", f.Document.Meta.ID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	destination, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	destination.transferReady = func() {
		if err := os.WriteFile(filepath.Join(dir, entries[0].Name()), []byte("changed to plaintext"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := destination.Import(bundle); err == nil {
		t.Fatal("Protected import accepted plaintext changed after metadata preparation")
	}
	listed, err := destination.ListAll()
	if err != nil || len(listed) != 0 {
		t.Fatal("Failed import published a document")
	}
}
