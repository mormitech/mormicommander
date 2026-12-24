//go:build linux && cgo && !android && !server && !purego

// Native file drags on Linux (board issue #108, feature_system_dragout.go). The files are offered the way file managers
// offer them (text/uri-list; with GTK 4 as a GdkFileList, which GTK also writes for sandboxed programs), so Files,
// Dolphin, Thunar and other programs receive real files. As on the other systems only a copy is offered, so a drop never
// moves a file out of its panel; a drop back inside the window arrives as an ordinary file drop and the page picks
// copy / move / link from the modifier keys.
//
// An HTML drag is not enough here: WebKitGTK keeps only one address of a text/uri-list set by a page, so a drag of
// several files would not arrive as those files.
//
// GTK is only used on its main thread; the drag runs in GTK's main loop, so starting it answers at once. The drag is
// begun from the window, not from the web view, so WebKit's and Wails' own drag handlers on the web view see it only as
// files arriving. Wails builds with GTK 4 unless the gtk3 tag is given, as dialogwin_linux.go.
package main

/*
#cgo !gtk3 pkg-config: gtk4
#cgo gtk3 pkg-config: gtk+-3.0
#include <stdlib.h>
#include <gtk/gtk.h>

extern void mcGtkDragEnded(int op);

// The modifier keys and mouse buttons held now, as GDK's mask.
static unsigned int mcPointerMask(void *w);

// The operation bits dragOpName reads (feature_system_dragout.go).
static int mcDragOp(GdkDragAction a) {
	if (a & GDK_ACTION_MOVE) return 16;
	if (a & GDK_ACTION_COPY) return 1;
	if (a & GDK_ACTION_LINK) return 2;
	return 0;
}

#if GTK_MAJOR_VERSION >= 4

static GdkSurface *mcSurface(void *w) {
	GtkNative *native = w ? gtk_widget_get_native(GTK_WIDGET(w)) : NULL;
	return native ? gtk_native_get_surface(native) : NULL;
}

static GdkDevice *mcPointer(GdkSurface *s) {
	GdkSeat *seat = gdk_display_get_default_seat(gdk_surface_get_display(s));
	return seat ? gdk_seat_get_pointer(seat) : NULL;
}

static unsigned int mcPointerMask(void *w) {
	GdkSurface *s = mcSurface(w);
	GdkDevice *dev = s ? mcPointer(s) : NULL;
	GdkModifierType mask = 0;
	double x, y;
	if (dev) gdk_surface_get_device_position(s, dev, &x, &y, &mask);
	return (unsigned int)mask;
}

static void mcDragFinished(GdkDrag *drag, gpointer data);
static void mcDragCancelled(GdkDrag *drag, GdkDragCancelReason why, gpointer data);

static void mcDragDone(GdkDrag *drag, gboolean ok) {
	int op = ok ? mcDragOp(gdk_drag_get_selected_action(drag)) : 0;
	g_signal_handlers_disconnect_by_func(drag, G_CALLBACK(mcDragFinished), NULL);
	g_signal_handlers_disconnect_by_func(drag, G_CALLBACK(mcDragCancelled), NULL);
	gdk_drag_drop_done(drag, ok);
	g_object_unref(drag);
	mcGtkDragEnded(op);
}

static void mcDragFinished(GdkDrag *drag, gpointer data) { mcDragDone(drag, TRUE); }
static void mcDragCancelled(GdkDrag *drag, GdkDragCancelReason why, gpointer data) { mcDragDone(drag, FALSE); }

static int mcStartFileDrag(void *w, char **paths, int n, const char *text) {
	GdkSurface *s = mcSurface(w);
	GdkDevice *dev = s ? mcPointer(s) : NULL;
	if (!dev || !(mcPointerMask(w) & GDK_BUTTON1_MASK)) return 0;

	GSList *files = NULL;
	for (int i = n - 1; i >= 0; i--) files = g_slist_prepend(files, g_file_new_for_path(paths[i]));
	GdkFileList *list = gdk_file_list_new_from_list(files);
	g_slist_free_full(files, g_object_unref);
	GValue v = G_VALUE_INIT;
	g_value_init(&v, GDK_TYPE_FILE_LIST);
	g_value_take_boxed(&v, list);
	GdkContentProvider *content = gdk_content_provider_new_for_value(&v);
	g_value_unset(&v);

	GdkDrag *drag = gdk_drag_begin(s, dev, content, GDK_ACTION_COPY, 0, 0);
	g_object_unref(content);
	if (!drag) return 0;
	g_signal_connect(drag, "dnd-finished", G_CALLBACK(mcDragFinished), NULL);
	g_signal_connect(drag, "cancel", G_CALLBACK(mcDragCancelled), NULL);
	gtk_drag_icon_set_child(GTK_DRAG_ICON(gtk_drag_icon_get_for_drag(drag)), gtk_label_new(text));
	gdk_drag_set_hotspot(drag, -12, -8);
	return 1;
}

#else

static unsigned int mcPointerMask(void *w) {
	GdkWindow *win = w ? gtk_widget_get_window(GTK_WIDGET(w)) : NULL;
	GdkSeat *seat = win ? gdk_display_get_default_seat(gdk_window_get_display(win)) : NULL;
	GdkDevice *dev = seat ? gdk_seat_get_pointer(seat) : NULL;
	GdkModifierType mask = 0;
	if (dev) gdk_window_get_device_position(win, dev, NULL, NULL, &mask);
	return (unsigned int)mask;
}

// The files of the drag under way are kept on its context, so a drag that is still finishing keeps its own.
#define MC_DRAG_URIS "mc-drag-uris"

static void mcDragDataGet(GtkWidget *w, GdkDragContext *ctx, GtkSelectionData *sel, guint info, guint time, gpointer data) {
	gchar **uris = g_object_get_data(G_OBJECT(ctx), MC_DRAG_URIS);
	if (uris) gtk_selection_data_set_uris(sel, uris);
}

static void mcFindWebView(GtkWidget *w, gpointer found) {
	GtkWidget **out = found;
	if (*out) return;
	if (g_strcmp0(G_OBJECT_TYPE_NAME(w), "WebKitWebView") == 0) *out = w;
	else if (GTK_IS_CONTAINER(w)) gtk_container_forall(GTK_CONTAINER(w), mcFindWebView, found);
}

// The button's release went to the drag, not to WebKit, which would go on as if the button were held (after Esc it took
// no clicks any more). So it is handed one at the pointer, as on macOS and Windows.
static void mcReleaseWebView(GtkWidget *win) {
	GtkWidget *view = NULL;
	mcFindWebView(win, &view);
	GdkWindow *gw = view ? gtk_widget_get_window(view) : NULL;
	if (!gw) return;
	GdkDevice *dev = gdk_seat_get_pointer(gdk_display_get_default_seat(gdk_window_get_display(gw)));
	double x = 0, y = 0;
	int rx = 0, ry = 0;
	gdk_window_get_device_position_double(gw, dev, &x, &y, NULL);
	gdk_window_get_root_coords(gw, (int)x, (int)y, &rx, &ry);
	GdkEvent *ev = gdk_event_new(GDK_BUTTON_RELEASE);
	ev->button.window = g_object_ref(gw);
	ev->button.send_event = TRUE;
	ev->button.time = GDK_CURRENT_TIME;
	ev->button.x = x;
	ev->button.y = y;
	ev->button.x_root = rx;
	ev->button.y_root = ry;
	ev->button.state = GDK_BUTTON1_MASK;
	ev->button.button = GDK_BUTTON_PRIMARY;
	gdk_event_set_device(ev, dev);
	gtk_widget_event(view, ev);
	gdk_event_free(ev);
}

static gboolean mcDragFailed(GtkWidget *w, GdkDragContext *ctx, GtkDragResult why, gpointer data) {
	g_object_set_data(G_OBJECT(ctx), "mc-drag-failed", GINT_TO_POINTER(1));
	return FALSE;
}

static void mcDragEnd(GtkWidget *w, GdkDragContext *ctx, gpointer data) {
	if (!g_object_get_data(G_OBJECT(ctx), MC_DRAG_URIS)) return;
	int failed = GPOINTER_TO_INT(g_object_get_data(G_OBJECT(ctx), "mc-drag-failed"));
	int op = failed ? 0 : mcDragOp(gdk_drag_context_get_selected_action(ctx));
	mcReleaseWebView(w);
	mcGtkDragEnded(op);
}

static int mcStartFileDrag(void *w, char **paths, int n, const char *text) {
	if (!w || !(mcPointerMask(w) & GDK_BUTTON1_MASK)) return 0;
	GtkWidget *win = GTK_WIDGET(w);
	if (!g_object_get_data(G_OBJECT(win), "mc-drag-source")) {
		g_object_set_data(G_OBJECT(win), "mc-drag-source", GINT_TO_POINTER(1));
		g_signal_connect(win, "drag-data-get", G_CALLBACK(mcDragDataGet), NULL);
		g_signal_connect(win, "drag-failed", G_CALLBACK(mcDragFailed), NULL);
		g_signal_connect(win, "drag-end", G_CALLBACK(mcDragEnd), NULL);
	}
	gchar **uris = g_new0(gchar *, n + 1);
	int k = 0;
	for (int i = 0; i < n; i++) {
		gchar *u = g_filename_to_uri(paths[i], NULL, NULL);
		if (u) uris[k++] = u;
	}
	GtkTargetList *targets = gtk_target_list_new(NULL, 0);
	gtk_target_list_add_uri_targets(targets, 0);
	GdkDragContext *ctx = k ? gtk_drag_begin_with_coordinates(win, targets, GDK_ACTION_COPY, GDK_BUTTON_PRIMARY, NULL, -1, -1) : NULL;
	gtk_target_list_unref(targets);
	if (!ctx) {
		g_strfreev(uris);
		return 0;
	}
	g_object_set_data_full(G_OBJECT(ctx), MC_DRAG_URIS, uris, (GDestroyNotify)g_strfreev);
	gtk_drag_set_icon_name(ctx, n > 1 ? "edit-copy" : "text-x-generic", -12, -8);
	return 1;
}

#endif

static int mcMaskShift(unsigned int m) { return (m & GDK_SHIFT_MASK) != 0; }
static int mcMaskCtrl(unsigned int m) { return (m & GDK_CONTROL_MASK) != 0; }
static int mcMaskSuper(unsigned int m) { return (m & GDK_SUPER_MASK) != 0; }
static int mcMaskButton(unsigned int m) { return (m & GDK_BUTTON1_MASK) != 0; }
static int mcMaskAlt(unsigned int m) {
#if GTK_MAJOR_VERSION >= 4
	return (m & GDK_ALT_MASK) != 0;
#else
	return (m & GDK_MOD1_MASK) != 0;
#endif
}
*/
import "C"

import (
	"fmt"
	"path/filepath"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const nativeDragSupported = true

// nativeFileDrag starts a native drag of the files from the window; false when it could not start (no window, or the
// mouse button already let go).
func nativeFileDrag(w *application.WebviewWindow, paths []string) bool {
	if w == nil || len(paths) == 0 {
		return false
	}
	text := filepath.Base(paths[0])
	if len(paths) > 1 {
		text = fmt.Sprintf("%s (+%d)", text, len(paths)-1)
	}
	return application.InvokeSyncWithResult(func() bool {
		size := C.size_t(len(paths)) * C.size_t(unsafe.Sizeof(uintptr(0)))
		cpaths := C.malloc(size)
		defer C.free(cpaths)
		arr := unsafe.Slice((**C.char)(cpaths), len(paths))
		for i, p := range paths {
			arr[i] = C.CString(p)
			defer C.free(unsafe.Pointer(arr[i]))
		}
		ctext := C.CString(text)
		defer C.free(unsafe.Pointer(ctext))
		return C.mcStartFileDrag(w.NativeWindow(), (**C.char)(cpaths), C.int(len(paths)), ctext) != 0
	})
}

// pointerMask reads the modifier keys and mouse buttons held now, on GTK's thread.
func pointerMask() C.uint {
	w, ok := application.Get().Window.GetByName(mainWindowName)
	if !ok || w == nil {
		return 0
	}
	return application.InvokeSyncWithResult(func() C.uint { return C.mcPointerMask(w.NativeWindow()) })
}

// mouseButtonDown: the left mouse button is held now (not to be called on GTK's own thread).
func mouseButtonDown() bool { return C.mcMaskButton(pointerMask()) != 0 }

// heldModifiers reads the modifier keys held now.
func heldModifiers() DragModifiers {
	m := pointerMask()
	return DragModifiers{
		ShiftKey: C.mcMaskShift(m) != 0,
		CtrlKey:  C.mcMaskCtrl(m) != 0,
		AltKey:   C.mcMaskAlt(m) != 0,
		MetaKey:  C.mcMaskSuper(m) != 0,
	}
}

//export mcGtkDragEnded
func mcGtkDragEnded(op C.int) {
	// The page is told from another goroutine, so GTK's thread is not held up.
	go dragEnded(int(op))
}
