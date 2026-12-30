// fillHeight: a Svelte attachment ({@attach fillHeight}) that makes a list panel run to the bottom of the scrolling content area,
// wherever the panel sits on the page. It measures the panel's own offset inside the content scroller
// (the .content element; the window when there is none), so no chrome height is guessed, and it re-measures
// on every resize of the layout: EVERY box from the panel up to the scroller is observed — the walk
// fitradar.js documents — so a box changing ABOVE the panel (an error line appearing or dismissed, a header
// filling in) moves the panel's offset and the height follows. The scroller alone never fires for that: the
// panel's own position changes while the scroller's box does not.
//
// It never measures from a HIDDEN pane: display:none does not inherit, so the chain is walked (the fitradar
// hidden-chain bail). A collapsed rect measures zeroed, and its computed offset would write a garbage height
// that the show would paint; instead the height is cleared and the show's own box change re-measures through
// the observer above. Settling is safe: a same-height write changes no box, so the observer stops.
//
// Below the narrow-screen breakpoint the panel is left to its content.
export const NARROW_PX = 1000;

export function fillHeight(node, gap = 20) {
  const scroller = node.closest('.content');

  // Any box from the node up to (and including) the scroller hidden: display:none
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

  const measure = () => {
    if (window.innerWidth <= NARROW_PX) {
      node.style.height = '';
      return;
    }
    // Never measure from a hidden pane: a zeroed rect would write a garbage
    // height from a rect that is not on screen (the fitradar bail). Clear the
    // height an earlier visible pass wrote so nothing stale rides into the show;
    // the show's box change re-measures through the observer.
    if (hiddenChain()) {
      node.style.height = '';
      return;
    }
    if (scroller) {
      // The panel's offset in the scroller's own coordinates (independent of how far it is scrolled).
      const offset = node.getBoundingClientRect().top - scroller.getBoundingClientRect().top + scroller.scrollTop;
      node.style.height = Math.max(240, scroller.clientHeight - offset - gap) + 'px';
    } else {
      node.style.height = Math.max(240, window.innerHeight - node.getBoundingClientRect().top - gap) + 'px';
    }
  };

  measure();
  const ro = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure);
  if (ro) {
    // Every box from the panel up to the scroller (fitradar's walk), the panel
    // included: content above the panel changes its offset without resizing the
    // scroller, and the panel's own height changes with its content. With no
    // scroller the walk runs to the document root — window resizes reach it
    // through the listener below as before.
    for (let el = node; el; el = el.parentElement) {
      ro.observe(el);
      if (el === scroller) break;
    }
  }
  window.addEventListener('resize', measure);
  // An attachment's cleanup: runs when the node leaves the DOM.
  return () => {
    ro?.disconnect();
    window.removeEventListener('resize', measure);
  };
}
