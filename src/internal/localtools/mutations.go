package localtools

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"chatmark/internal/conversation"
	"gopkg.in/yaml.v3"
)

const outputsBase = ".chatmark/outputs"

func resolveOutput(name string) (string, string, error) {
	relative := strings.TrimPrefix(name, "outputs/")
	if name == "outputs" || !publicPath(relative) {
		return "", "", errors.New("Expected a relative output file path")
	}
	return outputsBase + "/" + relative, "outputs/" + relative, nil
}

func readPath(name string) (string, error) {
	if name == "outputs" {
		return outputsBase, nil
	}
	if strings.HasPrefix(name, "outputs/") {
		internal, _, err := resolveOutput(name)
		return internal, err
	}
	return basePath(name)
}

func displayPath(name string) string {
	if name == outputsBase {
		return "outputs"
	}
	if relative, ok := strings.CutPrefix(name, outputsBase+"/"); ok {
		return "outputs/" + relative
	}
	return name
}

// Check all existing ancestors before creating or replacing anything, and keep
// the operation inside the workspace with os.Root.
func (s *Session) mutationPath(name string) error {
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := s.root.Lstat(filepath.FromSlash(strings.Join(parts[:i+1], "/")))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if i == len(parts)-1 && info.Mode().IsRegular() {
			return nil
		}
		if i == len(parts)-1 || !info.IsDir() {
			return errors.New("Output path must be a regular file reached through ordinary directories")
		}
	}
	return nil
}

func (s *Session) atomicText(ctx context.Context, name, text string, create bool) error {
	if err := s.mutationPath(name); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.FromSlash(path.Dir(name))
	if err := s.root.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".chatmark-tool-"+conversation.ID())
	f, err := s.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer s.root.Remove(tmp)
	_, err = f.WriteString(text)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.mutationPath(name); err != nil {
		return err
	}
	if create {
		return s.root.Link(tmp, filepath.FromSlash(name))
	}
	return s.root.Rename(tmp, filepath.FromSlash(name))
}

func (s *Session) output(ctx context.Context, a args, deleteFile bool) (any, error) {
	if !s.AllowChanges || s.Protected {
		return nil, errors.New("Output changes were not authorized")
	}
	internal, display, err := resolveOutput(a.Path)
	if err != nil {
		return nil, err
	}
	if deleteFile {
		info, err := s.checked(internal)
		if err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("Output file is unavailable")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err = s.root.Remove(filepath.FromSlash(internal)); err != nil {
			return nil, err
		}
	} else {
		content := *a.Content
		if len(content) > 1_000_000 || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
			return nil, errors.New("Output must be UTF-8 text of at most 1 MB")
		}
		if err = s.atomicText(ctx, internal, content, false); err != nil {
			return nil, err
		}
		return map[string]any{"path": display, "bytes_written": len(content)}, nil
	}
	return map[string]any{"path": display, "deleted": deleteFile}, nil
}

func (s *Session) memoryLock() (func(), error) {
	// The Rust app uses the same advisory file lock.
	lock := filepath.FromSlash(memoryBase + "/.write.lock")
	if err := s.mutationPath(memoryBase + "/.write.lock"); err != nil {
		return nil, err
	}
	if err := s.root.MkdirAll(filepath.FromSlash(memoryBase), 0700); err != nil {
		return nil, err
	}
	file, err := s.root.OpenFile(lock, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = tryLock(file); err != nil {
		file.Close()
		return nil, errors.New("Memory is being updated. Try again later")
	}
	return func() { file.Close() }, nil
}

func (s *Session) changeMemory(ctx context.Context, a args, remove bool) (any, error) {
	if !s.AllowChanges {
		return nil, errors.New("Memory changes were not authorized")
	}
	if s.Protected {
		return nil, errors.New("Protected chats cannot change plaintext memory")
	}
	unlock, err := s.memoryLock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	var entry memoryEntry
	if a.ID != "" {
		entry, err = s.memory(a.ID)
		if err != nil {
			return nil, err
		}
		if a.Revision == "" || a.Revision != entry.Revision {
			return nil, errors.New("Memory changed. Read its current revision first")
		}
	} else if remove || a.Revision != "" {
		return nil, errors.New("An existing memory ID and revision are required")
	}
	if remove {
		if err := s.root.Remove(filepath.FromSlash(child(memoryBase, entry.ID+".md"))); err != nil {
			return nil, err
		}
		return map[string]any{"id": entry.ID, "deleted": true}, nil
	}
	if a.Scope != "workspace" && a.Scope != "conversation" {
		return nil, errors.New("Choose workspace or conversation memory")
	}
	if a.ID != "" && a.Scope != entry.Scope {
		return nil, errors.New("Existing memory scope cannot change")
	}
	if a.Scope == "conversation" && !memoryID.MatchString(s.chatID) {
		return nil, errors.New("Conversation memory requires a valid owner")
	}
	if !memoryID.MatchString(s.chatID) {
		return nil, errors.New("Memory requires a valid source conversation ID")
	}
	title, content := strings.TrimSpace(a.Title), strings.TrimSpace(*a.Content)
	if title == "" || utf8.RuneCountInString(title) > 160 || strings.ContainsFunc(title, unicode.IsControl) {
		return nil, errors.New("Invalid memory title")
	}
	if content == "" || utf8.RuneCountInString(content) > 4000 || strings.ContainsFunc(content, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' }) {
		return nil, errors.New("Invalid memory content")
	}
	if len(a.Tags) > 10 {
		return nil, errors.New("Use at most ten memory tags")
	}
	tags := []string{}
	for _, tag := range a.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || utf8.RuneCountInString(tag) > 40 || strings.ContainsFunc(tag, unicode.IsControl) {
			return nil, errors.New("Invalid memory tag")
		}
		if !slices.ContainsFunc(tags, func(other string) bool { return strings.EqualFold(tag, other) }) {
			tags = append(tags, tag)
		}
	}
	if entry.ID == "" {
		files, err := s.directoryEntries(memoryBase)
		if err != nil {
			return nil, err
		}
		if len(files) >= 2000 {
			return nil, errors.New("Memory catalog is too large")
		}
		entry.ID, entry.CreatedAt = conversation.ID(), conversation.Now()
	}
	if tags == nil {
		tags = []string{}
	}
	var owner *string
	if a.Scope == "conversation" {
		owner = &s.chatID
	}
	header := map[string]any{"id": entry.ID, "title": title, "tags": tags, "scope": a.Scope, "conversation_id": owner,
		"source": map[string]any{"conversation_id": s.chatID, "message_id": nil}, "created_at": entry.CreatedAt, "updated_at": conversation.Now()}
	raw, err := yaml.Marshal(header)
	if err != nil {
		return nil, err
	}
	text := "---\n" + string(raw) + "---\n\n" + content + "\n"
	if len(text) > 32<<10 {
		return nil, errors.New("Memory exceeds 32 KiB")
	}
	if err = s.atomicText(ctx, child(memoryBase, entry.ID+".md"), text, a.ID == ""); err != nil {
		return nil, err
	}
	return s.memory(entry.ID)
}
