package workspace

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"chatmark/internal/conversation"
)

func (f File) IsDraft() bool { return f.draft }

// NewDraft reserves a conversation identity in memory, without writing a file.
func (s *Store) NewDraft(title, folder string) (File, error) {
	if err := ValidateFolder(folder); err != nil {
		return File{}, err
	}
	doc, err := conversation.New(title)
	if err != nil {
		return File{}, err
	}
	if folder != "" {
		doc, err = doc.Metadata(conversation.MetadataPatch{Folder: &folder})
		if err != nil {
			return File{}, err
		}
	}
	path := filepath.Join(filepath.FromSlash(folder), "chat-or"+strings.ReplaceAll(doc.Meta.ID, "-", "")+".md")
	if _, err := s.safe(path); err != nil {
		return File{}, err
	}
	return File{Path: path, Document: doc, draft: true}, nil
}

func (s *Store) publishDraft(file File, doc conversation.Document) (File, error) {
	for _, path := range []string{".chatmark/archive", ".chatmark/assets"} {
		full, err := s.safe(filepath.FromSlash(path))
		if err != nil {
			return file, err
		}
		if err := os.MkdirAll(full, 0700); err != nil {
			return file, err
		}
	}
	full, err := s.safe(file.Path)
	if err != nil {
		return file, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), ".chatmark-create-*")
	if err != nil {
		return file, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(doc.Raw)
	if err == nil {
		err = tmp.Sync()
	}
	if err := errors.Join(err, tmp.Close()); err != nil {
		return file, err
	}
	if _, err := s.safe(file.Path); err != nil {
		return file, err
	}
	// Publishing with a hard link is atomic and fails if the reserved name exists.
	if err := os.Link(tmp.Name(), full); err != nil {
		return file, err
	}
	return File{Path: file.Path, Document: doc, revision: sha256.Sum256([]byte(doc.Raw))}, nil
}
