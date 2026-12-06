package workspace

import (
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"chatmark/internal/conversation"
	"chatmark/internal/fileops"
)

type assetDigest struct {
	sum  [sha256.Size]byte
	size int64
}

func assetMatches(root *os.Root, name string, digest assetDigest) bool {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() != digest.size {
		return false
	}
	file, err := root.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, digest.size+1))
	return err == nil && n == digest.size && string(hash.Sum(nil)) == string(digest.sum[:])
}

// publishAssets stages every source before touching the destination. Matching
// files are reusable after a crash; cleanup owns only newly published files.
type stagedAssets struct {
	root       *os.Root
	dir, stage string
	digests    map[string]assetDigest
	existing   map[string]fs.FileInfo
	directory  fs.FileInfo
}

func (p *stagedAssets) Close() {
	if p.stage != "" {
		p.root.RemoveAll(p.stage)
	}
}

func publishAssets(root *os.Root, dir string, assets []assetFile) (func() error, error) {
	prepared, err := stageAssets(root, dir, assets)
	if err != nil {
		return nil, err
	}
	defer prepared.Close()
	return prepared.publish()
}

func stageAssets(root *os.Root, dir string, assets []assetFile) (*stagedAssets, error) {
	if len(assets) == 0 {
		return &stagedAssets{root: root, dir: dir}, nil
	}
	if err := fileops.MkdirAllRoot(root, filepath.Dir(dir), 0700); err != nil {
		return nil, err
	}
	stage := filepath.Join(filepath.Dir(dir), ".chatmark-assets-"+conversation.ID())
	if err := root.Mkdir(stage, 0700); err != nil {
		return nil, err
	}
	prepared := &stagedAssets{root: root, dir: dir, stage: stage}
	ready := false
	defer func() {
		if !ready {
			prepared.Close()
		}
	}()
	digests := map[string]assetDigest{}
	total := 0
	for _, asset := range assets {
		if !filepath.IsLocal(asset.name) || filepath.Base(asset.name) != asset.name || asset.name == "." {
			return nil, errors.New("Invalid attachment filename")
		}
		if _, exists := digests[asset.name]; exists {
			return nil, errors.New("Duplicate attachment filename")
		}
		data, err := asset.read()
		total += len(data)
		if err == nil && total > 128<<20 {
			err = errors.New("Copied attachments exceed 128 MiB")
		}
		if err == nil {
			digests[asset.name] = assetDigest{sha256.Sum256(data), int64(len(data))}
			err = fileops.Write(root, filepath.Join(stage, asset.name), data, 0600, true)
		}
		clear(data)
		if err != nil {
			return nil, err
		}
	}
	prepared.digests = digests
	prepared.existing = map[string]fs.FileInfo{}
	info, err := root.Lstat(dir)
	if err == nil {
		if !info.IsDir() {
			return nil, errors.New("Attachment destination must be an ordinary directory")
		}
		prepared.directory = info
		target, err := root.OpenRoot(dir)
		if err != nil {
			return nil, err
		}
		defer target.Close()
		for name, digest := range digests {
			info, err := target.Lstat(name)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil || !assetMatches(target, name, digest) {
				return nil, errors.New("Existing attachments conflict with the imported or exported files")
			}
			prepared.existing[name] = info
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ready = true
	return prepared, nil
}

func (p *stagedAssets) publish() (func() error, error) {
	noop := func() error { return nil }
	root, dir, stage, digests := p.root, p.dir, p.stage, p.digests
	if len(digests) == 0 {
		return noop, nil
	}
	current, err := root.Lstat(dir)
	if p.directory != nil {
		if err != nil || !os.SameFile(p.directory, current) {
			return noop, errors.New("Attachment destination changed; retry the transfer")
		}
	} else if err == nil {
		return noop, errors.New("Attachment destination appeared; retry the transfer")
	}
	mkdirErr := root.Mkdir(dir, 0700)
	createdDir := mkdirErr == nil
	if mkdirErr != nil && !errors.Is(mkdirErr, os.ErrExist) {
		return noop, mkdirErr
	}
	info, err := root.Lstat(dir)
	if err != nil || !info.IsDir() {
		return noop, errors.New("Attachment destination must be an ordinary directory")
	}
	if createdDir {
		if err := fileops.SyncRootParent(root, dir); err != nil {
			return noop, err
		}
	}
	target, err := root.OpenRoot(dir)
	if err != nil {
		return noop, err
	}
	defer target.Close()
	opened, err := target.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		return noop, errors.New("Attachment destination changed on disk")
	}
	created := map[string]fs.FileInfo{}
	cleanup := func() error {
		current, err := root.Lstat(dir)
		if err != nil || !os.SameFile(info, current) {
			return errors.New("Attachment rollback refused a replaced directory")
		}
		rollback, err := root.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer rollback.Close()
		opened, err := rollback.Stat(".")
		if err != nil || !os.SameFile(info, opened) {
			return errors.New("Attachment rollback refused a replaced directory")
		}
		var problems []error
		for name, owned := range created {
			now, err := rollback.Lstat(name)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil || !os.SameFile(owned, now) || !assetMatches(rollback, name, digests[name]) {
				problems = append(problems, errors.New("Attachment rollback preserved an externally changed file"))
				continue
			}
			problems = append(problems, rollback.Remove(name))
		}
		problems = append(problems, fileops.SyncRootParent(rollback, "file"))
		if err := errors.Join(problems...); err != nil {
			return err
		}
		if createdDir {
			if err := root.Remove(dir); err != nil { // Never recursively delete a destination.
				return err
			}
			return fileops.SyncRootParent(root, dir)
		}
		return nil
	}
	fail := func(err error) (func() error, error) {
		return noop, errors.Join(err, cleanup())
	}

	for name := range digests {
		if previous, exists := p.existing[name]; exists {
			now, err := target.Lstat(name)
			if err != nil || !os.SameFile(previous, now) || previous.Size() != now.Size() || !previous.ModTime().Equal(now.ModTime()) {
				return fail(errors.New("Existing attachment changed; retry the transfer"))
			}
			continue
		}
		if err := root.Link(filepath.Join(stage, name), filepath.Join(dir, name)); err != nil {
			return fail(err)
		}
		created[name], err = target.Lstat(name)
		if err != nil {
			return fail(err)
		}
	}
	if err := fileops.SyncRootParent(root, filepath.Join(dir, "file")); err != nil {
		return fail(err)
	}
	return cleanup, nil
}
