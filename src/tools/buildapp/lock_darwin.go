package main

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func buildLock() (*os.File, error) {
	file, err := os.OpenFile(".native-build.lock", os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errors.New("Another native build is in progress")
		}
		return nil, err
	}
	return file, nil
}
