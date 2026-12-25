package main

// Check for updates (F-454, Help > Check for updates, cm_CheckForUpdates). Only when the user chooses the command, the
// app asks GitHub for the latest published release of mormitech/mormicommander (internal/update) and the page shows
// what it found. If there is a newer version, the user may have it downloaded and installed; nothing is downloaded or
// installed without that second choice, and nothing goes online in the background (privacy_test.go checks both).
// The MCP server's check_for_updates tool (feature_mcp.go) asks the same question; it cannot install.
//
// Installing: the package is checked against the release's SHA256SUMS.txt and staged next to the running copy, then a
// small helper waits for the app to quit, puts the new copy in place and starts it.
//
//   - macOS: the .app bundle is swapped for the one in the release zip (the old one is kept until the new one is in
//     place, and put back if that fails). The folder holding the bundle must be writable (as /Applications is for an
//     admin user).
//   - Windows: the release installer runs silently (/SILENT: a progress window, no questions) for a copy that the
//     installer put in place (the per-user folder); a copy run from the zip gets the releases page instead.
//   - Linux: the program file from the tar.gz replaces the running one when its folder is writable (a tar.gz copy);
//     a copy from the .deb, owned by the system, gets the releases page instead.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"mormicommander/internal/update"
)

// Updater is what the page calls (window.go.main.Updater).
type Updater struct {
	app *App

	mu   sync.Mutex
	rel  *update.Release // the newest release the last Check found
	busy bool
}

// updateFeature is the one Updater, for the MCP server's check_for_updates tool (feature_mcp.go).
var updateFeature *Updater

func init() {
	registerFeature("update", func(a *App) []exposed {
		updateFeature = &Updater{app: a}
		return []exposed{expose(updateFeature)}
	})
}

// UpdateInfo is the answer of Check.
type UpdateInfo struct {
	Current    string // the running version
	Latest     string // the newest release's version
	Newer      bool   // Latest is newer than Current
	Page       string // the release's web page
	Notes      string // the release notes (Markdown)
	CanInstall bool   // the app can install it itself (otherwise: the release page)
	Why        string // why it cannot install it, when CanInstall is false
}

// updateLatest and updateNow are variables so tests never go online and can set the running version.
var (
	updateLatest = update.Latest
	updateNow    = version
)

// Check asks GitHub for the latest release (Help > Check for updates, and the MCP server's check_for_updates tool).
func (u *Updater) Check() (UpdateInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rel, err := updateLatest(ctx)
	if err != nil {
		return UpdateInfo{Current: updateNow()}, err
	}
	u.mu.Lock()
	u.rel = &rel
	u.mu.Unlock()
	info := UpdateInfo{Current: updateNow(), Latest: rel.Version(), Page: rel.Page, Notes: rel.Notes}
	info.Newer = update.Newer(info.Latest, info.Current)
	if info.Newer {
		_, why := installPlan(rel)
		info.CanInstall, info.Why = why == "", why
	}
	return info, nil
}

// installTarget is what an install replaces: the .app bundle (macOS), the program file (Linux) or the installed
// program (Windows), plus the release file it needs.
type installTarget struct {
	pkg  update.Asset
	dest string // the bundle, the program file, or the installed program
}

// updateExe is the running program (a variable for tests).
var updateExe = func() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p, nil
}

// installPlan works out what an install of rel would replace; the second answer says why it cannot ("" when it can).
func installPlan(rel update.Release) (installTarget, string) {
	name := update.PackageName(runtime.GOOS, rel.Version(), linuxGTK3)
	if name == "" {
		return installTarget{}, "There is no package for this system."
	}
	a, ok := rel.Asset(name)
	if !ok {
		return installTarget{}, "The release has no " + name + "."
	}
	exe, err := updateExe()
	if err != nil {
		return installTarget{}, "The running program could not be found."
	}
	switch runtime.GOOS {
	case "darwin":
		app := bundleOf(exe)
		if app == "" {
			return installTarget{}, "mormiCommander is not running from an .app bundle."
		}
		if !dirWritable(filepath.Dir(app)) {
			return installTarget{}, "The folder " + filepath.Dir(app) + " cannot be written to."
		}
		return installTarget{pkg: a, dest: app}, ""
	case "windows":
		if !installedByInstaller(exe) {
			return installTarget{}, "This copy was not installed by the installer (a copy from the zip)."
		}
		return installTarget{pkg: a, dest: exe}, ""
	case "linux":
		if !dirWritable(filepath.Dir(exe)) {
			return installTarget{}, "The folder " + filepath.Dir(exe) + " cannot be written to (installed from a package?)."
		}
		return installTarget{pkg: a, dest: exe}, ""
	}
	return installTarget{}, "There is no package for this system."
}

// bundleOf is the .app bundle that holds the program file ("" when none does).
func bundleOf(exe string) string {
	for d := filepath.Dir(exe); d != filepath.Dir(d); d = filepath.Dir(d) {
		if strings.HasSuffix(d, ".app") {
			return d
		}
	}
	return ""
}

// installedByInstaller: the program is where the Windows installer puts it (%LOCALAPPDATA%\Programs\mormicommander).
func installedByInstaller(exe string) bool {
	la := os.Getenv("LOCALAPPDATA")
	if la == "" {
		return false
	}
	want := filepath.Join(la, "Programs", "mormicommander")
	return strings.EqualFold(filepath.Clean(filepath.Dir(exe)), filepath.Clean(want))
}

// dirWritable tries to make (and remove) a file in dir.
func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".mormicommander-write-test-")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

// Install downloads the release the last Check found, checks it and gets it ready: a helper waits for the app to quit,
// then puts the new version in place and starts it. The page quits the app when this answers without an error.
// Progress goes to the page as "update-progress" events (bytes so far, size).
func (u *Updater) Install() error {
	u.mu.Lock()
	rel := u.rel
	if u.busy {
		u.mu.Unlock()
		return errors.New("an update is already being downloaded")
	}
	u.busy = true
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		u.busy = false
		u.mu.Unlock()
	}()
	if rel == nil {
		return errors.New("check for updates first")
	}
	if !update.Newer(rel.Version(), updateNow()) {
		return errors.New("this version is already the latest")
	}
	t, why := installPlan(*rel)
	if why != "" {
		return errors.New(why)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	sums, err := update.Sums(ctx, *rel)
	if err != nil {
		return err
	}
	sum := sums[t.pkg.Name]
	if sum == "" {
		return errors.New("SHA256SUMS.txt has no checksum for " + t.pkg.Name)
	}
	dir, err := os.MkdirTemp("", "mormicommander-update-")
	if err != nil {
		return err
	}
	file := filepath.Join(dir, t.pkg.Name)
	last := time.Time{}
	err = update.Download(ctx, t.pkg, sum, file, func(done, total int64) {
		if time.Since(last) > 200*time.Millisecond || done == total {
			last = time.Now()
			u.app.emit("update-progress", done, total)
		}
	})
	if err != nil {
		os.RemoveAll(dir)
		return err
	}
	if err := installStaged(t, file, dir); err != nil {
		os.RemoveAll(dir)
		return err
	}
	return nil
}
