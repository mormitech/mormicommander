// @vitest-environment happy-dom
// The ".." and (Windows) "\" buttons at the right end of the drive bar (core/panel.js renderDrives).
import { expect, test, vi } from 'vitest';
import { Panel } from '../src/core/panel.js';

function panel(platform) {
  const drives = document.createElement('div');
  const app = { platform, driveFor: () => null, openNetwork: vi.fn(), setActive: vi.fn(), run: vi.fn(), drivePath: (p, v) => v.path };
  const p = { app, path: '/a/b', $: { drives }, go: vi.fn() };
  const draw = () => Panel.prototype.renderDrives.call(p, [{ name: 'Disk', path: '/', kind: 'fixed' }]);
  draw(); draw(); // (drawn again, the buttons are still there once)
  return { p, app, buttons: [...drives.children].filter((e) => e.tagName === 'BUTTON') };
}

test('macOS and Linux have "..", Windows also has "\\", all before Network', () => {
  for (const os of ['darwin', 'linux']) expect(panel(os).buttons.map((b) => b.textContent.trim())).toEqual(['..', '']);
  const { buttons } = panel('windows');
  expect(buttons.map((b) => b.textContent.trim())).toEqual(['\\', '..', '']);
  expect(buttons[2].dataset.net).toBe('1');
});

test('they act on their own panel, made active first', () => {
  const { p, app, buttons } = panel('windows');
  buttons[0].click();
  expect(app.setActive).toHaveBeenLastCalledWith(p);
  expect(app.run).toHaveBeenLastCalledWith('cm_GoToRoot');
  buttons[1].click();
  expect(app.run).toHaveBeenLastCalledWith('cm_GoToParent');
  expect(app.setActive.mock.invocationCallOrder[1]).toBeLessThan(app.run.mock.invocationCallOrder[1]);
  expect(p.go).not.toHaveBeenCalled();
});
