//go:build !darwin

package tasks

const serviceUnavailable, serviceEnabled, serviceRequiresApproval = -1, 1, 2

func bundledSchedulerStatus() int                        { return serviceUnavailable }
func updateBundledScheduler(enabled, replace bool) error { return nil }
