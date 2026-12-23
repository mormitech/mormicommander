// Installing an update on Windows (feature_update.go): a hidden batch helper waits for the app to quit, runs the
// release installer with /SILENT (a progress window, no questions; it installs over the per-user copy) and starts the
// installed program again. The helper runs with CREATE_NO_WINDOW (a hidden console its children share): with
// DETACHED_PROCESS every tasklist/find/timeout it started got a console window of its own (a stuck `find "<pid>"`
// window) and timeout failed at once, so the wait loop ran out in a blink and the installer started with the app still open.

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	winNewProcessGroup = 0x00000200
	winCreateNoWindow  = 0x08000000
)

// installStaged writes the helper next to the downloaded installer and starts it.
func installStaged(t installTarget, file, tmp string) error {
	for _, s := range []string{file, t.dest, tmp} {
		if strings.ContainsAny(s, "\"%\r\n") {
			return fmt.Errorf("unexpected characters in %s", s)
		}
	}
	pid := os.Getpid()
	script := fmt.Sprintf("@echo off\r\n"+
		"set n=0\r\n"+
		":wait\r\n"+
		"tasklist /FI \"PID eq %d\" 2>nul | find \"%d\" >nul || goto run\r\n"+
		"set /a n+=1\r\n"+
		"if %%n%% gtr 120 goto run\r\n"+
		"ping -n 2 127.0.0.1 >nul\r\n"+
		"goto wait\r\n"+
		":run\r\n"+
		"\"%s\" /SILENT /SUPPRESSMSGBOXES /NORESTART\r\n"+
		"start \"\" \"%s\"\r\n"+
		"(goto) 2>nul & rd /s /q \"%s\"\r\n", pid, pid, file, t.dest, tmp)
	bat := filepath.Join(tmp, "finish-update.cmd")
	if err := os.WriteFile(bat, []byte(script), 0o644); err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/c", bat)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: winCreateNoWindow | winNewProcessGroup}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
