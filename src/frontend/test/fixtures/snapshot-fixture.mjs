// snapshot-fixture.mjs — the read services the built-in snapshot driver mounts every
// registry component over. One match (id 7): seven players and one bot, with the
// stored values a hand computation can check. Any query the fixture does not
// recognise answers empty rows, so a panel whose data is out of scope renders
// its empty state, deterministically.
//
// The fixture is injected through ComponentFrame's `reads` prop, so the panels run
// the real read API (readapi.js) and never reach the Wails bindings.

export const MATCH_ID = 7;
export const ALPHA = '76561190000000001';
export const BRAVO = '76561190000000002';
export const CHARLIE = '76561190000000003';
export const DELTA = '76561190000000004';
export const ECHO = '76561190000000005';
const BOT = '76561190000000009';

const PLAYERS = [
  { steam: ALPHA, name: 'Alpha', side: 'ct', score: 31, is_bot: 0 },
  { steam: BRAVO, name: 'Bravo', side: 'ct', score: 12, is_bot: 0 },
  { steam: CHARLIE, name: 'Charlie', side: 't', score: 25, is_bot: 0 },
  { steam: DELTA, name: 'Delta', side: 't', score: 7, is_bot: 0 },
  { steam: ECHO, name: 'Echo', side: '', score: 0, is_bot: 0 },
  { steam: BOT, name: 'Bot', side: 't', score: 9, is_bot: 1 },
];

const STATS = {
  [ALPHA]: { match_kills: 20, match_deaths: 10, match_assists: 3, match_adr: 90.5, match_total_damage: 1800, match_utility_weapon_damage: 150, match_mvps: 2, match_entry_kills: 4, match_entry_deaths: 1, match_kast: 0.75, match_hs_pct: 0.5, match_kd: 2, match_kda: 2.3, match_two_k: 2, match_three_k: 1, match_four_k: 0, match_five_k: 0, match_trade_kills: 2, match_best_streak: 3 },
  [BRAVO]: { match_kills: 12, match_deaths: 14, match_assists: 1, match_adr: 64.2, match_total_damage: 1100, match_utility_weapon_damage: 1200, match_mvps: 0, match_entry_kills: 0, match_entry_deaths: 2, match_kast: 0.6, match_hs_pct: 0.25, match_kd: 0.86, match_kda: 0.93, match_two_k: 1, match_three_k: 0, match_four_k: 0, match_five_k: 0, match_trade_kills: 0, match_best_streak: 1 },
  [CHARLIE]: { match_kills: 20, match_deaths: 15, match_assists: 4, match_adr: 80, match_total_damage: 1500, match_utility_weapon_damage: 300, match_mvps: 1, match_entry_kills: 1, match_entry_deaths: 3, match_kast: 0.7, match_hs_pct: 0.4, match_kd: 1.33, match_kda: 1.6, match_two_k: 3, match_three_k: 0, match_four_k: 0, match_five_k: 0, match_trade_kills: 1, match_best_streak: 2 },
  [DELTA]: { match_kills: 5, match_deaths: 16, match_assists: 0, match_adr: 30, match_total_damage: 500, match_utility_weapon_damage: 40, match_mvps: 0, match_entry_kills: 0, match_entry_deaths: 1, match_kast: 0.4, match_hs_pct: 0, match_kd: 0.31, match_kda: 0.31, match_two_k: 0, match_three_k: 0, match_four_k: 0, match_five_k: 0, match_trade_kills: 0, match_best_streak: 0 },
  [ECHO]: { match_kills: 3, match_deaths: 4, match_assists: 0, match_adr: 10, match_total_damage: 200, match_utility_weapon_damage: 0, match_mvps: 0, match_entry_kills: 0, match_entry_deaths: 0, match_kast: 0.2, match_hs_pct: 0, match_kd: 0.75, match_kda: 0.75, match_two_k: 0, match_three_k: 0, match_four_k: 0, match_five_k: 0, match_best_streak: 0 },
};

const DEF_NAMES = [
  'match_kills', 'match_deaths', 'match_assists', 'match_adr', 'match_total_damage', 'match_utility_weapon_damage', 'match_mvps', 'match_entry_kills', 'match_entry_deaths',
  'match_kast', 'match_hs_pct', 'match_kd', 'match_kda', 'match_two_k', 'match_three_k', 'match_four_k', 'match_five_k', 'match_trade_kills', 'match_best_streak',
  'match_top_fragger',
];
const DEFS = DEF_NAMES.map((name, i) => ({ id: i + 1, name, doc: `Formula of ${name}` }));
const idOf = (name) => DEFS.find((d) => d.name === name).id;

const IDENTITY = {
  match_top_fragger: { key: ALPHA, value: 20 },
};

const VALUES = [];
for (const [steam, stats] of Object.entries(STATS)) {
  for (const [name, value] of Object.entries(stats)) {
    VALUES.push({ matchId: MATCH_ID, metricId: idOf(name), subjectKey: steam, dim: '', value, valueKey: '' });
  }
}
for (const [name, { key, value }] of Object.entries(IDENTITY)) {
  VALUES.push({ matchId: MATCH_ID, metricId: idOf(name), subjectKey: '', dim: '', value, valueKey: key });
}

const TEAMS = [['ct', 'Alpha Squad'], ['t', '']];

function answer(sql) {
  const matchId = Number((/match_id = (\d+)/.exec(sql) || [])[1]);
  if (/FROM player_stats/.test(sql)) {
    const rows = PLAYERS.filter((p) => p.is_bot === 0 && matchId === MATCH_ID).map((p) => [p.steam, p.name, p.side, p.score]);
    rows.sort((a, b) => STATS[b[0]].match_kills - STATS[a[0]].match_kills || (a[1] < b[1] ? -1 : a[1] > b[1] ? 1 : 0));
    return { columns: ['steam_id', 'name', 'side', 'score'], rows };
  }
  if (/FROM teams/.test(sql)) return { columns: ['side', 'name'], rows: matchId === MATCH_ID ? TEAMS.map((r) => [...r]) : [] };
  if (/side_switches FROM matches/.test(sql)) {
    return { columns: ['side_switches'], rows: matchId === MATCH_ID ? [[0]] : [] };
  }
  return { columns: [], rows: [] };
}

export function snapshotReads() {
  return {
    listMetrics: async () => DEFS,
    getMetricValuesForMatch: async (matchId, ids) => VALUES.filter((v) => v.matchId === matchId && ids.includes(v.metricId)),
    getMetricValuesForPlayer: async () => [],
    getMetricValuesForRound: async () => [],
    getMetricSeries: async () => [],
    getMetricComputeState: async () => [],
    getMetricStates: async () => [],
    componentQuery: async (sql) => answer(sql),
  };
}
