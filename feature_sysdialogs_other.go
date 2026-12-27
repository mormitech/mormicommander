//go:build !darwin

package main

// Windows and Linux ask nothing in another app's window when a file is deleted.
var sysDialogs sysDialogSystem
