// duelssource.svelte.js — the Combat duels' reads for one match, as progressive slots (the utilitySource and
// economySource shape). The Openings content group reads the roster, the teams, the side switches, the openings
// rates and the side metrics; the Duels content group (the kill matrix) reads the roster, the teams, the side
// switches, the kill grid and its totals. Each composer passes what it shows (`openings`, `grid`), so no read runs
// for a panel that is not drawn. A slot is its empty value until its read lands; the panels draw their reserved
// space while it loads.
//
//   const src = duelsSource(() => ({ spectra, context }), { openings: true, grid: false });
//   src.data   // { teams, players (null until the roster lands), switches, rateUnits, sideUnits, gridUnits, totalUnits }
//
import { SQL_ROSTER, SQL_TEAMS, namesOf, rosterOf, sortedRoster, sideSwitchesOf, whileCurrent } from './helperdefs.js';
import { SQL_SWITCHES, unitAsReady, readDimUnitAsReady } from './builtins/match/panelhelpers.js';
import { onceReporter, progressive } from './progressive.js';
import { errText } from './services.js';

// The openings rates (unit reads) and the side metrics (dimensioned reads) of the Openings table.
const DUEL_RATE_METRICS = ['match_opening_attempt_pct', 'match_opening_success_rate', 'match_opening_death_rate', 'match_opening_traded_death_rate'];
const DUEL_SIDE_METRICS = ['match_opening_attempts_by_side', 'match_opening_deaths_by_side'];
// The kill matrix: the kill grid (subject = killer, dim = victim), its share beneath each cell, and the totals.
const DUEL_GRID_METRIC = 'match_kill_matrix';
const DUEL_PAIR_SHARE = 'match_pair_share';
const DUEL_TOTALS = ['match_kills', 'match_deaths'];

function emptyData() {
  return { teams: {}, players: null, switches: 0, rateUnits: new Map(), sideUnits: new Map(), gridUnits: new Map(), totalUnits: new Map() };
}

export function duelsSource(getInputs, { openings = true, grid = false } = {}) {
  let data = $state(emptyData());
  const patch = (fields) => {
    data = { ...data, ...fields };
  };
  const patchMap = (field, key, value) => {
    data = { ...data, [field]: new Map(data[field]).set(key, value) };
  };
  $effect(() =>
    whileCurrent((isCurrent) => {
      const { spectra, context } = getInputs();
      const matchId = context.matchId;
      data = emptyData();
      if (matchId == null) return;
      // One failure is one report to the frame (the panel's banner), however many of its reads fail.
      const report = onceReporter(spectra, isCurrent);
      const set = progressive({ isCurrent, errText });
      const rosterP = spectra.queryAsReady(SQL_ROSTER);
      const teamsP = spectra.queryAsReady(SQL_TEAMS);
      const roster = set.add('roster', () => rosterP, { fail: report });
      set.add('teams', () => teamsP, { fail: report });
      set.add('switches', () => spectra.queryAsReady(SQL_SWITCHES), {
        apply: (r) => patch({ switches: sideSwitchesOf(r) }),
        fail: report,
      });
      set.add('players', (ros) => sortedRoster(ros.rows), { after: roster, apply: (p) => patch({ players: p }), fail: report });
      set.add('names', (ros) => teamsP.then((t) => namesOf(t.rows, rosterOf(ros.rows))), {
        after: roster,
        apply: (n) => patch({ teams: n }),
        fail: report,
      });
      if (openings) {
        set.each(DUEL_RATE_METRICS, (m) => m, (m) => unitAsReady(spectra, m), {
          apply: (u, slot) => patchMap('rateUnits', slot.name, u),
          fail: report,
        });
        set.each(DUEL_SIDE_METRICS, (m) => m, (m) => readDimUnitAsReady(spectra, m), {
          apply: (u, slot) => patchMap('sideUnits', slot.name, u),
          fail: report,
        });
      }
      if (grid) {
        set.each([DUEL_GRID_METRIC, DUEL_PAIR_SHARE], (m) => m, (m) => readDimUnitAsReady(spectra, m), {
          apply: (u, slot) => patchMap('gridUnits', slot.name, u),
          fail: report,
        });
        set.each(DUEL_TOTALS, (m) => m, (m) => unitAsReady(spectra, m), {
          apply: (u, slot) => patchMap('totalUnits', slot.name, u),
          fail: report,
        });
      }
    }),
  );
  return {
    get data() {
      return data;
    },
  };
}
