// economysource.svelte.js — the economy a panel shows. Mounted alone (no rows
// given), the panel loads its own economy for the context's match. Mounted by
// the Economy composer, it takes the composer's rows, rounds, names, side
// switches and winner. Call it once from a component's top level.
//
//   const src = economySource(() => ({ spectra, context, given }));   // given = the rest props
//
// It takes a getter, not the values, so a prop that changes after mount is read
// again by the load and the derived data.
//   const rows = $derived(src.rows);
//
// The empty values (no rows, no names yet) are the same ones a panel shows while
// its own load runs; a failed own read keeps them. `pending` is true until the rows land.

import { untrack } from 'svelte';
import { economyReads } from './helperdefs.js';
import { whileCurrent } from './current.js';
import * as S from './strings/index.js';

const NAMES_DEFAULT = { ct: S.match.sideCt, t: S.match.sideT };

// Each piece of the economy lands as its read settles (economyReads, lib/helperdefs.js): a piece not yet in
// `own` is the empty value a panel shows while it loads, and the panel draws at once.
export function economySource(getInputs) {
  const standalone = $derived(getInputs().given.rows === undefined);
  const matchId = $derived(getInputs().context.matchId);
  let own = $state({});
  // The load is keyed on the match id only: a parent that passes an equal context again, or a re-render of the
  // frame, is not a new load (a banner the user dismissed stays dismissed). The spectra and the mount mode are
  // read untracked: they are fixed for the panel's life.
  $effect(() => {
    const id = matchId;
    return untrack(() =>
      whileCurrent((isCurrent) => {
        const { spectra } = getInputs();
        if (!standalone) return;
        own = {};
        if (id == null) return;
        economyReads(spectra, id, {
          isCurrent,
          apply: (field, value) => {
            own = { ...own, [field]: value };
          },
          fail: () => {},
        });
      }),
    );
  });
  return {
    get standalone() {
      return standalone;
    },
    get pending() {
      return standalone && own.rows === undefined;
    },
    get rows() {
      return standalone ? (own.rows ?? []) : (getInputs().given.rows ?? []);
    },
    get rounds() {
      return standalone ? (own.rounds ?? []) : (getInputs().given.rounds ?? []);
    },
    get names() {
      return standalone ? (own.names ?? NAMES_DEFAULT) : (getInputs().given.names ?? NAMES_DEFAULT);
    },
    get sideSwitches() {
      return standalone ? (own.sideSwitches ?? 0) : (getInputs().given.sideSwitches ?? 0);
    },
    get matchWinner() {
      return standalone ? (own.matchWinner ?? '') : (getInputs().given.matchWinner ?? '');
    },
    // The regulation length (mp_maxrounds); null when unknown (the round separators draw none).
    get maxRounds() {
      return standalone ? (own.maxRounds ?? null) : (getInputs().given.maxRounds ?? null);
    },
  };
}
