// fitRadar: a Svelte attachment ({@attach fitRadar}) that sizes the heatmap radar to the room left in the scroll area.
// It sets --radar-h (px) on the element it is used on: the radar's height cap. The radar's
// width cap is --radar-h times its aspect (style-m3a.css .heat-canvas-wrap), so the radar keeps
// its aspect and is limited by whichever of width and height is smaller.
//
// The cap runs from the radar's top edge down to the scroll area's bottom edge, both at scroll
// offset 0. Whatever sits below the radar counts against it: the card's own remainder, and the
// bottom padding and border of every box between the card and the scroll area (a panel's
// padding, for one). The measure never depends on the radar's own height, so setting the cap
// cannot feed back into it.
//
// The card is re-measured when any box from the card up to the scroll area changes size, so a
// header that fills in above it, or a hidden pane that is shown, moves the radar's top and the
// cap follows. A re-measure while visible writes in an animation frame, never inside a
// ResizeObserver callback: the card's box changes when the cap changes, and a size change made
// inside the observer's delivery is reported as a loop. Writes are skipped when the value is
// unchanged.
//
// A cap is never written from a HIDDEN pane (the item-1 finding of the heatmap/zones batch,
// 2026-12-11): a sub-tab pane is pre-mounted collapsed (.warm-hidden / the ap-pane
// display:none case), and its collapsed rect measures a cap far too big — the write would
// land one painted frame of that stale cap when the pane shows (the observer's own write
// only arrives in the next animation frame). apply() therefore walks node → scroll area and
// bails while any box on the way is display:none or visibility:hidden, clearing any cap an
// earlier visible pass left behind so nothing stale rides into the show; the ResizeObserver
// re-measures on the show. The hidden→shown transition is the ONE synchronous write (the
// match-view finding, 2026-12-11: the premounted pane showed with the smaller CSS 60vh
// fallback until the rAF write landed a frame later): while hidden no cap exists, so a write
// inside the observer's own delivery cannot answer its own resize, and the follow-up
// delivery falls back to the frame path (its value is then unchanged and writes nothing).
// Every other re-measure keeps the rAF write above.
//
// The smallest radar the cap allows. When a tall header leaves less room than this, the scroll area scrolls.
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
  // The last apply bailed on a hidden chain: the next delivery that finds the pane
  // visible is the hidden→shown transition (see the header note).
  let wasHidden = false;

  // Any box from the node up to (and including) the scroll area hidden: display:none
  // does not inherit, so the chain must be walked (visibility:hidden inherits and is
  // caught at the first descendant either way — one spelling of the check covers both).
  const hiddenChain = () => {
    for (let el = node; el; el = el.parentElement) {
      const st = getComputedStyle(el);
      if (st.display === 'none' || st.visibility === 'hidden') return true;
      if (el === scroller) break;
    }
    return false;
  };

  const apply = () => {
    frame = 0;
    const wrap = node.querySelector('.heat-canvas-wrap');
    if (!wrap) return;
    // Never measure from a hidden pane (header note): bail before any rect is read,
    // and drop a cap an earlier visible pass wrote so the show cannot paint it stale.
    if (hiddenChain()) {
      wasHidden = true;
      if (applied !== null) {
        applied = null;
        node.style.removeProperty('--radar-h');
      }
      return;
    }
    wasHidden = false;
    // Positions in the scroll area's own coordinates at scroll offset 0: the cap then fits the
    // radar at the top of the area, whatever the area's current scroll.
    const origin = scroller ? scroller.getBoundingClientRect().top + scroller.clientTop - scroller.scrollTop : 0;
    const wrapTop = wrap.getBoundingClientRect().top - origin;
    // Below the radar: what the card holds under it, then the trailing space of the card and of
    // every box up to the scroll area (the scroll area's own padding is part of the limit).
    let chromeBelow = root.getBoundingClientRect().bottom - wrap.getBoundingClientRect().bottom + trailingPx(getComputedStyle(root));
    let limit = window.innerHeight;
    if (scroller) {
      limit = scroller.clientHeight - (parseFloat(getComputedStyle(scroller).paddingBottom) || 0);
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
  // The hidden→shown transition writes synchronously (header note): the pane just
  // appeared, no cap exists yet, and the frame path would paint the CSS fallback for
  // one frame. While hidden no cap exists, so this write cannot answer its own resize;
  // every other delivery keeps the frame path.
  const onResize = () => {
    if (wasHidden && !hiddenChain()) {
      apply();
      return;
    }
    schedule();
  };

  apply();
  const ro = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(onResize);
  if (ro) {
    // Every box from the card up to the scroll area. Content above the card (a header filling in,
    // a hidden pane shown) moves the card without resizing it, and resizes the box that holds it.
    const stop = scroller ?? root;
    for (let el = node; el; el = el.parentElement) {
      ro.observe(el);
      if (el === stop) break;
    }
  }
  window.addEventListener('resize', schedule);
  // An attachment's cleanup: runs when the node leaves the DOM.
  return () => {
    ro?.disconnect();
    window.removeEventListener('resize', schedule);
    if (frame) cancelAnimationFrame(frame);
  };
}
