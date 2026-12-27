package main

// The keyboard follows the system's own questions during a delete. Files go to the trash through Finder on macOS, and a
// synced folder's service (OneDrive, Google Drive …) may ask too, so "Are you sure?" alerts of other apps come up one
// after another. macOS shows them without giving them the keyboard, and does not hand it back when they close.
//
// While a delete, trash or wipe job runs (and a moment longer: a sync service notices the delete late), the windows of
// those apps are looked at ten times a second. A new one that appears while mormiCommander is in front gets the focus;
// once the last of them is gone, mormiCommander takes it back (its top dialog, else the panels). If the user went to
// another app meanwhile, nothing is done. Only the window list is read (which app, which level, what size), which needs
// no permission; no title and no contents. Elsewhere than on macOS there is nothing to do (sysDialogs is nil).

import (
	"context"
	"strings"
	"sync"
	"time"

	"mormicommander/internal/fileops"
)

const (
	sysDialogPoll   = 100 * time.Millisecond
	sysDialogLinger = 3 * time.Second // watched on after the job
	sysDialogMax    = time.Minute     // the longest wait after the job for an alert that stays open
	// An ordinary window (not at an alert's level) may be a progress window that is gone in a moment.
	sysDialogSettle = time.Second
)

// sysWindow is one window on the screen.
type sysWindow struct {
	ID, PID, Layer, W, H int
	App                  string // the bundle identifier of its app
}

// sysDialogSystem is what the watcher asks of the system.
type sysDialogSystem interface {
	windows() []sysWindow
	front() (pid int, app string)
	self() int
	activate(pid int)
}

// asksAboutDeletes tells whether an app may ask something about a delete: Finder, macOS's own alert helpers and the
// sync services.
func asksAboutDeletes(app string) bool {
	switch app {
	case "com.apple.finder", "com.apple.coreservices.uiagent", "com.apple.UserNotificationCenter", "com.apple.SecurityAgent":
		return true
	}
	for _, p := range []string{"com.microsoft.OneDrive", "com.google.drivefs", "com.getdropbox.dropbox", "com.box.desktop"} {
		if strings.HasPrefix(app, p) {
			return true
		}
	}
	return false
}

// sysDialogTracker decides, look by look, which window gets the focus and when to take it back.
type sysDialogTracker struct {
	self      int
	known     map[int]bool      // windows that were there before, or that are none of ours to touch
	waiting   map[int]time.Time // ordinary windows that have to stay a moment first
	raised    map[int]bool      // the questions that got the focus
	prevFront int
	backAt    time.Time
}

func newSysDialogTracker(self int, there []sysWindow) *sysDialogTracker {
	t := &sysDialogTracker{self: self, known: map[int]bool{}, waiting: map[int]time.Time{}, raised: map[int]bool{}, prevFront: self}
	for _, w := range there {
		t.known[w.ID] = true
	}
	return t
}

// step looks at the windows once. raise is the app to give the focus to (0: none), back whether to take it back.
func (t *sysDialogTracker) step(now time.Time, wins []sysWindow, front int, frontApp string) (raise int, back bool) {
	// ours: the user is working here, or answering a question that came up here
	ours := front == t.self || t.prevFront == t.self || len(t.raised) > 0 || now.Sub(t.backAt) < time.Second
	if front != t.self && !asksAboutDeletes(frontApp) {
		ours = false // (the user went to another app)
	}
	live := map[int]bool{}
	for _, w := range wins {
		live[w.ID] = true
		// (20 and up are the Dock, menus, the menu bar and the like; a tiny window is no question)
		if t.known[w.ID] || t.raised[w.ID] || !asksAboutDeletes(w.App) || w.Layer < 0 || w.Layer >= 20 || w.W < 150 || w.H < 60 {
			continue
		}
		since, seen := t.waiting[w.ID]
		if !seen {
			if !ours {
				t.known[w.ID] = true
				continue
			}
			since = now
			t.waiting[w.ID] = now
		}
		if w.Layer == 0 && now.Sub(since) < sysDialogSettle {
			continue
		}
		delete(t.waiting, w.ID)
		if !ours {
			t.known[w.ID] = true
			continue
		}
		t.raised[w.ID] = true
		if front != w.PID {
			raise = w.PID
		}
	}
	for id := range t.waiting {
		if !live[id] {
			delete(t.waiting, id)
		}
	}
	had := len(t.raised) > 0
	for id := range t.raised {
		if !live[id] {
			delete(t.raised, id)
		}
	}
	if had && len(t.raised) == 0 && front != t.self && asksAboutDeletes(frontApp) {
		back, t.backAt = true, now
	}
	t.prevFront = front
	return raise, back
}

// sysDialogWatch runs one tracker for all the delete jobs at work.
type sysDialogWatch struct {
	mu      sync.Mutex
	jobs    int
	ended   time.Time
	running bool
}

var deleteDialogs sysDialogWatch

// during watches while wait (the job's end) has not returned.
func (d *sysDialogWatch) during(a *App, wait func()) {
	sys := sysDialogs
	if sys == nil || a.wapp == nil {
		return
	}
	d.mu.Lock()
	d.jobs++
	start := !d.running
	d.running = true
	d.mu.Unlock()
	if start {
		go d.run(a, sys, newSysDialogTracker(sys.self(), sys.windows()))
	}
	go func() {
		wait()
		d.mu.Lock()
		d.jobs--
		d.ended = time.Now()
		d.mu.Unlock()
	}()
}

func (d *sysDialogWatch) run(a *App, sys sysDialogSystem, t *sysDialogTracker) {
	for {
		time.Sleep(sysDialogPoll)
		now := time.Now()
		d.mu.Lock()
		after := now.Sub(d.ended)
		if a.isQuitting() || d.jobs == 0 && (after > sysDialogMax || after > sysDialogLinger && len(t.raised) == 0) {
			d.running = false
			d.mu.Unlock()
			return
		}
		d.mu.Unlock()
		pid, app := sys.front()
		raise, back := t.step(now, sys.windows(), pid, app)
		if raise != 0 {
			sys.activate(raise)
		}
		if back {
			a.Activate(context.Background()) // (the main window hands the focus on to its top dialog, if one is open)
		}
	}
}

// asksOutside tells whether a job can make other apps ask something. A queued job starts at some later time, when the
// user is likely elsewhere.
func asksOutside(r fileops.Request) bool {
	return !r.Queued && (r.Kind == fileops.Trash || r.Kind == fileops.Delete || r.Kind == fileops.Wipe)
}
