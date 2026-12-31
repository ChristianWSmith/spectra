// aimsource.svelte.js — the Combat aim reads for one match, shared by the Aim content groups (Encounters and
// Weapons). A composer passes the match-scope metrics it shows (`scalars`) and the per-weapon metrics (`dims`);
// each read is its own progressive slot, and a slot is PENDING_UNIT until its read lands. The roster and team
// names come from matchReads; the metric catalog gives each column its best-mark direction.
//
//   const aim = aimSource(() => ({ spectra, context }), { scalars: [...], dims: [...] });
//   aim.teamReads, aim.catalog, aim.byMetric, aim.byWeapon
//
import { matchReads } from './builtins/match/matchreads.svelte.js';
import { PENDING_UNIT, unitAsReady, readDimUnitAsReady, metricCatalog } from './builtins/match/panelhelpers.js';
import { whileCurrent } from './current.js';
import { progressive } from './progressive.js';

export function aimSource(getInputs, { scalars = [], dims = [] } = {}) {
  const teamReads = matchReads(() => getInputs().spectra);
  let catalog = $state(null);
  let byMetric = $state(new Map(scalars.map((n) => [n, PENDING_UNIT])));
  let byWeapon = $state(new Map(dims.map((m) => [m, PENDING_UNIT])));
  $effect(() =>
    whileCurrent((isCurrent) => {
      const { spectra, context } = getInputs();
      teamReads.reset();
      byMetric = new Map(scalars.map((n) => [n, PENDING_UNIT]));
      byWeapon = new Map(dims.map((m) => [m, PENDING_UNIT]));
      if (context.matchId == null) return;
      const reads = progressive({ isCurrent });
      teamReads.add(reads);
      reads.add('catalog', () => metricCatalog(spectra), { apply: (m) => (catalog = m) });
      for (const n of scalars) {
        reads.add(n, () => unitAsReady(spectra, n), { apply: (u) => (byMetric = new Map(byMetric).set(n, u)) });
      }
      for (const m of dims) {
        reads.add('weapon:' + m, () => readDimUnitAsReady(spectra, m), { apply: (u) => (byWeapon = new Map(byWeapon).set(m, u)) });
      }
    }),
  );
  return {
    teamReads,
    get catalog() {
      return catalog;
    },
    get byMetric() {
      return byMetric;
    },
    get byWeapon() {
      return byWeapon;
    },
  };
}
