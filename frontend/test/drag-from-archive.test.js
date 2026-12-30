// @vitest-environment happy-dom
// Dragging files out of an archive or a server: nothing at all is asked of Go while the mouse moves; letting the button
// go over a target starts one copy, straight to it, whatever it is (a folder, another archive, a server).
import { beforeEach, expect, test, vi } from 'vitest';

globalThis.requestAnimationFrame = (f) => setTimeout(f, 0);
let calls = [];
const kinds = (p) => ({ kind: /\.zip(\/|$)/.test(p) ? 'archive' : /:\/\//.test(p) ? 'other' : 'local', readOnly: p.includes('locked'), readOnlyWhy: p.includes('locked') ? 'It is locked.' : '' });
vi.mock('../src/core/go.js', () => {
  const go = new Proxy({}, { get: (_, o) => new Proxy({}, { get: (_t, m) => (...a) => {
    if (o === 'SystemDrag' && m === 'Supported') return Promise.resolve(true);
    calls.push([`${o}.${m}`, ...a]);
    if (m === 'PathInfo') return Promise.resolve(kinds(a[0]));
    if (m === 'ParseTarget') return Promise.resolve({ dir: a[0].replace(/\/$/, ''), rename: '', dirExists: !a[0].includes('missing') });
    if (m === 'PlanTransfer') return Promise.resolve({ sources: a[0], dest: a[2], move: a[1] });
    return Promise.resolve(null);
  } }) });
  return { go, on: () => () => {}, onFileDrop: () => {}, errText: (e) => String(e?.message || e) };
});
const jobs = [];
vi.mock('../src/core/jobs.js', () => ({ runJob: (req) => { jobs.push(['job', req]); return Promise.resolve({ state: 'done' }); }, jobBackends: [], holdProgress: () => () => {} }));
const { app } = await import('../src/core/app.js');
const dnd = await import('../src/features/system-dnd.js');

const flashes = [];
let under = null;
function panel(side, path) {
  const el = document.createElement('div');
  el.className = 'panel';
  el.innerHTML = '<div class="list"><div class="rows"><div class="row" data-i="0">docs</div><div class="row" data-i="1">a.txt</div></div></div>';
  document.body.append(el);
  const entries = [{ name: 'docs', dir: true }, { name: 'a.txt' }];
  return { side, path, el, entries, parent: '/', rowH: 20, $: { rows: el.querySelector('.rows'), list: el.querySelector('.list') },
    cur: entries[1], isSelected: () => true, selectedEntries: () => entries, fullPath(n) { return `${this.path}/${n}`; }, focusName: () => {}, reload: () => Promise.resolve(), vfs: kinds(path) };
}
const left = panel('left', '/z/x.zip'), right = panel('right', '/dest');
Object.assign(app, { panels: [left, right], volumes: [], platform: 'linux', demo: false, config: { values: {} },
  setting: (k, d) => (k === 'confirmDrop' ? false : d), flash: (m) => flashes.push(m), setActive: () => {}, on: () => {},
  isRemote: (p) => /^(sftp|webdav):\/\//.test(p), netJob: (req) => { jobs.push(['net', req]); return Promise.resolve({ state: 'done' }); } });
document.elementFromPoint = () => under;
dnd.init(app);

const tick = () => new Promise((r) => setTimeout(r, 20));
const ptr = (type, o = {}) => document.dispatchEvent(Object.assign(new Event(type, { bubbles: true }), { clientX: 50, clientY: 50, button: 0, buttons: type === 'pointerup' ? 0 : 1, ...o }));
async function begin() {
  under = left.$.rows.children[1];
  const ev = Object.assign(new Event('dragstart', { bubbles: true, cancelable: true }), { clientX: 10, clientY: 10 });
  under.dispatchEvent(ev);
  expect(ev.defaultPrevented).toBe(true); // (the browser's own drag does not run)
}
const go = (path) => { right.path = path; right.vfs = kinds(path); under = right.$.list; };

beforeEach(async () => { await tick(); calls = []; jobs.length = 0; flashes.length = 0; left.path = '/z/x.zip'; left.vfs = kinds(left.path); });

test('nothing happens until the button is let go, then one copy goes straight to the target', async () => {
  await begin();
  go('/dest');
  for (let i = 0; i < 5; i++) ptr('pointermove', { clientX: 50 + i });
  await tick();
  expect(calls).toEqual([]);
  expect(jobs).toEqual([]);
  expect(right.$.list.classList.contains('mc-system-drop')).toBe(true);
  expect(document.querySelector('.mc-system-dragging').textContent).toBe('2 files');
  ptr('pointerup');
  await tick();
  expect(jobs).toEqual([['job', expect.objectContaining({ kind: 'copy', sources: ['/z/x.zip/docs', '/z/x.zip/a.txt'], target: '/dest' })]]);
  expect(calls.some(([n]) => n.startsWith('SystemDrag'))).toBe(false);
  expect(document.querySelector('.mc-system-dragging')).toBe(null);
  expect(right.$.list.classList.contains('mc-system-drop')).toBe(false);
});

for (const [what, from, to, by] of [['another zip', '/z/x.zip', '/z/y.zip/in', 'job'], ['a server', '/z/x.zip', 'webdav://h/pub', 'net'],
  ['a folder, from a server', 'sftp://h/pub', '/dest', 'net'], ['a zip, from a server', 'sftp://h/pub', '/z/y.zip', 'net']]) {
  test(`dropped on ${what}`, async () => {
    left.path = from; left.vfs = kinds(from);
    await begin();
    go(to);
    ptr('pointermove');
    ptr('pointerup', { shiftKey: true });
    await tick();
    expect(jobs).toEqual([[by, expect.objectContaining({ kind: 'move', target: to, sources: [`${from}/docs`, `${from}/a.txt`] })]]);
  });
}

test('Esc, its own folder, outside the window, a lost button and a locked archive copy nothing', async () => {
  await begin(); go('/dest'); ptr('pointermove');
  window.dispatchEvent(Object.assign(new Event('keydown'), { key: 'Escape' }));
  ptr('pointerup');
  await begin(); under = left.$.list; ptr('pointermove'); ptr('pointerup');
  await begin(); go('/dest'); ptr('pointermove', { buttons: 0 }); ptr('pointerup');
  await tick();
  expect(flashes).toEqual([]);
  await begin(); under = null; ptr('pointermove'); ptr('pointerup');
  expect(flashes.pop()).toMatch(/only be dropped in this window/);
  await begin(); go('/z/locked.zip'); ptr('pointermove'); ptr('pointerup');
  await tick();
  expect(flashes.pop()).toBe('It is locked.');
  expect(jobs).toEqual([]);
  expect(document.querySelector('.mc-system-dragging')).toBe(null);
});

test('ordinary files still go the ordinary way, and onto a server with the network jobs', async () => {
  await dnd.performDrop(app, ['/a/b.txt'], { kind: 'folder', path: '/dest' }, 'copy', null);
  expect(calls.some(([n]) => n === 'SystemClip.PlanTransfer')).toBe(true);
  jobs.length = 0;
  await dnd.performDrop(app, ['/a/b.txt'], { kind: 'folder', path: 'webdav://h/pub' }, 'copy', null);
  expect(jobs).toEqual([['net', expect.objectContaining({ sources: ['/a/b.txt'], target: 'webdav://h/pub' })]]);
});
