#import <AppKit/AppKit.h>
#include <time.h>
#include "window.h"

static NSWindow *gWindow = nil;

int sm_test_window_open(double w, double h) {
	@autoreleasepool {
		if (!NSApp) {
			[NSApplication sharedApplication];
			[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
			[NSApp finishLaunching];
		}
		if (!gWindow) {
			// 放到屏幕外：isVisible 仍为真（播放视图靠它找窗口），但用户看不到闪窗。
			NSRect r = NSMakeRect(-20000, -20000, w, h);
			gWindow = [[NSWindow alloc] initWithContentRect:r
												 styleMask:NSWindowStyleMaskBorderless
												   backing:NSBackingStoreBuffered
													 defer:NO];
			[gWindow orderFrontRegardless];
		}
		return gWindow != nil ? 1 : 0;
	}
}

void sm_test_pump(int ms) {
	@autoreleasepool {
		NSDate *until = [NSDate dateWithTimeIntervalSinceNow:(double)ms / 1000.0];
		[[NSRunLoop currentRunLoop] runMode:NSDefaultRunLoopMode beforeDate:until];
	}
}

void sm_test_window_close(void) {
	@autoreleasepool {
		if (!gWindow) return;
		[gWindow orderOut:nil];
		gWindow = nil;
	}
}