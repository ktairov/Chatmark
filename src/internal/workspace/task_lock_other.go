//go:build !darwin && !linux && !windows

package workspace

import (
	"errors"
	"os"
)

func tryTaskLock(*os.File, bool) error {
	return errors.New("Task locks are unavailable on this platform")
}
