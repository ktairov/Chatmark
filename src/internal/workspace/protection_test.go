package workspace

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
)

func TestProtectionAttachmentsBranchAndTransfer(t *testing.T) {
	root := t.TempDir()
	store, _ := Open(root)
	file, err := store.Create("Protection test")
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "note.txt")
	if err = os.WriteFile(source, []byte("Attachment secret λ"), 0600); err != nil {
		t.Fatal(err)
	}
	m := conversation.NewMessage("user", "Body secret λ")
	file, err = store.AppendWithAttachments(file, m, []string{source}, true, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var attachment Attachment
	if err = json.Unmarshal(file.Document.Messages[0].Attachments[0], &attachment); err != nil {
		t.Fatal(err)
	}
	file, err = store.Protect(file, "password λ")
	if err != nil {
		t.Fatal(err)
	}
	files, _ := store.assets(file.Document.Meta.ID)
	storedAsset, err := files[0].read()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(file.Document.Raw, "Body secret") || len(files) != 1 || bytes.Contains(storedAsset, []byte("Attachment secret")) {
		t.Fatal("Stored plaintext")
	}
	if _, err = store.Unlock(file, "wrong"); err == nil {
		t.Fatal("Accepted incorrect password")
	}
	file, err = store.Unlock(file, "password λ")
	if err != nil {
		t.Fatal(err)
	}
	file, err = store.Append(file, conversation.NewMessage("assistant", "Encrypted reply"))
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := store.Read(file.Path)
	if strings.Contains(entry.Document.Raw, "Encrypted reply") || len(entry.Document.Messages) != 0 {
		t.Fatal("Append exposed protected reply")
	}
	branch, err := store.BranchProtected(file, m.ID, "branch λ")
	if err != nil {
		t.Fatal(err)
	}
	branch, err = store.Unlock(branch, "branch λ")
	if err != nil {
		t.Fatal(err)
	}
	var copied Attachment
	if err = json.Unmarshal(branch.Document.Messages[0].Attachments[0], &copied); err != nil {
		t.Fatal(err)
	}
	if attachment.Path == copied.Path {
		t.Fatal("Branch shares source attachment")
	}
	data, err := store.ReadAttachment(branch, copied)
	if err != nil || string(data) != "Attachment secret λ" {
		t.Fatalf("Branch asset: %q %v", data, err)
	}
	clone, err := store.CloneConversation(file, "Protection test (Clone)", "clone λ")
	if err != nil {
		t.Fatal(err)
	}
	if !clone.IsProtected() || strings.Contains(clone.Document.Raw, "Encrypted reply") {
		t.Fatal("Saved clone exposed protected content")
	}
	clone, err = store.Unlock(clone, "clone λ")
	if err != nil {
		t.Fatal(err)
	}
	if len(clone.Document.Messages) != 2 || clone.Document.Messages[1].Content != "Encrypted reply" {
		t.Fatal("Protected clone did not retain the complete history")
	}
	if err := json.Unmarshal(clone.Document.Messages[0].Attachments[0], &copied); err != nil {
		t.Fatal(err)
	}
	data, err = store.ReadAttachment(clone, copied)
	if err != nil || attachment.Path == copied.Path || string(data) != "Attachment secret λ" {
		t.Fatalf("Protected clone asset: %q %v", data, err)
	}
	file, err = store.ChangePassword(file, "password λ", "new password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Unlock(file, "password λ"); err == nil {
		t.Fatal("Old password still unlocks")
	}
	file, err = store.Unlock(file, "new password")
	if err != nil {
		t.Fatal(err)
	}
	for _, plain := range []bool{false, true} {
		bundle, err := store.Export(file, t.TempDir(), plain)
		if err != nil {
			t.Fatal(err)
		}
		dest, _ := Open(t.TempDir())
		imported, err := dest.Import(bundle)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = dest.Import(bundle); err == nil {
			t.Fatal("Duplicate import succeeded")
		}
		if !plain {
			imported, err = dest.Unlock(imported, "new password")
			if err != nil {
				t.Fatal(err)
			}
		}
		data, err = dest.ReadAttachment(imported, attachment)
		if err != nil || string(data) != "Attachment secret λ" || len(imported.Document.Messages) != 2 {
			t.Fatalf("Imported attachment: %q %v", data, err)
		}
	}
	file, err = store.RemoveProtection(file, "new password")
	if err != nil {
		t.Fatal(err)
	}
	data, err = store.ReadAttachment(file, attachment)
	if file.IsProtected() || err != nil || string(data) != "Attachment secret λ" {
		t.Fatal("Failed to remove protection")
	}
}

func TestInterruptedProtectionFinishesOnUnlock(t *testing.T) {
	store, _ := Open(t.TempDir())
	file, _ := store.Create("Recovery")
	id := file.Document.Meta.ID
	dir, _ := store.assetDir(id)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "asset.txt"), []byte("private asset"), 0600); err != nil {
		t.Fatal(err)
	}
	key, _ := conversation.NewKey()
	defer clear(key)
	meta, _ := conversation.WrapKey(id, "password", key)
	sealed, err := conversation.SealDocument(file.Document, key, meta)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err = sealed.ProtectionTransition(true)
	if err != nil {
		t.Fatal(err)
	}
	file, err = store.replace(file, sealed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Export(file, t.TempDir(), false); err == nil {
		t.Fatal("Exported unfinished protection transition")
	}
	view, err := store.Unlock(file, "password")
	if err != nil {
		t.Fatal(err)
	}
	disk, _ := store.Read(file.Path)
	files, _ := store.assets(id)
	recoveredAsset, err := files[0].read()
	if err != nil {
		t.Fatal(err)
	}
	if disk.Document.Meta.ProtectionPending || !view.IsUnlocked() || len(files) != 1 || !encryptedAsset(recoveredAsset) {
		t.Fatal("Unlock did not recover asset protection")
	}
}

func TestProtectionPreflightRejectsCorruptAssetWithoutWrites(t *testing.T) {
	store, _ := Open(t.TempDir())
	file, _ := store.Create("Preflight")
	source := filepath.Join(t.TempDir(), "asset.txt")
	if err := os.WriteFile(source, []byte("Private asset"), 0600); err != nil {
		t.Fatal(err)
	}
	var err error
	file, err = store.AppendWithAttachments(file, conversation.NewMessage("user", "Assets"), []string{source, source}, true, "", "")
	if err != nil {
		t.Fatal(err)
	}
	file, err = store.Protect(file, "password")
	if err != nil {
		t.Fatal(err)
	}
	assets, err := store.assets(file.Document.Meta.ID)
	if err != nil || len(assets) != 2 {
		t.Fatalf("Assets: %v %v", assets, err)
	}
	original, err := assets[0].read()
	if err != nil {
		t.Fatal(err)
	}
	damaged, err := assets[1].read()
	if err != nil {
		t.Fatal(err)
	}
	damaged[len(damaged)-1] ^= 1
	dir, _ := store.assetDir(file.Document.Meta.ID)
	if err := os.WriteFile(filepath.Join(dir, assets[1].name), damaged, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RemoveProtection(file, "password"); err == nil {
		t.Fatal("Accepted corrupt asset")
	}
	unchanged, err := store.Read(file.Path)
	if err != nil || unchanged.Document.Raw != file.Document.Raw {
		t.Fatal("Failed preflight modified the document")
	}
	data, err := assets[0].read()
	if err != nil || !bytes.Equal(data, original) {
		t.Fatal("Failed preflight modified an earlier asset")
	}
}
