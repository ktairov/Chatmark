package localtools

import (
	"context"
	_ "embed"
	"errors"
	"io/fs"
)

//go:embed compact.md
var compactSkill string

// InstallWorkspaceSkills adds Compact once, respecting later edits and removals.
func InstallWorkspaceSkills(root string) error {
	s, err := Open(root, "")
	if err != nil {
		return err
	}
	defer s.Close()
	const marker = ".chatmark/skills/.compact-installed"
	if _, err := s.root.Lstat(marker); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, file := range []struct{ path, content string }{
		{skillBase + "/compact/SKILL.md", compactSkill},
		{marker, ""},
	} {
		err := s.atomicText(context.Background(), file.path, file.content, true)
		if err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return nil
}
