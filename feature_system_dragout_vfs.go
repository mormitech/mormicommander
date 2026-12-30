package main

// Versions before 0.33.1 unpacked or downloaded files dragged out of an archive or a server to a folder of their own
// below the temporary folder "mormicommander-dragout" while the mouse button was still down. That is gone: the page
// drags such files itself and copies them when the button is let go (frontend/src/features/system-dnd.js startInside).
// What is left here removes the folders those versions left behind, at the start, once they are an hour old. Nothing but
// folders named "drag-…" directly inside "mormicommander-dragout" is ever removed.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	dragTempKeep     = time.Hour // how old a left-over folder must be
	dragTempRootName = "mormicommander-dragout"
	dragTempPrefix   = "drag-"
)

// dragTempRoot is the folder the per-drag folders went into (below Options > Zip > Temporary folder when that is set).
func dragTempRoot() string {
	base := os.TempDir()
	if s, ok := currentSettings(); ok {
		if t := strings.TrimSpace(s.Zip.TempDir); t != "" {
			if fi, err := os.Stat(t); err == nil && fi.IsDir() {
				base = t
			}
		}
	}
	return filepath.Join(base, dragTempRootName)
}

// removeDragTemp removes the per-drag folder dir, but only when it really is one: a folder (not a link) named
// "drag-…" directly inside root.
func removeDragTemp(root, dir string) bool {
	if root == "" || dir == "" || filepath.Base(filepath.Clean(root)) != dragTempRootName {
		return false
	}
	if filepath.Dir(filepath.Clean(dir)) != filepath.Clean(root) || !strings.HasPrefix(filepath.Base(dir), dragTempPrefix) {
		return false
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() {
		return false
	}
	return os.RemoveAll(dir) == nil
}

// cleanDragTemp removes the per-drag folders in root that are older than keep (left over from an earlier
// version); it answers how many it removed.
func cleanDragTemp(root string, keep time.Duration, now time.Time) int {
	es, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range es {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), dragTempPrefix) {
			continue
		}
		fi, err := e.Info()
		if err != nil || now.Sub(fi.ModTime()) < keep {
			continue
		}
		if removeDragTemp(root, filepath.Join(root, e.Name())) {
			n++
		}
	}
	return n
}

var dragTempCleanOnce sync.Once

func init() {
	onStartup(func(a *App) {
		if a.mock != nil {
			return
		}
		dragTempCleanOnce.Do(func() { go cleanDragTemp(dragTempRoot(), dragTempKeep, time.Now()) })
	})
}
