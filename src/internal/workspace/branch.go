package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"chatmark/internal/conversation"
)

func (s *Store) Branch(file File, messageID string) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.check(file)
	if err != nil {
		return File{}, err
	}
	d, err := current.Document.Branch(messageID)
	if err != nil {
		return File{}, err
	}
	folder := filepath.ToSlash(filepath.Dir(file.Path))
	if folder == "." {
		folder = ""
	}
	d, err = d.Metadata(conversation.MetadataPatch{Folder: &folder})
	if err != nil {
		return File{}, err
	}
	path := filepath.Join(filepath.FromSlash(folder), "chat-br"+strings.ReplaceAll(d.Meta.ID, "-", "")+".md")
	full, err := s.safe(path)
	if err != nil {
		return File{}, err
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return File{}, err
	}
	_, err = f.WriteString(d.Raw)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return File{}, err
	}
	return s.Read(path)
}
