//go:build darwin

package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// What another program receives from a native drag of panel files (board issue #108): every file as a file URL, as
// Finder drags them, and the old NSFilenamesPboardType list as well, which some players only read (VLC's playlist,
// for one). Names with spaces, accents and odd characters come through as they are.
func TestDragPasteboardFiles(t *testing.T) {
	dir := t.TempDir()
	names := []string{"01 - Scatman John - Scatman's World.flac", "02 - E-Rotic - Sex On The Phone.flac", "Ünnepi dal #3 [1995].mp3"}
	var paths []string
	for _, n := range names {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	sub := filepath.Join(dir, "BRAVO HITS 5")
	os.Mkdir(sub, 0o755)
	paths = append(paths, sub)
	// same: the lists name the same files in the same order (macOS writes /private/var as /var, and accents decomposed)
	same := func(got []string) bool {
		if len(got) != len(paths) {
			return false
		}
		for i := range got {
			a, err1 := os.Stat(got[i])
			b, err2 := os.Stat(paths[i])
			if err1 != nil || err2 != nil || !os.SameFile(a, b) {
				return false
			}
		}
		return true
	}

	types, gotNames, urls := dragPasteboard(paths)
	if !slices.Contains(types, "public.file-url") {
		t.Errorf("the first item has no public.file-url: %v", types)
	}
	if !same(urls) {
		t.Errorf("file URLs %v, want %v", urls, paths)
	}
	if !same(gotNames) {
		t.Errorf("NSFilenamesPboardType %v, want %v (programs that read only the old list get nothing)", gotNames, paths)
	}

	// one file alone too
	if _, n, u := dragPasteboard(paths[:1]); len(n) != 1 || len(u) != 1 {
		t.Errorf("one file: names %v, urls %v", n, u)
	}
}
