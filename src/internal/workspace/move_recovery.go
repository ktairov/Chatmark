package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/fileops"
)

const moveDirectory = ".chatmark/moves"

type moveIntent struct {
	Version    int    `json:"version"`
	ID         string `json:"id"`
	Source     string `json:"source"`
	Target     string `json:"target"`
	Stage      string `json:"stage"`
	SourceHash string `json:"source_hash"`
	TargetHash string `json:"target_hash"`
}

func (s *Store) prepareMove(root *os.Root, file File, target, stage, raw string) (moveIntent, string, error) {
	sum := sha256.Sum256([]byte(raw))
	intent := moveIntent{1, file.Document.Meta.ID, file.Path, target, stage, hex.EncodeToString(file.revision[:]), hex.EncodeToString(sum[:])}
	if err := intent.validate(); err != nil {
		return intent, "", err
	}
	if err := fileops.MkdirAllRoot(root, filepath.FromSlash(moveDirectory), 0700); err != nil {
		return intent, "", err
	}
	// Both the stage and its journal entry must survive before publication.
	if err := fileops.SyncRootParent(root, stage); err != nil {
		return intent, "", err
	}
	data, err := json.Marshal(intent)
	if err != nil {
		return intent, "", err
	}
	name := filepath.Join(filepath.FromSlash(moveDirectory), conversation.ID()+".json")
	if err := fileops.Write(root, name, data, 0600, true); err != nil {
		return intent, "", err
	}
	return intent, name, nil
}

func (m moveIntent) validate() error {
	validDocument := func(path string) bool {
		if !filepath.IsLocal(path) || filepath.Clean(path) != path || !strings.EqualFold(filepath.Ext(path), ".md") {
			return false
		}
		if strings.HasPrefix(filepath.ToSlash(path), ".chatmark/archive/") {
			return filepath.Dir(path) == filepath.FromSlash(".chatmark/archive")
		}
		for _, part := range strings.Split(filepath.ToSlash(path), "/") {
			if strings.HasPrefix(part, ".") {
				return false
			}
		}
		return true
	}
	if m.Version != 1 || !safeID(m.ID) || !validDocument(m.Source) || !validDocument(m.Target) || m.Source == m.Target ||
		!filepath.IsLocal(m.Stage) || filepath.Dir(m.Stage) != filepath.Dir(m.Target) || !strings.HasPrefix(filepath.Base(m.Stage), ".chatmark-save-") {
		return errors.New("Invalid workspace move journal")
	}
	for _, value := range []string{m.SourceHash, m.TargetHash} {
		if decoded, err := hex.DecodeString(value); err != nil || len(decoded) != sha256.Size {
			return errors.New("Invalid workspace move fingerprint")
		}
	}
	return nil
}

// moveFile returns whether a file exists, and refuses to act on a different
// revision or identity. Recovery never guesses which of two edited copies wins.
func moveFile(root *os.Root, path, id, expected string) (bool, error) {
	info, err := root.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return true, errors.New("Move journal references a nonregular file")
	}
	file, err := root.Open(path)
	if err != nil {
		return true, err
	}
	defer file.Close()
	meta, err := conversation.ReadMeta(file)
	if err != nil || meta.ID != id {
		return true, errors.New("Move journal conversation identity conflicts with disk")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return true, err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return true, err
	}
	if hex.EncodeToString(hash.Sum(nil)) != expected {
		return true, errors.New("Move journal revision conflicts with disk; both copies were preserved")
	}
	return true, nil
}

func finishMove(root *os.Root, intent moveIntent, journal string) error {
	if err := intent.validate(); err != nil {
		return err
	}
	source, err := moveFile(root, intent.Source, intent.ID, intent.SourceHash)
	if err != nil {
		return err
	}
	target, err := moveFile(root, intent.Target, intent.ID, intent.TargetHash)
	if err != nil {
		return err
	}
	stage, err := moveFile(root, intent.Stage, intent.ID, intent.TargetHash)
	if err != nil {
		return err
	}
	if !target && stage {
		if err := root.Link(intent.Stage, intent.Target); err != nil {
			return err
		}
		target = true
	}
	if !target && !source {
		return errors.New("Move recovery could not find either conversation copy")
	}
	if target {
		if err := fileops.SyncRootParent(root, intent.Target); err != nil {
			return err
		}
		if source {
			if err := root.Remove(intent.Source); err != nil {
				return err
			}
			if err := fileops.SyncRootParent(root, intent.Source); err != nil {
				return err
			}
		}
	}
	// No stage or target means publication never happened: keep the source.
	if stage {
		if err := root.Remove(intent.Stage); err != nil {
			return err
		}
		if err := fileops.SyncRootParent(root, intent.Stage); err != nil {
			return err
		}
	}
	if err := root.Remove(journal); err != nil {
		return err
	}
	return fileops.SyncRootParent(root, journal)
}

func (s *Store) recoverMoves() error {
	root, err := s.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	if info, err := root.Lstat(filepath.FromSlash(moveDirectory)); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	} else if !info.IsDir() {
		return errors.New("Workspace move journals require an ordinary directory")
	}
	readEntries := func() ([]os.DirEntry, error) {
		dir, err := root.Open(filepath.FromSlash(moveDirectory))
		if err != nil {
			return nil, err
		}
		defer dir.Close()
		return dir.ReadDir(-1)
	}
	entries, err := readEntries()
	if err != nil {
		return err
	}
	pending := false
	for _, entry := range entries {
		pending = pending || entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".json")
	}
	if !pending {
		return nil // Opening a healthy or read-only workspace needs no write lock.
	}
	lock, err := s.taskLock(".moves.lock", false)
	if errors.Is(err, ErrTaskBusy) {
		return nil // Another process is still performing the move.
	}
	if err != nil {
		return err
	}
	defer lock.Close()
	return s.recoverMovesLocked(root)
}

// The caller holds the move lease. Reconcile older attempts before allowing a
// retry to publish another destination for the same conversation identity.
func (s *Store) recoverMovesLocked(root *os.Root) error {
	dir, err := root.Open(filepath.FromSlash(moveDirectory))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	entries, err := dir.ReadDir(-1)
	dir.Close()
	if err != nil {
		return err
	}
	var problems []error
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		name := filepath.Join(filepath.FromSlash(moveDirectory), entry.Name())
		failure := func() error {
			file, err := root.Open(name)
			if err != nil {
				return err
			}
			var intent moveIntent
			err = json.NewDecoder(io.LimitReader(file, 64<<10)).Decode(&intent)
			file.Close()
			if err != nil {
				return err
			}
			if err := intent.validate(); err != nil {
				return err
			}
			// Respect an active scheduler's conversation lease before deleting.
			if source, err := s.Read(intent.Source); err == nil {
				unlock, err := s.lockIfScheduled(source)
				if err != nil {
					return err
				}
				defer unlock()
			}
			return finishMove(root, intent, name)
		}()
		if failure != nil {
			problems = append(problems, fmt.Errorf("Recover %s: %w", name, failure))
		}
	}
	return errors.Join(problems...)
}
