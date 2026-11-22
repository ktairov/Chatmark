package localtools

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
	"gopkg.in/yaml.v3"
)

const skillBase = ".chatmark/skills"
const memoryBase = ".chatmark/memory"

func frontmatter(text string) (string, string, bool) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return "", text, false
	}
	return strings.Cut(rest, "\n---\n")
}

func decodeYAML(text string, v any) error { return yaml.Unmarshal([]byte(text), v) }

func visibleText(text string) (string, error) {
	header, _, ok := frontmatter(text)
	if !ok || !strings.Contains(header, "chatmark_version") {
		return text, nil
	}
	doc, err := conversation.Parse(text)
	if err != nil {
		return "", errors.New("Chatmark document is invalid")
	}
	if doc.Meta.Encrypted {
		return "", errors.New("Encrypted chats are unavailable to workspace tools")
	}
	var out strings.Builder
	out.WriteString(doc.Meta.Title)
	for _, m := range doc.Messages {
		if m.State == "" || m.State == "active" {
			out.WriteString("\n\n" + m.Content)
		}
	}
	return out.String(), nil
}

func (s *Session) conversations(ctx context.Context, a args) (any, error) {
	if strings.TrimSpace(a.Query) == "" {
		return nil, errors.New("Search query cannot be empty")
	}
	type hit struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		Path     string `json:"path"`
		URL      string `json:"url"`
		Archived bool   `json:"archived"`
	}
	var results []hit
	totalBytes := 0
	scan := func(name string, item fs.DirEntry) error {
		if item.IsDir() || !strings.HasSuffix(strings.ToLower(name), ".md") {
			return nil
		}
		text, err := s.text(name, 1<<20)
		if err != nil {
			return nil
		}
		totalBytes += len(text)
		if totalBytes > 32<<20 {
			return errors.New("Conversation search is too large")
		}
		d, err := conversation.Parse(text)
		if err != nil {
			return nil
		}
		e := workspace.Entry{Title: d.Meta.Title, Tags: d.Meta.Tags, Encrypted: d.Meta.Encrypted}
		if !e.Encrypted {
			var contents strings.Builder
			for _, m := range d.Messages {
				if m.State == "" || m.State == "active" {
					contents.WriteString(m.Content + "\n")
				}
			}
			e.Text = contents.String()
		}
		if workspace.Matches(e, a.Query) {
			results = append(results, hit{d.Meta.ID, clip(d.Meta.Title, 160), name, "chatmark://conversation/" + d.Meta.ID, d.Meta.Archived})
		}
		return nil
	}
	if err := s.walk(ctx, ".", scan); err != nil {
		return nil, err
	}
	if _, err := s.root.Lstat(".chatmark/archive"); err == nil {
		if err = s.walk(ctx, ".chatmark/archive", scan); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("Archive is unavailable")
	}
	return slicePage(results, a, 15), nil
}

type skill struct {
	ID          string `json:"id"`
	Name        string `json:"name" yaml:"name"`
	Description string `json:"description" yaml:"description"`
}

func (s *Session) skill(id string) (skill, string, error) {
	if err := requireID(id); err != nil {
		return skill{}, "", err
	}
	text, err := s.text(child(child(skillBase, id), "SKILL.md"), 16<<10)
	if err != nil {
		return skill{}, "", err
	}
	head, body, ok := frontmatter(text)
	result := skill{ID: id}
	if !ok || decodeYAML(head, &result) != nil || strings.TrimSpace(result.Name) == "" || strings.TrimSpace(result.Description) == "" || strings.TrimSpace(body) == "" {
		return skill{}, "", errors.New("Invalid SKILL.md")
	}
	result.Name, result.Description = clip(result.Name, 100), clip(result.Description, 240)
	return result, strings.TrimSpace(body), nil
}

func (s *Session) directoryEntries(base string) ([]os.DirEntry, error) {
	if _, err := s.root.Lstat(filepath.FromSlash(base)); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	info, err := s.checked(base)
	if err != nil || !info.IsDir() {
		return nil, errors.New("Resource catalog is unavailable")
	}
	return fs.ReadDir(s.root.FS(), base)
}

func (s *Session) listSkills(ctx context.Context, a args) (any, error) {
	entries, err := s.directoryEntries(skillBase)
	if err != nil {
		return nil, err
	}
	if len(entries) > 2000 {
		return nil, errors.New("Skill catalog is too large")
	}
	var results []skill
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.IsDir() {
			continue
		}
		item, _, err := s.skill(entry.Name())
		if err == nil && strings.Contains(strings.ToLower(item.ID+" "+item.Name+" "+item.Description), strings.ToLower(a.Query)) {
			results = append(results, item)
		}
	}
	return slicePage(results, a, 20), nil
}

func (s *Session) activate(id, body string) error {
	if _, ok := s.loaded[id]; ok {
		return nil
	}
	if len(s.loaded) >= 8 || s.skillBytes+len(body) > 32<<10 {
		return errors.New("Skill guidance limit reached")
	}
	s.loaded[id] = body
	s.skillBytes += len(body)
	return nil
}

func (s *Session) loadSkill(ctx context.Context, id string) (any, error) {
	_, body, err := s.skill(id)
	if err != nil {
		return nil, err
	}
	if saved, ok := s.loaded[id]; ok {
		body = saved
	}
	if err := s.activate(id, body); err != nil {
		return nil, err
	}
	base := child(skillBase, id)
	files := []string{}
	err = s.walk(ctx, base, func(name string, item fs.DirEntry) error {
		if !item.IsDir() && item.Type().IsRegular() && len(files) < 32 && len(name) < 300 {
			files = append(files, name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "base_path": base, "instructions": body, "resources": files}, nil
}

func (s *Session) skillPath(name string) bool {
	rest, ok := strings.CutPrefix(name, skillBase+"/")
	if !ok || !publicPath(rest) {
		return false
	}
	id, _, _ := strings.Cut(rest, "/")
	_, ok = s.loaded[id]
	return ok
}

// Guidance resolves already selected skill IDs without offering tools.
func (s *Session) Guidance(ids []string) (string, error) {
	var instructions strings.Builder
	for _, id := range ids {
		if _, seen := s.loaded[id]; seen {
			continue
		}
		_, body, err := s.skill(id)
		if err != nil {
			return "", fmt.Errorf("Could not load selected skill %q: %w", id, err)
		}
		if err = s.activate(id, body); err != nil {
			return "", err
		}
		fmt.Fprintf(&instructions, "\n\nSelected skill %s (resource base %s)\n%s", id, child(skillBase, id), body)
	}
	return strings.TrimSpace(instructions.String()), nil
}

var memoryID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type memoryEntry struct {
	CreatedAt      string   `yaml:"created_at" json:"created_at,omitempty"`
	UpdatedAt      string   `yaml:"updated_at" json:"updated_at,omitempty"`
	ID             string   `yaml:"id" json:"id"`
	Title          string   `yaml:"title" json:"title"`
	Tags           []string `yaml:"tags" json:"tags"`
	Scope          string   `yaml:"scope" json:"scope"`
	ConversationID string   `yaml:"conversation_id" json:"-"`
	Content        string   `yaml:"-" json:"content,omitempty"`
	Revision       string   `yaml:"-" json:"revision"`
	Source         struct {
		ConversationID string `yaml:"conversation_id"`
		MessageID      string `yaml:"message_id"`
	} `yaml:"source" json:"-"`
	header string
}

func (s *Session) memory(id string) (memoryEntry, error) {
	return s.readMemory(id, func(item memoryEntry) bool {
		return item.Scope == "workspace" && item.ConversationID == "" ||
			item.Scope == "conversation" && s.chatID != "" && item.ConversationID == s.chatID
	})
}

func (s *Session) readMemory(id string, allows func(memoryEntry) bool) (memoryEntry, error) {
	if !memoryID.MatchString(id) {
		return memoryEntry{}, errors.New("Expected a memory UUID")
	}
	text, err := s.text(child(memoryBase, id+".md"), 32<<10)
	if err != nil {
		return memoryEntry{}, errors.New("Memory entry is unavailable")
	}
	header, body, ok := frontmatter(text)
	var item memoryEntry
	if !ok || decodeYAML(header, &item) != nil || item.ID != id || !allows(item) {
		return memoryEntry{}, errors.New("Memory entry is unavailable")
	}
	item.Content = clip(strings.TrimSpace(body), 4000)
	item.Revision = fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	item.header = header
	return item, nil
}
func (s *Session) searchMemory(ctx context.Context, a args) (any, error) {
	needle := strings.ToLower(strings.TrimSpace(a.Query))
	if needle == "" {
		return nil, errors.New("Search query cannot be empty")
	}
	entries, err := s.directoryEntries(memoryBase)
	if err != nil {
		return nil, err
	}
	if len(entries) > 2000 {
		return nil, errors.New("Memory catalog is too large")
	}
	items := map[string]memoryEntry{}
	var candidates []chunk
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		item, err := s.memory(strings.TrimSuffix(entry.Name(), ".md"))
		if err != nil {
			continue
		}
		text := item.Title + " " + strings.Join(item.Tags, " ") + " " + item.Content
		candidates = append(candidates, chunk{name: item.ID, text: text})
		item.Content = ""
		item.Title = clip(item.Title, 120)
		item.Tags = nil
		items[item.ID] = item
	}
	var hits []memoryEntry
	for _, match := range rank(candidates, needle) {
		hits = append(hits, items[match.name])
	}
	return slicePage(hits, a, 20), nil
}
