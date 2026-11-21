package workspace

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"chatmark/internal/conversation"
)

type Store struct {
	Root string
	mu   sync.Mutex
}
type Entry struct {
	Path, Title, ID, Updated, Created string
	ParentID                          *string
	Encrypted                         bool
	HasTasks                          bool
	Archived, Pinned                  bool
	Folder                            string
	Tags                              []string
	Text                              string
	ArticleSource                     *conversation.ArticleSource
}
type File struct {
	Path     string
	Document conversation.Document
	revision [32]byte
	key      []byte
	sealed   *conversation.Crypto
}

func Open(root string) (*Store, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("Workspace must be a directory")
	}
	return &Store{Root: root}, nil
}

func (s *Store) safe(path string) (string, error) {
	if filepath.IsAbs(path) || !filepath.IsLocal(path) {
		return "", errors.New("Path escapes workspace")
	}
	full := s.Root
	for _, part := range strings.Split(filepath.Clean(path), string(filepath.Separator)) {
		full = filepath.Join(full, part)
		info, err := os.Lstat(full)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("Symlinks are not supported")
		}
	}
	return full, nil
}

// List returns active conversations; ListAll also includes the flat archive.
func (s *Store) List() ([]Entry, error)    { return s.list(false) }
func (s *Store) ListAll() ([]Entry, error) { return s.list(true) }
func (s *Store) list(archive bool) ([]Entry, error) {
	var entries []Entry
	var problems []error
	add := func(path string) {
		rel, err := filepath.Rel(s.Root, path)
		if err != nil {
			problems = append(problems, err)
			return
		}
		f, err := s.Read(rel)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", rel, err))
			return
		}
		m := f.Document.Meta
		if !archive && m.Archived {
			return
		}
		folder := m.Folder
		if !m.Archived {
			folder = filepath.ToSlash(filepath.Dir(rel))
			if folder == "." {
				folder = ""
			}
		}
		e := Entry{Path: rel, Title: m.Title, ID: m.ID, Updated: m.UpdatedAt, Created: m.CreatedAt, ParentID: m.ParentID, Encrypted: m.Encrypted, HasTasks: len(m.Tasks) > 0, Archived: m.Archived, Folder: folder, Tags: m.Tags, Pinned: m.Pinned, ArticleSource: m.ArticleSource}
		if !m.Encrypted {
			for _, message := range f.Document.Messages {
				if message.State == "" || message.State == "active" {
					e.Text += message.Content + "\n"
				}
			}
		}
		entries = append(entries, e)
	}
	err := filepath.WalkDir(s.Root, func(path string, item fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			problems = append(problems, walkErr)
			return nil
		}
		if path == s.Root {
			return nil
		}
		if item.IsDir() && strings.HasPrefix(item.Name(), ".") {
			return filepath.SkipDir
		}
		if item.Type()&os.ModeSymlink != 0 || item.IsDir() || !strings.EqualFold(filepath.Ext(path), ".md") {
			return nil
		}
		add(path)
		return nil
	})
	if err != nil {
		problems = append(problems, err)
	}
	if archive {
		dir, err := s.safe(filepath.FromSlash(".chatmark/archive"))
		if err != nil {
			problems = append(problems, err)
		} else if items, err := os.ReadDir(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
			problems = append(problems, err)
		} else {
			for _, item := range items {
				if !item.IsDir() && item.Type()&os.ModeSymlink == 0 && strings.EqualFold(filepath.Ext(item.Name()), ".md") {
					add(filepath.Join(dir, item.Name()))
				}
			}
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Pinned != entries[j].Pinned {
			return entries[i].Pinned
		}
		if entries[i].Updated == entries[j].Updated {
			return entries[i].Path < entries[j].Path
		}
		return entries[i].Updated > entries[j].Updated
	})
	return entries, errors.Join(problems...)
}

func (s *Store) Read(path string) (File, error) {
	full, err := s.safe(path)
	if err != nil {
		return File{}, err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return File{}, err
	}
	d, err := conversation.Parse(string(data))
	return File{Path: path, Document: d, revision: sha256.Sum256(data)}, err
}

func (s *Store) Create(title string) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Match the original workspace layout so newly created workspaces also open
	// in the Tauri version. Merely opening a workspace remains read-only.
	for _, path := range []string{".chatmark/archive", ".chatmark/assets"} {
		full, err := s.safe(filepath.FromSlash(path))
		if err != nil {
			return File{}, err
		}
		if err := os.MkdirAll(full, 0700); err != nil {
			return File{}, err
		}
	}
	d, err := conversation.New(title)
	if err != nil {
		return File{}, err
	}
	path := "chat-or" + strings.ReplaceAll(d.Meta.ID, "-", "") + ".md"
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

// Append checks the on-disk revision before atomically replacing a file.
// The mutex serializes this process; external edits between check and rename
// still require the same single-writer discipline as the original application.
func (s *Store) Append(file File, messages ...conversation.Message) (File, error) {
	return s.Mutate(file, func(d conversation.Document) (conversation.Document, error) { return d.Append(messages...) })
}

// Mutate performs a typed document change under the same revision guard used
// for appends. A failed mutation never touches the existing file.
func (s *Store) Mutate(file File, change func(conversation.Document) (conversation.Document, error)) (File, error) {
	unlock, err := s.lockIfScheduled(file)
	if err != nil {
		return file, err
	}
	defer unlock()
	return s.mutate(file, false, change)
}
func (s *Store) mutate(file File, metadata bool, change func(conversation.Document) (conversation.Document, error)) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.check(file)
	if err != nil {
		return file, err
	}
	disk := current
	if !metadata && file.IsUnlocked() {
		current, err = unlockWith(current, file.key)
		if err != nil {
			return file, err
		}
	}
	if !metadata && current.Document.ReadOnly != "" {
		return file, errors.New(current.Document.ReadOnly)
	}
	d, err := change(current.Document)
	if err != nil {
		return file, err
	}
	if d.Meta.ID != current.Document.Meta.ID {
		return file, errors.New("Conversation identity cannot change")
	}
	return s.saveView(disk, current, d)
}
func (s *Store) check(file File) (File, error) {
	current, err := s.Read(file.Path)
	if err != nil {
		return file, err
	}
	if current.revision != file.revision {
		return file, errors.New("Chat changed on disk. Reload before saving; the pending reply is kept in memory")
	}
	return current, nil
}
func (s *Store) replace(file File, d conversation.Document) (File, error) {
	if d.Raw == file.Document.Raw {
		return file, nil
	}
	full, err := s.safe(file.Path)
	if err != nil {
		return file, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return file, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), ".chatmark-save-*")
	if err != nil {
		return file, err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Chmod(info.Mode().Perm()); err == nil {
		_, err = tmp.WriteString(d.Raw)
	}
	if err == nil {
		err = tmp.Sync()
	}
	err = errors.Join(err, tmp.Close())
	if err != nil {
		return file, err
	}
	if _, err = s.safe(file.Path); err != nil {
		return file, err
	}
	if err = os.Rename(tmp.Name(), full); err != nil {
		return file, err
	}
	return File{Path: file.Path, Document: d, revision: sha256.Sum256([]byte(d.Raw))}, nil
}
