//go:build !windows

package fileops

import "os"

func SyncDirectory(dir *os.File) error { return dir.Sync() }
