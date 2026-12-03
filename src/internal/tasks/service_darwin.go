package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const (
	serviceUnavailable      = -1
	serviceEnabled          = 1
	serviceRequiresApproval = 2
)

var serviceClass = sync.OnceValue(func() objc.Class {
	_, _ = purego.Dlopen("/System/Library/Frameworks/ServiceManagement.framework/ServiceManagement", purego.RTLD_NOW|purego.RTLD_LOCAL)
	return objc.GetClass("SMAppService")
})

func bundledScheduler() objc.ID {
	executable, err := os.Executable()
	if err != nil || filepath.Base(filepath.Dir(executable)) != "MacOS" {
		return 0
	}
	contents := filepath.Dir(filepath.Dir(executable))
	name := bundledLabel + ".plist"
	if _, err := os.Stat(filepath.Join(contents, "Library", "LaunchAgents", name)); err != nil || serviceClass() == 0 {
		return 0
	}
	plist := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), name)
	return objc.ID(serviceClass()).Send(objc.RegisterName("agentServiceWithPlistName:"), plist)
}

func withScheduler(fn func(objc.ID) int) int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	if service := bundledScheduler(); service != 0 {
		return fn(service)
	}
	return serviceUnavailable
}

func bundledSchedulerStatus() int {
	return withScheduler(func(service objc.ID) int { return int(service.Send(objc.RegisterName("status"))) })
}

func updateBundledScheduler(enabled, replace bool) error {
	result := withScheduler(func(service objc.ID) int {
		status := int(service.Send(objc.RegisterName("status")))
		registered := status == serviceEnabled || status == serviceRequiresApproval
		if registered && enabled && !replace {
			return 0
		}
		if registered || replace {
			unregistered := objc.Send[bool](service, objc.RegisterName("unregisterAndReturnError:"), uintptr(0))
			if !unregistered && registered && enabled {
				return 1
			}
			// A stale job can still be present after SMAppService loses its
			// association with the previous build.
			if _, loaded := schedulerJob(bundledLabel); loaded {
				_, domain, err := launchAgent()
				if err != nil || launchctl("bootout", domain+"/"+bundledLabel) != nil {
					if _, loaded := schedulerJob(bundledLabel); loaded {
						return 1
					}
				}
			}
			if !unregistered && registered && int(service.Send(objc.RegisterName("status"))) == serviceRequiresApproval {
				return 1
			}
		}
		if !enabled || objc.Send[bool](service, objc.RegisterName("registerAndReturnError:"), uintptr(0)) {
			return 0
		}
		return 1
	})
	if result != 0 {
		return errors.New("Cannot update Chatmark background scheduling in System Settings")
	}
	return nil
}
