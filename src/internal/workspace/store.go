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
	"unicode"

	"chatmark/internal/conversation"
)

type Store struct {
	Root     string
	identity os.FileInfo
	mu       sync.Mutex
}
type Entry struct {
	Path, Title, ID, Updated, Created string
	ParentID                          *string
	Encrypted                         bool
	HasTasks                          bool
	Archived, Pinned                  bool
	Folder                            string
	Tags                              []string
	searchText                        string
	ArticleSource                     *conversation.ArticleSource
}
type File struct {
	Path     string
	Document conversation.Document
	revision [32]byte
	draft    bool
	key      []byte
	sealed   *conversation.Document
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
	return &Store{Root: root, identity: info}, nil
}

// CreateRoot initializes a new workspace inside an existing directory.
func CreateRoot(parent, name string) (string, error) {
	name = strings.TrimSpace(name)
	if !filepath.IsLocal(name) || name == "." || strings.ContainsAny(name, `/\`) {
		return "", errors.New("Enter a folder name without path separators.")
	}
	if strings.TrimSpace(parent) == "" {
		return "", errors.New("Choose an existing parent folder.")
	}
	location, err := Open(strings.TrimSpace(parent))
	if err != nil {
		return "", err
	}
	root := filepath.Join(location.Root, name)
	if err := os.Mkdir(root, 0755); err != nil {
		return "", err
	}
	dirs := []string{root, filepath.Join(root, ".chatmark"), filepath.Join(root, ".chatmark", "archive"), filepath.Join(root, ".chatmark", "assets")}
	for i, dir := range dirs[1:] {
		if err := os.Mkdir(dir, 0700); err != nil {
			for j := i; j >= 0; j-- {
				_ = os.Remove(dirs[j])
			}
			return "", err
		}
	}
	return root, nil
}

func (s *Store) CheckRoot() error {
	info, err := os.Lstat(s.Root)
	if err != nil {
		return err
	}
	if !info.IsDir() || !os.SameFile(s.identity, info) {
		return errors.New("Workspace folder changed on disk")
	}
	return nil
}

func (s *Store) safe(path string) (string, error) {
	if err := s.CheckRoot(); err != nil {
		return "", err
	}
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
func (s *Store) List() ([]Entry, error)    { return s.list(false, true) }
func (s *Store) ListAll() ([]Entry, error) { return s.list(true, true) }

// ListMetadata returns active conversations without loading their message bodies.
func (s *Store) ListMetadata() ([]Entry, error) { return s.list(false, false) }

func (s *Store) list(archive, includeText bool) ([]Entry, error) {
	if err := s.CheckRoot(); err != nil {
		return nil, err
	}
	var entries []Entry
	var problems []error
	add := func(path string) {
		rel, err := filepath.Rel(s.Root, path)
		if err != nil {
			problems = append(problems, err)
			return
		}
		var doc conversation.Document
		if includeText {
			var file File
			file, err = s.Read(rel)
			doc = file.Document
		} else {
			doc.Meta, err = s.readMeta(rel)
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", rel, err))
			return
		}
		if !archive && doc.Meta.Archived {
			return
		}
		entries = append(entries, listingEntry(rel, doc, includeText))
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

// ListingEntry builds the sidebar and search entry for a saved conversation.
func (f File) ListingEntry() Entry {
	return listingEntry(f.Path, f.Document, true)
}

func listingEntry(rel string, doc conversation.Document, includeText bool) Entry {
	m := doc.Meta
	folder := m.Folder
	if !m.Archived {
		folder = filepath.ToSlash(filepath.Dir(rel))
		if folder == "." {
			folder = ""
		}
	}
	e := Entry{Path: rel, Title: m.Title, ID: m.ID, Updated: m.UpdatedAt, Created: m.CreatedAt, ParentID: m.ParentID, Encrypted: m.Encrypted, HasTasks: len(m.Tasks) > 0, Archived: m.Archived, Folder: folder, Tags: m.Tags, Pinned: m.Pinned, ArticleSource: m.ArticleSource}
	if includeText && !m.Encrypted {
		e.searchText = searchableText(doc.Messages)
	}
	return e
}

func searchableText(messages []conversation.Message) string {
	var size int
	for _, message := range messages {
		if message.State == "" || message.State == "active" {
			size += len(message.Content) + 1
		}
	}
	var text strings.Builder
	text.Grow(size)
	for _, message := range messages {
		if message.State == "" || message.State == "active" {
			for _, r := range message.Content {
				text.WriteRune(unicode.ToLower(r))
			}
			text.WriteByte('\n')
		}
	}
	return text.String()
}

func (s *Store) readMeta(path string) (conversation.Meta, error) {
	full, err := s.safe(path)
	if err != nil {
		return conversation.Meta{}, err
	}
	file, err := os.Open(full)
	if err != nil {
		return conversation.Meta{}, err
	}
	defer file.Close()
	return conversation.ReadMeta(file)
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
	file, err := s.NewDraft(title, "")
	if err != nil {
		return File{}, err
	}
	return s.publishDraft(file, file.Document)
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
	if file.IsDraft() {
		return file, nil
	}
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
	if file.IsDraft() {
		return s.publishDraft(file, d)
	}
	full, err := s.safe(file.Path)
	if err != nil {
		return file, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return file, err
	}
	tmp, err := stageDocument(full, d.Raw, info.Mode().Perm())
	if err != nil {
		return file, err
	}
	defer os.Remove(tmp)
	if _, err = s.safe(file.Path); err != nil {
		return file, err
	}
	if err = os.Rename(tmp, full); err != nil {
		return file, err
	}
	return File{Path: file.Path, Document: d, revision: sha256.Sum256([]byte(d.Raw))}, nil
}

func stageDocument(path, raw string, mode fs.FileMode) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".chatmark-save-*")
	if err != nil {
		return "", err
	}
	if err = tmp.Chmod(mode); err == nil {
		_, err = tmp.WriteString(raw)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return "", errors.Join(err, os.Remove(tmp.Name()))
	}
	return tmp.Name(), nil
}
