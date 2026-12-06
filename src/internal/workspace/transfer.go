package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"chatmark/internal/conversation"
	"chatmark/internal/fileops"
)

func (s *Store) Import(source string) (File, error) {
	info, err := os.Lstat(source)
	if err != nil {
		return File{}, err
	}
	if !info.Mode().IsRegular() {
		return File{}, errors.New("Import source must be a regular file")
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return File{}, err
	}
	d, err := conversation.Parse(string(data))
	if err != nil {
		return File{}, err
	}
	if d.Meta.ProtectionPending {
		return File{}, errors.New("Finish protecting attachments in the source workspace before importing")
	}
	if len(d.Meta.Tasks) > 0 {
		if d.Meta.Encrypted {
			return File{}, errors.New("Encrypted conversations cannot contain scheduled tasks")
		}
		lock, err := s.taskLock(".workspace.lock", false)
		if err != nil {
			return File{}, err
		}
		defer lock.Close()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.assetDir(d.Meta.ID)
	if err != nil {
		return File{}, err
	}
	entries, listErr := s.ListAll()
	for _, entry := range entries {
		if entry.ID == d.Meta.ID {
			return File{}, errors.New("A conversation with this ID already exists")
		}
	}
	// Refuse a duplicate even if its message body cannot be parsed.
	if listErr != nil {
		return File{}, listErr
	}
	if len(d.Meta.Tasks) > 0 {
		ids := map[string]bool{}
		for _, entry := range entries {
			if !entry.HasTasks {
				continue
			}
			existing, err := s.Read(entry.Path)
			if err != nil {
				return File{}, err
			}
			for _, node := range existing.Document.Meta.Tasks {
				var task struct{ ID string }
				if node.Decode(&task) == nil && task.ID != "" {
					ids[strings.ToLower(task.ID)] = true
				}
			}
		}
		d, err = d.PauseImportedTasks(ids)
		if err != nil {
			return File{}, err
		}
	}
	sourceDir, err := filepath.EvalSymlinks(filepath.Dir(source))
	if err != nil {
		return File{}, err
	}
	var assets []assetFile
	for _, candidate := range importDirectories(sourceDir, d.Meta.ID) {
		info, err := os.Lstat(candidate)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return File{}, err
		}
		if !info.IsDir() {
			return File{}, errors.New("Invalid attachment directory")
		}
		canonical, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			return File{}, err
		}
		if canonical != candidate {
			return File{}, errors.New("Attachment directories cannot be symbolic links")
		}
		assets, err = assetFiles(candidate)
		if err != nil {
			return File{}, err
		}
		break
	}
	if d.Meta.Encrypted {
		for _, asset := range assets {
			data, err := asset.read()
			if err != nil {
				return File{}, err
			}
			sealed := encryptedAsset(data)
			clear(data)
			if !sealed {
				return File{}, errors.New("Encrypted import contains an unencrypted copied attachment")
			}
		}
	}
	folder := ""
	d, err = d.Metadata(conversation.MetadataPatch{Folder: &folder})
	if err != nil {
		return File{}, err
	}
	parent := ""
	if d.Meta.Archived {
		parent = filepath.Join(".chatmark", "archive")
	}
	root, err := s.openRoot()
	if err != nil {
		return File{}, err
	}
	defer root.Close()
	for _, service := range []string{filepath.Join(".chatmark", "archive"), filepath.Join(".chatmark", "assets")} {
		_, err := s.safe(service)
		if err != nil {
			return File{}, err
		}
		if err = fileops.MkdirAllRoot(root, service, 0700); err != nil {
			return File{}, err
		}
	}
	path, err := s.conversationPath(parent, d.Meta, "")
	if err != nil {
		return File{}, err
	}
	_, err = s.safe(path)
	if err != nil {
		return File{}, err
	}
	relativeAssets, err := filepath.Rel(s.Root, dir)
	if err != nil {
		return File{}, err
	}
	cleanup, err := publishAssets(root, relativeAssets, assets)
	if err != nil {
		return File{}, err
	}
	if err = fileops.Write(root, path, []byte(d.Raw), 0600, true); err != nil {
		return File{}, errors.Join(err, cleanup())
	}
	return s.Read(path)
}

func importDirectories(dir, id string) []string {
	result := []string{filepath.Join(dir, "assets", id)}
	for {
		result = append(result, filepath.Join(dir, ".chatmark", "assets", id))
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return result
}

func (s *Store) Export(file File, directory string, decrypted bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	disk, err := s.check(file)
	if err != nil {
		return "", err
	}
	doc := disk.Document
	if doc.Meta.ProtectionPending {
		return "", errors.New("Unlock the conversation to finish protecting its attachments")
	}
	if decrypted && disk.IsProtected() {
		if !file.IsUnlocked() {
			return "", errors.New("Unlock before exporting a decrypted copy")
		}
		view, err := unlockWith(disk, file.key)
		if err != nil {
			return "", err
		}
		doc = view.Document
	}
	assets, err := s.assets(doc.Meta.ID)
	if err != nil {
		return "", err
	}
	if disk.IsProtected() {
		for i := range assets {
			read := assets[i].read
			assets[i].read = func() ([]byte, error) {
				data, err := read()
				if err != nil {
					return nil, err
				}
				if decrypted {
					defer clear(data)
					return openExistingAsset(doc.Meta.ID, file.key, data)
				}
				if !encryptedAsset(data) {
					clear(data)
					return nil, errors.New("Encrypted export would include an unencrypted copied attachment")
				}
				return data, nil
			}
		}
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(directory)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("Choose an existing export folder")
	}
	parent := filepath.Join(directory, "assets")
	if info, err := os.Lstat(parent); err == nil && !info.IsDir() {
		return "", errors.New("Invalid export assets directory")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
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
	cleanup, err := publishAssets(root, filepath.Join("assets", doc.Meta.ID), assets)
	if err != nil {
		return "", err
	}
	name := filepath.Base(file.Path)
	target := filepath.Join(directory, name)
	err = fileops.Write(root, filepath.Base(target), []byte(doc.Raw), 0600, true)
	if errors.Is(err, os.ErrExist) {
		target = filepath.Join(directory, strings.TrimSuffix(name, filepath.Ext(name))+"-"+conversation.ID()+".md")
		err = fileops.Write(root, filepath.Base(target), []byte(doc.Raw), 0600, true)
	}
	if err != nil {
		return "", errors.Join(err, cleanup())
	}
	return target, nil
}
