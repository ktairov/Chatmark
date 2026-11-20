package conversation

import (
	"os"
	"strings"
	"testing"
)

func TestRustProtectionFixtureUnlocksInGo(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	d, err := Parse(string(read("rust-protected.md")))
	if err != nil {
		t.Fatal(err)
	}
	key, err := UnwrapKey(d, "fixture λ")
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	plain, err := OpenDocument(d, key)
	if err != nil || len(plain.Messages) != 1 || plain.Messages[0].Content != "Rust body λ" {
		t.Fatalf("Rust body failed authentication: %v", err)
	}
	blob, err := encoding.DecodeString(strings.TrimSpace(string(read("rust-asset.b64"))))
	if err != nil {
		t.Fatal(err)
	}
	asset, err := OpenAsset(d.Meta.ID, key, blob)
	if err != nil || string(asset) != "Rust asset λ" {
		t.Fatalf("Rust asset failed authentication: %v", err)
	}
	blob[len(blob)-1] ^= 1
	if _, err = OpenAsset(d.Meta.ID, key, blob); err == nil {
		t.Fatal("Accepted modified ciphertext")
	}
}
