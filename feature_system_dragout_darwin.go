//go:build darwin

// The Go half of native file drags on macOS (board issue #108): it hands the files to the Objective-C code in
// feature_system_dragout_darwin.m on the main thread, and passes the end of the drag back to the page (dragEnded in
// feature_system_dragout.go).
package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>

int mcStartFileDrag(void *w, char **paths, int n);
unsigned long mcModifierFlags(void);
int mcLeftButtonDown(void);
char *mcPasteboardTypes(char **paths, int n);
*/
import "C"

import (
	"strings"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const nativeDragSupported = true

// nativeFileDrag starts a native drag of the files from the window; false when it could not start.
func nativeFileDrag(w *application.WebviewWindow, paths []string) bool {
	if w == nil || len(paths) == 0 {
		return false
	}
	return application.InvokeSyncWithResult(func() bool {
		cpaths := C.malloc(C.size_t(len(paths)) * C.size_t(unsafe.Sizeof(uintptr(0))))
		defer C.free(cpaths)
		arr := unsafe.Slice((**C.char)(cpaths), len(paths))
		for i, p := range paths {
			arr[i] = C.CString(p)
		}
		defer func() {
			for _, s := range arr {
				C.free(unsafe.Pointer(s))
			}
		}()
		return C.mcStartFileDrag(w.NativeWindow(), (**C.char)(cpaths), C.int(len(paths))) != 0
	})
}

// mouseButtonDown: the left mouse button is held now (safe from any goroutine).
func mouseButtonDown() bool { return C.mcLeftButtonDown() != 0 }

// heldModifiers reads the modifier keys held now.
func heldModifiers() DragModifiers { return modifiersFromMacFlags(uint64(C.mcModifierFlags())) }

//export mcDragEnded
func mcDragEnded(op C.int) {
	// The page is told from another goroutine, so the main thread that ended the drag is not held up.
	go dragEnded(int(op))
}

// dragPasteboard puts the files on a private pasteboard as a native drag does and reads back what another program
// would see: the first item's types, the old NSFilenamesPboardType names and the file URLs' paths (tests only).
func dragPasteboard(paths []string) (types, names, urls []string) {
	cpaths := C.malloc(C.size_t(len(paths)+1) * C.size_t(unsafe.Sizeof(uintptr(0))))
	defer C.free(cpaths)
	arr := unsafe.Slice((**C.char)(cpaths), len(paths)+1)
	for i, p := range paths {
		arr[i] = C.CString(p)
		defer C.free(unsafe.Pointer(arr[i]))
	}
	out := C.mcPasteboardTypes((**C.char)(cpaths), C.int(len(paths)))
	if out == nil {
		return nil, nil, nil
	}
	defer C.free(unsafe.Pointer(out))
	for _, line := range strings.Split(C.GoString(out), "\n") {
		k, v, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		switch k {
		case "type":
			types = append(types, v)
		case "name":
			names = append(names, v)
		case "url":
			urls = append(urls, v)
		}
	}
	return types, names, urls
}
