// Native file drags on macOS (board issue #108, feature_system_dragout_darwin.go). mcStartFileDrag begins an AppKit
// dragging session of file URLs from the main window's web view, the way a Finder window drags files, so Finder and
// other apps receive real files. The page has cancelled its own HTML drag before asking, while the mouse button is
// still down; the session is started with a made-up "mouse dragged" event at the pointer, as AppKit wants an event.
// Other programs are offered a copy (and "generic", which some players need), never a move, so a drop on Finder never
// moves a file out of its panel; inside this app
// every operation is offered and the page picks one from the modifier keys. When the session ends the web view is
// given the mouse-up it never saw (the session took the mouse), and Go is told what the drop did (mcDragEnded).
//
// The file is compiled without ARC, so objects are retained and released by hand.

#import <Cocoa/Cocoa.h>

extern void mcDragEnded(int op);

static void mcDumpPasteboard(NSPasteboard *pb, NSString *label);

@interface MCFileDragSource : NSObject <NSDraggingSource>
@property (assign) NSView *view;
@end

// The source of the drag under way (nil when none): only one native drag runs at a time.
static MCFileDragSource *mcSource = nil;

// mcFindWebView finds the web view inside a window's views (nil when there is none).
static NSView *mcFindWebView(NSView *v) {
	Class wk = NSClassFromString(@"WKWebView");
	if (!v || !wk) return nil;
	if ([v isKindOfClass:wk]) return v;
	for (NSView *s in [v subviews]) {
		NSView *f = mcFindWebView(s);
		if (f) return f;
	}
	return nil;
}

// mcMouseEvent makes a left mouse event of the given type at a point in the window.
static NSEvent *mcMouseEvent(NSEventType type, NSWindow *win, NSPoint p, float pressure) {
	return [NSEvent mouseEventWithType:type
				  location:p
			     modifierFlags:[NSEvent modifierFlags]
				 timestamp:[[NSProcessInfo processInfo] systemUptime]
			      windowNumber:[win windowNumber]
				   context:nil
			       eventNumber:0
				clickCount:1
				  pressure:pressure];
}

// mcFileWriter is what a dragged file puts on the drag pasteboard: its file URL, as Finder does. AppKit adds the older
// NSFilenamesPboardType list for programs that only read that (VLC's playlist, for one); mcPasteboardTypes checks it.
static id<NSPasteboardWriting> mcFileWriter(NSString *path) {
	return [NSURL fileURLWithPath:path];
}

// mcPasteboardTypes writes the files to a private pasteboard the way a drag does and reads them back as another
// program would (for the tests, feature_system_dragout_darwin_test.go): the types of the first item, the file names of
// the old NSFilenamesPboardType list and the file URLs, each line "type\t…", "name\t…" or "url\t…". The answer is
// malloc'ed (the caller frees it); NULL when nothing could be written.
char *mcPasteboardTypes(char **paths, int n) {
	@autoreleasepool {
		NSPasteboard *pb = [NSPasteboard pasteboardWithUniqueName];
		NSMutableArray *ws = [NSMutableArray array];
		for (int i = 0; i < n; i++) {
			if (paths[i]) [ws addObject:mcFileWriter([NSString stringWithUTF8String:paths[i]])];
		}
		[pb clearContents];
		if (![pb writeObjects:ws]) {
			[pb releaseGlobally];
			return NULL;
		}
		NSMutableString *out = [NSMutableString string];
		NSPasteboardItem *first = [[pb pasteboardItems] firstObject];
		for (NSString *t in [first types]) [out appendFormat:@"type\t%@\n", t];
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
		id names = [pb propertyListForType:NSFilenamesPboardType];
#pragma clang diagnostic pop
		if ([names isKindOfClass:[NSArray class]]) {
			for (id f in names) [out appendFormat:@"name\t%@\n", f];
		}
		NSArray *urls = [pb readObjectsForClasses:@[[NSURL class]] options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}];
		for (NSURL *u in urls) [out appendFormat:@"url\t%@\n", [u path]];
		[pb releaseGlobally];
		return strdup([out UTF8String]);
	}
}

@implementation MCFileDragSource

- (NSDragOperation)draggingSession:(NSDraggingSession *)session
	sourceOperationMaskForDraggingContext:(NSDraggingContext)context {
	if (context == NSDraggingContextWithinApplication) {
		return NSDragOperationCopy | NSDragOperationLink | NSDragOperationMove | NSDragOperationGeneric;
	}
	// Copy, and Generic ("as the target likes"): some programs take a file drop only when the source allows Generic, as
	// a Finder drag does (VLC's playlist); a Finder drop still copies, as there is no Move in the mask.
	return NSDragOperationCopy | NSDragOperationGeneric;
}

- (void)draggingSession:(NSDraggingSession *)session
	   endedAtPoint:(NSPoint)screenPoint
	      operation:(NSDragOperation)operation {
	NSView *v = self.view;
	NSWindow *win = [v window];
	mcDumpPasteboard([session draggingPasteboard], [NSString stringWithFormat:@"end operation=%lu at %.0f,%.0f", (unsigned long)operation, screenPoint.x, screenPoint.y]);
	if (v && win) {
		NSPoint p = [win convertPointFromScreen:screenPoint];
		[v mouseUp:mcMouseEvent(NSEventTypeLeftMouseUp, win, p, 0)];
	}
	mcDragEnded((int)operation);
	if (mcSource == self) {
		[mcSource autorelease];
		mcSource = nil;
	}
}

@end

// mcDumpPasteboard appends what a drag pasteboard holds (each item's types and the value of each type) under a label to
// mormicommander-dragdump.txt in the temp folder, so a drop that gets the wrong thing can be looked at.
static void mcDumpPasteboard(NSPasteboard *pb, NSString *label) {
	NSMutableString *out = [NSMutableString stringWithFormat:@"%@ %@ pasteboard %@\n", [NSDate date], label, [pb name]];
	for (NSPasteboardItem *it in [pb pasteboardItems]) {
		[out appendString:@"item\n"];
		for (NSString *t in [it types]) {
			NSString *v = [it stringForType:t];
			[out appendFormat:@"  %@ = %@\n", t, v ? v : @"(data)"];
		}
	}
	NSString *f = [NSTemporaryDirectory() stringByAppendingPathComponent:@"mormicommander-dragdump.txt"];
	NSFileHandle *h = [NSFileHandle fileHandleForWritingAtPath:f];
	if (!h) {
		[out writeToFile:f atomically:YES encoding:NSUTF8StringEncoding error:nil];
		return;
	}
	[h seekToEndOfFile];
	[h writeData:[out dataUsingEncoding:NSUTF8StringEncoding]];
	[h closeFile];
}

// mcStartFileDrag begins a drag of n files from the window w (an NSWindow). It answers 1 when the drag started, 0 when
// it could not (no window, no files, a drag already under way, or the mouse button no longer down).
int mcStartFileDrag(void *w, char **paths, int n) {
	@autoreleasepool {
		if (!w || n <= 0 || mcSource) return 0;
		if (([NSEvent pressedMouseButtons] & 1) == 0) return 0;
		NSWindow *win = (NSWindow *)w;
		NSView *view = mcFindWebView([win contentView]);
		if (!view) view = [win contentView];
		if (!view) return 0;
		NSPoint wp = [win convertPointFromScreen:[NSEvent mouseLocation]];
		NSPoint vp = [view convertPoint:wp fromView:nil];

		NSMutableArray *items = [NSMutableArray arrayWithCapacity:n];
		for (int i = 0; i < n; i++) {
			NSString *s = paths[i] ? [NSString stringWithUTF8String:paths[i]] : nil;
			if (!s) continue;
			NSDraggingItem *it = [[[NSDraggingItem alloc] initWithPasteboardWriter:mcFileWriter(s)] autorelease];
			NSImage *icon = [[NSWorkspace sharedWorkspace] iconForFile:s];
			[icon setSize:NSMakeSize(32, 32)];
			CGFloat off = (CGFloat)(i < 4 ? i : 4) * 4;
			[it setDraggingFrame:NSMakeRect(vp.x - 16 + off, vp.y - 16 - off, 32, 32) contents:icon];
			[items addObject:it];
		}
		if ([items count] == 0) return 0;

		mcSource = [[MCFileDragSource alloc] init];
		mcSource.view = view;
		NSDraggingSession *session = [view beginDraggingSessionWithItems:items
									   event:mcMouseEvent(NSEventTypeLeftMouseDragged, win, wp, 1)
									  source:mcSource];
		if (!session) {
			[mcSource release];
			mcSource = nil;
			return 0;
		}
		[[NSFileManager defaultManager] removeItemAtPath:[NSTemporaryDirectory() stringByAppendingPathComponent:@"mormicommander-dragdump.txt"] error:nil];
		mcDumpPasteboard([session draggingPasteboard], @"start");
		session.animatesToStartingPositionsOnCancelOrFail = YES;
		session.draggingFormation = NSDraggingFormationPile;
		return 1;
	}
}

// mcModifierFlags are the modifier keys held now (NSEventModifierFlags).
unsigned long mcModifierFlags(void) {
	return (unsigned long)[NSEvent modifierFlags];
}

// mcLeftButtonDown answers 1 while the left mouse button is held (Quartz event state, readable from any thread).
int mcLeftButtonDown(void) {
	return CGEventSourceButtonState(kCGEventSourceStateCombinedSessionState, kCGMouseButtonLeft) ? 1 : 0;
}
