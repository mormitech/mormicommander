// @vitest-environment happy-dom
// The cloud icons in the rows (features/cloud.js): the rows drawn are asked about in one call, the answer redraws them,
// and a folder that is not synced is asked about once per listing.
import { expect, test, vi } from 'vitest';

const calls = [];
let reply;
vi.mock('../src/core/go.js', () => {
  const go = new Proxy({}, { get: (_, obj) => new Proxy({}, { get: (_, m) => (...args) => {
    if (obj === 'Cloud') { calls.push(args); return Promise.resolve(reply(...args)); }
    return Promise.resolve(null);
  } }) });
  return { go, on: () => () => {}, errText: String, onFileDrop: () => () => {}, setClipboardText: async () => true };
});

const { Panel } = await import('../src/core/panel.js');
const { state } = await import('../src/features/config/util.js');
const { app } = await import('../src/core/app.js');
await import('../src/features/cloud.js');

const wait = () => new Promise((r) => setTimeout(r, 60));
function panel(path, names) {
  const entries = names.map((name) => ({ name, flags: 0 }));
  const p = { path, all: entries, entries, drawn: 0, renderRows() { this.drawn++; this.classes = this.entries.map((e) => Panel.extraRowClass(this, e).trim()); } };
  Object.defineProperty(app, 'panels', { value: [p], configurable: true, writable: true });
  return p;
}

test('rows of a synced folder get their state', async () => {
  state.values = { 'Display.CloudMark': '1' };
  reply = () => ({ in: true, service: 'OneDrive', states: { a: 'synced', b: 'online' } });
  const p = panel('/od', ['a', 'b', 'c']);
  p.renderRows();
  await wait();
  expect(calls).toEqual([['/od', ['a', 'b', 'c']]]);
  expect(p.classes).toEqual(['mc-cloud mc-cloud-synced', 'mc-cloud mc-cloud-online', '']);
  expect(p.drawn).toBe(2);
  p.renderRows();
  await wait();
  expect(calls.length).toBe(1);
  // a reread keeps the icons and asks again
  reply = () => ({ in: true, states: { a: 'syncing', b: 'online' } });
  p.all = p.entries = p.entries.map((e) => ({ ...e }));
  p.renderRows();
  expect(p.classes[0]).toBe('mc-cloud mc-cloud-synced');
  await wait();
  expect(p.classes[0]).toBe('mc-cloud mc-cloud-syncing');
});

test('an ordinary folder is asked about once; servers and the option off never', async () => {
  calls.length = 0;
  reply = () => ({ in: false, states: null });
  const p = panel('/tmp', ['a']);
  p.renderRows();
  await wait();
  p.entries = [...p.entries, { name: 'b', flags: 0 }];
  p.renderRows();
  await wait();
  expect(calls.length).toBe(1);
  panel('sftp://h/x', ['a']).renderRows();
  await wait();
  state.values = { 'Display.CloudMark': '0' };
  const q = panel('/od2', ['a']);
  q.renderRows();
  await wait();
  expect(calls.length).toBe(1);
  expect(q.classes).toEqual(['']);
});
