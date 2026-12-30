// @vitest-environment happy-dom
// The buttons of a question in a dialog window, with a page that behaves as in WebView2 on Windows: while the dialog's
// window is the active one, focus() moves document.activeElement in the owning page but sends no focusin event. The
// marked button in the window has to follow all the same (core/mirror.js flush).
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { Window } from 'happy-dom';

globalThis.WeakRef = class StrongRef { constructor(v) { this.v = v; } deref() { return this.v; } }; // (see mirror.test.js)

const handlers = {}, pushes = [];
let open = null, n = 0;
vi.mock('../src/core/go.js', () => {
  const go = new Proxy({}, { get: (_, obj) => new Proxy({}, { get: (_, m) => (...args) => {
    if (obj === 'DialogWindows' && m === 'Open') { open = { req: args[0], name: `dialog-${++n}` }; return Promise.resolve({ name: open.name, w: args[0].w, h: args[0].h }); }
    if (obj === 'DialogWindows' && m === 'Push') pushes.push(args);
    return Promise.resolve(null);
  } }) });
  return { go, on: (ev, fn) => { handlers[ev] = fn; return () => {}; }, errText: String };
});
vi.mock('../src/core/settings.js', () => ({ getSetting: (_, d) => d }));

const { messageDialog, modal } = await import('../src/core/dialogs.js');
const { Copy } = await import('../src/core/mirror-copy.js');
const { keyMsg } = await import('../src/core/mirror-events.js');

const silent = (ev) => ev.stopImmediatePropagation(); // (no focus event reaches the page's own listener)
const tick = () => new Promise((r) => setTimeout(r, 30));

// the dialog window: a copy in a document of its own that sends the keys and its own focus changes
async function dialogWindow() {
  await tick();
  const { req, name } = open;
  const doc = new Window().document;
  const copy = new Copy(doc);
  doc.body.append(copy.root(req.payload.tree));
  copy.nodes.get(req.payload.focus)?.focus();
  let q = 0, seen = pushes.length;
  const send = (m) => handlers['dlg-input'](name, { q: ++q, ...m });
  const sync = async () => { await tick(); for (; seen < pushes.length; seen++) if (pushes[seen][0] === name) copy.apply(pushes[seen][1]); };
  return {
    doc, send, copy, sync,
    at: () => doc.activeElement.textContent,
    press: async (key, o = {}) => { send(keyMsg(copy, { key, code: key, ...o }, 'keydown', doc.activeElement)); await sync(); },
  };
}

beforeEach(() => { for (const t of ['focus', 'focusin']) window.addEventListener(t, silent, true); });
afterEach(() => { for (const t of ['focus', 'focusin']) window.removeEventListener(t, silent, true); document.body.innerHTML = ''; });

for (const label of ['Move to Recycle Bin', 'Delete']) {
  test(`arrow keys and Tab move the marked button in the window ("${label}")`, async () => {
    const answer = messageDialog({ Title: 'Delete', Message: 'Sure?', Buttons: [label, 'Cancel'], DefaultButton: label });
    const w = await dialogWindow();
    expect(w.at()).toBe(label);
    for (const [key, o, want] of [['ArrowRight', {}, 'Cancel'], ['ArrowLeft', {}, label], ['ArrowDown', {}, 'Cancel'], ['ArrowUp', {}, label],
      ['Tab', {}, 'Cancel'], ['Tab', { shiftKey: true }, label], ['ArrowRight', {}, 'Cancel']]) {
      await w.press(key, o);
      expect(w.at(), key).toBe(want);
    }
    await w.press('Enter'); // the marked button is the one that answers
    expect(await answer).toBe('Cancel');
  });
}

test('a focus moved by the dialog itself, later, also shows in the window; one made in the window is not sent back', async () => {
  let box;
  modal((b) => { box = b; b.innerHTML = '<input id="x"><button id="y" type="button">Y</button><button id="z" type="button">Z</button>'; }, null, {});
  const w = await dialogWindow();
  box.querySelector('#z').focus();
  await w.sync();
  expect(w.at()).toBe('Z');
  const before = pushes.length;
  const y = [...w.copy.nodes].find(([, el]) => el.textContent === 'Y' && el.localName === 'button');
  y[1].focus();
  w.send({ t: 'focus', i: y[0] });
  await w.sync();
  expect(document.activeElement.id).toBe('y');
  expect(pushes.slice(before).flatMap((p) => p[1].ops).filter((o) => o.o === 'f')).toEqual([]);
});
