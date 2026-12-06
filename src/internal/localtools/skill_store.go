package localtools

import (
	"chatmark/internal/fileops"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"chatmark/internal/conversation"
	"gopkg.in/yaml.v3"
)

const maxSkillMarkdown = 16 << 10

type SkillDocument struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	Markdown     string `json:"markdown,omitempty"`
	Instructions string `json:"-"`
	Revision     string `json:"revision"`
}

var ErrSkillExists = errors.New("A skill with this ID already exists")

func decodeSkill(id, markdown string) (SkillDocument, error) {
	if len(markdown) > maxSkillMarkdown || !utf8.ValidString(markdown) || strings.ContainsRune(markdown, 0) {
		return SkillDocument{}, errors.New("SKILL.md must be UTF-8 and at most 16 KiB")
	}
	entry, instructions, err := parseSkill(id, markdown)
	if err != nil {
		return SkillDocument{}, err
	}
	return SkillDocument{ID: id, Title: entry.Name, Description: entry.Description, Markdown: markdown,
		Instructions: instructions, Revision: fmt.Sprintf("%x", sha256.Sum256([]byte(markdown)))}, nil
}

// SkillMarkdown updates the editable fields while keeping other YAML metadata.
func SkillMarkdown(original, title, description, instructions string) (string, error) {
	header := yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if original != "" {
		meta, _, ok := frontmatter(original)
		var parsed yaml.Node
		if !ok || decodeYAML(meta, &parsed) != nil || len(parsed.Content) != 1 || parsed.Content[0].Kind != yaml.MappingNode {
			return "", errors.New("Invalid SKILL.md")
		}
		header = *parsed.Content[0]
	}
	for _, field := range []struct{ key, value string }{{"name", title}, {"description", description}} {
		value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: strings.TrimSpace(field.value)}
		found := false
		for i := 0; i < len(header.Content); i += 2 {
			if header.Content[i].Value == field.key {
				old := header.Content[i+1]
				value.HeadComment, value.LineComment, value.FootComment = old.HeadComment, old.LineComment, old.FootComment
				value.Anchor = old.Anchor
				header.Content[i+1] = value
				found = true
				break
			}
		}
		if !found {
			header.Content = append(header.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: field.key}, value)
		}
	}
	encoded, err := yaml.Marshal(&header)
	if err != nil {
		return "", err
	}
	return "---\n" + string(encoded) + "---\n\n" + strings.Trim(instructions, "\r\n") + "\n", nil
}

func (s *Session) ReadSkill(id string) (SkillDocument, error) {
	if err := requireID(id); err != nil {
		return SkillDocument{}, err
	}
	text, err := s.text(path.Join(skillBase, id, "SKILL.md"), maxSkillMarkdown)
	if err != nil {
		return SkillDocument{}, err
	}
	return decodeSkill(id, text)
}

func (s *Session) lockSkills() (func(), error) {
	const lock = skillBase + "/.write.lock"
	if err := s.mutationPath(lock); err != nil {
		return nil, err
	}
	if err := s.root.MkdirAll(filepath.FromSlash(skillBase), 0700); err != nil {
		return nil, err
	}
	file, err := s.root.OpenFile(filepath.FromSlash(lock), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := tryLock(file); err != nil {
		file.Close()
		return nil, errors.New("Skills are being updated. Try again later")
	}
	return func() { file.Close() }, nil
}

// SaveSkill creates a package when revision is empty, or replaces SKILL.md at a known revision.
func (s *Session) SaveSkill(ctx context.Context, id, markdown, revision string) (SkillDocument, error) {
	if err := requireID(id); err != nil {
		return SkillDocument{}, err
	}
	skill, err := decodeSkill(id, markdown)
	if err != nil {
		return SkillDocument{}, err
	}
	unlock, err := s.lockSkills()
	if err != nil {
		return SkillDocument{}, err
	}
	defer unlock()
	if revision == "" {
		err = writeSkillPackage(ctx, s.root, skillBase, id, func(stage string) error {
			return s.root.WriteFile(filepath.FromSlash(path.Join(stage, "SKILL.md")), []byte(markdown), 0600)
		})
	} else if err = s.checkSkillRevision(id, revision); err == nil {
		err = s.atomicText(ctx, path.Join(skillBase, id, "SKILL.md"), markdown, false)
	}
	if err != nil {
		return SkillDocument{}, err
	}
	return skill, nil
}

func (s *Session) checkSkillRevision(id, expected string) error {
	current, err := s.ReadSkill(id)
	if err != nil {
		return err
	}
	if expected == "" || current.Revision != expected {
		return errors.New("SKILL.md changed on disk. Reload the skill before saving")
	}
	return nil
}

// SkillFiles returns package-relative paths for the settings preview.
func (s *Session) SkillFiles(ctx context.Context, id string) ([]string, error) {
	root, err := s.openSkillRoot(id)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := skillPackageEntries(ctx, root)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		if !entry.directory {
			files = append(files, entry.name)
		}
	}
	return files, nil
}

func (s *Session) openSkillRoot(id string) (*os.Root, error) {
	if err := requireID(id); err != nil {
		return nil, err
	}
	dir := path.Join(skillBase, id)
	info, err := s.checked(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("Expected a skill folder")
	}
	return s.root.OpenRoot(filepath.FromSlash(dir))
}

func (s *Session) ImportSkill(ctx context.Context, source, id string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("Choose a skill folder")
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	return s.installSkillPackage(ctx, root, id)
}

func (s *Session) DuplicateSkill(ctx context.Context, source, id string) error {
	root, err := s.openSkillRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	return s.installSkillPackage(ctx, root, id)
}

func (s *Session) installSkillPackage(ctx context.Context, source *os.Root, id string) error {
	unlock, err := s.lockSkills()
	if err != nil {
		return err
	}
	defer unlock()
	return copySkillPackage(ctx, source, s.root, skillBase, id)
}

func (s *Session) ExportSkill(ctx context.Context, id, directory string) error {
	source, err := s.openSkillRoot(id)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer target.Close()
	sourcePath, err := filepath.EvalSymlinks(source.Name())
	if err != nil {
		return err
	}
	targetPath, err := filepath.EvalSymlinks(target.Name())
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(sourcePath, targetPath); err == nil && filepath.IsLocal(rel) {
		return errors.New("Choose a destination outside the skill folder")
	}
	return copySkillPackage(ctx, source, target, ".", id)
}

func (s *Session) TrashSkill(id, revision string, trash func(string) error) error {
	unlock, err := s.lockSkills()
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.checkSkillRevision(id, revision); err != nil {
		return err
	}
	return trash(filepath.Join(s.root.Name(), filepath.FromSlash(path.Join(skillBase, id))))
}

type skillPackageEntry struct {
	name      string
	directory bool
}

func skillPackageEntries(ctx context.Context, root *os.Root) ([]skillPackageEntry, error) {
	var entries []skillPackageEntry
	var size int64
	err := fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if len(entries) >= 1000 {
			return errors.New("Skill package contains too many entries")
		}
		if !entry.IsDir() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return errors.New("Skill packages must contain ordinary files and folders")
			}
			size += info.Size()
			if size > 64<<20 {
				return errors.New("Skill package exceeds 64 MiB")
			}
		}
		entries = append(entries, skillPackageEntry{name: name, directory: entry.IsDir()})
		return nil
	})
	return entries, err
}

func copySkillPackage(ctx context.Context, source, target *os.Root, base, id string) error {
	entries, err := skillPackageEntries(ctx, source)
	if err != nil {
		return err
	}
	if !slices.Contains(entries, skillPackageEntry{name: "SKILL.md"}) {
		return errors.New("Choose a folder containing SKILL.md")
	}
	return writeSkillPackage(ctx, target, base, id, func(stage string) error {
		budget := int64(64 << 20)
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			name := entry.name
			dest := path.Join(stage, name)
			if entry.directory {
				if err := target.Mkdir(filepath.FromSlash(dest), 0700); err != nil {
					return err
				}
				continue
			}
			data, err := readSkillPackageFile(source, name, budget)
			if err != nil {
				return err
			}
			budget -= int64(len(data))
			if name == "SKILL.md" {
				if _, err := decodeSkill(id, string(data)); err != nil {
					return err
				}
			}
			if err = target.WriteFile(filepath.FromSlash(dest), data, 0600); err != nil {
				return err
			}
		}
		return nil
	})
}

func readSkillPackageFile(root *os.Root, name string, budget int64) ([]byte, error) {
	if name == "SKILL.md" {
		budget = min(budget, maxSkillMarkdown)
	}
	file, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > budget {
		return nil, errors.New("Skill package file is invalid or too large")
	}
	data, err := io.ReadAll(io.LimitReader(file, budget+1))
	if err == nil && int64(len(data)) > budget {
		err = errors.New("Skill package file is too large")
	}
	return data, err
}

func writeSkillPackage(ctx context.Context, root *os.Root, base, id string, write func(string) error) error {
	if err := requireID(id); err != nil {
		return err
	}
	stage, dest := path.Join(base, ".stage-"+conversation.ID()), path.Join(base, id)
	if err := root.Mkdir(filepath.FromSlash(stage), 0700); err != nil {
		return err
	}
	defer root.RemoveAll(filepath.FromSlash(stage))
	if err := write(stage); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := root.Lstat(filepath.FromSlash(dest)); err == nil {
		return ErrSkillExists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := root.Rename(filepath.FromSlash(stage), filepath.FromSlash(dest)); err != nil {
		return err
	}
	return fileops.SyncRootParent(root, filepath.FromSlash(dest))
}
