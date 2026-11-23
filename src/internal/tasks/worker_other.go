//go:build !darwin && !linux

package tasks

import "os/exec"

func detachScheduledWorker(_ *exec.Cmd) {}
