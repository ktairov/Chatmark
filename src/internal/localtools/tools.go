// Package localtools exposes bounded, read-only workspace data to one response.
package localtools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"chatmark/internal/provider"
)

type Session struct {
	ArticleWriter func(context.Context, string, string, *string) (any, error)
	root          *os.Root
	chatID        string
	loaded        map[string]string
	skillBytes    int
}

func Open(root, chatID string) (*Session, error) {
	folder, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	return &Session{root: folder, chatID: chatID, loaded: map[string]string{}}, nil
}
func (s *Session) Close() error { return s.root.Close() }

func (s *Session) Definitions() []provider.Tool {
	tools := []provider.Tool{
		define("get_current_datetime", "Return the current local date, time, UTC offset and UTC datetime.", `{}`),
		define("list_files", "List regular files and folders in the workspace (up to 50 entries per page). Hidden paths and symlinks are excluded.", `{"path":{"type":"string"},"limit":{"type":"integer"},"offset":{"type":"integer"}}`),
		define("read_file", "Read a UTF-8 workspace file or a resource of an already loaded skill. Returns numbered lines and a continuation position.", `{"path":{"type":"string"},"start_line":{"type":"integer"},"end_line":{"type":"integer"},"start_column":{"type":"integer"}}`, "path"),
		define("search_files", "Find case-insensitive literal matches in workspace text files. Returns paths and line numbers.", `{"query":{"type":"string"},"path":{"type":"string"},"limit":{"type":"integer"},"offset":{"type":"integer"}}`, "query"),
		define("search_conversations", "Find active and archived chats by title, tags or visible message text. Returns links. Search tag:name for an exact tag.", `{"query":{"type":"string"},"limit":{"type":"integer"},"offset":{"type":"integer"}}`, "query"),
		define("list_skills", "Find installed skills by name, ID or description. Returns metadata only.", `{"query":{"type":"string"},"limit":{"type":"integer"},"offset":{"type":"integer"}}`),
		define("load_skill", "Load guidance from an installed skill by exact ID and identify its resource paths. Never execute scripts.", `{"id":{"type":"string"}}`, "id"),
		define("search_memory", "Find saved workspace or current-chat memory by literal title, tag or text matches. Results contain entry IDs.", `{"query":{"type":"string"},"limit":{"type":"integer"},"offset":{"type":"integer"}}`, "query"),
		define("read_memory", "Read a saved memory entry by ID if it belongs to the workspace or current chat.", `{"id":{"type":"string"}}`, "id"),
	}
	if s.ArticleWriter != nil {
		tools = append(tools, define("create_article", "Save a new Markdown article only when the user asks for one. Preserve details and citations. Returns a link.", `{"title":{"type":"string"},"content":{"type":"string"},"folder":{"type":"string"}}`, "title", "content"))
	}
	return tools

}
func define(name, description, properties string, required ...string) provider.Tool {
	keys, _ := json.Marshal(required)
	if len(required) == 0 {
		keys = []byte("[]")
	}
	schema := `{"type":"object","additionalProperties":false,"properties":` + properties + `,"required":` + string(keys) + `}`
	return provider.Tool{Name: name, Description: description, Parameters: json.RawMessage(schema)}
}

type args struct {
	Title   string  `json:"title"`
	Content string  `json:"content"`
	Folder  *string `json:"folder"`
	Path    string  `json:"path"`
	Query   string  `json:"query"`
	ID      string  `json:"id"`
	Limit   int     `json:"limit"`
	Offset  int     `json:"offset"`
	Start   int     `json:"start_line"`
	End     int     `json:"end_line"`
	Column  int     `json:"start_column"`
}

func (s *Session) Call(ctx context.Context, name string, raw json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var a args
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if !json.Valid(raw) || len(raw) == 0 || strings.TrimSpace(string(raw))[0] != '{' || dec.Decode(&a) != nil {
		return "", errors.New("Invalid tool arguments")
	}
	if a.Limit < 0 || a.Offset < 0 || a.Start < 0 || a.End < 0 || a.Column < 0 || len(a.Query) > 800 {
		return "", errors.New("Tool arguments exceed allowed range")
	}
	var value any
	var err error
	switch name {
	case "get_current_datetime":
		now := time.Now()
		zone, _ := now.Zone()
		value = map[string]string{"local_date": now.Format(time.DateOnly), "local_time": now.Format(time.TimeOnly), "local_datetime": now.Format(time.RFC3339), "timezone": zone, "utc_offset": now.Format("-07:00"), "utc_datetime": now.UTC().Format(time.RFC3339)}
	case "list_files":
		value, err = s.list(ctx, a)
	case "read_file":
		value, err = s.read(a)
	case "search_files":
		value, err = s.search(ctx, a)
	case "search_conversations":
		value, err = s.conversations(ctx, a)
	case "list_skills":
		value, err = s.listSkills(ctx, a)
	case "load_skill":
		value, err = s.loadSkill(ctx, a.ID)
	case "create_article":
		if s.ArticleWriter == nil {
			return "", errors.New("Article creation is unavailable")
		}
		value, err = s.ArticleWriter(ctx, a.Title, a.Content, a.Folder)
	case "search_memory":
		value, err = s.searchMemory(ctx, a)
	case "read_memory":
		value, err = s.memory(a.ID)
	default:
		return "", errors.New("Tool is unavailable")
	}
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal(value)
	return string(encoded), err
}

func publicPath(name string) bool {
	if !fs.ValidPath(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, "\\:\x00") || len(name) > 1024 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

func (s *Session) checked(name string) (fs.FileInfo, error) {
	if name == "." {
		return s.root.Lstat(name)
	}
	parts := strings.Split(name, "/")
	for i := range parts {
		target := filepath.FromSlash(strings.Join(parts[:i+1], "/"))
		info, err := s.root.Lstat(target)
		if err != nil {
			return nil, errors.New("Workspace path is unavailable")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("Symbolic links are unavailable to tools")
		}
		if i == len(parts)-1 {
			return info, nil
		}
		if !info.IsDir() {
			break
		}
	}
	return nil, errors.New("Workspace path is unavailable")
}

func (s *Session) text(name string, limit int64) (string, error) {
	info, err := s.checked(name)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return "", errors.New("Expected a bounded regular text file")
	}
	f, err := s.root.Open(filepath.FromSlash(name))
	if err != nil {
		return "", errors.New("Workspace file could not be opened")
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("Expected a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit || !utf8.Valid(data) || slices.Contains(data, byte(0)) {
		return "", errors.New("File is unreadable, oversized or not UTF-8 text")
	}
	return string(data), nil
}

type page[T any] struct {
	Results []T  `json:"results"`
	Total   int  `json:"total_matches"`
	Next    *int `json:"next_offset"`
}

func slicePage[T any](items []T, a args, limit int) page[T] {
	if a.Limit > 0 {
		limit = min(a.Limit, limit)
	}
	start := min(a.Offset, len(items))
	end := start + min(limit, len(items)-start)
	result := page[T]{Results: append([]T{}, items[start:end]...), Total: len(items)}
	if end < len(items) {
		result.Next = &end
	}
	return result
}

func (s *Session) walk(ctx context.Context, base string, visit func(string, fs.DirEntry) error) error {
	if _, err := s.checked(base); err != nil {
		return err
	}
	seen := 0
	return fs.WalkDir(s.root.FS(), base, func(name string, item fs.DirEntry, err error) error {
		if err != nil {
			return errors.New("Workspace scan could not be completed")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		seen++
		if seen > 10000 {
			return errors.New("Workspace scan is too large. Narrow the path")
		}
		if name != base && strings.HasPrefix(item.Name(), ".") {
			if item.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if item.Type()&os.ModeSymlink != 0 {
			return nil
		}
		return visit(name, item)
	})
}

func basePath(name string) (string, error) {
	if name == "" || name == "." {
		return ".", nil
	}
	if !publicPath(name) {
		return "", errors.New("Expected a public workspace-relative path")
	}
	return name, nil
}

type listed struct {
	Path      string    `json:"path"`
	Directory bool      `json:"directory"`
	Size      int64     `json:"size_bytes"`
	Modified  time.Time `json:"modified_at"`
}

func (s *Session) list(ctx context.Context, a args) (any, error) {
	base, err := basePath(a.Path)
	if err != nil {
		if s.skillPath(a.Path) {
			base = a.Path
		} else {
			return nil, err
		}
	}
	var items []listed
	err = s.walk(ctx, base, func(name string, item fs.DirEntry) error {
		if name == base && item.IsDir() || len(name) > 1024 {
			return nil
		}
		info, err := item.Info()
		if err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			items = append(items, listed{name, info.IsDir(), info.Size(), info.ModTime()})
		}
		return nil
	})
	return slicePage(items, a, 25), err
}

func (s *Session) read(a args) (any, error) {
	if !publicPath(a.Path) && !s.skillPath(a.Path) {
		return nil, errors.New("Expected a public workspace-relative or loaded skill resource path")
	}
	text, err := s.text(a.Path, 1<<20)
	if err != nil {
		return nil, err
	}
	text, err = visibleText(text)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(text, "\n")
	start := max(1, a.Start)
	column := max(1, a.Column)
	if start > len(lines) || a.End != 0 && a.End < start {
		return nil, errors.New("Invalid line range")
	}
	end := min(start+99, len(lines))
	if a.End != 0 {
		end = min(end, a.End)
	}
	budget := 3500 // Also bound JSON escaping in the returned text.
	output := []map[string]any{}
	var nextLine, nextColumn *int
	for line := start; line <= end; line++ {
		chars := []rune(lines[line-1])
		if column-1 > len(chars) {
			return nil, errors.New("Invalid column")
		}
		usable := min(len(chars)-(column-1), budget)
		output = append(output, map[string]any{"line": line, "column": column, "text": string(chars[column-1 : column-1+usable])})
		budget -= usable + 1
		if column-1+usable < len(chars) {
			nextLine = &line
			next := column + usable
			nextColumn = &next
			break
		}
		column = 1
		if budget <= 0 || line == end {
			if line < len(lines) {
				next := line + 1
				nextLine = &next
			}
			break
		}
	}
	return map[string]any{"path": a.Path, "lines": output, "next_line": nextLine, "next_column": nextColumn}, nil
}

type match struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Snippet string `json:"snippet"`
}

func (s *Session) search(ctx context.Context, a args) (any, error) {
	needle := strings.ToLower(strings.TrimSpace(a.Query))
	if needle == "" {
		return nil, errors.New("Search query cannot be empty")
	}
	base, err := basePath(a.Path)
	if err != nil {
		return nil, err
	}
	var hits []match
	scanned := 0
	err = s.walk(ctx, base, func(name string, item fs.DirEntry) error {
		if item.IsDir() || !item.Type().IsRegular() {
			return nil
		}
		text, err := s.text(name, 1<<20)
		if err != nil {
			return nil
		}
		text, err = visibleText(text)
		if err != nil {
			return nil
		}
		scanned += len(text)
		if scanned > 32<<20 {
			return errors.New("Text scan is too large. Narrow the path")
		}
		for i, line := range strings.Split(text, "\n") {
			if strings.Contains(strings.ToLower(line), needle) {
				hits = append(hits, match{name, i + 1, clip(line, 200)})
			}
			if len(hits) > 20000 {
				return errors.New("Too many matches. Narrow the query")
			}
		}
		return nil
	})
	return slicePage(hits, a, 15), err
}

func clip(s string, n int) string {
	runes := []rune(s)
	if len(runes) > n {
		return string(runes[:n]) + "…"
	}
	return s
}

func child(base, id string) string { return path.Join(base, id) }
func requireID(id string) error {
	if len(id) > 100 || !publicPath(id) || strings.Contains(id, "/") {
		return fmt.Errorf("Invalid resource ID")
	}
	return nil
}
