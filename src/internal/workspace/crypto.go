package workspace

import (
	"errors"
	"path/filepath"

	"chatmark/internal/conversation"
	"chatmark/internal/fileops"
)

func (f File) IsUnlocked() bool  { return f.sealed != nil && len(f.key) == 32 }
func (f File) IsProtected() bool { return f.Document.Meta.Encrypted || f.IsUnlocked() }

// Locked returns the sealed view without reading disk or changing a key that
// an in-flight encrypted save may still need.
func (f File) Locked() File {
	if f.IsUnlocked() {
		f.Document, f.sealed, f.key = *f.sealed, nil, nil
	}
	return f
}

func unlockWith(file File, key []byte) (File, error) {
	plain, err := conversation.OpenDocument(file.Document, key)
	if err != nil {
		return file, err
	}
	sealed := file.Document
	file.sealed, file.key, file.Document = &sealed, key, plain
	return file, nil
}

func (s *Store) Unlock(file File, password string) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	disk, err := s.check(file)
	if err != nil {
		return file, err
	}
	key, err := conversation.UnwrapKey(disk.Document, password)
	if err != nil {
		return file, err
	}
	unlocked, err := unlockWith(disk, key)
	if err == nil && disk.Document.Meta.ProtectionPending {
		disk, err = s.finishProtection(disk, key)
		if err == nil {
			unlocked, err = unlockWith(disk, key)
		}
	}
	if err != nil {
		clear(key)
	}
	return unlocked, err
}

func (s *Store) Reload(file File) (File, error) {
	disk, err := s.Read(file.Path)
	if err != nil {
		return file, err
	}
	if disk.Document.Meta.ID != file.Document.Meta.ID {
		return file, errors.New("File now belongs to a different chat")
	}
	if file.IsUnlocked() {
		if !disk.Document.Meta.Encrypted || disk.Document.Meta.Crypto == nil || *disk.Document.Meta.Crypto != *file.sealed.Meta.Crypto {
			return file, errors.New("Encryption changed on disk. Lock the conversation and unlock again")
		}
		return unlockWith(disk, file.key)
	}
	return disk, nil
}

func (s *Store) saveView(disk, view File, d conversation.Document) (File, error) {
	if !view.IsUnlocked() {
		// Titles are public metadata, so protected messages cannot supply them.
		if !view.IsProtected() {
			titled, err := titleBranchAfterAppend(view.Document, d)
			if err != nil {
				return view, err
			}
			d = titled
		}
		return s.saveDocument(disk, d)
	}
	if d.Raw == view.Document.Raw {
		return view, nil
	}
	sealed, err := conversation.SealDocument(d, view.key, view.sealed.Meta.Crypto)
	if err != nil {
		return view, err
	}
	saved, err := s.saveDocument(disk, sealed)
	if err != nil {
		return view, err
	}
	saved.Document, saved.key, saved.sealed = d, view.key, &sealed
	return saved, nil
}

func (s *Store) Protect(file File, password string) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	disk, err := s.check(file)
	if err != nil {
		return file, err
	}
	if disk.Document.Meta.Encrypted || disk.Document.Meta.Archived || len(disk.Document.Meta.Tasks) > 0 {
		return file, errors.New("Only active unencrypted chats without scheduled tasks can be encrypted")
	}
	key, err := conversation.NewKey()
	if err != nil {
		return file, err
	}
	defer clear(key)
	meta, err := conversation.WrapKey(disk.Document.Meta.ID, password, key)
	if err != nil {
		return file, err
	}
	sealed, err := conversation.SealDocument(disk.Document, key, meta)
	if err != nil {
		return file, err
	}
	return s.convertProtection(disk, sealed, key, true)
}

func (s *Store) ChangePassword(file File, currentPassword, nextPassword string) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	disk, err := s.check(file)
	if err != nil {
		return file, err
	}
	if disk.Document.Meta.Archived {
		return file, errors.New("Restore the conversation first")
	}
	key, err := conversation.UnwrapKey(disk.Document, currentPassword)
	if err != nil {
		return file, err
	}
	defer clear(key)
	if _, err = conversation.OpenDocument(disk.Document, key); err != nil {
		return file, err
	}
	meta, err := conversation.WrapKey(disk.Document.Meta.ID, nextPassword, key)
	if err != nil {
		return file, err
	}
	next, err := disk.Document.Rewrap(meta)
	if err != nil {
		return file, err
	}
	if disk.Document.Meta.ProtectionPending {
		return file, errors.New("Unlock the conversation to finish protecting its attachments")
	}
	return s.replace(disk, next)
}

func (s *Store) RemoveProtection(file File, password string) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	disk, err := s.check(file)
	if err != nil {
		return file, err
	}
	if disk.Document.Meta.Archived {
		return file, errors.New("Restore the conversation first")
	}
	key, err := conversation.UnwrapKey(disk.Document, password)
	if err != nil {
		return file, err
	}
	defer clear(key)
	plain, err := conversation.OpenDocument(disk.Document, key)
	if err != nil {
		return file, err
	}
	return s.convertProtection(disk, plain, key, false)
}

// Publish the wrapped key before converting assets, so encrypted assets remain
// recoverable if the process exits. Removal publishes plaintext only after the
// assets are ready. On ordinary failures, restore every completed write.
func (s *Store) convertProtection(disk File, next conversation.Document, key []byte, encrypt bool) (File, error) {
	assets, err := s.assets(disk.Document.Meta.ID)
	if err != nil {
		return disk, err
	}
	// Authenticate each source independently before changing any files. Keep only
	// whether rollback must restore encryption, never all attachment bytes.
	sealedBefore := make([]bool, len(assets))
	for i, asset := range assets {
		data, err := asset.read()
		if err != nil {
			return disk, err
		}
		sealedBefore[i] = encryptedAsset(data)
		if !encrypt && sealedBefore[i] {
			plain, openErr := conversation.OpenAsset(disk.Document.Meta.ID, key, data)
			clear(plain)
			clear(data)
			if openErr != nil {
				return disk, openErr
			}
		} else {
			clear(data)
		}
	}
	directory, err := s.assetDir(disk.Document.Meta.ID)
	if err != nil {
		return disk, err
	}
	if len(assets) == 0 {
		return s.replace(disk, next)
	}
	original := disk
	marked := disk.Document
	if encrypt {
		marked = next
	}
	marked, err = marked.ProtectionTransition(true)
	if err != nil {
		return disk, err
	}
	saved, err := s.replace(disk, marked)
	if err != nil {
		return disk, err
	}
	rollback := func(count int, cause error) (File, error) {
		var restore error
		for i, asset := range assets[:count] {
			path := filepath.Join(directory, asset.name)
			data, err := readAsset(path)
			if err != nil {
				restore = errors.Join(restore, err)
				continue
			}
			var original []byte
			if encrypt {
				original, err = conversation.OpenAsset(disk.Document.Meta.ID, key, data)
			} else if sealedBefore[i] {
				original, err = conversation.SealAsset(disk.Document.Meta.ID, key, data)
			} else {
				clear(data)
				continue
			}
			clear(data)
			if err == nil {
				err = s.atomicAsset(path, original)
			}
			clear(original)
			restore = errors.Join(restore, err)
		}
		if restore == nil {
			_, restore = s.replace(saved, original.Document)
		}
		return original, errors.Join(cause, restore)
	}

	for i, asset := range assets {
		data, err := asset.read()
		if err != nil {
			return rollback(i, err)
		}
		var converted []byte
		if encrypt {
			converted, err = conversation.SealAsset(disk.Document.Meta.ID, key, data)
		} else {
			converted, err = openExistingAsset(disk.Document.Meta.ID, key, data)
		}
		clear(data)
		if err == nil {
			err = s.atomicAsset(filepath.Join(directory, asset.name), converted)
		}
		clear(converted)
		if err != nil {
			completed := i
			if fileops.Published(err) {
				completed++
			}
			return rollback(completed, err)
		}
	}
	next, err = next.ProtectionTransition(false)
	if err != nil {
		return rollback(len(assets), err)
	}
	result, err := s.replace(saved, next)
	if err != nil && !fileops.Published(err) {
		return rollback(len(assets), err)
	}
	return result, err
}

// If conversion was interrupted, restore the encrypted state before making
// the conversation available. Already sealed assets are authenticated first.
func (s *Store) finishProtection(file File, key []byte) (File, error) {
	dir, err := s.assetDir(file.Document.Meta.ID)
	if err != nil {
		return file, err
	}
	assets, err := s.assets(file.Document.Meta.ID)
	if err != nil {
		return file, err
	}
	for _, asset := range assets {
		data, err := asset.read()
		if err != nil {
			return file, err
		}
		if encryptedAsset(data) {
			plain, err := conversation.OpenAsset(file.Document.Meta.ID, key, data)
			clear(plain)
			clear(data)
			if err != nil {
				return file, err
			}
			continue
		}
		sealed, err := conversation.SealAsset(file.Document.Meta.ID, key, data)
		clear(data)
		if err != nil {
			return file, err
		}
		err = s.atomicAsset(filepath.Join(dir, asset.name), sealed)
		clear(sealed)
		if err != nil {
			return file, err
		}
	}
	done, err := file.Document.ProtectionTransition(false)
	if err != nil {
		return file, err
	}
	return s.replace(file, done)
}

func (s *Store) atomicAsset(path string, data []byte) error {
	return s.writeAbsolute(path, data, false)
}

func (f File) SameRevision(other File) bool { return f.revision == other.revision }
