package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mormicommander/internal/vfs"
)

func testZip(t *testing.T, p string) {
	t.Helper()
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, _ := z.Create("docs/in.txt")
	w.Write([]byte("inside"))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

// A zip on a WebDAV server and on an rclone remote opens in the panel like one on FTP: root, folder, back, a file read.
func TestArchivesOpenOnEveryServer(t *testing.T) {
	check := func(t *testing.T, dir string) {
		r := vfs.NewRouter()
		defer r.Close()
		f := &FS{app: &App{}, router: r}
		zp := dir + "/a.zip"
		l, err := r.List(t.Context(), zp)
		if err != nil || l.Path != zp || l.Parent != dir || len(l.Entries) != 1 || l.Entries[0].Name != "docs" {
			t.Fatalf("root: %+v %v", l, err)
		}
		l, err = r.List(t.Context(), r.Join(zp, "docs"))
		if err != nil || l.Path != zp+"/docs" || l.Parent != zp || len(l.Entries) != 1 || l.Entries[0].Name != "in.txt" {
			t.Fatalf("folder: %+v %v", l, err)
		}
		if in := f.PathInfo(l.Path); in.Kind != "archive" || !in.ReadOnly || !in.Remote {
			t.Errorf("info %+v", in)
		}
		if local, err := f.LocalCopy(l.Path + "/in.txt"); err != nil {
			t.Error(err)
		} else if b, _ := os.ReadFile(local); string(b) != "inside" {
			t.Errorf("read %q", b)
		}
		if l, err = r.List(t.Context(), dir); err != nil || len(l.Entries) != 2 {
			t.Errorf("back in the folder: %+v %v", l, err)
		}
		_, err = r.List(t.Context(), dir+"/plain.txt")
		if err == nil || !strings.Contains(listError("x", err), "is a file, not a folder") {
			t.Errorf("a plain file: %v", err)
		}
		r.Disconnect(dir)
		if r.Archives.Mounted(zp) {
			t.Error("the archive stays open after disconnecting")
		}
	}
	fill := func(t *testing.T, dir string) {
		os.MkdirAll(dir, 0o755)
		testZip(t, filepath.Join(dir, "a.zip"))
		os.WriteFile(filepath.Join(dir, "plain.txt"), []byte("x"), 0o644)
	}
	t.Run("webdav", func(t *testing.T) {
		host, dir := davServer(t, "", "")
		n, _ := testNet(t, nil)
		fill(t, filepath.Join(dir, "pub"))
		res, err := n.Connect("webdav://" + host + "/pub")
		if err != nil {
			t.Fatal(err)
		}
		check(t, res.Path)
	})
	t.Run("rclone", func(t *testing.T) {
		n, f := rcloneNet(t, "My Drive")
		fill(t, filepath.Join(f.Root, "My Drive", "Pub"))
		res, err := n.Connect("rclone://My Drive/Pub")
		if err != nil {
			t.Fatal(err)
		}
		check(t, res.Path)
	})
}

// A file that only has an archive's name says so; it does not say that it is not a folder.
func TestBadArchiveMessage(t *testing.T) {
	r := vfs.NewRouter()
	defer r.Close()
	for _, n := range []string{"a.zip", "a.7z", "a.rar"} {
		p := filepath.Join(t.TempDir(), n)
		os.WriteFile(p, []byte("not an archive at all"), 0o644)
		_, err := r.List(t.Context(), p)
		if err == nil {
			t.Fatal(n, "opened")
		}
		if m := listError(p, err); !strings.Contains(m, "is not a valid archive, or it is damaged") {
			t.Errorf("%s: %s", n, m)
		}
	}
}

// A folder inside a zip copied to a server, and a server's file copied into a zip: what a drop does (net jobs).
func TestNetJobArchiveToServerAndBack(t *testing.T) {
	host, dir := davServer(t, "", "")
	n, _ := testNet(t, nil)
	os.MkdirAll(filepath.Join(dir, "pub"), 0o755)
	os.WriteFile(filepath.Join(dir, "pub", "up.txt"), []byte("served"), 0o644)
	res, err := n.Connect("webdav://" + host + "/pub")
	if err != nil {
		t.Fatal(err)
	}
	zp := filepath.Join(t.TempDir(), "a.zip")
	testZip(t, zp)
	run := func(src, dst string) {
		t.Helper()
		id, err := n.StartJob(NetJobRequest{Kind: "copy", Sources: []string{src}, Target: dst})
		if err != nil {
			t.Fatal(err)
		}
		if p := waitJob(t, n, id, nil); p.State != "done" {
			t.Fatalf("%s: %+v", src, p)
		}
	}
	run(filepath.Join(zp, "docs"), res.Path)
	if b, _ := os.ReadFile(filepath.Join(dir, "pub", "docs", "in.txt")); string(b) != "inside" {
		t.Errorf("on the server: %q", b)
	}
	run(res.Path+"/up.txt", zp)
	l, err := n.router().List(t.Context(), zp)
	if err != nil || len(l.Entries) != 2 {
		t.Errorf("in the zip: %+v %v", l.Entries, err)
	}
}

// Dropping a zip's folder on another zip, and on an ordinary folder (the archive jobs).
func TestArchiveJobZipToZipAndFolder(t *testing.T) {
	f, js := vfsTestApp(t)
	dir := t.TempDir()
	a, b, out := filepath.Join(dir, "a.zip"), filepath.Join(dir, "b.zip"), filepath.Join(dir, "out")
	testZip(t, a)
	arcEditZip(t, b, map[string]string{"own.txt": "own"})
	os.Mkdir(out, 0o755)
	for _, target := range []string{b, out} {
		vfsRun(t, js, VfsRequest{Kind: "copy", Sources: []string{filepath.Join(a, "docs")}, Target: target})
	}
	if l, err := f.router.List(t.Context(), b); err != nil || len(l.Entries) != 2 {
		t.Errorf("in the other zip: %+v %v", l.Entries, err)
	}
	if l, err := f.router.List(t.Context(), filepath.Join(b, "docs")); err != nil || len(l.Entries) != 1 {
		t.Errorf("its folder: %+v %v", l.Entries, err)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "docs", "in.txt")); string(got) != "inside" {
		t.Errorf("in the folder: %q", got)
	}
}
