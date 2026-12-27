package trash

// macOS-only tests for the Finder call (issue #36): it carries an AppleScript timeout, and the two known failures
// (automation permission refused, no answer in time) come back as errors callers can recognise. The real trash is
// never touched: the command runner is faked.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDarwinFinderTimeoutAndErrors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	calls := fake(t)
	if err := Move(file); err != nil {
		t.Fatal(err)
	}
	if call := strings.Join((*calls)[0], "\n"); !strings.Contains(call, "with timeout of 61 seconds") {
		t.Errorf("the Finder call must carry a timeout:\n%s", call)
	}
	if finderTimeout(100000) != 600 {
		t.Error("the Finder timeout must be capped")
	}
	for out, want := range map[string]error{
		"execution error: Not authorized to send Apple events to Finder. (-1743)": ErrFinderNotAllowed,
		"execution error: Finder got an error: AppleEvent timed out. (-1712)":     ErrFinderTimeout,
	} {
		runCommand = func(*exec.Cmd) ([]byte, error) { return []byte(out), errors.New("exit status 1") }
		if err := Move(file); !errors.Is(err, want) || !strings.Contains(err.Error(), file) {
			t.Errorf("%q gave %v, want %v", out, err, want)
		}
	}
	runCommand = func(*exec.Cmd) ([]byte, error) { return []byte("some other failure"), errors.New("exit status 1") }
	if err := Move(file); err == nil || !strings.Contains(err.Error(), "some other failure") {
		t.Errorf("other output must be kept: %v", err)
	}
}

// An item of a synced folder goes without Finder, which refuses what is not downloaded; Finder is the second try only.
func TestDarwinCloudItemsSkipFinder(t *testing.T) {
	dir := t.TempDir()
	cloud, plain := filepath.Join(dir, "cloud"), filepath.Join(dir, "plain")
	for _, f := range []string{cloud, plain} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := inCloud
	t.Cleanup(func() { inCloud = old })
	inCloud = func(p string) bool { return p == cloud }
	calls := fake(t)
	if err := MoveAll([]string{plain, cloud}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 2 || !strings.Contains(strings.Join((*calls)[0], " "), "trashItemAtURL") || !strings.Contains(strings.Join((*calls)[1], " "), `"Finder"`) {
		t.Fatalf("want the cloud item without Finder and the plain one through it, got %v", *calls)
	}
	finder := 0
	finderWorks := true
	runCommand = func(c *exec.Cmd) ([]byte, error) {
		if !strings.Contains(strings.Join(c.Args, " "), `"Finder"`) {
			return []byte("no trash here"), errors.New("exit status 1")
		}
		finder++
		if finderWorks {
			return nil, nil
		}
		return []byte("Finder failed"), errors.New("exit status 1")
	}
	if err := Move(cloud); err != nil || finder != 1 {
		t.Errorf("Finder has to be the second try: %v, %d calls", err, finder)
	}
	finderWorks = false
	if err := Move(cloud); err == nil || !strings.Contains(err.Error(), "Finder failed") || !strings.Contains(err.Error(), "no trash here") {
		t.Errorf("both reasons have to be told: %v", err)
	}
}
