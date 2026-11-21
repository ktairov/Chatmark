//go:build !darwin && !linux && !windows

package localtools

import (
	"errors"
	"os"
)

func tryLock(*os.File) error { return errors.New("Memory writes are unavailable on this platform") }
