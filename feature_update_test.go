package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"mormicommander/internal/update"
)

func fakeUpdate(t *testing.T, now string, rel update.Release, err error) {
	t.Helper()
	oldL, oldN := updateLatest, updateNow
	updateLatest = func(context.Context) (update.Release, error) { return rel, err }
	updateNow = func() string { return now }
	t.Cleanup(func() { updateLatest, updateNow = oldL, oldN })
}

func TestUpdaterCheck(t *testing.T) {
	name := update.PackageName(runtime.GOOS, "9.9.9", linuxGTK3)
	rel := update.Release{Tag: "v9.9.9", Page: "https://github.com/x", Assets: []update.Asset{{Name: name, URL: "u"}}}

	fakeUpdate(t, "0.16.0", rel, nil)
	info, err := (&Updater{}).Check()
	if err != nil || !info.Newer || info.Latest != "9.9.9" || info.Current != "0.16.0" {
		t.Fatalf("%+v %v", info, err)
	}
	if info.CanInstall == (info.Why != "") {
		t.Errorf("CanInstall %v but Why %q", info.CanInstall, info.Why)
	}

	fakeUpdate(t, "9.9.9", rel, nil)
	if info, _ := (&Updater{}).Check(); info.Newer || info.CanInstall {
		t.Errorf("the same version counts as newer: %+v", info)
	}

	fakeUpdate(t, "0.16.0", update.Release{}, errors.New("offline"))
	if _, err := (&Updater{}).Check(); err == nil {
		t.Error("no error when GitHub cannot be reached")
	}
	if err := (&Updater{}).Install(); err == nil || !strings.Contains(err.Error(), "check for updates first") {
		t.Errorf("Install without a check: %v", err)
	}
}

func TestUpdaterInstallPlan(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS bundle layout")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "mormicommander.app", "Contents", "MacOS", "mormicommander")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	old := updateExe
	updateExe = func() (string, error) { return exe, nil }
	defer func() { updateExe = old }()

	rel := update.Release{Tag: "v9.9.9"}
	if _, why := installPlan(rel); !strings.Contains(why, "has no") {
		t.Errorf("a release without the package: %q", why)
	}
	rel.Assets = []update.Asset{{Name: update.PackageName("darwin", "9.9.9", false)}}
	tg, why := installPlan(rel)
	if why != "" || tg.dest != filepath.Join(dir, "mormicommander.app") {
		t.Errorf("%+v %q", tg, why)
	}
	updateExe = func() (string, error) { return "/usr/local/bin/mormicommander", nil }
	if _, why := installPlan(rel); !strings.Contains(why, ".app") {
		t.Errorf("a program outside a bundle: %q", why)
	}
}

func TestBundleOf(t *testing.T) {
	p := filepath.FromSlash
	if got := bundleOf(p("/Applications/mormicommander.app/Contents/Resources/bin/mormicommander")); got != p("/Applications/mormicommander.app") {
		t.Error(got)
	}
	if got := bundleOf(p("/usr/bin/mormicommander")); got != "" {
		t.Error(got)
	}
}
