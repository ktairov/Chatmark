package tasks

import (
	"sync"

	"github.com/ebitengine/purego"
)

var systemReady = sync.OnceValue(loadReadiness)

func Ready() bool { return systemReady()() }

func loadReadiness() func() bool {
	unavailable := func() bool { return false }
	libraries := make(map[string]uintptr)
	for _, name := range []string{"IOKit", "CoreFoundation", "SystemConfiguration"} {
		lib, err := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			return unavailable
		}
		libraries[name] = lib
	}
	var matching func(string) uintptr
	var getService func(uint32, uintptr) uint32
	var ioRelease func(uint32) int32
	var property func(uint32, uintptr, uintptr, uint32) uintptr
	var cfString func(uintptr, string, uint32) uintptr
	var cfRelease func(uintptr)
	var typeID func(uintptr) uint64
	var numberID func() uint64
	var numberValue func(uintptr, int32, *int64) bool
	var reachability func(uintptr, *[28]byte) uintptr
	var flags func(uintptr, *uint32) bool
	symbols := []struct {
		lib, name string
		out       any
	}{
		{"IOKit", "IOServiceMatching", &matching},
		{"IOKit", "IOServiceGetMatchingService", &getService},
		{"IOKit", "IOObjectRelease", &ioRelease},
		{"IOKit", "IORegistryEntryCreateCFProperty", &property},
		{"CoreFoundation", "CFStringCreateWithCString", &cfString},
		{"CoreFoundation", "CFRelease", &cfRelease},
		{"CoreFoundation", "CFGetTypeID", &typeID},
		{"CoreFoundation", "CFNumberGetTypeID", &numberID},
		{"CoreFoundation", "CFNumberGetValue", &numberValue},
		{"SystemConfiguration", "SCNetworkReachabilityCreateWithAddress", &reachability},
		{"SystemConfiguration", "SCNetworkReachabilityGetFlags", &flags},
	}
	for _, symbol := range symbols {
		addr, err := purego.Dlsym(libraries[symbol.lib], symbol.name)
		if err != nil {
			return unavailable
		}
		purego.RegisterFunc(symbol.out, addr)
	}
	return func() bool {
		service := getService(0, matching("IOPMrootDomain"))
		if service == 0 {
			return false
		}
		defer ioRelease(service)
		const utf8Encoding = 0x08000100
		key := cfString(0, "System Capabilities", utf8Encoding)
		if key == 0 {
			return false
		}
		defer cfRelease(key)
		value := property(service, key, 0, 0)
		if value == 0 {
			return false
		}
		defer cfRelease(value)
		const int64Type, fullWake = 4, 0x01 | 0x02 // kCFNumberSInt64Type and CPU/graphics capabilities.
		var caps int64
		if typeID(value) != numberID() || !numberValue(value, int64Type, &caps) || caps&fullWake != fullWake {
			return false
		}
		const reachable, connectionRequired = 1 << 1, 1 << 2
		for _, address := range [][28]byte{{16, 2}, {28, 30}} { // sockaddr_in and sockaddr_in6.
			target := reachability(0, &address)
			if target == 0 {
				continue
			}
			var state uint32
			available := flags(target, &state)
			cfRelease(target)
			if available && state&reachable != 0 && state&connectionRequired == 0 {
				return true
			}
		}
		return false
	}
}
