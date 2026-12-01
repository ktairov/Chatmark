package workspace

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"chatmark/internal/conversation"
)

func (s *Store) Branch(file File, messageID string) (File, error) {
	return s.BranchProtected(file, messageID, "")
}

func (s *Store) BranchProtected(file File, messageID, password string) (File, error) {
	return s.copyConversation(file, password, "chat-br", "Unlock the source and set a password for the branch", func(d conversation.Document) (conversation.Document, error) {
		return d.Branch(messageID)
	})
}

func (s *Store) CloneConversation(file File, title, password string) (File, error) {
	return s.copyConversation(file, password, "chat-or", "Unlock the source and set a password for the clone", func(d conversation.Document) (conversation.Document, error) {
		return d.Clone(title)
	})
}

func (s *Store) copyConversation(file File, password, prefix, passwordError string, copyDocument func(conversation.Document) (conversation.Document, error)) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.check(file)
	if err != nil {
		return File{}, err
	}
	protected := current.IsProtected()
	if protected {
		if !file.IsUnlocked() || password == "" {
			return File{}, errors.New(passwordError)
		}
		current, err = unlockWith(current, file.key)
		if err != nil {
			return File{}, err
		}
	}
	d, err := copyDocument(current.Document)
	if err != nil {
		return File{}, err
	}
	folder := filepath.ToSlash(filepath.Dir(file.Path))
	if folder == "." {
		folder = ""
	}
	d, err = d.Metadata(conversation.MetadataPatch{Folder: &folder})
	if err != nil {
		return File{}, err
	}
	var key []byte
	if protected {
		key, err = conversation.NewKey()
		if err != nil {
			return File{}, err
		}
		defer clear(key)
	}
	var assets []assetFile
	mapped := map[string]string{}
	changes := map[string]conversation.Message{}
	for _, m := range d.Messages {
		if len(m.Attachments) == 0 {
			continue
		}
		m.Attachments = slices.Clone(m.Attachments)
		for i, raw := range m.Attachments {
			var a Attachment
			if err := json.Unmarshal(raw, &a); err != nil {
				return File{}, err
			}
			if !a.Copied {
				continue
			}
			if target, ok := mapped[a.Path]; ok {
				a.Path = target
			} else {
				data, err := s.ReadAttachment(current, a)
				if err != nil {
					return File{}, err
				}
				if protected {
					sealed, err := conversation.SealAsset(d.Meta.ID, key, data)
					clear(data)
					if err != nil {
						return File{}, err
					}
					data = sealed
				}
				name := conversation.ID() + filepath.Ext(filepath.Base(a.Path))
				assets = append(assets, assetFile{name, data})
				target := filepath.ToSlash(filepath.Join(".chatmark", "assets", d.Meta.ID, name))
				mapped[a.Path] = target
				a.Path = target
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				return File{}, err
			}
			fields["path"], _ = json.Marshal(a.Path)
			m.Attachments[i], err = json.Marshal(fields)
			if err != nil {
				return File{}, err
			}
		}
		changes[m.ID] = m
	}
	if len(changes) > 0 {
		d, err = d.Update(nil, changes)
		if err != nil {
			return File{}, err
		}
	}
	d, err = d.WithAttachmentCount()
	if err != nil {
		return File{}, err
	}
	if protected {
		meta, err := conversation.WrapKey(d.Meta.ID, password, key)
		if err != nil {
			return File{}, err
		}
		d, err = conversation.SealDocument(d, key, meta)
		if err != nil {
			return File{}, err
		}
	}
	path := filepath.Join(filepath.FromSlash(folder), prefix+strings.ReplaceAll(d.Meta.ID, "-", "")+".md")
	full, err := s.safe(path)
	if err != nil {
		return File{}, err
	}
	dir, err := s.assetDir(d.Meta.ID)
	if err != nil {
		return File{}, err
	}
	cleanup, err := publishAssets(dir, assets)
	if err != nil {
		return File{}, err
	}
	if err = exclusiveFile(full, []byte(d.Raw)); err != nil {
		return File{}, errors.Join(err, cleanup())
	}
	return s.Read(path)
}
