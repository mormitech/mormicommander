//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// The helper script swaps the copies once the app's process is gone (here one that has already ended).
func TestUpdateHelperSwaps(t *testing.T) {
	dir := t.TempDir()
	old, stage, tmp := filepath.Join(dir, "app"), filepath.Join(dir, "stage"), filepath.Join(dir, "tmp")
	fresh := filepath.Join(stage, "new")
	for _, d := range []string{old, fresh, tmp} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(filepath.Join(old, "v"), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(fresh, "v"), []byte("new"), 0o644)
	done := exec.Command("true")
	done.Run()
	pid := done.ProcessState.Pid()
	out, err := exec.Command("/bin/sh", "-c", updateHelper, "x", strconv.Itoa(pid), old, fresh, stage, tmp, "none").CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(old, "v")); string(b) != "new" {
		t.Errorf("not swapped: %q", b)
	}
	for _, d := range []string{stage, tmp} {
		if _, err := os.Stat(d); err == nil {
			t.Errorf("%s left behind", d)
		}
	}
}
