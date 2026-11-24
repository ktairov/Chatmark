//go:build darwin || linux

package chatgptauth

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func owner(f *os.File, mode uint32) error {
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return err
	}
	if st.Uid != uint32(os.Geteuid()) || uint32(st.Mode)&unix.S_IFMT != mode {
		return errors.New("ChatGPT credentials require files owned by the current user")
	}
	if mode == unix.S_IFREG && (st.Nlink != 1 || uint32(st.Mode)&0077 != 0) {
		return errors.New("ChatGPT credentials require an owner-only file without hard links")
	}
	if mode == unix.S_IFDIR && uint32(st.Mode)&0022 != 0 {
		return errors.New("ChatGPT credentials require an owner-controlled directory")
	}
	return nil
}

func privateDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	fd, err := unix.Open(path, unix.O_DIRECTORY|unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	return owner(f, unix.S_IFDIR)
}

func privateFile(path string, flags int) (*os.File, error) {
	fd, err := unix.Open(path, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	if err := owner(f, unix.S_IFREG); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func tryLock(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return errLockBusy
	}
	return err
}

func replaceAuthFile(source, destination string) error {
	return os.Rename(source, destination)
}
