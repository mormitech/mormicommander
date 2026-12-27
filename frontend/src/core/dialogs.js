// Dialogs drawn by the page (never alert()). One modal() helper: a box over the page, Esc = cancel, keys don't reach the
// panels while it is open, focus comes back afterwards. Every open dialog is listed, so control mode can read it
// ("dialog") and answer it ("dialog_answer") by pressing its buttons and filling its fields, the same as a person.
//
// With the setting "dialogsInWindows" (on unless false) every dialog shows in a native window of its own: the box is
// still built here, in this page, and stays here invisibly while the page is dimmed; a window shows a live copy of it
// and sends back what the user does there (core/mirror.js, feature_dialog_window.go). Nothing changes for the code
// that builds a dialog or for control mode. A dialog drawn as a floating box (position: fixed, a menu at the pointer)
// is drawn inside the dialog window below it when there is one, else in the page; the kinds in PAGE_ONLY_KINDS
// (mirror-dom.js) and in the setting "dialogsInPage" (a list of kinds) always stay in the page.
//
// meta.modeless (Find files with the option FindFiles.Modeless, board issue #110) makes a dialog that shows in a window
// leave the page usable, as TC's Find files is: the page is not dimmed, keys meant for the page reach it, and the page
// gets its own focus back when its window is activated. Such a dialog and every dialog opened from it are "detached":
// they take only the keys aimed at them (keyOwner), and a modal dialog the page opens meanwhile goes on top as usual.
// A modeless dialog that has to stay in the page (no dialog windows) is modal as before.
//
//   await messageDialog({Title, Message, Buttons: ['Overwrite', 'Skip', 'Cancel'], DefaultButton, CancelButton}) → label
//   await inputDialog({title, label, value, select: [0, 4], okLabel}) → text or null
//   await formDialog(title, html, read, setup) → what read(box) returns, or null
//   infoDialog(html) → a box with a close button

import { tr, tText, Msg, translateTree } from './i18n.js';
import './dialogs.css';
import { waitForUser } from './busy.js';
import { getSetting } from './settings.js';
import { mirrorDialog, mirrorAvailable, now } from './mirror.js';
import { PAGE_ONLY_KINDS } from './mirror-dom.js';
import { moveButton } from './dialogkeys.js';

const esc = (s) => String(s ?? '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
export { esc };

const open = []; // the dialogs on screen, last = top

// F1 in a dialog opens the help on that dialog (F-145). The help registers itself here (features/config/help.js), so
// this file needs nothing from it: fn({kind, title}).
let dialogHelp = null;
export function setDialogHelp(fn) { dialogHelp = fn; }

// Dialogs in the page (dialogsInWindows off, or a kind that stays in the page) can be moved like windows: drag the
// title (or any empty part of the box). The box is shifted with a transform and kept inside the app window. Where a kind of dialog was left is remembered for the
// session, so Options or the copy dialog open where you put them last; double-clicking the title puts it back in the
// middle. Popup menus drawn as boxes (position: fixed, placed at the pointer) are not draggable.
const placed = new Map(); // dialog kind → {x, y} offset from the centred position
const KEEP = 40; // pixels of the box that always stay inside the window, so it can be grabbed again

function draggable(box, kind) {
  if (getComputedStyle(box).position === 'fixed') return;
  box.classList.add('mc-draggable');
  let off = { x: 0, y: 0 };
  const apply = () => {
    // Clamp against the box's centred position so a dialog never ends up out of reach, also after the window shrank.
    box.style.transform = '';
    const r = box.getBoundingClientRect();
    const minX = KEEP - r.right, maxX = innerWidth - KEEP - r.left;
    const minY = -r.top, maxY = innerHeight - KEEP - r.top;
    off = { x: Math.min(maxX, Math.max(minX, off.x)), y: Math.min(maxY, Math.max(minY, off.y)) };
    box.style.transform = off.x || off.y ? `translate(${off.x}px, ${off.y}px)` : '';
  };
  if (kind && placed.has(kind)) { off = { ...placed.get(kind) }; apply(); }
  const isHandle = (t) => t === box || t.closest('h2, .mc-drag') && !t.closest('input, select, textarea, button, a, [contenteditable]');
  box.addEventListener('pointerdown', (ev) => {
    if (ev.button !== 0 || !isHandle(ev.target)) return;
    ev.preventDefault();
    const start = { x: ev.clientX - off.x, y: ev.clientY - off.y };
    box.setPointerCapture(ev.pointerId);
    box.classList.add('mc-dragging');
    const move = (e) => { off = { x: e.clientX - start.x, y: e.clientY - start.y }; apply(); };
    const up = () => {
      box.removeEventListener('pointermove', move);
      box.removeEventListener('pointerup', up);
      box.removeEventListener('pointercancel', up);
      box.classList.remove('mc-dragging');
      if (kind) placed.set(kind, off);
    };
    box.addEventListener('pointermove', move);
    box.addEventListener('pointerup', up);
    box.addEventListener('pointercancel', up);
  });
  box.addEventListener('dblclick', (ev) => {
    if (!ev.target.closest('h2, .mc-drag')) return;
    off = { x: 0, y: 0 };
    apply();
    if (kind) placed.delete(kind);
  });
}

// modal shows a box; build fills it and gets done(value) to close it with an answer. meta: {kind} for control mode,
// and optionally onKey(ev) → true when the dialog handles a key itself (keys don't reach elements inside otherwise), and
// onClose() for the close button of its dialog window (else that button does what Esc does: see requestClose below).
// windowsWanted tells whether a dialog of this kind goes to a window of its own.
function windowsWanted(kind) {
  if (!mirrorAvailable() || getSetting('dialogsInWindows', true) === false) return false;
  if (PAGE_ONLY_KINDS.includes(kind)) return false;
  const extra = getSetting('dialogsInPage', []);
  return !(Array.isArray(extra) && extra.includes(kind));
}

// keyOwner is the open dialog a key aimed at target is for: the detached dialog it is in (or the newest dialog opened
// from that one), else the newest dialog that is not detached; null when the key is the page's (no modal dialog open).
// With no modeless dialog open this is always the top dialog, as it has always been.
export function keyOwner(list, target) {
  const inside = target && list.findLast((e) => e.detached && e.back?.contains?.(target));
  if (inside) {
    const root = rootOf(inside);
    return list.findLast((e) => e.detached && rootOf(e) === root) || inside;
  }
  return list.findLast((e) => !e.detached) || null;
}
const rootOf = (e) => { while (e.under?.detached) e = e.under; return e; };

// focusDialog brings the window of the open dialog whose box is given to the front with the focus (nothing for a
// dialog in the page).
export function focusDialog(box) { open.find((e) => e.box === box)?.mirror?.focus?.(); }

// keyOwnerBox is the box of the dialog a key aimed at target is for (keyOwner), for features that look at keys first.
export const keyOwnerBox = (target) => keyOwner(open, target)?.box || null;

// A page that gets the focus back (its window was activated) while the focus is still on the hidden copy of a
// detached dialog gives it to what had it before that dialog opened, so the panels have the keys again.
let focusHooked = false;
function hookPageFocus() {
  if (focusHooked) return;
  focusHooked = true;
  window.addEventListener('focus', () => {
    const ae = document.activeElement;
    const e = ae && open.find((x) => x.detached && x.back.contains(ae));
    if (!e) return;
    const back = rootOf(e).prevFocus;
    if (back?.isConnected && !open.some((x) => x.back.contains(back))) back.focus?.({ preventScroll: true });
    else ae.blur?.();
  });
}

// focusBack gives the focus of a closed dialog back to what had it before. Questions of a job can close in any order
// (the progress box goes while a question over it is still open), so when that element is gone, the focus goes to what
// had it before the dialog it was in; a dialog still open keeps it.
function focusBack(entry) {
  const top = open.findLast((e) => !e.detached);
  if (!entry.detached && top?.back.contains(document.activeElement)) return;
  let e = entry;
  while (e && !e.prevFocus?.isConnected) e = e.under;
  e?.prevFocus?.focus?.();
}

export function modal(build, cancelValue, meta = {}) {
  const t0 = now();
  return waitForUser(new Promise((resolve) => {
    const prevFocus = document.activeElement;
    // the open dialog this one is opened from (the focus is in it); a dialog opened from a detached one is detached too
    const under = prevFocus ? open.findLast((e) => e.back.contains(prevFocus)) || null : null;
    const back = document.createElement('div');
    back.className = 'mc-modal';
    back.setAttribute('role', 'dialog');
    back.setAttribute('aria-modal', 'true');
    const box = document.createElement('form');
    box.className = 'mc-box';
    box.autocomplete = 'off';
    back.append(box);
    let closed = false;
    const entry = { box, back, meta, done: null, under, prevFocus, detached: false };
    const done = (v) => {
      if (closed) return;
      closed = true;
      // (a detached dialog gives the focus back only when it still has it: the user may be working in the panels)
      const hadFocus = !entry.detached || !document.activeElement || document.activeElement === document.body || back.contains(document.activeElement);
      entry.mirror?.close();
      entry.layerOf?.removeLayer(back);
      back.remove();
      open.splice(open.indexOf(entry), 1);
      window.removeEventListener('keydown', key, true);
      if (hadFocus) focusBack(entry);
      resolve(v);
    };
    entry.done = done;
    entry.cancel = () => done(cancelValue);
    // requestClose: the close button of the dialog's window. It goes the way Esc goes, so a dialog that handles Esc
    // itself (Compare by content asks to save changes) does the same here; meta.onClose replaces that when given.
    entry.requestClose = () => {
      if (closed) return;
      if (meta.onClose) { meta.onClose(); return; }
      const ae = document.activeElement;
      const target = ae && box.contains(ae) ? ae : box;
      const ev = new KeyboardEvent('keydown', { key: 'Escape', code: 'Escape', bubbles: true, cancelable: true, composed: true, view: window });
      target.dispatchEvent(ev);
      // (nothing took the key although this dialog is on top: cancel it, as before)
      if (!closed && !ev.defaultPrevented && keyOwner(open, target) === entry) done(cancelValue);
    };
    const key = (ev) => {
      if (keyOwner(open, ev.target) !== entry) return;
      // meta.onKey(ev) → true: the dialog used the key itself (F2 Queue in the copy dialog, a dropdown's Esc)
      if (meta.onKey?.(ev)) { ev.preventDefault(); ev.stopImmediatePropagation(); return; }
      // F1: the help on this dialog (F-145), when a help is hooked in and this is not the help itself
      if (ev.key === 'F1' && !ev.ctrlKey && !ev.altKey && !ev.metaKey && !ev.shiftKey && dialogHelp && meta.kind !== 'help') {
        ev.preventDefault(); ev.stopImmediatePropagation();
        dialogHelp({ kind: meta.kind || '', title: box.querySelector('h2')?.textContent?.trim() || '' });
        return;
      }
      if (ev.key === 'Escape') { ev.preventDefault(); ev.stopImmediatePropagation(); done(cancelValue); return; }
      if (moveButton(box, ev)) { ev.preventDefault(); ev.stopImmediatePropagation(); return; } // (Tab, arrows)
      ev.stopImmediatePropagation(); // the panels' keys are not for it while a dialog is open
    };
    window.addEventListener('keydown', key, true);
    build(box, done);
    // the dialog window a floating box is drawn in: the detached dialog it was opened from, else the top modal one
    const below = under?.detached ? under : open.findLast((e) => !e.detached);
    open.push(entry);
    document.body.append(back);
    // where it shows: a window of its own, a layer of the dialog window below it (a floating box), or the page
    let mode = 'page';
    if (windowsWanted(meta.kind)) {
      if (getComputedStyle(box).position !== 'fixed') mode = 'window';
      else if (below?.mirror?.alive) mode = 'layer';
    }
    if (mode === 'page') draggable(box, meta.kind);
    // detached: a modeless dialog in a window, or a window or layer opened from a detached dialog
    if (mode !== 'page' && (meta.modeless && mode === 'window' || under?.detached)) {
      entry.detached = true;
      entry.over = under?.detached ? (under.mirror?.name || under.layerOf?.name || '') : '';
      back.classList.add('mc-modeless');
      back.setAttribute('aria-modal', 'false');
      hookPageFocus();
    }
    const first = box.querySelector('[autofocus]') || box.querySelector('.primary') || box.querySelector('button');
    first?.focus();
    if (first?.select && first.dataset.select) { const [a, b] = first.dataset.select.split(',').map(Number); first.setSelectionRange(a, b); }
    if (mode === 'window') {
      entry.mirror = mirrorDialog(entry, back, box, t0, () => {
        if (closed) return;
        draggable(box, meta.kind);
        // (no window after all: the dialog is in the page, so it is modal again)
        if (entry.detached && !under?.detached) { entry.detached = false; back.classList.remove('mc-modeless'); back.setAttribute('aria-modal', 'true'); }
      });
    }
    if (mode === 'layer') {
      // (placed by its builder in a moment, often in an animation frame: the layer is made after that)
      const layerOf = below.mirror;
      back.classList.add('mc-mirror-layer');
      requestAnimationFrame(() => { if (!closed && layerOf.alive) { entry.layerOf = layerOf; layerOf.addLayer(back); } });
    }
  }));
}

// dialogOpen tells whether a dialog that blocks the page is open (a detached one, such as a modeless Find files
// window, does not).
export const dialogOpen = () => open.some((e) => !e.detached);

// currentDialog describes the top dialog for control mode: title, message, buttons, fields.
export function currentDialog() {
  const d = open[open.length - 1];
  if (!d) return null;
  const box = d.box;
  const fields = {};
  box.querySelectorAll('input, select, textarea').forEach((el) => {
    const id = el.id || el.name;
    if (!id) return;
    fields[id] = el.type === 'checkbox' || el.type === 'radio' ? el.checked : el.value;
  });
  return {
    kind: d.meta.kind || '',
    title: box.querySelector('h2')?.textContent || '',
    message: box.querySelector('.mc-msg')?.textContent || '',
    buttons: [...box.querySelectorAll('button')].filter((b) => !b.classList.contains('mc-close')).map((b) => b.textContent.trim()),
    fields,
    error: box.querySelector('.mc-err:not([hidden])')?.textContent || '',
    window: d.mirror ? d.mirror.info() : d.layerOf ? { layerOf: d.layerOf.name || '' } : null, // a dialog window shows it (mirror.js)
  };
}

// answerDialog fills fields ({id: value}) and presses a button (by its text, case-insensitive). With no button the form
// is submitted (Enter); button "Esc" cancels.
export function answerDialog(button, fields = {}) {
  const d = open[open.length - 1];
  if (!d) throw new Error('no dialog is open');
  for (const [id, v] of Object.entries(fields)) {
    const el = d.box.querySelector(`#${CSS.escape(id)}`) || d.box.querySelector(`[name="${CSS.escape(id)}"]`);
    if (!el) throw new Error(`the dialog has no field "${id}"`);
    if (el.type === 'checkbox' || el.type === 'radio') el.checked = !!v;
    else el.value = v;
    el.dispatchEvent(new Event('input', { bubbles: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
  }
  if (button === 'Esc') { d.cancel(); return; }
  if (!button) { d.box.requestSubmit(); return; }
  // (the English label also finds its translated button, so control mode and the AI tools work in any language)
  const want = new Set([String(button), tr(String(button))].map((s) => s.trim().toLowerCase()));
  const b = [...d.box.querySelectorAll('button')].find((x) => want.has(x.textContent.trim().toLowerCase()));
  if (!b) throw new Error(`the dialog has no button "${button}"`);
  b.click();
}

// messageDialog: a title, a message and buttons; the answer is the label of the button (CancelButton for Esc).
export function messageDialog(o) {
  const buttons = o.Buttons?.length ? o.Buttons : ['OK'];
  const cancel = o.CancelButton || (buttons.includes('Cancel') ? 'Cancel' : buttons.includes('No') ? 'No' : buttons.at(-1));
  return modal((box, done) => {
    box.innerHTML = `<h2>${esc(tr(o.Title))}</h2><p class="mc-msg">${esc(tText(o.Message)).replace(/\n/g, '<br>')}</p><div class="mc-btns"></div>`;
    const row = box.querySelector('.mc-btns');
    for (const b of buttons) {
      const el = document.createElement('button');
      el.type = 'button';
      el.textContent = tr(b);
      if (b === (o.DefaultButton || buttons[0])) el.className = 'primary';
      if (o.Danger && b === (o.DefaultButton || buttons[0])) el.classList.add('danger');
      el.onclick = () => done(b);
      row.append(el);
    }
    box.onsubmit = (ev) => { ev.preventDefault(); done(o.DefaultButton || buttons[0]); };
  }, cancel, { kind: o.Kind || 'message' });
}

// inputDialog asks for one line of text. select: [start, end] of the text to select (default: all). The answer is the
// text, or null when cancelled. validate(text) may return an error sentence to keep the dialog open.
export function inputDialog({ title, label = '', value = '', select, okLabel = 'OK', note = '', validate, kind = 'input' }) {
  return modal((box, done) => {
    const sel = select ? select.join(',') : `0,${value.length}`;
    box.innerHTML = `<h2>${esc(tr(title))}</h2>
      <div class="mc-row"><label for="mc-input">${esc(tr(label))}</label><input id="mc-input" type="text" spellcheck="false" value="${esc(value)}" autofocus data-select="${sel}"></div>
      ${note ? `<p class="mc-note">${esc(tr(note))}</p>` : ''}<p class="mc-err" hidden></p>
      <div class="mc-btns"><button type="button" class="cancel">${esc(tr('Cancel'))}</button><button type="submit" class="primary">${esc(tr(okLabel))}</button></div>`;
    box.querySelector('.cancel').onclick = () => done(null);
    box.onsubmit = (ev) => {
      ev.preventDefault();
      const v = box.querySelector('#mc-input').value;
      const err = validate?.(v);
      if (err) { const e = box.querySelector('.mc-err'); e.hidden = false; e.textContent = tText(err); return; }
      done(v);
    };
  }, null, { kind });
}

// formDialog shows html fields; read(box) returns the answer, or a string to show as an error and keep the dialog open.
export function formDialog(title, html, read, setup, { okLabel = 'OK', kind = 'form' } = {}) {
  return modal((box, done) => {
    box.innerHTML = `<h2>${esc(tr(title))}</h2>${html}<p class="mc-err" hidden></p><div class="mc-btns"><button type="button" class="cancel">${esc(tr('Cancel'))}</button><button type="submit" class="primary">${esc(tr(okLabel))}</button></div>`;
    translateTree(box); // (the form's own words, before setup fills in anything else; nothing without a language file)
    box.querySelector('.cancel').onclick = () => done(null);
    box.onsubmit = (ev) => {
      ev.preventDefault();
      const v = read(box);
      if (typeof v === 'string' || v instanceof Msg) { const e = box.querySelector('.mc-err'); e.hidden = false; e.textContent = tText(v); return; }
      done(v);
    };
    setup?.(box, done);
  }, null, { kind });
}

// infoDialog shows html with a close button (×, Esc, or a click beside it).
export function infoDialog(html, cls = '', kind = 'info') {
  return modal((box, done) => {
    box.classList.add('mc-info');
    if (cls) box.classList.add(cls);
    box.innerHTML = `<button type="button" class="mc-close" aria-label="Close" title="Close (Esc)">×</button>${html}`;
    box.querySelector('.mc-close').onclick = () => done();
    box.onsubmit = (ev) => { ev.preventDefault(); done(); };
    box.parentElement.addEventListener('mousedown', (ev) => { if (ev.target === ev.currentTarget) done(); });
  }, undefined, { kind });
}
