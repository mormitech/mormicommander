// Real file drag-out (board issue #108): when a drag goes to the system (the system able), and how
// the drop of our own native drag back into the window is told apart from files dragged in from another app.
import { expect, test } from 'vitest';
import { dragPlan, NATIVE_DROP_WINDOW_MS, nativeHoverEl, ownNativeDrop, sameFiles, useNativeDrag } from '../src/features/system-dragout.js';
import { MORE_BRIDGE } from '../src/features/config/optbridge.js';

test('native drags only where the system can', () => {
  expect(useNativeDrag(true)).toBe(true);
  expect(useNativeDrag(false)).toBe(false);
  expect(useNativeDrag(undefined)).toBe(false);
});

test('there is no option for native drag-out any more', () => {
  expect(MORE_BRIDGE['DragDrop.NativeDragOut']).toBeUndefined();
});

test('sameFiles ignores order and a folder\'s trailing slash', () => {
  expect(sameFiles(['/a/x', '/a/sub'], ['/a/sub/', '/a/x'])).toBe(true);
  expect(sameFiles(['/a/x'], ['/a/x', '/a/y'])).toBe(false);
  expect(sameFiles(['/a/x'], ['/a/y'])).toBe(false);
  expect(sameFiles([], [])).toBe(false);
  expect(sameFiles(null, ['/a'])).toBe(false);
  expect(sameFiles(['/'], ['/'])).toBe(true);
});

test('ownNativeDrop: our files, while the drag runs or just after it', () => {
  const live = { from: 'left', paths: ['/a/x', '/a/y'], native: true };
  expect(ownNativeDrop(live, ['/a/y', '/a/x'], 1000)).toBe(live);
  expect(ownNativeDrop(live, ['/b/other'], 1000)).toBe(null);

  const ended = { ...live, endedAt: 10_000 };
  expect(ownNativeDrop(ended, ['/a/x', '/a/y'], 10_000 + NATIVE_DROP_WINDOW_MS)).toBe(ended);
  expect(ownNativeDrop(ended, ['/a/x', '/a/y'], 10_001 + NATIVE_DROP_WINDOW_MS)).toBe(null);

  // an HTML drag (not native) or none at all: the files came from another app
  expect(ownNativeDrop({ from: 'left', paths: ['/a/x'] }, ['/a/x'], 0)).toBe(null);
  expect(ownNativeDrop(null, ['/a/x'], 0)).toBe(null);
});

test('dragPlan: local panels drag natively; archives and servers are dragged by the page, whatever their size', () => {
  expect(dragPlan({ supported: true, kind: 'local' })).toBe('native');
  expect(dragPlan({ supported: true, kind: undefined })).toBe('native');
  for (const kind of ['archive', 'ftp', 'sftp', 'other']) {
    expect(dragPlan({ supported: true, kind })).toBe('inside');
    expect(dragPlan({ supported: false, kind })).toBe('inside');
  }
  expect(dragPlan({ supported: true, kind: 'results' })).toBe('html');
  expect(dragPlan({ supported: true, kind: 'network' })).toBe('html');
  expect(dragPlan({ supported: false, kind: 'local' })).toBe('html');
});

test('nativeHoverEl lights only allowed targets of our own native drag', () => {
  const el = {};
  const d = { native: true, paths: ['/a/x'] };
  expect(nativeHoverEl(d, { el }, () => true)).toBe(el);
  expect(nativeHoverEl(d, { el }, () => false)).toBe(null);
  expect(nativeHoverEl({ paths: ['/a/x'] }, { el }, () => true)).toBe(null);
  expect(nativeHoverEl(d, null, () => true)).toBe(null);
  expect(nativeHoverEl(d, { kind: 'cmdline' }, () => true)).toBe(null);
});

// What other programs get from an HTML drag (the native drag off): file URLs and paths, with every awkward character
// of a music file's name encoded so the URL still names that file.
test('htmlDragData: own data always, file URLs and paths only when dragging out is allowed', async () => {
  const { htmlDragData, fileURL } = await import('../src/features/system-dnd.js');
  const paths = ['/Volumes/music/flac/BRAVO HITS/02 - E-Rotic - Sex On The Phone.flac', '/m/Ünnepi #3 [1995]?.mp3'];
  const d = htmlDragData('left', paths, true);
  expect(JSON.parse(d['application/x-mormicommander'])).toEqual({ side: 'left', paths });
  expect(d['text/uri-list']).toBe('file:///Volumes/music/flac/BRAVO%20HITS/02%20-%20E-Rotic%20-%20Sex%20On%20The%20Phone.flac\r\nfile:///m/%C3%9Cnnepi%20%233%20%5B1995%5D%3F.mp3');
  expect(d['text/plain']).toBe(paths.join('\n'));
  expect(Object.keys(htmlDragData('right', paths, false))).toEqual(['application/x-mormicommander']);
  for (const p of paths) expect(decodeURIComponent(new URL(fileURL(p)).pathname)).toBe(p);
  expect(fileURL('C:\\Music\\a b.flac')).toBe('file:///C:/Music/a%20b.flac');
});
