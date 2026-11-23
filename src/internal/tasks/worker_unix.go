//go:build darwin || linux

package tasks

import (
	"os/exec"
	"syscall"
)

func detachScheduledWorker(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
