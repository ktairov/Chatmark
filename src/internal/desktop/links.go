package desktop

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"chatmark/internal/fileops"
	"chatmark/internal/localtools"
	"chatmark/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/markdown/parser"
)

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var messagePattern = regexp.MustCompile(`^[-\w:.]+$`)

type conversationLink struct{ ID, Path, Message string }

var bareConversationURL = regexp.MustCompile(`(?i)chatmark://conversation/[^\s\p{Z}<>()\[\]{}"'\x60«,»;!…–—]+`)

// Link references in prose while keeping Markdown destinations and code samples intact.
func linkifyConversations(source, label string) string {
	if !strings.Contains(source, "`") && !bareConversationURL.MatchString(source) {
		return source
	}
	doc := parser.New(parser.Default)
	doc.Set(source)
	var output strings.Builder
	copied := 0
	writeLink := func(start, end int, text, dest string) {
		output.WriteString(source[copied:start])
		output.WriteString("[" + text + "](" + dest + ")")
		copied = end
	}
	for i := 1; i < doc.Len(); i++ {
		linkEnd := 0
		for index, inline := range doc.Inlines(i) {
			if index < linkEnd || inline.Start < copied || inline.End > len(source) || inline.End <= inline.Start {
				continue
			}
			switch inline.Kind {
			case parser.Link, parser.Image:
				linkEnd = inline.Next
				if inline.Kind == parser.Link && inline.Auto {
					if link, err := parseConversationLink(inline.Dest); err == nil && link.ID != "" {
						writeLink(inline.Start, inline.End, label, inline.Dest)
					}
				}
			case parser.Code:
				if !strings.ContainsAny(inline.Text, ".:%") {
					continue
				}
				if link, err := parseConversationLink(inline.Text); err == nil {
					u, _ := url.Parse(inline.Text)
					text := source[inline.Start:inline.End]
					if link.ID != "" {
						text = label
					}
					writeLink(inline.Start, inline.End, text, u.String())
				}
			case parser.Text:
				text := source[inline.Start:inline.End]
				if !strings.Contains(text, "://") {
					continue
				}
				for _, match := range bareConversationURL.FindAllStringIndex(text, -1) {
					start := inline.Start + match[0]
					previous, _ := utf8.DecodeLastRuneInString(source[:start])
					if unicode.IsLetter(previous) || unicode.IsDigit(previous) || strings.ContainsRune("_./:@%#?&=+-", previous) {
						continue
					}
					dest := strings.TrimRight(text[match[0]:match[1]], ".:?")
					if _, err := parseConversationLink(dest); err == nil {
						writeLink(start, start+len(dest), label, dest)
					}
				}
			}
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
		if u.Host != "conversation" || u.RawQuery != "" || u.ForceQuery || u.User != nil || !uuidPattern.MatchString(strings.TrimPrefix(u.Path, "/")) {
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
	if a.chatNavigationBlocked() || a.store == nil {
		return
	}
	if path, ok := outputLinkPath(href); ok {
		a.downloadOutput(path, mygo.Dialog.Save)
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

func outputLinkPath(href string) (string, bool) {
	u, err := url.Parse(href)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil ||
		u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	path := strings.TrimPrefix(u.Path, "./")
	return path, strings.HasPrefix(path, "outputs/")
}

func (a *app) downloadOutput(path string, save func(mygo.SaveDialogOptions) (string, error)) {
	root := a.store.Root
	withBusy(a, nil, func() ([]byte, error) {
		return localtools.ReadOutput(root, path)
	}, func(data []byte, err error) {
		if err != nil {
			a.reportError("Downloading generated file", err)
			return
		}
		destination, err := save(mygo.SaveDialogOptions{Parent: a.win, DefaultPath: filepath.Base(path)})
		if err != nil {
			a.reportError("Downloading generated file", err)
			return
		}
		if destination == "" {
			return
		}
		withBusy(a, nil, func() (struct{}, error) {
			dir, err := os.OpenRoot(filepath.Dir(destination))
			if err != nil {
				return struct{}{}, err
			}
			defer dir.Close()
			return struct{}{}, fileops.Write(dir, filepath.Base(destination), data, 0600, false)
		}, func(_ struct{}, err error) {
			a.result("Downloading generated file", "File downloaded", err)
		})
	})
}

func (a *app) openLinkTarget(link conversationLink) {
	target := chatOpen{path: link.Path, id: link.ID, revealMessage: link.Message, showHidden: link.Message != ""}
	if link.ID != "" {
		for _, entry := range a.entries {
			if entry.ID == link.ID {
				target.path = entry.Path
				break
			}
		}
	}
	a.openChat(target)
}
