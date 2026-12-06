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
	d, err = s.prepareImport(d)
	if err != nil {
		return File{}, err
	}
	dir, err := s.assetDir(d.Meta.ID)
	if err != nil {
		return File{}, err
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
		for i := range assets {
			read := assets[i].read
			assets[i].read = func() ([]byte, error) {
				data, err := read()
				if err != nil {
					return nil, err
				}
				if !encryptedAsset(data) {
					clear(data)
					return nil, errors.New("Encrypted import contains an unencrypted copied attachment")
				}
				return data, nil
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
	relativeAssets, err := filepath.Rel(s.Root, dir)
	if err != nil {
		return File{}, err
	}
	if s.transferReady != nil {
		s.transferReady()
	}
	prepared, err := stageAssets(root, relativeAssets, assets)
	if err != nil {
		return File{}, err
	}
	defer prepared.Close()
	document, err := fileops.Stage(root, filepath.Join(parent, "import-document"), []byte(d.Raw), 0600)
	if err != nil {
		return File{}, err
	}
	defer root.Remove(document)
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, scanErr := s.ListAll()
	if scanErr != nil {
		return File{}, scanErr
	}
	for _, entry := range entries {
		if entry.ID == d.Meta.ID {
			return File{}, errors.New("A conversation with this ID already exists")
		}
	}
	path, err := s.conversationPath(parent, d.Meta, "")
	if err != nil {
		return File{}, err
	}
	if _, err := s.safe(path); err != nil {
		return File{}, err
	}
	cleanup, err := prepared.publish()
	if err != nil {
		return File{}, err
	}
	if err := fileops.Publish(root, document, path, true); err != nil {
		return File{}, errors.Join(err, cleanup())
	}
	return s.Read(path)
}

func (s *Store) prepareImport(d conversation.Document) (conversation.Document, error) {
	var err error
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, listErr := s.ListAll()
	for _, entry := range entries {
		if entry.ID == d.Meta.ID {
			return d, errors.New("A conversation with this ID already exists")
		}
	}
	// Refuse a duplicate even if its message body cannot be parsed.
	if listErr != nil {
		return d, listErr
	}
	if len(d.Meta.Tasks) > 0 {
		ids := map[string]bool{}
		for _, entry := range entries {
			if !entry.HasTasks {
				continue
			}
			existing, err := s.Read(entry.Path)
			if err != nil {
				return d, err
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
			return d, err
		}
	}
	return d, nil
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
	doc, assets, closeAssets, err := s.exportSnapshot(file, decrypted)
	if err != nil {
		return "", err
	}
	defer closeAssets()
	if s.transferReady != nil {
		s.transferReady()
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
