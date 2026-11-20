#import <Foundation/Foundation.h>
#import <IOKit/IOKitLib.h>
#import <IOKit/pwr_mgt/IOPM.h>
#import <Network/Network.h>
#include <stdatomic.h>

// Read current capabilities, not the last wake reason or the display's brightness.
// Missing/changed registry properties defer execution rather than guessing awake.
int chatmark_scheduler_readiness(void) {
    if (@available(macOS 10.14, *)) {
        io_service_t root = IOServiceGetMatchingService(MACH_PORT_NULL, IOServiceMatching("IOPMrootDomain"));
        if (!root) return 0;
        CFTypeRef value = IORegistryEntryCreateCFProperty(root, CFSTR("System Capabilities"), kCFAllocatorDefault, 0);
        IOObjectRelease(root);
        int64_t capabilities = 0;
        bool valid = value && CFGetTypeID(value) == CFNumberGetTypeID()
            && CFNumberGetValue((CFNumberRef)value, kCFNumberSInt64Type, &capabilities);
        if (value) CFRelease(value);
        const int64_t fullWake = kIOPMSystemCapabilityCPU | kIOPMSystemCapabilityGraphics;
        if (!valid || (capabilities & fullWake) != fullWake) return 0;

        // Default-route reachability is a local preflight, not a provider/DNS request
        // or a guarantee that a particular service is reachable.
        nw_path_monitor_t monitor = nw_path_monitor_create();
        if (!monitor) return 0;
        dispatch_semaphore_t completed = dispatch_semaphore_create(0);
        __block atomic_bool connected = false;
        nw_path_monitor_set_update_handler(monitor, ^(nw_path_t path) {
            atomic_store(&connected, nw_path_get_status(path) == nw_path_status_satisfied);
            dispatch_semaphore_signal(completed);
        });
        nw_path_monitor_set_queue(monitor, dispatch_queue_create("com.chatmark.scheduler.readiness", DISPATCH_QUEUE_SERIAL));
        nw_path_monitor_start(monitor);
        bool received = dispatch_semaphore_wait(completed, dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC)) == 0;
        nw_path_monitor_cancel(monitor);
        return received && atomic_load(&connected);
    }
    return 0;
}
