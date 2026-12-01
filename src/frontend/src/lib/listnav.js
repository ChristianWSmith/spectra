// listnav.js — keyboard navigation of a list of options (the pickers and the
// suggestion lists). A list moves its highlighted row with the arrows, wrapping at
// the ends; Enter picks the highlighted row; the highlighted row is kept in view.
//
//   function move(d) { active = stepActive(items.length, activeIdx, d); }
//   function onKey(e) { onListKey(e, { move, pick: () => pick(activeIdx) }); }
//   $effect(() => { open; active; scrollActive(listEl, '.mp-opt.active'); });

// stepActive is the index d rows away from activeIdx in a list of count rows, wrapping.
// An index below zero (no row highlighted) counts from the first row.
export function stepActive(count, activeIdx, d) {
  if (!count) return activeIdx;
  const from = activeIdx < 0 ? 0 : activeIdx;
  return (from + d + count) % count;
}

// openOrStep is the arrow move of a picker over count rows: on a closed list the first
// arrow opens it on the edge row it points at (down: the first row, up: the last); on an
// open list it steps the highlight. It returns the next { active, open }; no rows leave it as it is.
export function openOrStep(count, activeIdx, open, d) {
  if (!count) return { active: activeIdx, open };
  if (!open) return { active: d > 0 ? 0 : count - 1, open: true };
  return { active: stepActive(count, activeIdx, d), open: true };
}

// onListKey handles ArrowDown, ArrowUp and Enter for a list: the arrows call move(±1),
// Enter calls pick() when canPick() allows it (always, by default). The default action
// of a handled key is stopped.
export function onListKey(e, { move, pick, canPick = () => true }) {
  if (e.key === 'ArrowDown') {
    e.preventDefault();
    move(1);
  } else if (e.key === 'ArrowUp') {
    e.preventDefault();
    move(-1);
  } else if (e.key === 'Enter' && canPick()) {
    e.preventDefault();
    pick();
  }
}

// scrollActive keeps the row matching selector inside listEl in view, after the frame
// that renders the new highlight.
export function scrollActive(listEl, selector) {
  requestAnimationFrame(() => {
    const el = listEl && listEl.querySelector(selector);
    if (el && el.scrollIntoView) el.scrollIntoView({ block: 'nearest' });
  });
}

// The height a picker's list needs under its trigger: below this much room, the popover opens above.
export const POP_ROOM = 340;

// popOpensAbove says whether a popover anchored to trigger should open above it: the room below is
// short (under POP_ROOM) and the room above is more. No trigger, or no layout box, opens below.
export function popOpensAbove(trigger) {
  const r = trigger?.getBoundingClientRect();
  if (!r) return false;
  const below = window.innerHeight - r.bottom;
  return below < POP_ROOM && r.top > below;
}
