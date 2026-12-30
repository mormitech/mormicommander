package plainfile

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestIs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.zip")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(p)
	di, _ := os.Stat(dir)
	if !Is(fi) || Is(di) || Is(nil) || !Plain(fi).Mode().IsRegular() || !Plain(di).IsDir() {
		t.Error("a file, a folder or nothing is told wrong")
	}
	yes, no := func() bool { return true }, func() bool { return false }
	for _, c := range []struct {
		m    fs.FileMode
		dir  func() bool
		want bool
	}{
		{0o644, no, true},
		{fs.ModeIrregular | 0o666, no, reparseFiles}, // a file OneDrive manages
		{fs.ModeIrregular | 0o666, yes, false},       // a junction
		{fs.ModeDir | fs.ModeIrregular, yes, false},  // a folder OneDrive manages
		{fs.ModeSymlink, no, false},
		{fs.ModeSocket, no, false},
	} {
		if got := is(c.m, c.dir); got != c.want {
			t.Errorf("%v: %v, want %v", c.m, got, c.want)
		}
	}
}
