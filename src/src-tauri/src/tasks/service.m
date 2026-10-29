#import <Foundation/Foundation.h>
#import <ServiceManagement/ServiceManagement.h>
#include <stdio.h>
#include <stdbool.h>

// Keep the Objective-C boundary small; all scheduling and storage stay in Rust.
int chatmark_scheduler_service_status(void) {
    @autoreleasepool {
        if (@available(macOS 13.0, *)) {
            return (int)[SMAppService agentServiceWithPlistName:@"com.chatmark.scheduler.plist"].status;
        }
        return -1;
    }
}

int chatmark_scheduler_service_update(bool enabled, bool replace, char *message, size_t capacity) {
    @autoreleasepool {
        if (@available(macOS 13.0, *)) {
            SMAppService *service = [SMAppService agentServiceWithPlistName:@"com.chatmark.scheduler.plist"];
            NSError *error = nil;
            if (service.status == SMAppServiceStatusEnabled || service.status == SMAppServiceStatusRequiresApproval) {
                if (enabled && !replace) return 0;
                if (![service unregisterAndReturnError:&error]) {
                    snprintf(message, capacity, "%s", error.localizedDescription.UTF8String ?: "Cannot unregister scheduler");
                    return 1;
                }
            }
            if (enabled && ![service registerAndReturnError:&error]) {
                snprintf(message, capacity, "%s", error.localizedDescription.UTF8String ?: "Cannot register scheduler");
                return 1;
            }
            return 0;
        }
        return -1;
    }
}
