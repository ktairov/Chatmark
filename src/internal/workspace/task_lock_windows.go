package workspace

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func tryTaskLock(file *os.File, shared bool) error {
	mode := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if !shared {
		mode |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	var overlap windows.Overlapped
	err := windows.LockFileEx(windows.Handle(file.Fd()), mode, 0, 1, 0, &overlap)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrTaskBusy
	}
	return err
}
