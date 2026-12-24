//go:build !darwin && !windows && !(linux && cgo && !android && !server && !purego)

// Native file drags are made on macOS, Windows and Linux (feature_system_dragout_darwin.go, _windows.go, _linux.go).
// A build without GTK through cgo keeps the page's HTML drag, which carries file URLs (text/uri-list) and paths as text.
package main

import "github.com/wailsapp/wails/v3/pkg/application"

const nativeDragSupported = false

func nativeFileDrag(w *application.WebviewWindow, paths []string) bool { return false }

func heldModifiers() DragModifiers { return DragModifiers{} }

func mouseButtonDown() bool { return false }
