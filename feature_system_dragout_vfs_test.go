// Tests for the cleanup of the folders older versions made for drags out of archives and servers
// (feature_system_dragout_vfs.go): it never touches anything but "drag-…" folders inside "mormicommander-dragout".
package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRemoveDragTempOnlyDragFolders(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, dragTempRootName)
	mk := func(p string) string {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	drag := mk(filepath.Join(root, "drag-1"))
	other := mk(filepath.Join(root, "keep"))
	outside := mk(filepath.Join(base, "drag-2"))
	nested := mk(filepath.Join(drag, "drag-3"))
	if removeDragTemp(root, other) || removeDragTemp(root, outside) || removeDragTemp(base, outside) || removeDragTemp(root, nested) {
		t.Error("removed something that is not a per-drag folder")
	}
	link := filepath.Join(root, "drag-link")
	if os.Symlink(other, link) == nil && removeDragTemp(root, link) {
		t.Error("removed through a link")
	}
	if !removeDragTemp(root, drag) {
		t.Error("the per-drag folder was not removed")
	}
	for _, p := range []string{other, outside} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s is gone", p)
		}
	}
}

func TestCleanDragTemp(t *testing.T) {
	root := filepath.Join(t.TempDir(), dragTempRootName)
	old := filepath.Join(root, "drag-old")
	fresh := filepath.Join(root, "drag-new")
	keep := filepath.Join(root, "notes")
	for _, d := range []string{old, fresh, keep} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(root, "drag-file")
	os.WriteFile(file, []byte("x"), 0o644)
	long := time.Now().Add(-2 * time.Hour)
	for _, p := range []string{old, keep, file} {
		os.Chtimes(p, long, long)
	}
	if n := cleanDragTemp(root, time.Hour, time.Now()); n != 1 {
		t.Errorf("removed %d folders, want 1", n)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("the old per-drag folder is still there")
	}
	for _, p := range []string{fresh, keep, file} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed", p)
		}
	}
	if n := cleanDragTemp(filepath.Join(root, "missing"), time.Hour, time.Now()); n != 0 {
		t.Error("cleaning a missing folder removed something")
	}
}
