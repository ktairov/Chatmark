package conversation

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

type Crypto struct {
	KDF        string `yaml:"kdf"`
	Cipher     string `yaml:"cipher"`
	Salt       string `yaml:"salt"`
	Nonce      string `yaml:"wrap_nonce"`
	WrappedKey string `yaml:"wrapped_content_key"`
}

type sealedBody struct {
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

var encoding = base64.StdEncoding
var assetPrefix = []byte("CHATMARK-ASSET-V1\n")

func aad(kind, id string) []byte { return []byte("chatmark:" + kind + ":" + id + ":v1") }

func seal(key, data, associated []byte) ([]byte, []byte, error) {
	cipher, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, nil, err
	}
	nonce := make([]byte, cipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, err
	}
	return nonce, cipher.Seal(nil, nonce, data, associated), nil
}

func open(key, nonce, data, associated []byte) ([]byte, error) {
	cipher, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	if len(nonce) != cipher.NonceSize() {
		return nil, errors.New("Invalid encryption nonce")
	}
	plain, err := cipher.Open(nil, nonce, data, associated)
	if err != nil {
		return nil, errors.New("Incorrect password or damaged encrypted conversation")
	}
	return plain, nil
}

func WrapKey(id, password string, key []byte) (*Crypto, error) {
	if password == "" {
		return nil, errors.New("Password cannot be empty")
	}
	if len(key) != 32 {
		return nil, errors.New("Invalid content key")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	derived := argon2.IDKey([]byte(password), salt, 3, 64*1024, 4, 32)
	defer clear(derived)
	nonce, wrapped, err := seal(derived, key, aad("key", id))
	if err != nil {
		return nil, err
	}
	return &Crypto{"argon2id", "xchacha20-poly1305", encoding.EncodeToString(salt), encoding.EncodeToString(nonce), encoding.EncodeToString(wrapped)}, nil
}

func UnwrapKey(d Document, password string) ([]byte, error) {
	meta := d.Meta.Crypto
	if !d.Meta.Encrypted || meta == nil || meta.KDF != "argon2id" || meta.Cipher != "xchacha20-poly1305" {
		return nil, errors.New("Unsupported conversation encryption metadata")
	}
	salt, e1 := encoding.DecodeString(meta.Salt)
	nonce, e2 := encoding.DecodeString(meta.Nonce)
	wrapped, e3 := encoding.DecodeString(meta.WrappedKey)
	if e1 != nil || e2 != nil || e3 != nil || len(salt) != 16 || len(nonce) != 24 || len(wrapped) != 48 {
		return nil, errors.New("Invalid conversation encryption metadata")
	}
	derived := argon2.IDKey([]byte(password), salt, 3, 64*1024, 4, 32)
	defer clear(derived)
	return open(derived, nonce, wrapped, aad("key", d.Meta.ID))
}

func NewKey() ([]byte, error) {
	key := make([]byte, 32)
	_, err := rand.Read(key)
	return key, err
}

func SealDocument(d Document, key []byte, meta *Crypto) (Document, error) {
	if d.Meta.Encrypted || len(d.Meta.Tasks) > 0 {
		return d, errors.New("Remove scheduled tasks before encrypting")
	}
	_, body, err := split(d.Raw)
	if err != nil {
		return d, err
	}
	nonce, ciphertext, err := seal(key, []byte(body), aad("body", d.Meta.ID))
	if err != nil {
		return d, err
	}
	return d.rewriteEncryption(meta, "\n```chatmark-encrypted\n"+encodeBody(nonce, ciphertext)+"\n```\n")
}

func encodeBody(nonce, ciphertext []byte) string {
	data, _ := json.Marshal(sealedBody{encoding.EncodeToString(nonce), encoding.EncodeToString(ciphertext)})
	return string(data)
}

func OpenDocument(d Document, key []byte) (Document, error) {
	if !d.Meta.Encrypted {
		return d, errors.New("Conversation is not encrypted")
	}
	_, body, err := split(d.Raw)
	if err != nil {
		return d, err
	}
	body, ok := strings.CutPrefix(strings.TrimSpace(body), "```chatmark-encrypted\n")
	if !ok {
		return d, errors.New("Invalid encrypted conversation block")
	}
	body, ok = strings.CutSuffix(body, "\n```")
	if !ok {
		return d, errors.New("Invalid encrypted conversation block")
	}
	var payload sealedBody
	if err = json.Unmarshal([]byte(body), &payload); err != nil {
		return d, err
	}
	nonce, e1 := encoding.DecodeString(payload.Nonce)
	ciphertext, e2 := encoding.DecodeString(payload.Ciphertext)
	if e1 != nil || e2 != nil {
		return d, errors.New("Invalid encrypted conversation payload")
	}
	data, err := open(key, nonce, ciphertext, aad("body", d.Meta.ID))
	if err != nil {
		return d, err
	}
	defer clear(data)
	return d.rewriteEncryption(nil, string(data))
}

func (d Document) Rewrap(meta *Crypto) (Document, error) {
	_, body, err := split(d.Raw)
	if err != nil {
		return d, err
	}
	return d.rewriteEncryption(meta, body)
}

func (d Document) rewriteEncryption(meta *Crypto, body string) (Document, error) {
	// Keep the encrypted header marked as such until the new body is installed.
	header, _, err := split(d.Raw)
	if err != nil {
		return d, err
	}
	d.Raw = "---\n" + header + "\n---\n" + body
	if meta == nil {
		return d.withHeader(map[string]any{"encrypted": false, "updated_at": d.Meta.UpdatedAt}, "crypto")
	}
	return d.withHeader(map[string]any{"encrypted": true, "crypto": meta, "updated_at": d.Meta.UpdatedAt})
}

func SealAsset(id string, key, data []byte) ([]byte, error) {
	nonce, ciphertext, err := seal(key, data, aad("asset", id))
	if err != nil {
		return nil, err
	}
	result := append(bytes.Clone(assetPrefix), nonce...)
	return append(result, ciphertext...), nil
}

func OpenAsset(id string, key, data []byte) ([]byte, error) {
	payload, ok := bytes.CutPrefix(data, assetPrefix)
	if !ok {
		return nil, errors.New("Expected an encrypted copied attachment")
	}
	if len(payload) < 24 {
		return nil, errors.New("Invalid encrypted attachment")
	}
	return open(key, payload[:24], payload[24:], aad("asset", id))
}

// ProtectionTransition marks an interrupted multi-file conversion. The wrapped
// key remains on disk so opening the chat can finish protecting its assets.
func (d Document) ProtectionTransition(pending bool) (Document, error) {
	fields := map[string]any{"updated_at": d.Meta.UpdatedAt}
	if pending {
		fields["native_protection_pending"] = true
		return d.withHeader(fields)
	}
	return d.withHeader(fields, "native_protection_pending")
}
