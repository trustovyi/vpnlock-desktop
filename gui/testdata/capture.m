#import <Cocoa/Cocoa.h>
#import <CoreGraphics/CoreGraphics.h>
#include <unistd.h>

int main(int argc, const char **argv) {
    if (argc != 4) return 2;
    @autoreleasepool {
        const int pid = atoi(argv[1]);
        NSString *title = [NSString stringWithUTF8String:argv[2]];
        NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly, kCGNullWindowID));
        NSNumber *windowID = nil;
        for (NSDictionary *window in windows) {
            if ([window[(NSString *)kCGWindowOwnerPID] intValue] != pid ||
                [window[(NSString *)kCGWindowLayer] intValue] != 0) continue;
            if (!windowID) windowID = window[(NSString *)kCGWindowNumber];
            if ([window[(NSString *)kCGWindowName] isEqualToString:title]) {
                windowID = window[(NSString *)kCGWindowNumber];
                break;
            }
        }
        if (!windowID) {
            fprintf(stderr, "Test window not found\n");
            return 3;
        }
        execl("/usr/sbin/screencapture", "screencapture", "-x", "-o", "-l",
            [[windowID stringValue] UTF8String], argv[3], (char *)NULL);
        return 4;
    }
}
