package workspace

import (
	"chatmark/internal/fileops"
	"crypto/sha256"
	"os"
	"path/filepath"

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
	path, err := s.conversationPath(filepath.FromSlash(folder), doc.Meta, "")
	if err != nil {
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
		if err := fileops.MkdirAll(full, 0700); err != nil {
			return file, err
		}
	}
	path, err := s.conversationPath(filepath.Dir(file.Path), doc.Meta, "")
	if err != nil {
		return file, err
	}
	full, err := s.safe(path)
	if err != nil {
		return file, err
	}
	tmp, err := stageDocument(full, doc.Raw, 0600)
	if err != nil {
		return file, err
	}
	defer os.Remove(tmp)
	if _, err := s.safe(path); err != nil {
		return file, err
	}
	// Publishing with a hard link is atomic and fails if the reserved name exists.
	if err := os.Link(tmp, full); err != nil {
		return file, err
	}
	if err := fileops.SyncParent(full); err != nil {
		return file, err
	}
	return File{Path: path, Document: doc, diskRaw: doc.Raw, revision: sha256.Sum256([]byte(doc.Raw))}, nil
}
