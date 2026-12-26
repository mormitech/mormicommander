//go:build darwin

package netbrowse

/*
#cgo LDFLAGS: -framework NetFS -framework CoreFoundation
#include <stdlib.h>
#include <CoreFoundation/CoreFoundation.h>
#include <NetFS/NetFS.h>

static CFStringRef mcStr(const char *s) { return s ? CFStringCreateWithCString(NULL, s, kCFStringEncodingUTF8) : NULL; }

// mcNetFSMount mounts url under /Volumes without any window of macOS: 0, or the error it would have shown one for.
static int mcNetFSMount(const char *url, const char *user, const char *password) {
	int r = EINVAL;
	CFStringRef s = mcStr(url), u = mcStr(user), p = mcStr(password);
	CFURLRef link = s ? CFURLCreateWithString(NULL, s, NULL) : NULL;
	CFMutableDictionaryRef open = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	if (link && open) {
		CFArrayRef points = NULL;
		CFDictionarySetValue(open, kNAUIOptionKey, kNAUIOptionNoUI);
		r = NetFSMountURLSync(link, NULL, u, p, open, NULL, &points);
		if (points) CFRelease(points);
	}
	if (open) CFRelease(open);
	if (link) CFRelease(link);
	if (p) CFRelease(p);
	if (u) CFRelease(u);
	if (s) CFRelease(s);
	return r;
}
*/
import "C"

import (
	"context"
	"syscall"
	"unsafe"
)

// quietMount asks macOS to mount t without showing its sign-in window or its "There was a problem connecting" alert:
// nil, or macOS's reason (EACCES: the server refused the share, EAUTH: it wants a user name and password). macOS can't be
// interrupted here, so when ctx ends first its error is returned and the attempt is left to finish by itself.
func quietMount(ctx context.Context, t Target, c Creds) error {
	done := make(chan syscall.Errno, 1)
	go func() {
		u := t
		u.User = ""
		link := C.CString(u.URL())
		defer C.free(unsafe.Pointer(link))
		var user, password *C.char
		if c.User != "" {
			user = C.CString(c.User)
			defer C.free(unsafe.Pointer(user))
			if c.Password != "" {
				password = C.CString(c.Password)
				defer C.free(unsafe.Pointer(password))
			}
		}
		done <- syscall.Errno(C.mcNetFSMount(link, user, password))
	}()
	select {
	case e := <-done:
		if e == 0 {
			return nil
		}
		return e
	case <-ctx.Done():
		return ctx.Err()
	}
}
