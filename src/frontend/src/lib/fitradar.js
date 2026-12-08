// fitRadar: a Svelte action that sizes the heatmap radar to the space left in the
// viewport. It sets --radar-h (px) on the element it is used on: the radar's height
// cap. The radar's width cap is --radar-h times its aspect (style-m3a.css
// .heat-canvas-wrap), so the radar keeps its aspect and is limited by whichever of
// width and height is smaller.
//
// The cap is the room between the radar's top and the bottom of the scroll area, less
// everything that sits below the radar (hint row, paddings). That is measured with the
// radar collapsed to 0, so the result depends on the chrome above and below the radar
// and never on the radar's own size: setting the cap cannot feed back into the
// measurement. It is re-measured when the card's own box changes (a note or control
// row above the radar, a resize) and on window resize.
export const RADAR_MIN_PX = 220;

export function fitRadar(node) {
  const root = node.parentElement ?? node;
  const scroller = node.closest('.content');
  const measure = () => {
    if (!node.querySelector('.heat-canvas-wrap')) return;
    // Collapsed first, so the root's bottom is the chrome above plus the chrome below.
    node.style.setProperty('--radar-h', '0px');
    const below = root.getBoundingClientRect().bottom;
    const limit = scroller
      ? scroller.getBoundingClientRect().bottom - (parseFloat(getComputedStyle(scroller).paddingBottom) || 0)
      : window.innerHeight;
    node.style.setProperty('--radar-h', `${Math.max(RADAR_MIN_PX, Math.floor(limit - below))}px`);
  };
  measure();
  const ro = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure);
  if (ro) {
    ro.observe(root);
    if (scroller) ro.observe(scroller);
  }
  window.addEventListener('resize', measure);
  return {
    destroy() {
      ro?.disconnect();
      window.removeEventListener('resize', measure);
    },
  };
}
