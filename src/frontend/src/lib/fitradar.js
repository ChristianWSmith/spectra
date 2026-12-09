// fitRadar: a Svelte action that sizes the heatmap radar to the room left in the scroll area.
// It sets --radar-h (px) on the element it is used on: the radar's height cap. The radar's
// width cap is --radar-h times its aspect (style-m3a.css .heat-canvas-wrap), so the radar keeps
// its aspect and is limited by whichever of width and height is smaller.
//
// The cap runs from the radar's top edge down to the scroll area's bottom edge. Whatever sits
// below the radar counts against it: the card's own remainder, and the bottom padding and
// border of every box between the card and the scroll area (a panel's padding, for one). The
// measure never depends on the radar's own height, so setting the cap cannot feed back into it.
//
// The write happens in an animation frame, never inside a ResizeObserver callback: the card's
// box changes when the cap changes, and a size change made inside the observer's delivery is
// reported as a loop. Writes are skipped when the value is unchanged.
export const RADAR_MIN_PX = 220;

// radarCapPx: the cap that puts the radar's bottom edge at `limit` minus `chromeBelow`, the
// space that stays under the radar. `top` is the radar's top edge in the same coordinates.
export function radarCapPx({ limit, top, chromeBelow }) {
  return Math.max(RADAR_MIN_PX, Math.floor(limit - top - chromeBelow));
}

// trailingPx: the space a box takes after its content (bottom padding, bottom border, bottom margin).
export function trailingPx(style) {
  return (parseFloat(style.paddingBottom) || 0) + (parseFloat(style.borderBottomWidth) || 0) + (parseFloat(style.marginBottom) || 0);
}

export function fitRadar(node) {
  const root = node.parentElement ?? node;
  const scroller = node.closest('.content');
  let frame = 0;
  let applied = null;

  const apply = () => {
    frame = 0;
    const wrap = node.querySelector('.heat-canvas-wrap');
    if (!wrap) return;
    const wrapTop = wrap.getBoundingClientRect().top;
    // Below the radar: what the card holds under it, then the trailing space of the card and of
    // every box up to the scroll area (the scroll area's own padding is part of the limit).
    let chromeBelow = root.getBoundingClientRect().bottom - wrap.getBoundingClientRect().bottom + trailingPx(getComputedStyle(root));
    let limit = window.innerHeight;
    if (scroller) {
      limit = scroller.getBoundingClientRect().bottom - (parseFloat(getComputedStyle(scroller).paddingBottom) || 0);
      for (let el = root.parentElement; el && el !== scroller; el = el.parentElement) {
        chromeBelow += trailingPx(getComputedStyle(el));
      }
    }
    const px = `${radarCapPx({ limit, top: wrapTop, chromeBelow })}px`;
    if (px === applied) return;
    applied = px;
    node.style.setProperty('--radar-h', px);
  };
  const schedule = () => {
    if (!frame) frame = requestAnimationFrame(apply);
  };

  apply();
  const ro = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(schedule);
  if (ro) {
    ro.observe(root);
    if (scroller) ro.observe(scroller);
  }
  window.addEventListener('resize', schedule);
  return {
    destroy() {
      ro?.disconnect();
      window.removeEventListener('resize', schedule);
      if (frame) cancelAnimationFrame(frame);
    },
  };
}
