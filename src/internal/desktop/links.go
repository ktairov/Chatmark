package desktop

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
)

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var messagePattern = regexp.MustCompile(`^[-\w:.]+$`)

type conversationLink struct{ ID, Path, Message string }

// Link inline-code references emitted by models without changing fenced code
// samples or nesting links inside an existing Markdown link.
func linkifyConversations(source string) string {
	if !strings.Contains(source, "`") {
		return source
	}
	var output strings.Builder
	offset, copied := 0, 0
	fence := byte(0)
	width := 0
	for line := range strings.SplitAfterSeq(source, "\n") {
		lineStart := offset
		offset += len(line)
		trim := strings.TrimLeft(line, " ")
		if len(line)-len(trim) <= 3 && len(trim) >= 3 && (trim[0] == '`' || trim[0] == '~') {
			n := 0
			for n < len(trim) && trim[n] == trim[0] {
				n++
			}
			if n >= 3 {
				if fence == 0 {
					fence, width = trim[0], n
				} else if fence == trim[0] && n >= width && strings.TrimSpace(trim[n:]) == "" {
					fence = 0
				}
				continue
			}
		}
		if fence != 0 {
			continue
		}
		depth := 0
		for i := 0; i < len(line); {
			if line[i] == '\\' && i+1 < len(line) {
				i += 2
				continue
			}
			if line[i] == '[' {
				depth++
			}
			if line[i] == ']' && depth > 0 {
				depth--
			}
			if line[i] == '`' {
				n := 1
				for i+n < len(line) && line[i+n] == '`' {
					n++
				}
				delim := line[i : i+n]
				end := strings.Index(line[i+n:], delim)
				if end >= 0 {
					end += i + n
					candidate := line[i+n : end]
					span := line[i : end+n]
					if depth == 0 && strings.ContainsAny(candidate, ".:%") {
						if _, err := parseConversationLink(candidate); err == nil {
							u, _ := url.Parse(candidate)
							output.WriteString(source[copied : lineStart+i])
							output.WriteString("[" + span + "](" + u.String() + ")")
							copied = lineStart + end + n
						}
					}
					i = end + n
					continue
				}
			}
			i++
		}
	}
	if copied == 0 {
		return source
	}
	output.WriteString(source[copied:])
	return output.String()
}

func parseConversationLink(href string) (conversationLink, error) {
	u, err := url.Parse(href)
	if err != nil {
		return conversationLink{}, err
	}
	link := conversationLink{Message: u.Fragment}
	if len(link.Message) > 200 || link.Message != "" && !messagePattern.MatchString(link.Message) {
		return link, errors.New("Invalid message link")
	}
	if strings.EqualFold(u.Scheme, "chatmark") {
		if u.Host != "conversation" || u.RawQuery != "" || u.User != nil || !uuidPattern.MatchString(strings.TrimPrefix(u.Path, "/")) {
			return link, errors.New("Invalid conversation link")
		}
		link.ID = strings.TrimPrefix(u.Path, "/")
		return link, nil
	}
	if u.Scheme != "" || u.Host != "" || u.RawQuery != "" || u.ForceQuery || strings.HasPrefix(href, "//") {
		return link, errors.New("Not an internal conversation link")
	}
	path := strings.TrimPrefix(u.Path, "./")
	if len(path) > 1024 || !strings.HasSuffix(path, ".md") || strings.ContainsAny(path, "\\?#") || strings.ContainsFunc(path, unicode.IsControl) {
		return link, errors.New("Invalid conversation path")
	}
	if err := workspace.ValidateFolder(path); err != nil {
		if !strings.HasPrefix(path, ".chatmark/archive/") || workspace.ValidateFolder(strings.TrimPrefix(path, ".chatmark/archive/")) != nil {
			return link, err
		}
	}
	link.Path = path
	return link, nil
}

func (a *app) followLink(href string) {
	if a.protectedDraftBlocksNavigation() {
		return
	}
	if a.navigationBlocked() || a.store == nil {
		return
	}
	link, err := parseConversationLink(href)
	if err != nil {
		u, parseErr := url.Parse(href)
		if parseErr == nil && (u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "mailto") {
			a.status = ""
			if err := mygo.Shell.OpenExternal(href); err != nil {
				a.reportProblem(err.Error())
			}
			return
		}
		a.reportProblem(err.Error())
		return
	}
	a.openLinkTarget(link)
}

func (a *app) openLinkTarget(link conversationLink) {
	a.keepDraft()
	a.busy = true
	s := a.store
	go func() {
		var f workspace.File
		var err error
		if link.ID != "" {
			f, err = s.Find(link.ID)
		} else {
			f, err = s.Read(link.Path)
		}
		if err == nil && link.Message != "" && !f.Document.Meta.Encrypted {
			found := false
			for _, m := range f.Document.Messages {
				if m.ID == link.Message {
					found = true
				}
			}
			if !found {
				err = errors.New("Linked message is hidden or no longer exists")
			}
		}
		a.update(func() {
			a.busy = false
			if err != nil {
				a.reportProblem(err.Error())
				return
			}
			a.file = &f
			a.pendingAttachments = nil
			a.assetPreview = nil
			a.draft = a.drafts[a.key()]
			a.showArchive = f.Document.Meta.Archived
			if !a.showArchive {
				a.activeFolder = folderFor(f.Path)
			}
			a.revealMessage = link.Message
			a.selectedMessages = nil
			a.showHidden = link.Message != ""
			a.selectChatModel()
			a.persistSession()
			a.status = "Conversation opened"
		})
	}()
}
