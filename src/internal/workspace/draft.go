package workspace

import (
	"chatmark/internal/fileops"
	"crypto/sha256"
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
	root, err := s.openRoot()
	if err != nil {
		return file, err
	}
	defer root.Close()
	for _, path := range []string{".chatmark/archive", ".chatmark/assets"} {
		if _, err := s.safe(filepath.FromSlash(path)); err != nil {
			return file, err
		}
		if err := fileops.MkdirAllRoot(root, filepath.FromSlash(path), 0700); err != nil {
			return file, err
		}
	}
	path, err := s.conversationPath(filepath.Dir(file.Path), doc.Meta, "")
	if err != nil {
		return file, err
	}
	if _, err := s.safe(path); err != nil {
		return file, err
	}
	if err := fileops.Write(root, path, []byte(doc.Raw), 0600, true); err != nil {
		return file, err
	}
	return File{Path: path, Document: doc, diskRaw: doc.Raw, revision: sha256.Sum256([]byte(doc.Raw))}, nil
}
