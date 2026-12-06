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
func publishAssets(root *os.Root, dir string, assets []assetFile) (func() error, error) {
	noop := func() error { return nil }
	if len(assets) == 0 {
		return noop, nil
	}
	if err := fileops.MkdirAllRoot(root, filepath.Dir(dir), 0700); err != nil {
		return noop, err
	}
	stage := filepath.Join(filepath.Dir(dir), ".chatmark-assets-"+conversation.ID())
	if err := root.Mkdir(stage, 0700); err != nil {
		return noop, err
	}
	defer root.RemoveAll(stage)
	digests := map[string]assetDigest{}
	total := 0
	for _, asset := range assets {
		if !filepath.IsLocal(asset.name) || filepath.Base(asset.name) != asset.name || asset.name == "." {
			return noop, errors.New("Invalid attachment filename")
		}
		if _, exists := digests[asset.name]; exists {
			return noop, errors.New("Duplicate attachment filename")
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
			return noop, err
		}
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
	listing, err := target.Open(".")
	if err != nil {
		return fail(err)
	}
	entries, err := listing.ReadDir(-1)
	listing.Close()
	if err != nil {
		return fail(err)
	}
	for _, entry := range entries {
		digest, expected := digests[entry.Name()]
		// Older exports and user-added files may share this directory. They
		// remain outside this publication's ownership and must be preserved.
		if expected && !assetMatches(target, entry.Name(), digest) {
			return fail(errors.New("Existing attachments conflict with the imported or exported files"))
		}
	}
	for name, digest := range digests {
		if assetMatches(target, name, digest) {
			continue
		}
		staged, err := root.Open(filepath.Join(stage, name))
		if err != nil {
			return fail(err)
		}
		data, err := io.ReadAll(io.LimitReader(staged, digest.size+1))
		staged.Close()
		if err == nil && (int64(len(data)) != digest.size || sha256.Sum256(data) != digest.sum) {
			err = errors.New("Staged attachment changed on disk")
		}
		if err == nil {
			err = fileops.Write(target, name, data, 0600, true)
		}
		clear(data)
		if errors.Is(err, os.ErrExist) && assetMatches(target, name, digest) {
			continue
		}
		if err != nil {
			return fail(err)
		}
		created[name], err = target.Lstat(name)
		if err != nil {
			return fail(err)
		}
	}
	return cleanup, nil
}
