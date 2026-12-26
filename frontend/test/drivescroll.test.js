// @vitest-environment happy-dom
// core/drivescroll.js: the drive buttons scroll sideways when they don't fit, by dragging on Windows and Linux.
import { expect, test, vi } from 'vitest';
import { driveStrip, fadeEnds, updateFade } from '../src/core/drivescroll.js';

function strip(drag) {
  const s = driveStrip({ drag: () => drag });
  Object.defineProperties(s, { scrollWidth: { value: 500 }, clientWidth: { value: 200 } });
  s.innerHTML = '<button type="button">C:</button>';
  document.body.replaceChildren(s);
  return s;
}
const mouse = (el, type, clientX, buttons = 1) => el.dispatchEvent(new MouseEvent(type, { bubbles: true, cancelable: true, button: 0, buttons, clientX }));

test('the strip fades only at an end with more buttons behind it', () => {
  expect(fadeEnds({ scrollLeft: 0, clientWidth: 200, scrollWidth: 200 })).toEqual({ left: false, right: false });
  expect(fadeEnds({ scrollLeft: 0, clientWidth: 200, scrollWidth: 500 })).toEqual({ left: false, right: true });
  expect(fadeEnds({ scrollLeft: 100, clientWidth: 200, scrollWidth: 500 })).toEqual({ left: true, right: true });
  expect(fadeEnds({ scrollLeft: 299.5, clientWidth: 200, scrollWidth: 500 })).toEqual({ left: true, right: false });
  const s = strip(false);
  updateFade(s);
  expect(s.className).toBe('mc-drive-scroll fade-r');
});

test('a drag scrolls and does not open the drive; a click still does', () => {
  const s = strip(true), b = s.firstChild, click = vi.fn();
  document.body.onclick = click;
  mouse(b, 'mousedown', 150); mouse(window, 'mousemove', 50); mouse(window, 'mouseup', 50, 0); mouse(b, 'click', 50, 0);
  expect(s.scrollLeft).toBe(100);
  expect(s.classList.contains('dragging')).toBe(false);
  expect(click).not.toHaveBeenCalled();
  mouse(b, 'mousedown', 50); mouse(window, 'mousemove', 52); mouse(window, 'mouseup', 52, 0); mouse(b, 'click', 52, 0);
  expect(s.scrollLeft).toBe(100);
  expect(click).toHaveBeenCalledTimes(1);
});

test('on macOS a drag does nothing (the two-finger pan scrolls)', () => {
  const s = strip(false);
  mouse(s.firstChild, 'mousedown', 150); mouse(window, 'mousemove', 50);
  expect(s.scrollLeft).toBe(0);
});
