package workspace

import (
	"errors"
	"os"
	"path/filepath"

	"chatmark/internal/fileops"
)

// openRoot pins the checked workspace identity. Subsequent operations stay
// confined even if another process replaces an ancestor with a symbolic link.
func (s *Store) openRoot() (*os.Root, error) {
	root, err := os.OpenRoot(s.Root)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil || !os.SameFile(s.identity, info) {
		root.Close()
		return nil, errors.New("Workspace folder changed on disk")
	}
	return root, nil
}

func (s *Store) writePath(path string, data []byte, mode os.FileMode, exclusive bool) error {
	if _, err := s.safe(path); err != nil {
		return err
	}
	root, err := s.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	return s.publish(root, path, data, mode, exclusive)
}

func (s *Store) publish(root *os.Root, path string, data []byte, mode os.FileMode, exclusive bool) error {
	if s.publishFile != nil {
		return s.publishFile(root, path, data, mode, exclusive)
	}
	return fileops.Write(root, path, data, mode, exclusive)
}

func (s *Store) writeAbsolute(path string, data []byte, exclusive bool) error {
	relative, err := filepath.Rel(s.Root, path)
	if err != nil {
		return err
	}
	return s.writePath(relative, data, 0600, exclusive)
}
