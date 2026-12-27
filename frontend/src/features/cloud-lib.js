// The pure part of the cloud state icons (cloud.js).
import { F } from '../core/format.js';

// isCloudOnly says whether a panel entry is an online-only cloud placeholder (its contents are not downloaded).
export const isCloudOnly = (e) => !!e && !e.up && !!(e.flags & F.CLOUD);

// The states Go tells (internal/cloudfile State), with their tooltips.
export const STATE_TEXT = {
  online: 'Only in the cloud: opening it downloads it',
  syncing: 'Syncing',
  local: 'Only on this computer: not in the cloud',
  synced: 'On this computer and in the cloud',
  error: 'Could not be synced',
};

// shownState is the state a row shows: what Go told, else what the listing itself says (online-only), else none.
export function shownState(e, told) {
  if (!e || e.up) return '';
  return told || (isCloudOnly(e) ? 'online' : '');
}

// unsettled states change by themselves soon, so they are asked about again quickly.
export const unsettled = (s) => s === 'syncing' || s === 'local';

const CLOUD = '<path d="M7 18.5h10.2a4 4 0 0 0 .6-7.95 6 6 0 0 0-11.5-1.4A4.7 4.7 0 0 0 7 18.5z"/>';
const INNER = {
  online: '',
  syncing: '<path d="M9.2 13.2a3 3 0 0 1 5.2-1.2M14.8 14.2a3 3 0 0 1-5.2 1.2"/><path d="M14.8 10.2v2h-2M9.2 17.2v-2h2"/>',
  local: '<path d="M4 4l16 17"/>',
  synced: '<path d="M9 13.8l2.2 2.2 4-4.4"/>',
  error: '<path d="M12 11v3M12 16.3v.1"/>',
};

// cloudIcon is the icon of a state.
export const cloudIcon = (s) => (s in INNER ? `<svg viewBox="0 0 24 24" aria-hidden="true">${CLOUD}${INNER[s]}</svg>` : '');
