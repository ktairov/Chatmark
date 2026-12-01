package workspace

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"chatmark/internal/conversation"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

var uuidFilenameID = regexp.MustCompile(`^(?:[0-9a-f]{32}|[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12})$`)

func filenameSlug(title string) string {
	var slug strings.Builder
	separator, count := false, 0
	for _, ch := range cases.Lower(language.Und).String(title) {
		if unicode.IsLetter(ch) || unicode.IsNumber(ch) || unicode.Is(unicode.Other_Alphabetic, ch) {
			if separator {
				slug.WriteByte('_')
				count++
				if count == 12 {
					break
				}
			}
			slug.WriteRune(ch)
			count++
			if count == 12 {
				break
			}
			separator = false
		} else if count > 0 {
			separator = true
		}
	}
	return strings.TrimSuffix(slug.String(), "_")
}

func filenameID(id string) string {
	uuid := strings.ToLower(id)
	if inner, ok := strings.CutPrefix(uuid, "urn:uuid:"); ok && len(inner) == 36 {
		uuid = inner
	} else if len(uuid) == 38 && uuid[0] == '{' && uuid[37] == '}' {
		uuid = uuid[1:37]
	}
	if uuidFilenameID.MatchString(uuid) {
		return strings.ReplaceAll(uuid, "-", "")
	}
	return hex.EncodeToString([]byte(id))
}

func (s *Store) conversationPath(folder string, meta conversation.Meta, current string) (string, error) {
	directory, err := s.safe(filepath.Clean(folder))
	if err != nil {
		return "", err
	}
	slug := filenameSlug(meta.Title)
	if slug == "" {
		slug = "untitled"
	}
	kind := "-or"
	if meta.ParentID != nil {
		kind = "-br"
	}
	id := filenameID(meta.ID)
	for length := 5; length <= max(5, len(id)); length++ {
		name := slug + kind + id[max(0, len(id)-length):] + ".md"
		candidate := filepath.Join(folder, name)
		if candidate == current {
			return candidate, nil
		}
		if _, err := os.Lstat(filepath.Join(directory, name)); errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", errors.New("No unique filename is available for this conversation")
}
