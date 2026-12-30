//go:build darwin && cgo

package shutdown

/*
#cgo darwin CFLAGS: -x objective-c -fobjc-arc
#cgo darwin LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>
#include <stdatomic.h>

static _Atomic int dtPending;

// macOS asks this before it logs out, restarts or shuts down.
static NSUInteger dtShouldTerminate(id self, SEL cmd, NSApplication *app) {
	int n = atomic_load(&dtPending);
	if (n == 0) return NSTerminateNow;
	NSAlert *a = [[NSAlert alloc] init];
	a.messageText = n == 1 ? @"1 file is still uploading" : [NSString stringWithFormat:@"%d files are still uploading", n];
	a.informativeText = @"Choose Wait, and try again when the DriveThru icon is blue. Otherwise the upload goes on the next time DriveThru runs.";
	[a addButtonWithTitle:@"Wait"];
	[a addButtonWithTitle:@"Quit Anyway"];
	[NSApp activateIgnoringOtherApps:YES];
	return [a runModal] == NSAlertFirstButtonReturn ? NSTerminateCancel : NSTerminateNow;
}

static void dtHold(int n) {
	atomic_store(&dtPending, n);
	static dispatch_once_t once;
	dispatch_once(&once, ^{
		dispatch_async(dispatch_get_main_queue(), ^{
			id d = [NSApp delegate];
			if (d == nil) return;
			class_replaceMethod([d class], @selector(applicationShouldTerminate:), (IMP)dtShouldTerminate, "Q@:@");
			[NSApp setDelegate:nil]; // NSApp remembers which methods the delegate has
			[NSApp setDelegate:d];
		});
	});
}
*/
import "C"

func update(files int) { C.dtHold(C.int(files)) }
