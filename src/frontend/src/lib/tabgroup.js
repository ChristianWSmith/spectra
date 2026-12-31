// The pure parts of TabGroup (components/TabGroup.svelte): which subtab shows, the key of a
// subtab pane, and the premount queue the warm walk applies. Items are [{ id, label, subs? }]; an
// item's subs count only when there are more than one (a one-sub item is a leaf, with no strip).

export const subsOf = (it) => (it.subs && it.subs.length > 1 ? it.subs : []);

// shownSubOf — the subtab an item shows: the caller's pick when it names one of the item's subs,
// else the first sub. null for a leaf.
export function shownSubOf(it, pick) {
  const subs = subsOf(it);
  if (!subs.length) return null;
  return subs.some((s) => s.id === pick) ? pick : subs[0].id;
}

export const subPaneKey = (id, sub) => `${id}/${sub}`;

// tabWarmQueue — the steps the premount walk applies, in order: each tab not yet mounted (the
// selected one excepted, so the overview is included whenever another tab is shown), then the
// subtab panes of that tab that are neither shown nor mounted. A step is { id } for a tab and
// { id, sub } for a subtab pane. `seen` and `seenSub` are the mounted records, keyed by id and by
// subPaneKey; `pick(id)` is the caller's subtab pick.
export function tabWarmQueue(items, { selected = null, seen = {}, seenSub = {}, pick = () => null } = {}) {
  const out = [];
  for (const it of items) {
    if (it.id !== selected && !seen[it.id]) out.push({ id: it.id });
    const shown = shownSubOf(it, pick(it.id));
    for (const s of subsOf(it)) {
      if (s.id !== shown && !seenSub[subPaneKey(it.id, s.id)]) out.push({ id: it.id, sub: s.id });
    }
  }
  return out;
}
