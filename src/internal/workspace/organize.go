package workspace

import (
	"chatmark/internal/fileops"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"chatmark/internal/conversation"
)

func ValidateFolder(path string) error {
	if path == "" {
		return nil
	}
	if filepath.IsAbs(path) || !filepath.IsLocal(path) || strings.ContainsAny(path, `\:<>"|?*`) {
		return errors.New("Invalid workspace folder path")
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.TrimSpace(part) != part {
			return errors.New("Invalid workspace folder path")
		}
		for _, r := range part {
			if r < 32 || r == 127 {
				return errors.New("Invalid workspace folder path")
			}
		}
	}
	return nil
}

func (s *Store) Folders() ([]string, error) {
	var folders []string
	err := filepath.WalkDir(s.Root, func(path string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == s.Root || !item.IsDir() {
			return nil
		}
		if strings.HasPrefix(item.Name(), ".") {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(s.Root, path)
		if err != nil {
			return err
		}
		folders = append(folders, filepath.ToSlash(rel))
		return nil
	})
	slices.Sort(folders)
	return folders, err
}

func (s *Store) CreateFolder(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if path == "" {
		return errors.New("The workspace root already exists")
	}
	if err := ValidateFolder(path); err != nil {
		return err
	}
	_, err := s.safe(filepath.FromSlash(path))
	if err != nil {
		return err
	}
	root, err := s.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Mkdir(filepath.FromSlash(path), 0700); err != nil {
		return err
	}
	return fileops.SyncRootParent(root, filepath.FromSlash(path))
}

func (s *Store) Organize(file File, p conversation.MetadataPatch) (File, error) {
	if p.Archived != nil {
		return s.SetArchived(file, *p.Archived)
	}
	if p.Folder != nil {
		return s.Move(file, *p.Folder)
	}
	unlock, err := s.lockIfScheduled(file)
	if err != nil {
		return file, err
	}
	defer unlock()
	return s.mutate(file, true, func(d conversation.Document) (conversation.Document, error) { return d.Metadata(p) })
}

func (s *Store) saveDocument(file File, d conversation.Document) (File, error) {
	if file.IsDraft() || file.Document.Meta.Title == d.Meta.Title || d.Meta.Archived {
		return s.replace(file, d)
	}
	destination, err := s.conversationPath(filepath.Dir(file.Path), d.Meta, file.Path)
	if err != nil {
		return file, err
	}
	return s.relocate(file, d, destination)
}

func (s *Store) Move(file File, folder string) (File, error) {
	unlock, err := s.lockIfScheduled(file)
	if err != nil {
		return file, err
	}
	defer unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ValidateFolder(folder); err != nil {
		return file, err
	}
	current, err := s.check(file)
	if err != nil {
		return file, err
	}
	if current.Document.Meta.Archived {
		return file, errors.New("Restore the conversation before moving it")
	}
	d, err := current.Document.Metadata(conversation.MetadataPatch{Folder: &folder})
	if err != nil {
		return file, err
	}
	if current.IsDraft() {
		if filepath.Dir(current.Path) == filepath.Clean(filepath.FromSlash(folder)) {
			return current, nil
		}
		current.Path = filepath.Join(filepath.FromSlash(folder), filepath.Base(current.Path))
		saved, err := s.publishDraft(current, d)
		if err != nil {
			return file, err
		}
		return saved, nil
	}
	destination, err := s.conversationPath(filepath.FromSlash(folder), d.Meta, current.Path)
	if err != nil {
		return file, err
	}
	return s.relocate(current, d, destination)
}

func (s *Store) SetArchived(file File, archived bool) (File, error) {
	unlock, err := s.lockIfScheduled(file)
	if err != nil {
		return file, err
	}
	defer unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.check(file)
	if err != nil {
		return file, err
	}
	if current.Document.Meta.Archived == archived {
		return current, nil
	}
	if current.IsDraft() {
		return current, errors.New("Send a message before archiving this conversation.")
	}
	folder := current.Document.Meta.Folder
	if !current.Document.Meta.Archived {
		folder = filepath.ToSlash(filepath.Dir(file.Path))
		if folder == "." {
			folder = ""
		}
	}
	if err := ValidateFolder(folder); err != nil {
		return file, err
	}
	d, err := current.Document.Metadata(conversation.MetadataPatch{Archived: &archived, Folder: &folder})
	if err != nil {
		return file, err
	}
	parent := filepath.FromSlash(folder)
	if archived {
		parent = filepath.FromSlash(".chatmark/archive")
	}
	destination, err := s.conversationPath(parent, d.Meta, current.Path)
	if err != nil {
		return file, err
	}
	return s.relocate(current, d, destination)
}

// relocate preserves the source on failed writes. Like the original storage
// layer, it assumes a single external writer during a checked filesystem move.
func (s *Store) relocate(file File, d conversation.Document, destination string) (File, error) {
	_, err := s.safe(file.Path)
	if err != nil {
		return file, err
	}
	_, err = s.safe(destination)
	if err != nil {
		return file, err
	}
	if file.Path == destination {
		return s.replace(file, d)
	}
	lease, err := s.taskLock(".moves.lock", false)
	if err != nil {
		return file, err
	}
	defer lease.Close()
	root, err := s.openRoot()
	if err != nil {
		return file, err
	}
	defer root.Close()
	if err := s.recoverMovesLocked(root); err != nil {
		return file, err
	}
	source, target := file.Path, destination
	info, err := root.Stat(source)
	if err != nil {
		return file, err
	}
	if err := fileops.MkdirAllRoot(root, filepath.Dir(target), 0700); err != nil {
		return file, err
	}
	tmp, err := fileops.Stage(root, target, []byte(d.Raw), info.Mode().Perm())
	if err != nil {
		return file, err
	}
	journaled := false
	defer func() {
		if !journaled {
			root.Remove(tmp)
		}
	}()
	if _, err := s.check(file); err != nil {
		return file, err
	}
	if _, err := s.safe(destination); err != nil {
		return file, err
	}
	intent, journal, err := s.prepareMove(root, file, target, tmp, d.Raw)
	if err != nil {
		return file, err
	}
	journaled = true
	if err := finishMove(root, intent, journal); err != nil {
		return file, err
	}
	if exists, err := moveFile(root, target, intent.ID, intent.TargetHash); err != nil {
		return file, err
	} else if !exists {
		return file, errors.New("Move publication was interrupted; the source was preserved")
	}
	return File{Path: destination, Document: d, diskRaw: d.Raw, revision: sha256.Sum256([]byte(d.Raw))}, nil
}

func remap(folder, from, to string) (string, bool) {
	if folder == from {
		return to, true
	}
	if strings.HasPrefix(folder, from+"/") {
		return strings.TrimPrefix(to+"/"+strings.TrimPrefix(folder, from+"/"), "/"), true
	}
	return folder, false
}

func (s *Store) MoveFolder(from, to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if from == "" || to == "" {
		return errors.New("The workspace root cannot be moved")
	}
	if err := ValidateFolder(from); err != nil {
		return err
	}
	if err := ValidateFolder(to); err != nil {
		return err
	}
	if from == to {
		return nil
	}
	if strings.HasPrefix(to, from+"/") {
		return errors.New("A folder cannot be moved into itself or its child")
	}
	_, err := s.safe(filepath.FromSlash(from))
	if err != nil {
		return err
	}
	_, err = s.safe(filepath.FromSlash(to))
	if err != nil {
		return err
	}
	root, err := s.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	source, target := filepath.FromSlash(from), filepath.FromSlash(to)
	info, err := root.Stat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("Folder not found")
	}
	if _, err := root.Lstat(target); err == nil {
		return errors.New("A folder with this name already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	info, err = root.Stat(filepath.Dir(target))
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("Destination folder does not exist")
	}
	entries, unlock, err := s.listAndLockWorkspace()
	if err != nil {
		return err
	}
	defer unlock()
	type update struct {
		before File
		next   conversation.Document
		path   string
	}
	var updates []update
	for _, entry := range entries {
		folder, affected := remap(entry.Folder, from, to)
		if !affected {
			continue
		}
		file, err := s.Read(entry.Path)
		if err != nil {
			return err
		}
		next, err := file.Document.Metadata(conversation.MetadataPatch{Folder: &folder})
		if err != nil {
			return err
		}
		path := entry.Path
		if !entry.Archived {
			path = filepath.Join(filepath.FromSlash(folder), filepath.Base(path))
		}
		updates = append(updates, update{file, next, path})
	}
	if err := root.Rename(source, target); err != nil {
		return err
	}
	if err := errors.Join(fileops.SyncRootParent(root, target), fileops.SyncRootParent(root, source)); err != nil {
		return err
	}
	var saved []fileRestore
	for _, u := range updates {
		moved := u.before
		moved.Path = u.path
		next, err := s.replace(moved, u.next)
		if err != nil {
			restoreErr := s.restoreFiles(saved)
			return errors.Join(err, restoreErr, root.Rename(target, source))
		}
		saved = append(saved, fileRestore{u.before, next})
	}
	return nil
}

func safeID(id string) bool {
	return id != "" && !strings.HasPrefix(id, ".") && !strings.ContainsAny(id, "/\\\x00") && id != ".."
}

// Trash uses the platform's recoverable trash service, injected for tests.
// Linked assets are never touched; only .chatmark/assets/<conversation-id> moves.
func (s *Store) Trash(file File, trash func(string) error) error {
	unlock, err := s.lockIfScheduled(file)
	if err != nil {
		return err
	}
	defer unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if trash == nil {
		return errors.New("System trash is unavailable")
	}
	current, err := s.check(file)
	if err != nil {
		return err
	}
	if !safeID(current.Document.Meta.ID) {
		return errors.New("Unsafe conversation asset ID")
	}
	full, err := s.safe(file.Path)
	if err != nil {
		return err
	}
	assets, err := s.safe(filepath.Join(".chatmark", "assets", current.Document.Meta.ID))
	if err != nil {
		return err
	}
	if err := trash(full); err != nil {
		return err
	}
	if _, err := os.Lstat(assets); err == nil {
		return trash(assets)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Store) TrashFolder(folder string, trash func(string) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if folder == "" {
		return errors.New("The workspace root cannot be deleted")
	}
	if trash == nil {
		return errors.New("System trash is unavailable")
	}
	if err := ValidateFolder(folder); err != nil {
		return err
	}
	full, err := s.safe(filepath.FromSlash(folder))
	if err != nil {
		return err
	}
	info, err := os.Stat(full)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("Folder not found")
	}
	entries, unlock, err := s.listAndLockWorkspace()
	if err != nil {
		return err
	}
	defer unlock()
	for _, e := range entries {
		if _, ok := remap(e.Folder, folder, ""); ok && !safeID(e.ID) {
			return errors.New("Unsafe conversation asset ID")
		}
	}
	if err := trash(full); err != nil {
		return err
	}
	var problems []error
	for _, e := range entries {
		if _, ok := remap(e.Folder, folder, ""); !ok {
			continue
		}
		if e.Archived {
			file, err := s.Read(e.Path)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			next, err := file.Document.Metadata(conversation.MetadataPatch{Folder: conversation.String("")})
			if err != nil {
				problems = append(problems, err)
				continue
			}
			_, err = s.replace(file, next)
			problems = append(problems, err)
		} else {
			assets, err := s.safe(filepath.Join(".chatmark", "assets", e.ID))
			if err != nil {
				problems = append(problems, err)
				continue
			}
			if _, err := os.Lstat(assets); err == nil {
				problems = append(problems, trash(assets))
			} else if !errors.Is(err, os.ErrNotExist) {
				problems = append(problems, err)
			}
		}
	}
	return errors.Join(problems...)
}

func (s *Store) Find(id string) (File, error) {
	entries, scanErr := s.ListAll()
	var path string
	for _, e := range entries {
		if e.ID == id {
			if path != "" {
				return File{}, fmt.Errorf("Duplicate conversation ID %s", id)
			}
			path = e.Path
		}
	}
	if path == "" {
		return File{}, errors.Join(errors.New("Conversation not found"), scanErr)
	}
	// Unrelated unreadable files must not hide a readable conversation. Bulk
	// mutations still require a complete scan to preserve task locking and metadata.
	return s.Read(path)
}

// Matches checks public sidebar metadata without reading any message bodies.
// Use Store.Match for lazy full-text search or File.Matches for a loaded file.
func Matches(e Entry, query string) bool {
	needle := strings.ToLower(strings.TrimSpace(query))
	if tag, ok := strings.CutPrefix(needle, "tag:"); ok {
		tag = strings.TrimSpace(tag)
		return tag != "" && slices.ContainsFunc(e.Tags, func(t string) bool { return strings.EqualFold(t, tag) })
	}
	if needle == "" || strings.Contains(strings.ToLower(e.Title), needle) {
		return true
	}
	if e.Encrypted {
		return false
	}
	return slices.ContainsFunc(e.Tags, func(tag string) bool { return strings.Contains(strings.ToLower(tag), needle) })
}

func (s *Store) RemoveTag(tag string) error {
	key := strings.TrimSpace(tag)
	matches := func(value string) bool { return strings.EqualFold(strings.TrimSpace(value), key) }
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, unlock, err := s.listAndLockWorkspace()
	if err != nil {
		return err
	}
	defer unlock()
	var saved []fileRestore
	for _, e := range entries {
		if !slices.ContainsFunc(e.Tags, matches) {
			continue
		}
		file, err := s.Read(e.Path)
		if err != nil {
			return err
		}
		tags := slices.DeleteFunc(slices.Clone(file.Document.Meta.Tags), matches)
		d, err := file.Document.Metadata(conversation.MetadataPatch{Tags: &tags})
		if err != nil {
			return err
		}
		next, err := s.replace(file, d)
		if err != nil {
			return errors.Join(err, s.restoreFiles(saved))
		}
		saved = append(saved, fileRestore{file, next})
	}
	return nil
}

// listAndLockWorkspace must be called with s.mu held. The second scan is
// intentional: a scheduler may have changed documents before lock acquisition.
func (s *Store) listAndLockWorkspace() ([]Entry, func(), error) {
	entries, err := s.ListAll()
	if err != nil {
		return nil, nil, err
	}
	lock, err := s.lockWorkspaceTasks(entries)
	if err != nil {
		return nil, nil, err
	}
	if lock == nil {
		return entries, func() {}, nil
	}
	entries, err = s.ListAll()
	if err != nil {
		return nil, nil, errors.Join(err, lock.Close())
	}
	return entries, func() { _ = lock.Close() }, nil
}

type fileRestore struct{ before, after File }

func (s *Store) restoreFiles(saved []fileRestore) error {
	var problems []error
	for i := len(saved) - 1; i >= 0; i-- {
		_, err := s.replace(saved[i].after, saved[i].before.Document)
		problems = append(problems, err)
	}
	return errors.Join(problems...)
}
