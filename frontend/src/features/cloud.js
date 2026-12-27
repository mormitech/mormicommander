// Cloud state icons (issue #30, F-873; Go: feature_cloud.go, internal/cloudfile): in a folder that OneDrive, Google
// Drive, iCloud Drive or another service syncs, a small cloud after each name tells whether the file is only in the
// cloud (plain cloud), syncing (arrows), only on this computer (struck through), synced (tick) or could not be synced
// (exclamation mark). Options > Display > "Show the cloud state of files in synced folders" (Display.CloudMark).
//
// The state comes from the system's own record, so nothing is downloaded and no server is asked. Each answer takes about
// a millisecond, so only the rows on screen are asked about, after they are drawn. A folder is asked first whether it
// is synced at all; outside synced folders that is the only question per listing. The icons follow changes: files that
// are syncing (or not uploaded yet) are asked about every 2 seconds, the others every 15, while the window is in front.

import './cloud.css';
import { Panel } from '../core/panel.js';
import { go } from '../core/go.js';
import { t } from '../core/i18n.js';
import { app as theApp } from '../core/app.js';
import { addControlCommand } from '../core/control.js';
import { isLocal } from './system-lib.js';
import { on } from './config/util.js';
import { shownState, cloudIcon, unsettled, STATE_TEXT } from './cloud-lib.js';

const FAST = 2000, SLOW = 15000;
const enabled = () => on('Display.CloudMark');
const infos = new WeakMap(); // panel → {path, all, in, service, states, want, busy, at}

// infoOf is what is known of the folder a panel shows. A reread keeps the old states (no flicker) but asks again.
function infoOf(p) {
  let i = infos.get(p);
  if (!i || i.path !== p.path) infos.set(p, (i = { path: p.path, all: p.all, in: null, service: '', states: new Map(), asked: new Set(), want: new Set(), busy: false, slowAt: Date.now() }));
  else if (i.all !== p.all) { i.all = p.all; i.in = i.in || null; i.asked.clear(); }
  return i;
}

const usable = (p) => enabled() && !!p.path && isLocal(p.path);

function stateOf(p, e) {
  if (!usable(p) || !e || e.up) return '';
  return shownState(e, infoOf(p).states.get(e.name));
}

let timer = 0;
function wantRow(p, e) {
  const i = infoOf(p);
  if (i.in === false || i.asked.has(e.name)) return;
  i.want.add(e.name);
  if (!timer) timer = setTimeout(() => { timer = 0; for (const q of theApp.panels || []) ask(q); }, 30);
}

// ask gets the states of the wanted names of a panel's folder.
async function ask(p) {
  if (!usable(p)) return;
  const i = infoOf(p);
  if (i.busy || !i.want.size) return;
  const names = [...i.want], all = i.all;
  i.want.clear();
  i.busy = true;
  for (const n of names) i.asked.add(n);
  let r = null;
  try { r = await go.Cloud.States(i.path, names); } catch { /* no Go side (tests) */ }
  i.busy = false;
  if (infos.get(p) !== i) return; // the panel went to another folder
  let changed = false;
  if (r?.late) i.asked.clear(); // (the service did not answer in time: the next redraw asks again)
  if (r && !r.late) {
    if (i.all === all) i.in = !!r.in;
    i.service = r.service || '';
    for (const n of names) {
      const s = (r.in && r.states?.[n]) || '';
      if ((i.states.get(n) || '') === s) continue;
      if (s) i.states.set(n, s); else i.states.delete(n);
      changed = true;
    }
  }
  if (changed) p.renderRows();
  if (i.want.size) ask(p);
}

Panel.rowClassHooks.push((p, e) => {
  if (!usable(p)) return '';
  wantRow(p, e);
  const s = stateOf(p, e);
  return s ? `mc-cloud mc-cloud-${s}` : '';
});

// marks adds the icons to the rows just drawn.
function marks(p) {
  for (const row of p.$.rows.children) {
    if (!row.classList.contains('mc-cloud') || row.querySelector('.mc-cloud-mark')) continue;
    const s = stateOf(p, p.entries[+row.dataset.i]);
    if (!s) continue;
    const m = document.createElement('span');
    m.className = 'mc-cloud-mark';
    const service = infoOf(p).service;
    m.title = `${service ? `${service}: ` : ''}${t(STATE_TEXT[s])}`;
    m.innerHTML = cloudIcon(s);
    (row.querySelector('.n') || row).append(m);
  }
}

// again asks once more about the rows on screen whose state may have changed.
function again() {
  if (!document.hasFocus() || document.visibilityState !== 'visible') return;
  for (const p of theApp.panels || []) {
    if (!usable(p)) continue;
    const i = infoOf(p);
    if (!i.in) continue;
    const slow = Date.now() - i.slowAt >= SLOW;
    if (slow) i.slowAt = Date.now();
    for (const row of p.$.rows.children) {
      const e = p.entries[+row.dataset.i];
      if (e && !e.up && (slow || unsettled(i.states.get(e.name)))) i.want.add(e.name);
    }
    ask(p);
  }
}

addControlCommand('cloud', (m = {}) => {
  const p = theApp.panel(m.side || 'active');
  const i = infoOf(p);
  return { in: !!i.in, service: i.service, states: Object.fromEntries(i.states) };
});

export function init(app) {
  for (const p of app.panels) new MutationObserver(() => marks(p)).observe(p.$.rows, { childList: true });
  setInterval(again, FAST);
  window.addEventListener('focus', () => { for (const p of app.panels) if (infos.has(p)) infos.get(p).slowAt = 0; again(); });
}
