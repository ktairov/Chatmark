//go:build darwin || linux

package workspace

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func tryTaskLock(file *os.File, shared bool) error {
	mode := unix.LOCK_EX
	if shared {
		mode = unix.LOCK_SH
	}
	err := unix.Flock(int(file.Fd()), mode|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return ErrTaskBusy
	}
	return err
}
