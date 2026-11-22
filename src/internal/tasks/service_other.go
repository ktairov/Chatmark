//go:build !darwin

package tasks

const serviceUnavailable, serviceEnabled = -1, 1

func bundledSchedulerStatus() int               { return serviceUnavailable }
func updateBundledScheduler(enabled bool) error { return nil }
