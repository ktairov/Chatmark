package workspace

import (
	"bytes"
	"chatmark/internal/fileops"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"chatmark/internal/conversation"
)

const MaxMessageAttachmentBytes = 32 << 20

type Attachment struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Copied bool   `json:"copied"`
}

// PreparedAttachment holds the file contents selected for a draft message.
// The source may change or disappear before the message is sent.
type PreparedAttachment struct {
	source    string
	name      string
	data      []byte
	reference Attachment
}

func (a PreparedAttachment) Name() string {
	if a.reference.Kind != "" {
		return a.reference.Name
	}
	if a.name != "" {
		return a.name
	}
	return filepath.Base(a.source)
}

func (a PreparedAttachment) Kind() string {
	if a.reference.Kind != "" {
		return a.reference.Kind
	}
	switch http.DetectContentType(a.data) {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return "image"
	}
	return "file"
}

func (a PreparedAttachment) Size() int { return len(a.data) }

func PrepareReference(chatID, messageID, name string) PreparedAttachment {
	return PreparedAttachment{reference: NewReference(chatID, messageID, name)}
}

func NewReference(chatID, messageID, name string) Attachment {
	ref := Attachment{ID: conversation.ID(), Name: name, Kind: "conversation", Path: chatID}
	if messageID != "" {
		ref.Kind, ref.Path = "message", chatID+"/"+messageID
	}
	return ref
}

func (a Attachment) ReferenceTarget() (chatID, messageID string, err error) {
	switch a.Kind {
	case "conversation":
		if safeID(a.Path) {
			return a.Path, "", nil
		}
	case "message":
		chatID, messageID, found := strings.Cut(a.Path, "/")
		if found && safeID(chatID) && safeID(messageID) {
			return chatID, messageID, nil
		}
	}
	return "", "", errors.New("Invalid conversation reference")
}

func PrepareAttachment(source string) (PreparedAttachment, error) {
	data, err := readAsset(source)
	if err != nil {
		return PreparedAttachment{}, err
	}
	if len(data) > MaxMessageAttachmentBytes {
		return PreparedAttachment{}, errors.New("Attachment exceeds 32 MiB")
	}
	return PreparedAttachment{source: source, data: data}, nil
}

func PrepareClipboardImage(name string, data []byte) (PreparedAttachment, error) {
	if len(data) > MaxMessageAttachmentBytes {
		return PreparedAttachment{}, errors.New("Attachment exceeds 32 MiB")
	}
	info, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || info.Width <= 0 || info.Height <= 0 || int64(info.Width)*int64(info.Height) > 24_000_000 {
		return PreparedAttachment{}, errors.New("Unsupported image or image is too large")
	}
	return PreparedAttachment{name: name, data: bytes.Clone(data)}, nil
}

type assetFile struct {
	name string
	read func() ([]byte, error)
}

func (s *Store) assetDir(id string) (string, error) {
	if !safeID(id) || !filepath.IsLocal(id) || strings.Contains(id, ":") {
		return "", errors.New("Invalid conversation asset ID")
	}
	return s.safe(filepath.Join(".chatmark", "assets", id))
}

func readAsset(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("Attachment must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxMessageAttachmentBytes+128))
	if len(data) >= MaxMessageAttachmentBytes+128 {
		return nil, errors.New("Attachment exceeds 32 MiB")
	}
	return data, err
}

func assetFiles(directory string) ([]assetFile, error) {
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var assets []assetFile
	total := 0
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".chatmark-asset-") {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("Attachment must be a regular file")
		}
		if info.Size() >= MaxMessageAttachmentBytes+128 {
			return nil, errors.New("Attachment exceeds 32 MiB")
		}
		total += int(info.Size())
		if total > 128<<20 {
			return nil, errors.New("Copied attachments exceed 128 MiB")
		}
		assets = append(assets, assetFile{name: entry.Name(), read: func() ([]byte, error) { return readAsset(path) }})
	}
	return assets, nil
}

func (s *Store) assets(id string) ([]assetFile, error) {
	dir, err := s.assetDir(id)
	if err != nil {
		return nil, err
	}
	return assetFiles(dir)
}

func openExistingAsset(id string, key, data []byte) ([]byte, error) {
	if !encryptedAsset(data) {
		return bytes.Clone(data), nil
	}
	return conversation.OpenAsset(id, key, data)
}

func (s *Store) ReadAttachment(file File, a Attachment) ([]byte, error) {
	if file.IsProtected() && !file.IsUnlocked() {
		return nil, errors.New("Unlock this conversation first")
	}
	if !a.Copied {
		if !filepath.IsAbs(a.Path) {
			return nil, errors.New("Linked attachment must have an absolute path")
		}
		return readAsset(a.Path)
	}
	dir, err := s.assetDir(file.Document.Meta.ID)
	if err != nil {
		return nil, err
	}
	prefix := filepath.ToSlash(filepath.Join(".chatmark", "assets", file.Document.Meta.ID)) + "/"
	name, ok := strings.CutPrefix(a.Path, prefix)
	if !ok || name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return nil, errors.New("Invalid copied attachment path")
	}
	data, err := readAsset(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	if file.IsUnlocked() {
		return openExistingAsset(file.Document.Meta.ID, file.key, data)
	}
	return data, nil
}

// AppendWithAttachments commits the message only after its owned files exist.
func (s *Store) AppendWithAttachments(file File, m conversation.Message, paths []string, copyFiles bool, provider, model string) (File, error) {
	attachments := make([]PreparedAttachment, 0, len(paths))
	total := 0
	for _, source := range paths {
		attachment, err := PrepareAttachment(source)
		if err != nil {
			return file, err
		}
		total += attachment.Size()
		if total > MaxMessageAttachmentBytes {
			return file, errors.New("Attachments exceed 32 MiB per message")
		}
		attachments = append(attachments, attachment)
	}
	return s.appendAttachments(file, m, attachments, copyFiles, provider, model)
}

// AppendPreparedAttachments saves the selected copies together with the message.
func (s *Store) AppendPreparedAttachments(file File, m conversation.Message, attachments []PreparedAttachment, provider, model string) (File, error) {
	return s.appendAttachments(file, m, attachments, true, provider, model)
}

func (s *Store) appendAttachments(file File, m conversation.Message, attachments []PreparedAttachment, copyFiles bool, provider, model string) (File, error) {
	unlock, err := s.lockIfScheduled(file)
	if err != nil {
		return file, err
	}
	defer unlock()
	return s.appendAttachmentsLocked(file, m, attachments, copyFiles, provider, model)
}

func (l *TaskConversation) AppendPreparedAttachments(file File, m conversation.Message, attachments []PreparedAttachment, provider, model string) (File, error) {
	if file.Document.Meta.ID != l.id {
		return file, errors.New("Task lock belongs to a different conversation")
	}
	return l.store.appendAttachmentsLocked(file, m, attachments, true, provider, model)
}

func (s *Store) appendAttachmentsLocked(file File, m conversation.Message, attachments []PreparedAttachment, copyFiles bool, provider, model string) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	disk, err := s.check(file)
	if err != nil {
		return file, err
	}
	view := disk
	if file.IsUnlocked() {
		view, err = unlockWith(disk, file.key)
		if err != nil {
			return file, err
		}
	}
	if view.Document.ReadOnly {
		return file, view.Document.WriteError()
	}
	dir, err := s.assetDir(view.Document.Meta.ID)
	if err != nil {
		return file, err
	}
	root, err := s.openRoot()
	if err != nil {
		return file, err
	}
	defer root.Close()
	relativeDir, err := filepath.Rel(s.Root, dir)
	if err != nil {
		return file, err
	}
	var created []string
	committed := false
	defer func() {
		if !committed {
			for _, path := range created {
				_ = root.Remove(path)
				_ = fileops.SyncRootParent(root, path)
			}
		}
	}()
	total := 0
	for _, attachment := range attachments {
		if attachment.reference.Kind != "" {
			value, err := json.Marshal(attachment.reference)
			if err != nil {
				return file, err
			}
			m.Attachments = append(m.Attachments, value)
			continue
		}
		data := attachment.data
		total += attachment.Size()
		if total > MaxMessageAttachmentBytes {
			return file, errors.New("Attachments exceed 32 MiB per message")
		}
		name := attachment.Name()
		a := Attachment{ID: conversation.ID(), Name: name, Kind: attachment.Kind(), Path: attachment.source, Copied: copyFiles}
		if copyFiles {
			if err := fileops.MkdirAllRoot(root, relativeDir, 0700); err != nil {
				return file, err
			}
			if view.IsUnlocked() {
				data, err = conversation.SealAsset(view.Document.Meta.ID, view.key, data)
				if err != nil {
					return file, err
				}
			}
			filename := a.ID + filepath.Ext(name)
			target := filepath.Join(relativeDir, filename)
			if err = fileops.Write(root, target, data, 0600, true); err != nil {
				return file, err
			}
			created = append(created, target)
			a.Path = filepath.ToSlash(filepath.Join(".chatmark", "assets", view.Document.Meta.ID, filename))
		} else if !filepath.IsAbs(attachment.source) {
			return file, fmt.Errorf("Attachment requires an absolute path: %s", name)
		}
		value, err := json.Marshal(a)
		if err != nil {
			return file, err
		}
		m.Attachments = append(m.Attachments, value)
	}
	next, err := view.Document.Append(m)
	if err != nil {
		return file, err
	}
	next, err = next.WithAttachmentCount()
	if err != nil {
		return file, err
	}
	if provider != "" {
		next, err = next.WithModel(provider, model)
		if err != nil {
			return file, err
		}
	}
	saved, err := s.saveView(disk, view, next)
	committed = err == nil
	return saved, err
}

// exclusiveFile pins an external publication directory before creating a file.
func exclusiveFile(path string, data []byte) error {
	before, err := os.Lstat(filepath.Dir(path))
	if err != nil || !before.IsDir() {
		return errors.New("Expected an ordinary publication directory")
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	after, err := root.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		return errors.New("Publication directory changed on disk")
	}
	return fileops.Write(root, filepath.Base(path), data, 0600, true)
}

func encryptedAsset(data []byte) bool { return bytes.HasPrefix(data, []byte("CHATMARK-ASSET-V1\n")) }
