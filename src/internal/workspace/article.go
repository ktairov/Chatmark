package workspace

import (
	"bytes"
	"chatmark/internal/fileops"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"chatmark/internal/conversation"
)

type Article struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Folder  string `json:"folder"`
	Path    string `json:"path"`
	URL     string `json:"url"`
	Created bool   `json:"created"`
}

func (s *Store) CreateArticle(ctx context.Context, source File, responseID, title, content string, folder *string, provider, model string) (Article, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Article{}, err
	}
	current, err := s.check(source)
	if err != nil {
		return Article{}, err
	}
	if current.IsProtected() || current.Document.Meta.Archived || current.Document.ReadOnly || responseID == "" {
		return Article{}, errors.New("Articles require an active unprotected conversation")
	}
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > 200 || strings.ContainsFunc(title, unicode.IsControl) {
		return Article{}, errors.New("Use a nonempty title of up to 200 characters")
	}
	if strings.TrimSpace(content) == "" || len(content) > 1_000_000 || !utf8.ValidString(content) {
		return Article{}, errors.New("Article text must be nonempty UTF-8 and at most 1 MB")
	}
	targetFolder := filepath.ToSlash(filepath.Dir(source.Path))
	if targetFolder == "." {
		targetFolder = ""
	}
	if folder != nil {
		targetFolder = *folder
	}
	if err := ValidateFolder(targetFolder); err != nil {
		return Article{}, err
	}
	var fingerprint bytes.Buffer
	enc := json.NewEncoder(&fingerprint)
	enc.SetEscapeHTML(false)
	if err := enc.Encode([]string{current.Document.Meta.ID, responseID, title, content, targetFolder}); err != nil {
		return Article{}, err
	}
	sum := sha256.Sum256(bytes.TrimSuffix(fingerprint.Bytes(), []byte("\n")))
	sum[6] = sum[6]&15 | 64
	sum[8] = sum[8]&63 | 128
	id := fmt.Sprintf("%x-%x-%x-%x-%x", sum[:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
	reference := conversation.ArticleSource{ConversationID: current.Document.Meta.ID, MessageID: responseID}
	entries, _ := s.list(true)
	for _, entry := range entries {
		if entry.ID != id {
			continue
		}
		if entry.ArticleSource == nil || *entry.ArticleSource != reference {
			return Article{}, errors.New("An unrelated document has the article ID")
		}
		return Article{id, entry.Title, entry.Folder, filepath.ToSlash(entry.Path), "chatmark://conversation/" + id, false}, nil
	}
	d, err := conversation.NewArticle(id, title, content, targetFolder, provider, model, reference)
	if err != nil {
		return Article{}, err
	}
	relative, err := s.conversationPath(filepath.FromSlash(targetFolder), d.Meta, "")
	if err != nil {
		return Article{}, err
	}
	if _, err := s.safe(relative); err != nil {
		return Article{}, err
	}
	root, err := s.openRoot()
	if err != nil {
		return Article{}, err
	}
	defer root.Close()
	if err = ctx.Err(); err != nil {
		return Article{}, err
	}
	if err = root.MkdirAll(filepath.Dir(relative), 0700); err != nil {
		return Article{}, err
	}
	temporary := filepath.Join(filepath.Dir(relative), ".chatmark-article-"+conversation.ID())
	staged, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return Article{}, err
	}
	defer root.Remove(temporary)
	_, err = staged.WriteString(d.Raw)
	if err == nil {
		err = staged.Sync()
	}
	err = errors.Join(err, staged.Close())
	if err != nil {
		return Article{}, err
	}
	if err = ctx.Err(); err != nil {
		return Article{}, err
	}
	if err = root.Link(temporary, relative); err != nil {
		return Article{}, err
	}
	if err = fileops.SyncRootParent(root, relative); err != nil {
		return Article{}, err
	}

	return Article{id, title, targetFolder, filepath.ToSlash(relative), "chatmark://conversation/" + id, true}, nil
}

func (s *Store) ExportArticle(file File, directory string) (string, error) {
	current, err := s.check(file)
	if err != nil {
		return "", err
	}
	if current.IsProtected() || current.Document.Meta.ArticleSource == nil {
		return "", errors.New("Expected an unprotected article")
	}
	var blocks []string
	for _, message := range current.Document.Messages {
		if message.State == "" || message.State == "active" {
			blocks = append(blocks, message.Content)
		}
	}
	if len(blocks) == 0 {
		return "", errors.New("Article has no visible content")
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(s.Root, directory)
	if err != nil {
		return "", err
	}
	if filepath.IsLocal(relative) {
		return "", errors.New("Choose an export directory outside the workspace")
	}
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() {
		return "", errors.New("Choose an ordinary export directory")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return "", err
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		return "", errors.New("Export directory changed on disk")
	}
	data := []byte(strings.Join(blocks, "\n\n") + "\n")
	stem := filenameSlug(current.Document.Meta.Title)
	if stem == "" {
		stem = "article"
	}
	for index := 1; index < 10000; index++ {
		name := stem
		if index > 1 {
			name = fmt.Sprintf("%s_%d", stem, index)
		}
		target := filepath.Join(directory, name+".md")
		if err := fileops.Write(root, filepath.Base(target), data, 0600, true); !errors.Is(err, os.ErrExist) {
			return target, err
		}
	}
	target := filepath.Join(directory, filenameID(conversation.ID())+"_"+stem+".md")
	return target, fileops.Write(root, filepath.Base(target), data, 0600, true)
}
