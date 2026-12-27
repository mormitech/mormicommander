import { describe, it, expect } from 'vitest';
import { isCloudOnly, shownState, cloudIcon, unsettled, STATE_TEXT } from '../src/features/cloud-lib.js';
import { F } from '../src/core/format.js';

describe('cloud state icons (#30)', () => {
  it('reads the flag Go sets', () => {
    expect(F.CLOUD).toBe(1024);
    expect(isCloudOnly({ name: 'a', flags: F.CLOUD })).toBe(true);
    expect(isCloudOnly({ name: 'a', flags: F.HIDDEN | F.WINATTRS })).toBe(false);
    expect(isCloudOnly({ name: '..', up: true, flags: F.CLOUD })).toBe(false);
    expect(isCloudOnly(null)).toBe(false);
  });
  it('shows what the service says, else what the listing says', () => {
    const e = { name: 'a', flags: F.CLOUD };
    expect(shownState(e)).toBe('online');
    expect(shownState(e, 'syncing')).toBe('syncing');
    expect(shownState({ name: 'b', flags: 0 })).toBe('');
    expect(shownState({ name: 'b', flags: 0 }, 'synced')).toBe('synced');
    expect(shownState({ name: '..', up: true, flags: 0 }, 'synced')).toBe('');
  });
  it('has a different icon and a tooltip for every state', () => {
    const states = Object.keys(STATE_TEXT);
    expect(new Set(states.map(cloudIcon)).size).toBe(5);
    expect(cloudIcon('')).toBe('');
    expect(states.filter(unsettled)).toEqual(['syncing', 'local']);
  });
});
