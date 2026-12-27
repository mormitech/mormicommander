package main

import (
	"os"
	"path/filepath"
	"testing"

	"mormicommander/internal/config"
	lst "mormicommander/internal/listing"
	"mormicommander/internal/vfs"
)

// #30: ordinary files are kept for thumbnails whether or not the option is on (a real placeholder would need iCloud
// or OneDrive, and the detection itself is tested in internal/cloudfile with faked stat data).
func TestCloudKeepDownloaded(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.jpg")
	os.WriteFile(a, []byte("x"), 0o644)
	in := []string{a, filepath.Join(dir, "missing.jpg")}
	for _, skip := range []bool{false, true} {
		if got := cloudKeepDownloaded(append([]string(nil), in...), skip); len(got) != 2 {
			t.Errorf("skip=%v: %v", skip, got)
		}
	}
}

func TestCloudFieldAndOptionDefaults(t *testing.T) {
	f, ok := lst.LookupField("mc.cloud")
	if !ok {
		t.Fatal("[=mc.cloud] is not registered")
	}
	if v := f.Get(&lst.Item{Name: "a", Attr: lst.AttrCloud}, "", nil); v.Text != "online-only" {
		t.Errorf("placeholder: %+v", v)
	}
	if v := f.Get(&lst.Item{Name: "a"}, "", nil); v.Text != "" {
		t.Errorf("downloaded file: %+v", v)
	}
	// the cloud state icons are on by default; leaving online-only files unread waits until the user asks
	for name, def := range map[string]string{"Display.CloudMark": "1", "Operation.CloudNoDownload": "0"} {
		s, ok := config.LookupSetting(name)
		if !ok || s.Default != def {
			t.Errorf("%s: missing or not %s by default (%+v)", name, def, s)
		}
	}
	if lst.SkipCloudContent == nil {
		t.Error("the media fields are not wired to the option")
	}
}

// The custom columns build their items from listing entries, so the flag must reach [=mc.cloud] (and the media fields).
func TestCloudFlagReachesColumnItems(t *testing.T) {
	it := viewsItemFromEntry("/x", vfs.Entry{Name: "a.txt", Flags: vfs.FlagCloud}, 0)
	if it.Attr&lst.AttrCloud == 0 {
		t.Error("vfs.FlagCloud was not carried into the column item")
	}
}

// An ordinary folder is not synced, and neither a relative path nor a server's is looked up.
func TestCloudStatesOutsideSyncedFolders(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a"), []byte("x"), 0o644)
	for _, d := range []string{dir, "", "relative", "sftp://host/x"} {
		if r := (&Cloud{}).States(d, []string{"a"}); r.In || r.Late || len(r.States) != 0 {
			t.Errorf("%q: %+v", d, r)
		}
	}
}
