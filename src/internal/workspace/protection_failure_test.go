package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chatmark/internal/conversation"
	"chatmark/internal/fileops"
)

func TestProtectionFailuresPreserveRecoverableContent(t *testing.T) {
	for _, encrypt := range []bool{false, true} {
		for _, phase := range []string{"asset-before", "asset-after", "final-before", "final-after"} {
			count := 1
			if strings.HasPrefix(phase, "asset") {
				count = 3
			}
			for failedAsset := 0; failedAsset < count; failedAsset++ {
				t.Run(fmt.Sprintf("encrypt=%v/%s/%d", encrypt, phase, failedAsset), func(t *testing.T) {
					s, err := Open(t.TempDir())
					if err != nil {
						t.Fatal(err)
					}
					f, err := s.Create("Failure fixture")
					if err != nil {
						t.Fatal(err)
					}
					source := filepath.Join(t.TempDir(), "asset.txt")
					if err := os.WriteFile(source, []byte("attachment secret"), 0600); err != nil {
						t.Fatal(err)
					}
					f, err = s.AppendWithAttachments(f, conversation.NewMessage("user", "Body"), []string{source, source, source}, true, "", "")
					if err != nil {
						t.Fatal(err)
					}
					if !encrypt {
						f, err = s.Protect(f, "password")
						if err != nil {
							t.Fatal(err)
						}
					}
					assetIndex, documents, fired := 0, 0, false
					s.publishFile = func(root *os.Root, path string, data []byte, mode os.FileMode, exclusive bool) error {
						trigger := false
						if strings.HasPrefix(filepath.ToSlash(path), ".chatmark/assets/") {
							trigger = strings.HasPrefix(phase, "asset") && assetIndex == failedAsset
							assetIndex++
						} else if path == f.Path {
							documents++
							trigger = strings.HasPrefix(phase, "final") && documents == 2
						}
						trigger = trigger && !fired
						failure := errors.New("Injected publication failure")
						if trigger {
							fired = true
							if strings.HasSuffix(phase, "before") {
								return failure
							}
						}
						if err := fileops.Write(root, path, data, mode, exclusive); err != nil {
							return err
						}
						if trigger {
							return &fileops.PublishedError{Err: failure}
						}
						return nil
					}
					if encrypt {
						_, err = s.Protect(f, "password")
					} else {
						_, err = s.RemoveProtection(f, "password")
					}
					s.publishFile = nil
					if err == nil || !fired {
						t.Fatalf("Fault was not observed: %v", err)
					}
					disk, err := s.Read(f.Path)
					if err != nil {
						t.Fatal(err)
					}
					wantProtected := !encrypt
					if phase == "final-after" {
						wantProtected = encrypt
					}
					if disk.IsProtected() != wantProtected || disk.Document.Meta.ProtectionPending {
						t.Fatalf("Unexpected document protection state: %+v", disk.Document.Meta)
					}
					var key []byte
					if wantProtected {
						key, err = conversation.UnwrapKey(disk.Document, "password")
						if err != nil {
							t.Fatal(err)
						}
						defer clear(key)
					}
					assets, err := s.assets(f.Document.Meta.ID)
					if err != nil {
						t.Fatal(err)
					}
					for _, asset := range assets {
						data, err := asset.read()
						if err != nil {
							t.Fatal(err)
						}
						if encryptedAsset(data) != wantProtected {
							t.Fatal("Document and attachment protection disagree")
						}
						if wantProtected {
							data, err = conversation.OpenAsset(f.Document.Meta.ID, key, data)
							if err != nil {
								t.Fatal("Attachment key was lost", err)
							}
						}
						if string(data) != "attachment secret" {
							t.Fatal("Attachment content changed")
						}
						clear(data)
					}
				})
			}
		}
	}
}
