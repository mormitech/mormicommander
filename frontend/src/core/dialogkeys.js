// The keyboard in a dialog that only has buttons (a question, the progress box): Tab / Shift+Tab and the arrow keys go
// from button to button, round and round. The browser's own Tab is not enough: a macOS web view skips buttons unless
// "Keyboard navigation" is on in System Settings, and arrow keys never move between buttons. A dialog with fields
// keeps the browser's keys. Used by the page that owns a dialog (dialogs.js) and by the dialog's window
// (mirror-events.js), which then leaves these keys to the owning page.

const FIELDS = 'input, select, textarea, [contenteditable=""], [contenteditable="true"], [tabindex]';
const NEXT = ['Tab', 'ArrowRight', 'ArrowDown'], PREV = ['ArrowLeft', 'ArrowUp'];

// onlyButtons tells whether a dialog box has buttons and nothing else that takes keys.
export const onlyButtons = (box) => !!box?.querySelector('button') && !box.querySelector(FIELDS);

// buttonStep is where a key moves the focus in such a dialog: 1 forward, -1 back, 0 for any other key.
export function buttonStep(ev) {
  if (ev.ctrlKey || ev.altKey || ev.metaKey) return 0;
  if (ev.key === 'Tab') return ev.shiftKey ? -1 : 1;
  if (ev.shiftKey) return 0;
  return NEXT.includes(ev.key) ? 1 : PREV.includes(ev.key) ? -1 : 0;
}

// moveButton moves the focus for the key; true when it was one of these keys in a dialog of buttons.
export function moveButton(box, ev) {
  const step = buttonStep(ev);
  if (!step || !onlyButtons(box)) return false;
  const list = [...box.querySelectorAll('button')].filter((b) => !b.disabled && !b.closest('[hidden]') && !b.classList.contains('mc-close'));
  if (!list.length) return false;
  const at = list.indexOf(box.ownerDocument.activeElement);
  const to = at < 0 ? (step > 0 ? 0 : list.length - 1) : (at + step + list.length) % list.length;
  list[to].focus();
  return true;
}
