// Dialogs in real windows of their own. Every dialog of the app is still built by the page that asks for it (the core's
// modal() in frontend/src/core/dialogs.js), so the features' code, their closures and control mode keep working on the
// real elements. That page keeps the dialog hidden and has a native window show a live copy of it: the window's page
// (frontend/dialog.html, started by frontend/src/dialog-window.js) draws the copy, gets every change of it as a patch,
// and sends back what the user does there (typing, clicks, keys, focus, scrolling), which the dialog's page replays on
// the real dialog (frontend/src/core/mirror.js). This file only manages the windows and carries the messages:
//
//   - a pool of two hidden windows is made in advance (Prepare), so a dialog only has to be filled and shown. The
//     windows are reused for as long as the app runs: when a dialog closes, its window is hidden and reset (recycle,
//     "dlg-reset") and waits for the next dialog. A new window is made only when every window is in use (a nested
//     dialog), and it stays in the pool too. No window is made while a dialog is open, which on Windows took its focus;
//   - Open sizes the window to the dialog, puts it in the middle of the window that asked for it (or where a dialog of
//     that kind was last left), keeps it above that window (a child window on macOS, an owned window on Windows, a
//     transient window on Linux) and hands it the dialog; the window asks to be shown once it has drawn it (ShowMe);
//   - Push carries patches from the dialog's page to its window, Input the user's actions the other way ("dlg-patch"
//     and "dlg-input" events sent to that one window only); every message is numbered, so their order is kept;
//   - the window's close button does what Esc does in the dialog: the window stays, and the dialog's page is asked to
//     close it ("dlg-close-request"), so a dialog can ask first ("Save changes?") or refuse; the page says it got the
//     request (CloseAsked), and should it not answer within closeAskWait the next click closes the window anyway and
//     cancels the dialog ("dlg-closed"). A window with another dialog window above it is not closed (the top one gets
//     the focus). Close is the page closing it after an answer; the window's place (and its size, when it was
//     resized) is kept per dialog kind in the setting "dialogWindows";
//   - a watchdog wakes a shown window whose page has not said the dialog is drawn (Shown) within half a second, a few
//     times (dialogWake in dialogwin_logic.go, wakeWindow per system), so a window never stays an empty box.
//
// While a dialog window is open, the window that asked for it stays dimmed and gives the keyboard to the dialog; when it
// gets the focus (a click on it), the top dialog window takes it back, the way system dialogs behave. A modeless dialog
// window (Find files with the option FindFiles.Modeless, like TC's) is the exception: it stays above its window, but that
// window is not dimmed and keeps its focus and keys; the dialogs opened from it go over it (Over). Control mode
// lists the dialog windows with "windows" (kind "dialog", the dialog's kind and title, shown, bounds, timings).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const (
	dialogWindowPrefix = "dialog-"
	dialogPoolSize     = 2 // the windows made at start; they are reused for every dialog (more are made only while needed)
	// The smallest a resizable dialog window gets, and what a window starts with before it is sized.
	dialogMinW, dialogMinH = 260, 120
)

// DialogOpenRequest is what a page asks for when a dialog should show in a window.
type DialogOpenRequest struct {
	Kind      string          `json:"kind"`  // the dialog's kind (meta.kind), for the kept place
	Title     string          `json:"title"` // the window's title (the dialog's heading)
	W         int             `json:"w"`     // the dialog's size in CSS pixels (the window's inside)
	H         int             `json:"h"`
	Resizable bool            `json:"resizable"` // big tool windows can be resized
	Bg        string          `json:"bg"`        // the dialog's background ("rgb(r, g, b)"), so the window never flashes another colour
	Payload   json.RawMessage `json:"payload"`   // the dialog itself, for the window's page (opaque here)
	// Modeless: the dialog does not block the window that asked for it (Find files with FindFiles.Modeless on, and the
	// dialogs opened from it): that window keeps its focus and keys, and a modal dialog opened from it later is put
	// over it, not over this one. Over names the dialog window it was opened from ("" for none: the window below it is
	// the newest modal one, as always).
	Modeless bool   `json:"modeless,omitempty"`
	Over     string `json:"over,omitempty"`
}

// dialogWin is one dialog window as Go knows it.
type dialogWin struct {
	w         *application.WebviewWindow
	name      string
	ready     bool               // its page is loaded and has asked for work
	req       *DialogOpenRequest // the dialog it shows (nil while it is a hidden spare)
	owner     *application.WebviewWindow
	ownerName string                     // the owner's name (for topOf)
	parent    *application.WebviewWindow // the window it stays above (the owner, or the dialog below it)
	shown     bool
	byPage    bool      // closed by the page (an answer), not by the user
	asked     time.Time // when the page was asked to close it (the close button) and has not answered yet
	pending   []json.RawMessage
	title     string
	placed    [2]int        // where it was put (x, y), to tell whether the user moved it
	placedCh  chan struct{} // closed once it is sized and placed (it is not shown before)
	size      [2]int        // the inside size it was given
	opened    time.Time
	shownAt   time.Time
	order     int
	openMs    float64 // ms from the page's modal() to the window on the screen and painted (its page measures it)
	painted   bool    // its page said the dialog is on the screen and painted (Shown)
	woken     int     // how many times the watchdog woke it
	gen       int     // which use of the window this is (each dialog it shows, see recycle): old timers see it changed
}

// DialogWindows is what the pages call about dialog windows (see the top of this file).
type DialogWindows struct {
	app    *App
	mu     sync.Mutex
	wins   map[string]*dialogWin
	spares []*dialogWin
	making int
	seq    int
	order  int
	ready  bool   // a page asked for the pool, so spares may be made
	frame  [2]int // how much bigger a window is than its inside (title bar, borders), learnt from the first page
	hooked map[string]bool
}

var dialogWindows *DialogWindows

func init() {
	registerFeature("dialogwindows", func(a *App) []exposed {
		dialogWindows = &DialogWindows{app: a, wins: map[string]*dialogWin{}, hooked: map[string]bool{}, frame: [2]int{-1, -1}}
		return []exposed{expose(dialogWindows)}
	})
}

// Prepare makes the hidden windows the dialogs are shown in, once (the pages call it once they are up and dialogs in
// windows are on). They are reused for every dialog afterwards (recycle).
func (dw *DialogWindows) Prepare() {
	dw.mu.Lock()
	dw.ready = true
	dw.mu.Unlock()
	dw.fill()
}

// Open shows a dialog in a window: a spare one when there is one, else a new one. It answers the window's name and the
// inside size the window got (a kept size for a resizable kind, or the one asked for, limited to the screen).
func (dw *DialogWindows) Open(ctx context.Context, req DialogOpenRequest) (map[string]any, error) {
	a := dw.app
	if a.wapp == nil {
		return nil, errNoApp
	}
	owner, _ := windowOf(ctx).(*application.WebviewWindow)
	if owner == nil {
		owner = a.mainWindow()
	}
	if owner == nil {
		return nil, errors.New("no window to show the dialog over")
	}
	dw.mu.Lock()
	dw.ready = true
	v, rest, _ := takeSpare(dw.spares, func(s *dialogWin) bool { return s.ready }) // a loaded spare, else any
	dw.spares = rest
	parent := owner
	if over := dw.wins[req.Over]; req.Over != "" && over != nil && over.req != nil && over.ownerName == owner.Name() {
		parent = over.w // (opened from a modeless dialog window: it goes over that one)
	} else if top := dw.topOf(owner.Name()); top != nil {
		parent = top.w
	}
	dw.mu.Unlock()
	if v == nil {
		v = dw.newWindow()
	}
	dw.hookOwner(owner)

	// The size: what the dialog measured, or the kept size of a resizable kind; never more than the screen.
	w, h := req.W, req.H
	keptPlace, kept := dw.kept(req.Kind)
	sized := false
	if req.Resizable && usableKeptSize(keptPlace, kept) {
		w, h, sized = keptPlace.W, keptPlace.H, true
	}
	frameW, frameH := dw.frameSize(v.w)
	area := screenArea(owner)
	w, h = clampDialogSize(w, h, area, frameW, frameH)
	title := req.Title
	if title == "" {
		title = "mormiCommander"
	}
	// The window's page gets the dialog first, so it draws it while the window is sized and placed here; it is shown
	// once both are done (show waits for placed).
	dw.mu.Lock()
	r := req
	dw.order++
	v.req, v.owner, v.ownerName, v.parent, v.title, v.opened, v.order = &r, owner, owner.Name(), parent, title, time.Now(), dw.order
	v.size, v.placedCh = [2]int{w, h}, make(chan struct{})
	v.gen++
	gen, ready := v.gen, v.ready
	dw.mu.Unlock()
	dlgDebug("open %s ready=%v", v.name, ready)
	if ready { // (a window still loading gets the dialog when its page asks for it, see Ready)
		dispatchTo(v.w, "dlg-open", dw.openMessage(v))
	}

	// The place: where this kind was left (relative to the owner), else the middle of the window below it.
	x, y := dialogPosition(keptPlace, kept, frameOf(owner), frameOf(parent), w+frameW, h+frameH, area)
	v.w.SetTitle(title)
	if c, ok := cssColour(req.Bg); ok {
		v.w.SetBackgroundColour(c)
	}
	v.w.SetResizable(req.Resizable)
	v.w.SetMaximiseButtonState(dialogZoomState(req.Resizable)) // (after SetResizable, which redoes the window's style)
	if req.Resizable {
		v.w.SetMinSize(dialogMinW, dialogMinH)
	} else {
		v.w.SetMinSize(0, 0)
	}
	placeWindow(v.w, x, y, w, h, frameW, frameH)
	attachOwned(v.w, parent)
	dw.mu.Lock()
	v.placed = [2]int{x, y}
	dw.mu.Unlock()
	close(v.placedCh)
	dlgDebug("placed %s", v.name)

	// The page shows the window once the dialog is drawn (ShowMe); should it not manage, the window comes anyway.
	time.AfterFunc(2*time.Second, func() { dw.show(v, gen) })
	return map[string]any{"name": v.name, "w": w, "h": h, "sized": sized}, nil
}

// openMessage is what a window's page gets to draw: its name, the request and the time Go got it.
func (dw *DialogWindows) openMessage(v *dialogWin) map[string]any {
	dw.mu.Lock()
	defer dw.mu.Unlock()
	return map[string]any{"name": v.name, "kind": v.req.Kind, "w": v.size[0], "h": v.size[1], "payload": v.req.Payload}
}

// Ready is called by a dialog window's page once it is loaded, with the size of its inside (from which Go learns how
// much the title bar and borders add). It answers the window's name and the dialog to draw (null for a spare).
func (dw *DialogWindows) Ready(ctx context.Context, innerW, innerH int) map[string]any {
	v := dw.of(ctx)
	if v == nil {
		return map[string]any{"name": "", "request": nil}
	}
	fw, fh := v.w.Size()
	dw.mu.Lock()
	if ew, eh := fw-innerW, fh-innerH; innerW > 0 && ew >= 0 && eh >= 0 && ew < 200 && eh < 200 && dw.frame[0] < 0 {
		dw.frame = [2]int{ew, eh}
	}
	v.ready = true
	has := v.req != nil
	dlgDebug("ready %s has=%v", v.name, has)
	pending := v.pending
	v.pending = nil
	dw.mu.Unlock()
	if !has {
		return map[string]any{"name": v.name, "request": nil}
	}
	msg := dw.openMessage(v)
	if len(pending) > 0 {
		go func() {
			for _, p := range pending {
				dispatchTo(v.w, "dlg-patch", p)
			}
		}()
	}
	return map[string]any{"name": v.name, "request": msg}
}

// ShowMe shows the window the call came from (its page calls it once the dialog is drawn).
func (dw *DialogWindows) ShowMe(ctx context.Context) {
	if v := dw.of(ctx); v != nil {
		dw.show(v, -1)
	}
}

// Shown records how long the dialog took from the page's modal() to its window being on the screen and painted.
func (dw *DialogWindows) Shown(ctx context.Context, ms float64) {
	v := dw.of(ctx)
	if v == nil {
		return
	}
	dw.mu.Lock()
	v.openMs = ms
	v.painted = true
	woken := v.woken
	dw.mu.Unlock()
	if woken > 0 {
		dlgDebug("painted %s after %d wakes", v.name, woken)
	}
}

// Push gives a dialog window's page a patch from the dialog's page (the changes of the dialog since the last one).
func (dw *DialogWindows) Push(name string, msg json.RawMessage) {
	dw.mu.Lock()
	v := dw.wins[name]
	if v == nil {
		dw.mu.Unlock()
		return
	}
	if !v.ready {
		v.pending = append(v.pending, append(json.RawMessage(nil), msg...))
		dw.mu.Unlock()
		return
	}
	dw.mu.Unlock()
	dispatchTo(v.w, "dlg-patch", msg)
}

// Input gives the page that owns the dialog what the user did in the dialog window the call came from.
func (dw *DialogWindows) Input(ctx context.Context, msg json.RawMessage) {
	v := dw.of(ctx)
	if v == nil {
		return
	}
	dw.mu.Lock()
	owner := v.owner
	dw.mu.Unlock()
	if owner != nil {
		dispatchTo(owner, "dlg-input", v.name, msg)
	}
}

// SetTitle changes a dialog window's title (the dialog's heading changed).
func (dw *DialogWindows) SetTitle(name, title string) {
	dw.mu.Lock()
	v := dw.wins[name]
	if v != nil {
		v.title = title
	}
	dw.mu.Unlock()
	if v != nil {
		v.w.SetTitle(title)
	}
}

// Resize changes the inside size of a dialog window whose dialog grew or shrank; its top left corner stays.
func (dw *DialogWindows) Resize(name string, w, h int) {
	dw.mu.Lock()
	v := dw.wins[name]
	if v == nil || v.req == nil {
		dw.mu.Unlock()
		return
	}
	owner := v.owner
	v.size = [2]int{w, h}
	dw.mu.Unlock()
	frameW, frameH := dw.frameSize(v.w)
	w, h = clampDialogSize(w, h, screenArea(owner), frameW, frameH)
	x, y := v.w.Position()
	placeWindow(v.w, x, y, w, h, frameW, frameH)
}

// FocusTop gives the focus to the top dialog window over the window the call came from (a click on its dimmed page).
func (dw *DialogWindows) FocusTop(ctx context.Context) {
	w := windowOf(ctx)
	if w == nil {
		return
	}
	dw.mu.Lock()
	v := dw.topOf(w.Name())
	dw.mu.Unlock()
	if v != nil {
		v.Focus()
	}
}

// Focus gives the focus to the dialog window named (Alt+F7 while the modeless Find files window is open).
func (dw *DialogWindows) Focus(name string) {
	dw.mu.Lock()
	v := dw.wins[name]
	dw.mu.Unlock()
	if v != nil && v.req != nil {
		v.Focus()
	}
}

// Close closes a dialog window after its dialog got its answer.
func (dw *DialogWindows) Close(name string) {
	dw.mu.Lock()
	v := dw.wins[name]
	if v != nil {
		v.byPage = true
	}
	dw.mu.Unlock()
	if v != nil {
		v.w.Close()
	}
}

// CloseAsked is the dialog's page saying it got a close request ("dlg-close-request") and handled it the way Esc is
// handled: the dialog closed, asks something first, or stays. The next click on the close button asks it again.
func (dw *DialogWindows) CloseAsked(name string) {
	dw.mu.Lock()
	if v := dw.wins[name]; v != nil {
		v.asked = time.Time{}
	}
	dw.mu.Unlock()
}

// keepOpen tells whether a window that is about to close stays (see closeChoice): instead, the page is asked to close
// it, or the dialog window above it gets the focus.
func (dw *DialogWindows) keepOpen(v *dialogWin) bool {
	dw.mu.Lock()
	byUser := v.req != nil && !v.byPage && v.owner != nil && !dw.app.isQuitting()
	top := dw.topOf(v.ownerName)
	isTop := top == v
	if v.req != nil && v.req.Modeless {
		// (a modeless window is not under the modal ones of its owner: only a dialog opened from it, which
		// blockingClose has already looked for, keeps it from closing)
		isTop = true
	}
	now := time.Now()
	choice := closeChoice(byUser, isTop, v.asked, now)
	if choice == closeAskPage {
		v.asked = now
	}
	owner, name := v.owner, v.name
	dw.mu.Unlock()
	dlgDebug("close button %s: %d", name, choice)
	switch choice {
	case closeAskPage:
		dispatchTo(owner, "dlg-close-request", name)
	case closeFocusTop:
		if top != nil {
			go top.w.Focus()
		}
	case closeNow:
		return false
	}
	return true
}

// ---- the windows ----

// fill makes spare windows until the pool is full (one at a time, in the background).
func (dw *DialogWindows) fill() {
	for {
		dw.mu.Lock()
		if !dw.ready || dw.app.wapp == nil || dw.app.isQuitting() || sparesToMake(len(dw.spares), dw.making, dialogPoolSize) == 0 {
			dw.mu.Unlock()
			return
		}
		dw.making++
		dw.mu.Unlock()
		v := dw.newWindow()
		dw.mu.Lock()
		dw.making--
		dw.spares = append(dw.spares, v)
		dw.mu.Unlock()
	}
}

// newWindow makes a hidden dialog window, which starts loading its page at once.
func (dw *DialogWindows) newWindow() *dialogWin {
	a := dw.app
	dw.mu.Lock()
	dw.seq++
	name := fmt.Sprintf("%s%d", dialogWindowPrefix, dw.seq)
	dw.mu.Unlock()
	win := a.wapp.Window.NewWithOptions(dialogWindowOptions(name, a.opts.Theme))
	v := &dialogWin{w: win, name: name}
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if top := dw.blockingClose(v); top != nil { // a nested dialog is open above it: that one gets the focus
			e.Cancel()
			go top.w.Focus()
			return
		}
		if dw.keepOpen(v) { // the page is asked to close it the way Esc does
			e.Cancel()
			return
		}
		dw.mu.Lock()
		hadDialog := v.req != nil
		dw.mu.Unlock()
		dw.closing(v)
		// The window stays, hidden, for the next dialog (recycle). While the app quits, and for a spare that is closed
		// by the system without a dialog, it really closes.
		if hadDialog && !dw.app.isQuitting() {
			e.Cancel()
			dw.recycle(v)
		}
	})
	dw.mu.Lock()
	dw.wins[name] = v
	dw.mu.Unlock()
	return v
}

// dialogWindowOptions are the options a dialog window is made with: hidden, loading the dialog page. It cannot be
// minimised on its own, and it can never go full screen (TC's dialogs have no maximise box): on macOS it is kept out of
// full-screen Spaces, so its green button is greyed out while it cannot be resized and only zooms when it can
// (issue #138); the maximise box follows dialogZoomState each time a dialog is opened in it.
func dialogWindowOptions(name, theme string) application.WebviewWindowOptions {
	return application.WebviewWindowOptions{
		Name:             name,
		Title:            "mormiCommander",
		Width:            420,
		Height:           240,
		URL:              "/dialog.html",
		Hidden:           true,
		BackgroundColour: windowBackground,
		// No menu of its own on Windows and Linux (macOS keeps the app's menu bar).
		Windows: application.WindowsWindow{Theme: windowsTheme(theme), DisableMenu: true},
		Mac: application.MacWindow{
			Appearance:         macAppearance(theme),
			CollectionBehavior: dialogCollectionBehavior,
		},
		Linux:               application.LinuxWindow{Icon: appIcon},
		MinimiseButtonState: application.ButtonDisabled,
		MaximiseButtonState: dialogZoomState(false),
	}
}

// blockingClose is the dialog window that keeps the user from closing v: the newest one open above it (a nested dialog,
// issue #137), or nil when v may close. A window the page closes (an answer, or its owner closing) and every window while
// the app quits always may.
func (dw *DialogWindows) blockingClose(v *dialogWin) *dialogWin {
	dw.mu.Lock()
	defer dw.mu.Unlock()
	if v.byPage || v.req == nil || dw.app.isQuitting() {
		return nil
	}
	var links []dlgLink
	for _, o := range dw.wins {
		if o.req != nil && o.parent != nil {
			links = append(links, dlgLink{Name: o.name, Parent: o.parent.Name(), Order: o.order})
		}
	}
	if top := topAbove(v.name, links); top != "" {
		return dw.wins[top]
	}
	return nil
}

// closing forgets a dialog window that is closing: the dialog's page is told when the user closed it (= cancel), its
// place is kept, and the window below it gets the focus back.
func (dw *DialogWindows) closing(v *dialogWin) {
	dw.mu.Lock()
	delete(dw.wins, v.name)
	for i, s := range dw.spares {
		if s == v {
			dw.spares = append(dw.spares[:i], dw.spares[i+1:]...)
			break
		}
	}
	req, owner, byPage, shown := v.req, v.owner, v.byPage, v.shown
	placed, size, parent := v.placed, v.size, v.parent
	dw.mu.Unlock()
	if req == nil {
		return
	}
	detachOwned(v.w, v.parent)
	if shown && !v.w.IsMinimised() {
		dw.keep(v, req, placed, size)
	}
	if !byPage && owner != nil {
		dispatchTo(owner, "dlg-closed", v.name)
	}
	go func() { // (after the window has gone, so the focus does not come back to it)
		time.Sleep(10 * time.Millisecond)
		// (looked up now, not when it closed: the next question may have come up meanwhile, or the dialog below may
		// have closed too, and focusing its hidden window would bring it back empty)
		dw.mu.Lock()
		next := dw.focusAfter(req, owner, parent)
		shown := next != nil && next.shown
		dw.mu.Unlock()
		if next != nil {
			if shown { // (one still being drawn takes the focus when it is shown)
				next.w.Focus()
			}
		} else if owner != nil && !dw.app.isQuitting() {
			owner.Focus()
		}
	}()
}

// focusAfter is the dialog window that gets the focus once a dialog has closed, or nil for the owner. dw.mu is held.
func (dw *DialogWindows) focusAfter(req *DialogOpenRequest, owner, parent *application.WebviewWindow) *dialogWin {
	if req.Modeless && parent != nil {
		// (a dialog opened from the modeless Find files window gives the focus back to that window; the modeless
		// window itself gives it to its owner, which hands it on to a modal dialog of its own if it has one)
		if p := dw.wins[parent.Name()]; p != nil && p.req != nil {
			return p
		}
		return nil
	}
	if owner == nil {
		return nil
	}
	return dw.topOf(owner.Name())
}

// recycle makes a dialog window that has just closed its dialog a spare again, instead of letting it be destroyed: it
// is hidden, forgets the dialog (Go's side here, the page's side with "dlg-reset", after which the page asks for work
// again with Ready), and the next dialog takes it. So no window is made while the app runs, beyond the ones made at
// start (or a nested dialog's extra one, which stays too): making a window was what took the focus from an open dialog
// on Windows (Wails hides and shows a new window's WebView2 once its page has loaded).
func (dw *DialogWindows) recycle(v *dialogWin) {
	v.w.Hide()
	dw.mu.Lock()
	v.req, v.owner, v.ownerName, v.parent = nil, nil, "", nil
	v.shown, v.byPage, v.painted, v.ready = false, false, false, false
	v.asked, v.pending, v.woken, v.openMs, v.placedCh = time.Time{}, nil, 0, 0, nil
	v.gen++
	dw.wins[v.name] = v
	dw.spares = append(dw.spares, v)
	dw.mu.Unlock()
	dlgDebug("recycled %s", v.name)
	dispatchTo(v.w, "dlg-reset", nil)
}

// show shows a window that was given a dialog (once) and gives it the focus. gen is the use of the window the call is
// about (-1: the current one), so a late timer of an earlier dialog never shows the window for the next one.
func (dw *DialogWindows) show(v *dialogWin, gen int) {
	dw.mu.Lock()
	if v.shown || v.req == nil || dw.wins[v.name] != v || (gen >= 0 && gen != v.gen) {
		dw.mu.Unlock()
		return
	}
	v.shown = true
	v.shownAt = time.Now()
	parent, placed, cur := v.parent, v.placedCh, v.gen
	dw.mu.Unlock()
	if placed != nil {
		select {
		case <-placed:
		case <-time.After(time.Second):
		}
	}
	dlgDebug("show %s", v.name)
	prepareShow(v.w)
	v.w.Show()
	dlgDebug("shown %s visible=%v", v.name, v.w.IsVisible())
	if !showOwned(v.w, parent) { // (macOS: showing made it the key window already)
		v.w.Focus()
	}
	// A dialog that was drawn slower than one opened after it (a progress box under a question) must not keep the
	// keyboard it just took.
	dw.mu.Lock()
	var top *dialogWin
	if v.req != nil && !v.req.Modeless && v.gen == cur {
		top = dw.topOf(v.ownerName)
	}
	above := top != nil && top != v && top.shown
	dw.mu.Unlock()
	if above {
		top.w.Focus()
	}
	go dw.watch(v, time.Now(), cur)
}

// watch is the watchdog of a shown dialog window: while its page has not said the dialog is drawn (Shown), the window
// is woken now and then (dialogWake), and its page is told ("dlg-wake") so it lays the dialog out and paints it again.
func (dw *DialogWindows) watch(v *dialogWin, shownAt time.Time, gen int) {
	for wait := dialogWakeAt[0]; wait > 0; {
		time.Sleep(wait)
		dw.mu.Lock()
		var wake bool
		wake, wait = dialogWake(time.Since(shownAt), v.painted, dw.wins[v.name] == v && v.req != nil && v.gen == gen, v.woken)
		if wake {
			v.woken++
		}
		n := v.woken
		dw.mu.Unlock()
		if wake {
			dlgDebug("wake %s #%d", v.name, n)
			wakeWindow(v.w)
			dispatchTo(v.w, "dlg-wake", n)
		}
	}
}

// Focus gives the window the focus.
func (v *dialogWin) Focus() { v.w.Focus() }

// topOf is the newest shown-or-showing modal dialog window over the window named (nil for none): the one that has the
// keyboard, gets the focus when its owner is clicked, and goes below the next dialog. Modeless dialog windows (Find
// files with FindFiles.Modeless on) never count. dw.mu is held.
func (dw *DialogWindows) topOf(owner string) *dialogWin {
	var top *dialogWin
	for _, v := range dw.wins {
		if v.req != nil && !v.req.Modeless && v.ownerName == owner && (top == nil || v.order > top.order) {
			top = v
		}
	}
	return top
}

// hookOwner makes a window that opens dialogs hand the focus on to its top dialog window when it gets it, and close its
// dialog windows when it closes itself (once per window).
func (dw *DialogWindows) hookOwner(owner *application.WebviewWindow) {
	name := owner.Name()
	dw.mu.Lock()
	if dw.hooked[name] {
		dw.mu.Unlock()
		return
	}
	dw.hooked[name] = true
	dw.mu.Unlock()
	owner.OnWindowEvent(events.Common.WindowFocus, func(*application.WindowEvent) {
		dw.mu.Lock()
		top := dw.topOf(name)
		dw.mu.Unlock()
		if top != nil && top.shown {
			go top.w.Focus()
		}
	})
	owner.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		dw.mu.Lock()
		var mine []*dialogWin
		for _, v := range dw.wins {
			if v.owner == owner {
				v.byPage = true
				mine = append(mine, v)
			}
		}
		delete(dw.hooked, name)
		dw.mu.Unlock()
		for _, v := range mine {
			v.w.Close()
		}
	})
}

// of is the dialog window a call came from, or nil.
func (dw *DialogWindows) of(ctx context.Context) *dialogWin {
	w := windowOf(ctx)
	if w == nil {
		return nil
	}
	dw.mu.Lock()
	defer dw.mu.Unlock()
	return dw.wins[w.Name()]
}

// frameSize is how much bigger a dialog window is than its inside: asked of the window where the system tells it
// (macOS), else learnt from the first page (0, 0 until a page told).
func (dw *DialogWindows) frameSize(win *application.WebviewWindow) (int, int) {
	nw, nh, ok := frameExtra(win)
	dw.mu.Lock()
	defer dw.mu.Unlock()
	return pickFrame(nw, nh, ok, dw.frame)
}

// ---- the kept places (dialogwin_logic.go) ----

func (dw *DialogWindows) kept(kind string) (dialogPlace, bool) {
	s := dw.app.settings
	if s == nil {
		return dialogPlace{}, false
	}
	all, _ := s.Get("dialogWindows").(map[string]any)
	return placeFrom(all, kind)
}

// keep notes where the user left a dialog window, and its size when it was resized.
func (dw *DialogWindows) keep(v *dialogWin, req *DialogOpenRequest, placed, size [2]int) {
	s := dw.app.settings
	if s == nil || req.Kind == "" || v.owner == nil {
		return
	}
	x, y := v.w.Position()
	fw, fh := v.w.Size()
	frameW, frameH := dw.frameSize(v.w)
	w, h := fw-frameW, fh-frameH
	moved, resized := placeChanges(placed, size, x, y, w, h, req.Resizable)
	if !moved && !resized {
		return
	}
	ox, oy := v.owner.Position()
	all, _ := s.Get("dialogWindows").(map[string]any)
	_ = s.put("dialogWindows", withPlace(all, req.Kind, moved, x-ox, y-oy, resized, w, h))
}

// frameOf is a window's frame on the screen.
func frameOf(w *application.WebviewWindow) dlgRect {
	if w == nil {
		return dlgRect{}
	}
	x, y := w.Position()
	width, height := w.Size()
	return dlgRect{x, y, width, height}
}

// screenArea is the work area of the screen a window is on (zero when unknown).
func screenArea(w *application.WebviewWindow) dlgRect {
	if w == nil {
		return dlgRect{}
	}
	s, err := w.GetScreen()
	if err != nil || s == nil {
		return dlgRect{}
	}
	a := s.WorkArea
	return dlgRect{a.X, a.Y, a.Width, a.Height}
}

// cssColour reads a colour as getComputedStyle gives it ("rgb(34, 49, 72)" or "rgba(…)").
func cssColour(s string) (application.RGBA, bool) {
	var r, g, b int
	if _, err := fmt.Sscanf(strings.TrimPrefix(strings.TrimPrefix(s, "rgba("), "rgb("), "%d, %d, %d", &r, &g, &b); err != nil {
		return application.RGBA{}, false
	}
	return application.NewRGB(uint8(r), uint8(g), uint8(b)), true
}

// dispatchTo sends an event to the page of one window; the values reach the page's listener as its arguments.
func dispatchTo(w *application.WebviewWindow, event string, data ...any) {
	if w == nil {
		return
	}
	if data == nil {
		data = []any{}
	}
	w.DispatchWailsEvent(&application.CustomEvent{Name: event, Data: any(data)})
}

// ---- control mode ----

// dialogWindowInfo adds what Go knows of a dialog window to its entry in control mode's "windows".
func (dw *DialogWindows) dialogWindowInfo(name string, e map[string]any) {
	dw.mu.Lock()
	defer dw.mu.Unlock()
	e["kind"] = "dialog"
	v := dw.wins[name]
	if v == nil {
		return
	}
	e["ready"] = v.ready
	e["spare"] = v.req == nil
	if v.req != nil {
		e["dialogKind"], e["title"], e["shown"] = v.req.Kind, v.title, v.shown
		e["innerW"], e["innerH"] = v.size[0], v.size[1]
		if v.owner != nil {
			e["owner"] = v.owner.Name()
		}
		if v.parent != nil {
			e["parent"] = v.parent.Name()
		}
		if v.openMs > 0 {
			e["openMs"] = v.openMs
		}
		if v.woken > 0 {
			e["woken"] = v.woken
		}
	}
}

// isDialogWindow tells whether a window name is a dialog window's.
func isDialogWindow(name string) bool { return strings.HasPrefix(name, dialogWindowPrefix) }

func dlgDebug(f string, a ...any) {
	if os.Getenv("MC_DLG_DEBUG") != "" {
		fmt.Fprintf(os.Stderr, "%s dlg: "+f+"\n", append([]any{time.Now().Format("15:04:05.000")}, a...)...)
	}
}
