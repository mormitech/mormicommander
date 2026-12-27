package main

import (
	"testing"
	"time"

	"mormicommander/internal/fileops"
)

// The focus during a delete (feature_sysdialogs.go), with made-up windows: 1 is this app, 2 Finder, 3 OneDrive, 4 a browser.
func TestSysDialogTracker(t *testing.T) {
	const finder, onedrive = "com.apple.finder", "com.microsoft.OneDrive"
	apps := map[int]string{1: "me", 2: finder, 3: onedrive, 4: "com.apple.Safari"}
	old := sysWindow{ID: 10, PID: 2, W: 800, H: 600, App: finder} // a Finder window that was open before
	alert := func(id, pid int) sysWindow {
		return sysWindow{ID: id, PID: pid, Layer: 8, W: 400, H: 200, App: apps[pid]}
	}
	plain := func(id, pid int) sysWindow { return sysWindow{ID: id, PID: pid, W: 400, H: 200, App: apps[pid]} }
	type look struct {
		after time.Duration // since the start
		front int
		wins  []sysWindow
		raise int
		back  bool
	}
	ms := time.Millisecond
	for name, looks := range map[string][]look{
		"one alert after another, then back": {
			{0, 1, []sysWindow{old}, 0, false},
			{100 * ms, 1, []sysWindow{old, alert(11, 2)}, 2, false},
			{200 * ms, 2, []sysWindow{old, alert(11, 2)}, 0, false},
			{300 * ms, 2, []sysWindow{old, alert(11, 2), alert(12, 3)}, 3, false},
			{400 * ms, 3, []sysWindow{old, alert(11, 2)}, 0, false},
			{500 * ms, 2, []sysWindow{old}, 0, true},
			{600 * ms, 2, []sysWindow{old, alert(13, 2)}, 0, false}, // (Finder is still in front: nothing to raise)
			{700 * ms, 2, []sysWindow{old}, 0, true},
			{800 * ms, 1, []sysWindow{old}, 0, false},
		},
		"macOS gave it the focus itself": {
			{0, 1, nil, 0, false},
			{100 * ms, 2, []sysWindow{alert(11, 2)}, 0, false},
			{200 * ms, 2, nil, 0, true},
		},
		"an ordinary window has to stay a moment": {
			{0, 1, []sysWindow{plain(11, 3)}, 0, false},
			{500 * ms, 1, []sysWindow{plain(11, 3)}, 0, false},
			{1100 * ms, 1, []sysWindow{plain(11, 3)}, 3, false},
		},
		"a progress window that is soon gone": {
			{0, 1, []sysWindow{plain(11, 2)}, 0, false},
			{500 * ms, 1, nil, 0, false},
		},
		"the user is in another app": {
			{0, 4, nil, 0, false},
			{100 * ms, 4, nil, 0, false},
			{200 * ms, 4, []sysWindow{alert(11, 2)}, 0, false},
			{300 * ms, 4, nil, 0, false},
		},
		"the user leaves while an alert is open": {
			{0, 1, []sysWindow{alert(11, 2)}, 2, false},
			{100 * ms, 2, []sysWindow{alert(11, 2)}, 0, false},
			{200 * ms, 4, []sysWindow{alert(11, 2)}, 0, false},
			{300 * ms, 4, nil, 0, false},
		},
		"other apps, menus and tiny windows": {
			{0, 1, []sysWindow{alert(11, 4), {ID: 12, PID: 2, Layer: 25, W: 400, H: 200, App: finder}, {ID: 13, PID: 2, Layer: 8, W: 20, H: 20, App: finder}}, 0, false},
		},
	} {
		start := time.Unix(1000, 0)
		tr := newSysDialogTracker(1, []sysWindow{old})
		for i, l := range looks {
			raise, back := tr.step(start.Add(l.after), l.wins, l.front, apps[l.front])
			if raise != l.raise || back != l.back {
				t.Errorf("%s, look %d: raise %d back %v, want %d %v", name, i, raise, back, l.raise, l.back)
			}
		}
	}
}

func TestAsksOutside(t *testing.T) {
	for k, want := range map[fileops.Kind]bool{fileops.Trash: true, fileops.Delete: true, fileops.Wipe: true, fileops.Copy: false, fileops.Move: false} {
		if asksOutside(fileops.Request{Kind: k}) != want {
			t.Errorf("%s: want %v", k, want)
		}
	}
	if asksOutside(fileops.Request{Kind: fileops.Trash, Queued: true}) {
		t.Error("a queued job is not watched")
	}
}
