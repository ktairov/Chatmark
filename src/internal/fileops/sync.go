// Package fileops provides durable publication helpers for local files.
package fileops

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

func SyncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return SyncDirectory(dir)
}

func SyncParent(path string) error { return SyncDir(filepath.Dir(path)) }

func SyncRootParent(root *os.Root, path string) error {
	dir, err := root.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return SyncDirectory(dir)
}

// MkdirAll persists newly created directory entries before files use them.
func MkdirAll(path string, mode fs.FileMode) error {
	var parents []string
	for next := filepath.Clean(path); ; next = filepath.Dir(next) {
		_, err := os.Lstat(next)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		parent := filepath.Dir(next)
		if parent == next {
			break
		}
		parents = append(parents, parent)
	}
	if err := os.MkdirAll(path, mode); err != nil {
		return err
	}
	for _, parent := range parents {
		if err := SyncDir(parent); err != nil {
			return err
		}
	}
	return nil
}
