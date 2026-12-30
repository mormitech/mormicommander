// The scrolling part of a drive bar: all the drive buttons, in a strip that scrolls sideways when they don't fit, while
// the "\", ".." and Network buttons stay at the right end of the bar outside it (panel.js renderDrives). A two-finger pan scrolls the
// strip by itself (overflow-x); with drag on (Windows and Linux) holding the mouse button and pulling does too. The strip
// fades out at an end that has more buttons behind it.

// DRAG_PX is how far the mouse must move with the button held before it is a drag and no longer a click.
export const DRAG_PX = 5;

// fadeEnds says at which ends of the strip buttons are hidden (a pixel of slack: scroll positions can be fractions).
export function fadeEnds({ scrollLeft, clientWidth, scrollWidth }) {
  return { left: scrollLeft > 1, right: scrollLeft + clientWidth < scrollWidth - 1 };
}

export function updateFade(strip) {
  const f = fadeEnds(strip);
  strip.classList.toggle('fade-l', f.left);
  strip.classList.toggle('fade-r', f.right);
}

// showButton scrolls the strip just enough to show a button in full, clear of the fade.
export function showButton(strip, b, margin = 26) {
  const s = strip.getBoundingClientRect(), r = b.getBoundingClientRect();
  if (r.left < s.left + margin) strip.scrollLeft -= s.left + margin - r.left;
  else if (r.right > s.right - margin) strip.scrollLeft += r.right - (s.right - margin);
}

// driveStrip makes the strip. drag() says whether pulling with the mouse scrolls it (asked at each press: the bar is
// first drawn before the platform is known).
export function driveStrip({ drag = () => false } = {}) {
  const strip = document.createElement('div');
  strip.className = 'mc-drive-scroll';
  strip.addEventListener('scroll', () => updateFade(strip), { passive: true });
  if (typeof ResizeObserver !== 'undefined') new ResizeObserver(() => updateFade(strip)).observe(strip);
  dragScroll(strip, drag);
  return strip;
}

function dragScroll(strip, drag) {
  let from = null, dragged = false;
  strip.addEventListener('mousedown', (ev) => {
    dragged = false;
    if (!drag() || ev.button !== 0 || strip.scrollWidth <= strip.clientWidth) return;
    from = { x: ev.clientX, left: strip.scrollLeft };
    // (on the window: the pull goes on when the mouse leaves the bar)
    window.addEventListener('mousemove', move);
    window.addEventListener('mouseup', end);
  });
  const move = (ev) => {
    if (!(ev.buttons & 1)) { end(); return; } // released outside the window
    const dx = ev.clientX - from.x;
    if (!dragged && Math.abs(dx) < DRAG_PX) return;
    dragged = true;
    strip.classList.add('dragging');
    strip.scrollLeft = from.left - dx;
    ev.preventDefault();
  };
  const end = () => {
    window.removeEventListener('mousemove', move);
    window.removeEventListener('mouseup', end);
    strip.classList.remove('dragging');
  };
  // the click that ends a drag doesn't open the drive under the mouse
  strip.addEventListener('click', (ev) => {
    if (!dragged) return;
    dragged = false;
    ev.preventDefault();
    ev.stopPropagation();
  }, true);
}
