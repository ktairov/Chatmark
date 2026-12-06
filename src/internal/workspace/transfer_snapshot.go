package workspace

import (
	"chatmark/internal/conversation"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Pin asset inodes while the store mutex excludes protection changes. Atomic
// replacements can then proceed while the exporter reads the previous snapshot.
func (s *Store) pinAssets(id string) ([]assetFile, func(), error) {
	assets, err := s.assets(id)
	if err != nil {
		return nil, nil, err
	}
	root, err := s.openRoot()
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	var opened []*os.File
	closeAll := func() {
		for _, file := range opened {
			file.Close()
		}
	}
	for i := range assets {
		name := filepath.Join(".chatmark", "assets", id, assets[i].name)
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			closeAll()
			return nil, nil, errors.New("Attachment changed while taking a snapshot")
		}
		file, err := root.Open(name)
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		opened = append(opened, file)
		actual, err := file.Stat()
		if err != nil || !os.SameFile(info, actual) {
			closeAll()
			return nil, nil, errors.New("Attachment changed while taking a snapshot")
		}
		assets[i].read = func() ([]byte, error) {
			if _, err := file.Seek(0, io.SeekStart); err != nil {
				return nil, err
			}
			data, err := io.ReadAll(io.LimitReader(file, MaxMessageAttachmentBytes+128))
			after, statErr := file.Stat()
			if err == nil && (statErr != nil || len(data) >= MaxMessageAttachmentBytes+128 || after.Size() != actual.Size() || !after.ModTime().Equal(actual.ModTime())) {
				err = errors.New("Attachment changed during export")
			}
			if err != nil {
				clear(data)
				return nil, err
			}
			return data, nil
		}
	}
	return assets, closeAll, nil
}

func (s *Store) exportSnapshot(file File, decrypted bool) (conversation.Document, []assetFile, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	disk, err := s.check(file)
	if err != nil {
		return conversation.Document{}, nil, nil, err
	}
	doc := disk.Document
	if doc.Meta.ProtectionPending {
		return doc, nil, nil, errors.New("Unlock the conversation to finish protecting its attachments")
	}
	if decrypted && disk.IsProtected() {
		if !file.IsUnlocked() {
			return doc, nil, nil, errors.New("Unlock before exporting a decrypted copy")
		}
		view, err := unlockWith(disk, file.key)
		if err != nil {
			return doc, nil, nil, err
		}
		doc = view.Document
	}
	assets, closeAssets, err := s.pinAssets(doc.Meta.ID)
	if err != nil {
		return doc, nil, nil, err
	}
	if disk.IsProtected() {
		for i := range assets {
			read := assets[i].read
			assets[i].read = func() ([]byte, error) {
				data, err := read()
				if err != nil {
					return nil, err
				}
				if decrypted {
					defer clear(data)
					return openExistingAsset(doc.Meta.ID, file.key, data)
				}
				if !encryptedAsset(data) {
					clear(data)
					return nil, errors.New("Encrypted export would include an unencrypted copied attachment")
				}
				return data, nil
			}
		}
	}
	return doc, assets, closeAssets, nil
}
