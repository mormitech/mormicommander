// @vitest-environment happy-dom
// The keyboard through a chain of questions: Tab and the arrow keys between buttons (core/dialogkeys.js), the focus
// after the last answer (core/dialogs.js), and windows opened in the order of their dialogs (core/mirror.js).
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

globalThis.WeakRef = class StrongRef { constructor(v) { this.v = v; } deref() { return this.v; } }; // (see mirror.test.js)

const opened = [];
vi.mock('../src/core/go.js', () => {
  const go = new Proxy({}, { get: (_, obj) => new Proxy({}, { get: (_, m) => (...args) => {
    if (obj === 'DialogWindows' && m === 'Open') return new Promise((resolve) => { opened.push({ req: args[0], resolve }); });
    return Promise.resolve(null);
  } }) });
  return { go, on: () => () => {}, errText: String };
});
let windows = false;
vi.mock('../src/core/settings.js', () => ({ getSetting: (k, d) => (k === 'dialogsInWindows' ? windows : d) }));

const { modal, messageDialog, inputDialog } = await import('../src/core/dialogs.js');
const { keyTakenHere } = await import('../src/core/mirror-events.js');

const press = (key, init = {}) => {
  const ev = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...init });
  document.activeElement.dispatchEvent(ev);
  return ev;
};
const at = () => document.activeElement.textContent;
const tick = () => new Promise((r) => setTimeout(r, 0));

let list;
beforeEach(() => { windows = false; opened.length = 0; list = document.createElement('div'); list.tabIndex = 0; document.body.append(list); list.focus(); });
afterEach(() => { document.body.innerHTML = ''; });

test('Tab and the arrow keys go round the buttons of a question; the answer gives the focus back', async () => {
  const p = messageDialog({ Title: 'Delete', Message: 'Sure?', Buttons: ['Yes', 'All', 'Cancel'] });
  expect(at()).toBe('Yes');
  expect(press('ArrowRight').defaultPrevented).toBe(true);
  expect(at()).toBe('All');
  press('Tab');
  expect(at()).toBe('Cancel');
  press('Tab');
  expect(at()).toBe('Yes');
  press('Tab', { shiftKey: true });
  expect(at()).toBe('Cancel');
  press('ArrowLeft');
  expect(at()).toBe('All');
  document.activeElement.click();
  expect(await p).toBe('All');
  expect(document.activeElement).toBe(list);
});

test('a dialog with a field keeps the browser\'s keys', async () => {
  const p = inputDialog({ title: 'Name', value: 'a' });
  expect(press('ArrowRight').defaultPrevented).toBe(false);
  expect(press('Tab').defaultPrevented).toBe(false);
  press('Escape');
  await p;
});

test('the dialog window leaves these keys to the page only in a dialog of buttons', () => {
  document.body.innerHTML = '<form class="mc-box"><button id="b">Yes</button></form><form class="mc-box"><input id="i"><button id="c">OK</button></form>';
  const ev = (id, key) => ({ key, target: document.getElementById(id) });
  expect(keyTakenHere(ev('b', 'Tab'))).toBe(true);
  expect(keyTakenHere(ev('b', 'ArrowLeft'))).toBe(true);
  expect(keyTakenHere(ev('i', 'ArrowLeft'))).toBe(false);
  expect(keyTakenHere(ev('c', 'Tab'))).toBe(false);
});

test('the focus comes back to the panel when the box below a question closed first', async () => {
  let closeBox;
  const box = modal((b, done) => { b.innerHTML = '<button>Stop</button>'; closeBox = done; }, null, {});
  const q = messageDialog({ Title: 'Q', Message: 'Sure?', Buttons: ['Yes', 'No'] });
  closeBox();
  await box;
  expect(at()).toBe('Yes'); // (the open question keeps the keyboard)
  document.activeElement.click();
  await q;
  expect(document.activeElement).toBe(list);
});

test('two dialogs at the same moment open their windows one after the other', async () => {
  windows = true;
  messageDialog({ Title: 'First', Message: 'a' });
  messageDialog({ Title: 'Second', Message: 'b' });
  await tick();
  expect(opened.map((o) => o.req.title)).toEqual(['First']);
  opened[0].resolve({ name: 'dialog-1', w: 1, h: 1 });
  await tick();
  expect(opened.map((o) => o.req.title)).toEqual(['First', 'Second']);
});
