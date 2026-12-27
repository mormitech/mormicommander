//go:build darwin

// What feature_sysdialogs.go asks of macOS: the windows on the screen, the app in front, and giving an app the focus.
package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

typedef struct { int id, pid, layer, w, h; } mcSysWin;

static int mcSysWindows(mcSysWin *out, int max) {
	int n = 0;
	@autoreleasepool {
		CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
		if (!list) return 0;
		for (NSDictionary *d in (__bridge NSArray *)list) {
			if (n >= max) break;
			if ([d[(__bridge NSString *)kCGWindowAlpha] doubleValue] <= 0) continue;
			CGRect r = CGRectZero;
			CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)d[(__bridge NSString *)kCGWindowBounds], &r);
			out[n].id = [d[(__bridge NSString *)kCGWindowNumber] intValue];
			out[n].pid = [d[(__bridge NSString *)kCGWindowOwnerPID] intValue];
			out[n].layer = [d[(__bridge NSString *)kCGWindowLayer] intValue];
			out[n].w = (int)r.size.width;
			out[n].h = (int)r.size.height;
			n++;
		}
		CFRelease(list);
	}
	return n;
}

static void mcBundleOf(int pid, char *buf, int size) {
	@autoreleasepool {
		buf[0] = 0;
		NSString *s = [[NSRunningApplication runningApplicationWithProcessIdentifier:pid] bundleIdentifier];
		if (s) [s getCString:buf maxLength:size encoding:NSUTF8StringEncoding];
	}
}

static int mcFrontPID(void) {
	@autoreleasepool { return [[[NSWorkspace sharedWorkspace] frontmostApplication] processIdentifier]; }
}

// mcActivate gives another app the focus. Since macOS 14 an app only gets it when the one in front lets go of it.
static void mcActivate(int pid) {
	@autoreleasepool {
		NSRunningApplication *a = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
		if (!a) return;
		if (@available(macOS 14.0, *)) {
			[NSApp yieldActivationToApplication:a];
			[a activateFromApplication:[NSRunningApplication currentApplication] options:0];
		} else {
			[a activateWithOptions:0];
		}
	}
}
*/
import "C"

import (
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type macSysDialogs struct{}

var sysDialogs sysDialogSystem = macSysDialogs{}

func (macSysDialogs) windows() []sysWindow {
	var buf [512]C.mcSysWin
	n := int(C.mcSysWindows(&buf[0], C.int(len(buf))))
	out := make([]sysWindow, 0, n)
	apps := map[int]string{} // (an app with several windows is looked up once)
	for _, w := range buf[:n] {
		pid := int(w.pid)
		if _, ok := apps[pid]; !ok {
			apps[pid] = bundleOfPID(pid)
		}
		out = append(out, sysWindow{ID: int(w.id), PID: pid, Layer: int(w.layer), W: int(w.w), H: int(w.h), App: apps[pid]})
	}
	return out
}

func bundleOfPID(pid int) string {
	var b [256]C.char
	C.mcBundleOf(C.int(pid), &b[0], C.int(len(b)))
	return C.GoString(&b[0])
}

func (macSysDialogs) front() (int, string) {
	pid := int(C.mcFrontPID())
	return pid, bundleOfPID(pid)
}

func (macSysDialogs) self() int { return os.Getpid() }

func (macSysDialogs) activate(pid int) {
	application.InvokeSync(func() { C.mcActivate(C.int(pid)) })
}
