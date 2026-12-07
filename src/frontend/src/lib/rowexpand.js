// rowexpand.js — THE one expanded-row-at-a-time mechanism for expandable-row
// tables (the owner's blanket rule, 2026-12-07): a table shows ONE expanded
// row at a time by default — expanding a row collapses every other — and a
// table that wants several open at once passes `{ multiple: true }` to the
// same functions, so the default and the override are one code path.
//
// WHY FUNCTIONS AND NOT A COMPONENT: an expanded row's detail is a <tr> (or
// several) inside the host table's own {#each}, beside controls, keys and
// classes only the host knows — the row's own openRow() handlers with
// CONTROL_SELECTOR, aria-expanded on that row, the host's colspan, the host's
// split/separator classes. A component would have to be handed all of that and
// emit table rows through snippets anyway; the shared thing is the STATE RULE,
// so the mechanism is these two pure functions over the host's own $state
// array plus the documented pattern:
//
//   let open = $state([]);                                   // the open row ids
//   <tr class="clickable" tabindex="0" aria-expanded={open.includes(r.round)}
//       {...openRow(() => (open = toggleExpanded(open, r.round)),
//                   { ignore: CONTROL_SELECTOR, enterOnly: true })}>
//   {#if open.includes(r.round)}
//     <tr class="…-expand"><td colspan="9">…</td></tr>
//   {/if}
//
// Both functions are pure and return a NEW array (Svelte sees the assignment;
// the caller's array is never mutated), so `node --test` imports this module
// raw — no runes (the viewstate.svelte.js discipline).
//
// A LINK-REACHED EXPANSION IS URL STATE (the state-placement rule): when the
// rows arrive, `open = seedExpanded(want, has)` once — [] when the URL names
// no row — and a user's own collapse stands afterwards (never re-written to the
// URL). seedExpanded is that one seed; has() decides whether the named row
// exists in the host's rows.

// toggleExpanded — THE toggle: open the row, or close it. One row at a time
// by default (any other open row collapses); `multiple: true` keeps the rest.
export function toggleExpanded(open, id, { multiple = false } = {}) {
  const isOpen = open.includes(id);
  if (multiple) return isOpen ? open.filter((x) => x !== id) : [...open, id];
  return isOpen ? [] : [id];
}

// seedExpanded — THE route seed: the row the URL asks open, when the host has
// such a row; nothing otherwise. Normalize the route value to the id the rows
// use (Number) before calling — `want` is checked as given ('' and null are
// "no row"), `has` decides whether that id names a row that exists.
export function seedExpanded(want, has = () => true) {
  if (want == null || want === '') return [];
  return has(want) ? [want] : [];
}
