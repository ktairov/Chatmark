package fileops

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// PublishedError reports a durability failure after the destination changed.
// Callers must account for the new bytes even though publication returned an error.
type PublishedError struct{ Err error }

func (e *PublishedError) Error() string { return e.Err.Error() }
func (e *PublishedError) Unwrap() error { return e.Err }

func Published(err error) bool {
	var published *PublishedError
	return errors.As(err, &published)
}

// Stage writes and syncs a unique sibling through a confined directory handle.
// The returned name is relative to root and remains owned by the caller.
func Stage(root *os.Root, path string, data []byte, mode fs.FileMode) (string, error) {
	temporary := filepath.Join(filepath.Dir(path), ".chatmark-save-"+rand.Text())
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return "", err
	}
	if err = file.Chmod(mode); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return "", errors.Join(err, root.Remove(temporary))
	}
	return temporary, nil
}

func Publish(root *os.Root, temporary, path string, exclusive bool) error {
	if exclusive {
		staged, err := root.Lstat(temporary)
		if err != nil {
			return err
		}
		rollback := func(failure error) error {
			current, err := root.Lstat(path)
			if err != nil || !os.SameFile(staged, current) {
				return errors.Join(failure, errors.New("Publication rollback refused a changed target"))
			}
			return errors.Join(failure, root.Remove(path), SyncRootParent(root, path))
		}
		if err := root.Link(temporary, path); err != nil {
			return err
		}
		if err := root.Remove(temporary); err != nil {
			return rollback(err)
		}
		if err := SyncRootParent(root, path); err != nil {
			return rollback(err)
		}
		return nil
	} else if err := root.Rename(temporary, path); err != nil {
		return err
	}
	if err := SyncRootParent(root, path); err != nil {
		return &PublishedError{Err: err}
	}
	return nil
}

func Write(root *os.Root, path string, data []byte, mode fs.FileMode, exclusive bool) error {
	temporary, err := Stage(root, path, data, mode)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	return Publish(root, temporary, path, exclusive)
}

func MkdirAllRoot(root *os.Root, path string, mode fs.FileMode) error {
	var created []string
	for next := filepath.Clean(path); ; next = filepath.Dir(next) {
		_, err := root.Lstat(next)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		created = append(created, next)
	}
	if err := root.MkdirAll(path, mode); err != nil {
		return err
	}
	for _, name := range created {
		if err := SyncRootParent(root, name); err != nil {
			return err
		}
	}
	return nil
}
