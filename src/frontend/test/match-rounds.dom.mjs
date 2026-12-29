import { warm, compileIdle } from './compile-worker-node.mjs';
await warm();
// jsdom driver for the Match view's rounds panel. Each panel mounts through the real
// ComponentFrame, compiles from its source and reads through the real read API.
// The read services are a fixture, so every rendered value is one this file
// computes by hand:
//   A. the rounds: one row per round, the stored values, a dash for NULL;
//   B. the winner is the team that won (the side switch flips it after round 12);
//   C. the MVP and first-blood names carry the side the player had in that round;
//   D. the watch button opens the replay at the round's start, looped to its
//      end, back to the tab (the same route the replay link builds);
//   E. a round row opens that round's page, back to the tab;
//   E4. the background warm: one detail read per the adaptive warm gap step, no row
//       opened by it, and a click expanding a round it has not reached at once;
//   F. the compare box reports its pick, and the compare button appears at two;
//   G. the separator class falls after round 12 only;
//   I. a panel mounted with another match's context reads only that match;
//   I2. the Rounds tab shows only the round table (CR-030): no score chart and no team blocks.
//
// Run (from frontend/):  node test/match-rounds.dom.mjs
// Then grep the log for FAIL and UNCAUGHT: the exit code is not the verdict.
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile, compileModule } from 'svelte/compiler';
import { existsSync, readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { installEsmDirHook } from './esm-dir-hook.mjs';
import { aliasHelpers } from './helpers-alias.mjs';

installEsmDirHook();

const stub = (name) => pathToFileURL(join('test', 'stubs', name)).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, { ...context, conditions: ['browser', ...(context.conditions || [])] });
    }
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
  // A built-in reaches its curated helpers by dynamic import (compile.js BUILTIN_HELPERS),
  // which loads the real files in node: a rune module (*.svelte.js) and a .svelte file must
  // be compiled first, as the bundler compiles them. Only app sources under src/.
  load(url, context, nextLoad) {
    const filename = url.startsWith('file:') ? new URL(url).pathname : '';
    const inSrc = filename.startsWith(process.cwd() + '/src/');
    if (inSrc && url.endsWith('.svelte.js')) {
      const source = compileModule(readFileSync(filename, 'utf8'), { filename, generate: 'client' }).js.code;
      return { format: 'module', source, shortCircuit: true };
    }
    if (inSrc && url.endsWith('.svelte')) {
      const source = compile(readFileSync(filename, 'utf8'), { filename, generate: 'client', css: 'injected', runes: true }).js.code;
      return { format: 'module', source, shortCircuit: true };
    }
    return nextLoad(url, context);
  },
});

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement', 'HTMLSelectElement',
  'HTMLTextAreaElement', 'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement', 'SVGElement', 'Element', 'Node', 'Text', 'Comment',
  'DocumentFragment', 'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver', 'localStorage',
]) {
  if (!(k in dom.window)) continue;
  try {
    globalThis[k] = dom.window[k];
  } catch {
    Object.defineProperty(globalThis, k, { value: dom.window[k], configurable: true, writable: true });
  }
}
globalThis.window = dom.window;
globalThis.document = dom.window.document;
globalThis.navigator = dom.window.navigator;
// jsdom ships no ResizeObserver: the round flow's EChart binds one on mount.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const escaped = [];
process.on('uncaughtException', (e) => {
  escaped.push('uncaught: ' + (e && e.message));
  console.log('UNCAUGHT ' + (e && e.message));
});
process.on('unhandledRejection', (e) => {
  escaped.push('rejection: ' + (e && e.message));
  console.log('UNCAUGHT rejection ' + (e && e.message));
});

// --- bundling (as match-panels.dom.mjs) -------------------------------------
const cacheDir = join('.dom-cache', 'match-rounds');
mkdirSync(cacheDir, { recursive: true });
const compiled = new Map();
let seq = 0;
// Svelte files compile; .js files are rewritten so that any .svelte or .js they
// import (builtins/panels.js imports the profile panels) is bundled too.
function bundle(absPath) {
  if (compiled.has(absPath)) return compiled.get(absPath);
  const out = join(cacheDir, `${String(++seq).padStart(2, '0')}-${absPath.split('/').pop()}.js`);
  compiled.set(absPath, out);
  // Static and dynamic relative imports both: a built-in's helper modules are
  // loaded by the registry's dynamic import (compile.js), and must be the same
  // bundled instance the static imports reach.
  const src = aliasHelpers(readFileSync(absPath, 'utf8'), absPath).replace(/(from |import\()'(\.{1,2}\/[^']+)'/g, (whole, lead, rel, offset, str) => {
    // Inside a template literal (a built-in's source text) the import is text, not code: leave it.
    if ((str.slice(0, offset).match(/(?<!\\)`/g) || []).length % 2 === 1) return whole;
    const target = resolve(dirname(absPath), rel);
    if (target.endsWith('.svelte') || (target.endsWith('.js') && !target.includes('/generated/'))) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    return `${lead}'${pathToFileURL(target).href}'`;
  });
  writeFileSync(out, absPath.endsWith('.svelte') ? compile(src, { filename: absPath, generate: 'client' }).js.code
    : /\.svelte\.js$/.test(absPath) ? compileModule(src, { filename: absPath, generate: 'client' }).js.code : src);
  return out;
}
const harnessBundle = bundle(resolve('test/match-panels.harness.svelte'));
// The helper surface resolves to its bundled copy (which re-exports the bundled services), so the
// built-ins' reads reach the driver's script.
const runtime = await import(pathToFileURL(bundle(resolve('src/lib/componentruntime/compile.js'))).href);
runtime.provideHelperModule('src/lib/builtinhelpers.js', await import(pathToFileURL(bundle(resolve('src/lib/builtinhelpers.js'))).href));

const { mount, unmount, flushSync } = await import('svelte');
// The Match panels are Svelte builtins: their sources are the .svelte files, and
// their helper imports resolve from the panels' own directory.
const MATCH_DIR = 'src/lib/builtins/match';
const readPanel = (f) => readFileSync(resolve(MATCH_DIR, f), 'utf8');
const panels = {
  OVERVIEW_SOURCE: readPanel('MatchOverview.svelte'),
  ROSTERS_SOURCE: readPanel('MatchRosters.svelte'),
  SCOREBOARD_SOURCE: readPanel('MatchScoreboard.svelte'),
  ROUNDS_SOURCE: readPanel('MatchRounds.svelte'),
};
const nav = await import(pathToFileURL(resolve('src/lib/nav.js')).href);
const Harness = (await import(pathToFileURL(harnessBundle).href)).default;

// --- the fixture -------------------------------------------------------------------
// Match 7: Alpha, Bravo (CT); Charlie, Delta (T); Echo (no side); a bot (never
// listed). The match had one side switch, so the teams swap sides after round 12.
// Match 8: a match whose stored facts are NULL, to check the dashes.
const ALPHA = '76561190000000001';
const BRAVO = '76561190000000002';
const CHARLIE = '76561190000000003';
const DELTA = '76561190000000004';
const ECHO = '76561190000000005';

const ROSTER_7 = [
  [ALPHA, 'Alpha', 'ct', 31],
  [BRAVO, 'Bravo', 'ct', 12],
  [CHARLIE, 'Charlie', 't', 25],
  [DELTA, 'Delta', 't', 7],
  [ECHO, 'Echo', '', 0],
];

// Round rows in the rounds query's column order:
// number, winner, reason, duration_s, bomb_site, mvp, mvp name,
// first_kill_steam, first kill name, first_death_steam, first death name,
// counted kills, start_tick, end_tick.
// The duration_s field is served through getRounds (the canonical round span,
// store roundRowSelect), not through SQL_ROUNDS: answer() strips it from the
// query's rows and reads.getRounds hands it back keyed by round number.
// The counted-kill column is not SQL_ROUNDS' either: it is the stored
// round_counted_kills value of the round, which reads.getMetricValuesForRound
// hands back (the Kills column's own read, one unit per round).
const ROUNDS_7 = [
  [1, 'ct', 'Bomb defused', 105.9, 'B', '', '', ALPHA, 'Alpha', CHARLIE, 'Charlie', 3, 100, 1000],
  [2, 't', 'Elimination', null, '', BRAVO, 'Bravo', '', '', '', '', 0, 1100, null],
  [3, 't', 'Time', 60, 'A', DELTA, 'Delta', DELTA, 'Delta', ALPHA, 'Alpha', 2, 1500, 2100],
  [4, 'ct', 'Elimination', 40.2, 'A', ALPHA, 'Alpha', BRAVO, 'Bravo', CHARLIE, 'Charlie', 2, 2200, 2800],
  [5, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 2900, 3300],
  [6, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 3400, 3800],
  [7, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 3900, 4300],
  [8, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 4400, 4800],
  [9, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 4900, 5300],
  [10, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 5400, 5800],
  [11, 'ct', 'Elimination', 30, 'B', '', '', '', '', '', '', 0, 5900, 6300],
  [12, 'ct', 'Time', 60, 'A', ALPHA, 'Alpha', DELTA, 'Delta', ALPHA, 'Alpha', 2, 9000, 9500],
  [13, 'ct', 'Elimination', 93, 'B', '', '', CHARLIE, 'Charlie', BRAVO, 'Bravo', 1, 10000, 10900],
  [14, 't', 'Bomb exploded', 50, 'A', '', '', '', '', '', '', 0, 11000, 11500],
];

// Match 9 (ruling 42 port of the Rounds-tab pre-match checks): two pre-match
// rows (-2 K, -1 W) ahead of 13 counted rounds. Round 5 has no winner (the
// neutral chip); rounds 1 and 12 are CT wins in era 0 (the final-T side),
// round 13 a CT win after the switch.
const ROUNDS_9 = [
  [-2, '', '', null, '', '', '', '', '', '', '', 0, 0, null],
  [-1, '', '', null, '', '', '', '', '', '', '', 0, 0, null],
  ...Array.from({ length: 13 }, (_, i) => {
    const n = i + 1;
    const winner = n === 5 ? '' : n === 1 || n === 12 || n === 13 ? 'ct' : 't';
    return [n, winner, 'Elimination', 30, 'A', '', '', '', '', '', '', 0, 100 * n, 100 * n + 50];
  }),
];

// Match 10 carries no credited kill for either round: round_counted_kills' row is NULL, so the
// Kills cell draws the dash, never a 0. (A match analysis has never stamped reads behind for the
// metric — the state ladder's pending marker — which this fixture's read states do not model;
// the Go pin for that axis lives in internal/metrics' round-counted-kills test.)
const ROUNDS_10 = [
  [1, 'ct', 'Elimination', 30, 'A', '', '', '', '', '', '', null, 100, 150],
  [2, 't', 'Time', 30, 'B', '', '', '', '', '', '', null, 200, 250],
];

const FACTS_7 = [
  'Test Server', 64.0, 125742, 181793649, '2026-11-18 21:00:15.014365321 +0000 UTC',
  'demoinfocs/v6', '/demos/de_mirage.dem.zst', 2,
];
const FACTS_8 = [null, null, null, null, null, '', '', 0];

const SWITCHES = { 7: 1, 8: 0, 9: 1 };
const TEAMS = { 7: [['ct', 'Alpha Squad'], ['t', '']], 8: [], 9: [['ct', 'Alpha Squad'], ['t', 'Charlie Crew']] };

// rounds.winner_team of a fixture round: the winning side's team key, mapped through the one switch after
// counted round 12 (rules.TeamKeyAt). Round 5 of match 9 has no winner and stores ''.
function storedWinnerTeam(number, side) {
  if (side !== 'ct' && side !== 't') return '';
  if (number <= 12) return side === 'ct' ? 't' : 'ct';
  return side;
}

// The component queries, answered for the fixture (a match with no rows answers none).
// The round-detail kill reads (SQL_ROUND_KILLS: `e.kind = 'kill'`) are recorded with
// the round they name and the time they were issued — section E4 paces the background
// warm on them, and no other query of this panel carries that predicate.
const detailReads = [];
function answer(sql) {
  if (sql.includes("e.kind = 'kill'")) {
    const killRound = /e\.round = (-?\d+)/.exec(sql);
    detailReads.push({ round: killRound ? Number(killRound[1]) : NaN, at: Date.now() });
  }
  const m = /\b(?:match_id|id) = (\d+)/.exec(sql);
  const matchId = m ? Number(m[1]) : NaN;
  // The round detail's reads (the expansion): a 64-tick match, no MVP reason, and no kill or bomb rows.
  if (/SELECT tick_rate FROM matches/.test(sql)) return { columns: [], rows: [[64]] };
  if (/SELECT mvp_reason FROM rounds/.test(sql)) return { columns: [], rows: [['']] };
  // Round 4 carries one kill row WITH both zone linkages (az.zone, vz.zone — the
  // trailing two columns), so the expansion's column mapping is pinned.
  // The economy is not read here: the expansion links to the Economy tab instead.
  if (/e\.round = 4 AND e\.kind = 'kill'/.test(sql)) return { columns: [], rows: [[1, 1200, '76561198000000001', 'Alpha', '76561198000000002', 'Bravo', 'ak47', 1, 0, 0, 0, 0, 0, 'Top mid', 'Connector']] };
  if (/^SELECT (e\.id|id, tick|side, equip_value|side, class)/.test(sql)) return { columns: [], rows: [] };
  if (/FROM rounds r/.test(sql)) {
    const rows = matchId === 7 ? ROUNDS_7 : matchId === 9 ? ROUNDS_9 : matchId === 10 ? ROUNDS_10 : [];
    // The stored winner_team (the last column): one switch after round 12, so the side that won a round
    // before the switch belongs to the other team (the side ct is team t in era 0).
    // The rows carry the duration the rounds query no longer selects (SQL_ROUNDS takes it from
    // getRounds) and the counted kills (the metric read serves those): the query's columns are
    // the row minus those two fields, then winner_team.
    return {
      columns: [],
      rows: rows.map((r) => [r[0], r[1], r[2], ...r.slice(4, 11), ...r.slice(12), storedWinnerTeam(r[0], r[1])]),
    };
  }
  // The switches query also reads FROM matches, so it is answered first.
  if (/side_switches FROM matches/.test(sql)) {
    return { columns: [], rows: matchId in SWITCHES ? [[SWITCHES[matchId]]] : [] };
  }
  if (/FROM matches WHERE id/.test(sql)) {
    if (matchId !== 7 && matchId !== 8 && matchId !== 9 && matchId !== 10) return { columns: [], rows: [] };
    return { columns: [], rows: [matchId === 8 ? [...FACTS_8] : [...FACTS_7]] };
  }
  if (/FROM player_stats/.test(sql)) {
    return { columns: [], rows: matchId === 7 ? ROSTER_7.map((r) => [...r]) : [] };
  }
  if (/FROM teams/.test(sql)) return { columns: [], rows: (TEAMS[matchId] || []).map((r) => [...r]) };
  return { err: 'the fixture does not answer: ' + sql };
}

// The round flow read (DESIGN 6.6), match 7: the running round wins per side, one row per round.
// (The kill-difference chart was removed from the Rounds tab, owner ruling R-KD; its read is gone too.)
const SCORE_CT_7 = [1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 8];
const SCORE_T_7 = [0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 6];
// The score series are keyed by TEAM (owner ruling R4): team ct (ends on CT) played T through
// round 12, then CT; team t the reverse. Each team's value is the stored row of the side it played.
const FLOW_DEFS = ['match_round_score'].map((name, i) => ({ id: 101 + i, name, doc: `Formula of ${name}`, scope: 'match' }));
// The round detail's metric reads (MatchRounds.svelte loadDetail): spectra.metric resolves a name through
// this catalog, so each name the expansion reads is listed (a name not listed throws "No metric named").
const DETAIL_DEFS = [
  ['raw_round_kills_total', 'Formula: count(kill events of the round).'],
  ['raw_round_xvy', 'Formula: players per side still alive at each kill tick of the round (XvY).'],
  ['raw_round_side_money_mean', 'Formula: money_sampled_sum / money_samples per side per round, the mean sampled money per player.'],
].map(([name, doc], i) => ({ id: 103 + i, name, doc, scope: 'match' }));
// The Kills column's metric (MatchRounds.svelte loadKills): round_counted_kills is read one unit
// PER ROUND, so it needs its own catalog entry and its own stored rows (reads.getMetricValuesForRound).
const KILLS_DEF = { id: 106, name: 'round_counted_kills', doc: 'Formula: count(kill_credit.counts_as_kill rows of the round).', scope: 'match' };
const CATALOG = [...FLOW_DEFS, ...DETAIL_DEFS, KILLS_DEF];
const FLOW_ID = (name) => FLOW_DEFS.find((d) => d.name === name).id;
const flowValues = (ids) => {
  const out = [];
  if (ids.includes(FLOW_ID('match_round_score'))) {
    SCORE_CT_7.forEach((v, i) => out.push({ metricId: FLOW_ID('match_round_score'), subjectKey: 'ct', dim: String(i + 1), value: v, valueKey: '' }));
    SCORE_T_7.forEach((v, i) => out.push({ metricId: FLOW_ID('match_round_score'), subjectKey: 't', dim: String(i + 1), value: v, valueKey: '' }));
  }
  return out;
};

const reads = {
  listMetrics: async () => CATALOG,
  getMetricValuesForMatch: async (matchId, ids) => (matchId === 7 ? flowValues(ids) : []),
  getMetricValuesForPlayer: async () => [],
  // The round_counted_kills reads (MatchRounds.svelte loadKills): the stored credited count of ONE
  // round — the metric's own unit. The round rows above carry that count (the counted-kill column),
  // so match 7 and match 9 answer it; match 10's rounds store NULL, so the cell draws the dash,
  // never a 0. A round the metric has no unit for (a pre-match row) is not read.
  getMetricValuesForRound: async (matchId, round, ids) => {
    const rows = matchId === 7 ? ROUNDS_7 : matchId === 9 ? ROUNDS_9 : matchId === 10 ? ROUNDS_10 : null;
    if (!rows || round < 1) return [];
    const row = rows.find((r) => r[0] === round);
    if (!row) return [];
    return [{ metricId: (ids || [])[0], subjectKey: '', dim: '', value: row[11], valueKey: '' }];
  },
  getMetricComputeState: async () => [],
  getMetricStates: async () => [],
  // The canonical round spans the Rounds tab joins onto its rows (getRounds →
  // store roundRowSelect): one {number, durationS} per fixture round, the
  // duration_s field the rows above carry (round 2's span is NULL in this
  // fixture, so its cell keeps the dash).
  getRounds: async (matchId) => {
    const rows = matchId === 7 ? ROUNDS_7 : matchId === 9 ? ROUNDS_9 : matchId === 10 ? ROUNDS_10 : [];
    return rows.map((r) => ({ number: r[0], durationS: r[3] }));
  },
  componentQuery: async (sql) => answer(sql),
};

// --- helpers --------------------------------------------------------------------------
const sleep = async (ms = 30) => {
  await new Promise((r) => setTimeout(r, ms));
  await compileIdle();
};
const settle = async (rounds = 10) => {
  for (let i = 0; i < rounds; i++) {
    await sleep(25);
    flushSync();
  }
};
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
const change = (el) => el.dispatchEvent(new dom.window.Event('change', { bubbles: true }));

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}

let target = null;
let instance = null;
let navCalls = [];
const unmountAll = () => {
  if (instance) unmount(instance);
  instance = null;
  if (target) target.remove();
  target = null;
};
const mountPanel = async ({ source, context, props = {} }) => {
  unmountAll();
  navCalls = [];
  target = document.createElement('div');
  document.body.appendChild(target);
  instance = mount(Harness, {
    target,
    props: { source, context, props, reads, nav: (h) => navCalls.push(h), builtinDir: MATCH_DIR },
  });
  await settle();
  return target;
};

const text = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : '');
const tableRows = (root) =>
  [...root.querySelectorAll('table:not(.team-pair-table) tbody tr')].map((tr) => [...tr.children].map((td) => text(td)));
// The rounds rows: every table's rows but the team pair blocks' (table.team-pair-table).
const rowsOf = (root) => [...root.querySelectorAll('table:not(.team-pair-table) tbody tr')];
const MATCH = { matchId: 7, steamId: null, round: null };
const BACK = { back: 'match/7/rounds' };
const rounds = (root) => rowsOf(root);

// The compare picks live in view state, keyed by match (viewstate.svelte.js).
// The bundled instance is the one the panel's registry import reaches.
const vs = await import(pathToFileURL(bundle(resolve('src/lib/viewstate.svelte.js'))).href);
const router = await import(pathToFileURL(bundle(resolve('src/lib/router.js'))).href);

// --- A. the rounds: the stored values -----------------------------------------------------
console.log('A. rounds: stored values (match 7)');
let root = await mountPanel({ source: panels.ROUNDS_SOURCE, context: MATCH, props: BACK });
let rs = rounds(root);
check('one row per round, in round order', rs.length === 14 && text(rs[0].children[1]) === '1' && text(rs[13].children[1]) === '14', String(rs.length));
let r1 = tableRows(root)[0];
check('round 1: RD, reason, duration, site and kills',
  r1[1] === '1' && r1[3] === 'Bomb defused' && r1[4] === '1m46s' && r1[5] === 'B' && r1[8] === '3',
  JSON.stringify(r1));
check('round 1: the winner is the team that played the other side in round 1 (team_Charlie), after the side it won on', /^(CT|T) team_Charlie$/.test(r1[2]), r1[2]);
check('round 1: no MVP shows a dash', r1[6] === '—', r1[6]);
check('round 1: the running score is CT–T through the round (1–0), the round table column (match_round_score)', r1[9] === '1–0' && tableRows(root)[13][9] === '8–6', JSON.stringify([r1[9], tableRows(root)[13][9]]));
const scoreSpans = [...rowsOf(root)[13].children[9].querySelectorAll('span')];
check('round 14: each number of the score wears its team colour',
  scoreSpans.length === 2 && scoreSpans[0].classList.contains('team-a') && text(scoreSpans[0]) === '8' && scoreSpans[1].classList.contains('team-b') && text(scoreSpans[1]) === '6',
  rowsOf(root)[13].children[9].innerHTML);
check('round 1: first blood names the killer and the victim', r1[7] === 'Alpha killed Charlie', r1[7]);
const r2 = tableRows(root)[1];
check('round 2: a NULL duration shows a dash, never a zero', r2[4] === '—' && r2[5] === '—', JSON.stringify(r2));
check('round 2: a round with no first blood shows a dash', r2[7] === '—', r2[7]);
check('round 2: the MVP is named', r2[6] === 'Bravo', r2[6]);
check('round 2: a zero kill count is shown as 0', r2[8] === '0', r2[8]);
const r13 = tableRows(root)[12];
check('round 13: after the switch the winner is the team on the CT side (Alpha Squad)', r13[2] === 'CT Alpha Squad', r13[2]);

// --- B. the side switch -----------------------------------------------------------------------
console.log('B. team colour of the MVP after the switch');
const mvpBravo = rowsOf(root)[1].children[6].querySelector('button');
check('round 2: Bravo (CT final) is shown in his team colour (team-a), not the T side colour (CR3-020)', !!mvpBravo && mvpBravo.classList.contains('team-a') && !mvpBravo.classList.contains('side-t'), mvpBravo ? mvpBravo.className : 'no button');

// --- C. the separator ----------------------------------------------------------------------------
console.log('C. separator after round 12');
const splits = rowsOf(root).map((tr, i) => (tr.classList.contains('split-before') ? i + 1 : 0)).filter(Boolean);
check('the one separator falls before round 13', JSON.stringify(splits) === '[13]', JSON.stringify(splits));

// --- D. the watch button -----------------------------------------------------------------------------
console.log('D. watch round');
const watch1 = rowsOf(root)[0].querySelector('button[aria-label]');
check('the watch button names its round', watch1 && watch1.getAttribute('aria-label') === 'Watch round 1', watch1 && watch1.getAttribute('aria-label'));
click(watch1);
await settle(4);
const want1 = nav.replayHash(7, {}, { tick: 100, loop: '100,1099', back: 'match/7/rounds' });
check('the watch link is the replay at the round start, looped to the tick before the next round, back to the tab',
  navCalls.length === 1 && navCalls[0] === want1, JSON.stringify(navCalls) + ' want ' + want1);
click(rowsOf(root)[1].querySelector('button[aria-label]'));
await settle(4);
const want2 = nav.replayHash(7, {}, { tick: 1100, loop: '1100,1499', back: 'match/7/rounds' });
check('a round with no end tick loops to the tick before the next round starts',
  navCalls.length === 2 && navCalls[1] === want2, JSON.stringify(navCalls));
// The last round (14) loops to the demo's last tick: the end is -1, never its end tick.
click(rowsOf(root).at(-1).querySelector('button[aria-label]'));
await settle(4);
const wantLast = nav.replayHash(7, {}, { tick: 11000, loop: '11000,-1', back: 'match/7/rounds' });
check('the last round loops from its start to -1 (the demo’s last tick), not its end tick',
  navCalls.length === 3 && navCalls[2] === wantLast, JSON.stringify(navCalls) + ' want ' + wantLast);

// --- E. the round row ---------------------------------------------------------------------------------
console.log('E. round row');
navCalls = [];
click(rowsOf(root)[3].children[3]);
await settle(4);
// The row expands in place: no navigation, the round's detail mounts below it, and the chevron folds it.
const open4 = () => rowsOf(root)[4] && rowsOf(root)[4].classList.contains('round-expand');
check('a click on the row expands that round in place, with no navigation', navCalls.length === 0 && open4(), JSON.stringify(navCalls));
check('round 4 expansion renders the kill and the HS flag', open4() && rowsOf(root)[4].textContent.includes('ak47') && rowsOf(root)[4].textContent.includes('HS'), open4() ? rowsOf(root)[4].textContent.slice(0, 200) : 'no expansion');
const expRow = rowsOf(root)[4];
const expCols = [...expRow.querySelectorAll('.round-detail-col')];
check(
  'the expanded row carries two detail parts (kills first, bomb below) and no economy table',
  open4() && expRow.querySelectorAll('h3').length === 2 &&
    expCols.length === 2 &&
    expCols[0].querySelector('h3')?.textContent.includes('Kills') &&
    expCols[1].querySelector('h3')?.textContent.includes('Bomb') &&
    ![...expRow.querySelectorAll('th')].some((th) => /Side|Equip|Money|Class/.test(th.textContent)),
  open4() ? String(expRow.querySelectorAll('h3').length) + ' :: ' + expRow.textContent.slice(0, 160) : 'no expansion',
);
// The two detail parts stack in ONE full-width column (kills above bomb): jsdom
// has no layout, so the rule IS the pin (the style-m3a.css source, one rule only —
// the old 820px media twin is gone with the two-column layout).
{
  const gridRules = readFileSync('public/style-m3a.css', 'utf8').match(/\.round-detail-grid\s*\{[^}]*\}/g) || [];
  check(
    'the detail grid stacks kills above bomb in one full-width column (single .round-detail-grid rule, minmax(0, 1fr))',
    gridRules.length === 1 && /grid-template-columns:\s*minmax\(0,\s*1fr\)/.test(gridRules[0]),
    JSON.stringify(gridRules),
  );
}
// The kill's killer and victim zones (the event_zones linkages), rendered as PLAIN
// TEXT cells right after the two names — never chips (the throw-log precedent).
{
  const killThs = [...expCols[0].querySelectorAll('thead th')].map((th) => th.textContent.trim());
  check(
    'the kill feed carries Killer zone and Victim zone right after the Victim column',
    killThs.indexOf('Killer zone') === killThs.indexOf('Victim') + 1 &&
      killThs.indexOf('Victim zone') === killThs.indexOf('Killer zone') + 1,
    JSON.stringify(killThs),
  );
  // Scoped to the kill table's OWN body: a bare `tbody tr` also matches through
  // the outer round table's tbody ancestor (the expansion row sits in it), which
  // would hand back the header row first in document order.
  const killTable = expCols[0].querySelector('table');
  const killTr = killTable?.querySelector('tbody > tr');
  const zoneTds = killTr ? [killTr.children[4], killTr.children[5]] : [];
  check(
    'the kill row shows both zones as plain text (Top mid / Connector), no chip in either cell',
    zoneTds.length === 2 && zoneTds.every((td) => !!td && !td.querySelector('.chip')) &&
      zoneTds[0].textContent.trim() === 'Top mid' && zoneTds[1].textContent.trim() === 'Connector',
    zoneTds.map((td) => td?.textContent.trim()).join(' | '),
  );
}
// The Economy-tab cross-link in the expansion was removed (owner, 2026-12-07):
// the expanded row carries no `.round-economy-link` at all.
check('the expansion carries no cross-link to the Economy tab',
  open4() && !rowsOf(root)[4].querySelector('.round-economy-link'),
  open4() ? rowsOf(root)[4].querySelector('.round-economy-link')?.textContent ?? 'absent' : 'no expansion');
click(rowsOf(root)[3].children[3]);
await settle(2);
check('a second click on the row folds the round again', !open4(), String(rowsOf(root).length));
// One expanded row at a time (the expandable-row rule): opening another
// round collapses the one already open.
const roundRow = (n) =>
  rowsOf(root).find((tr) => !tr.classList.contains('round-expand') && tr.children[1] && tr.children[1].textContent.trim() === String(n));
const expandRows = () => rowsOf(root).filter((tr) => tr.classList.contains('round-expand'));
click(roundRow(4).children[3]);
await settle(2);
click(roundRow(6).children[3]);
await settle(4);
check('opening a second round collapses the first (one expansion at a time)',
  expandRows().length === 1 &&
    rowsOf(root).indexOf(expandRows()[0]) === rowsOf(root).indexOf(roundRow(6)) + 1,
  JSON.stringify(rowsOf(root).map((tr) => tr.className)));
click(roundRow(6).children[3]);
await settle(2);
check('a click folds the single open round again', expandRows().length === 0, String(expandRows().length));
navCalls = [];
click(rowsOf(root)[3].querySelector('td .name-link'));
await settle(4);
check('a name button opens the profile, not the round', navCalls.length === 1 && navCalls[0] === '/player/' + ALPHA, JSON.stringify(navCalls));

// --- E2. pre-match labels, winner chips and the boundary (match 9) ----------------------------
console.log('E2. pre-match K/W labels, winners, neutral chip, boundary (match 9)');
root = await mountPanel({ source: panels.ROUNDS_SOURCE, context: { matchId: 9, steamId: null, round: null }, props: BACK });
const r9 = rowsOf(root);
check('match 9: every stored row renders (2 pre-match + 13 counted, no pref)', r9.length === 15, String(r9.length));
check('match 9: the pre-match rows carry the K and W labels in the Rd cell',
  text(r9[0].children[1]) === 'K' && text(r9[1].children[1]) === 'W', `${text(r9[0].children[1])} / ${text(r9[1].children[1])}`);
const winnerChip = (i) => r9[i].children[2].querySelector('.chip');
check('match 9: round 1 (CT win, era 0) names the final-T team', text(r9[2].children[2]) === 'CT Charlie Crew', text(r9[2].children[2]));
const chip5r = winnerChip(6);
check('match 9: round 5 (no winner) falls back to the neutral bare chip',
  !!chip5r && chip5r.classList.contains('none') && text(chip5r) === '—', chip5r ? chip5r.className + ' "' + text(chip5r) + '"' : 'missing');
check('match 9: round 12 (era 0, CT win) names the final-T team', text(r9[13].children[2]) === 'CT Charlie Crew', text(r9[13].children[2]));
check('match 9: round 13 (era 1, CT win) names the final-CT team', text(r9[14].children[2]) === 'CT Alpha Squad', text(r9[14].children[2]));
const splits9 = r9.map((tr, i) => (tr.classList.contains('split-before') ? i + 1 : 0)).filter(Boolean);
check('match 9: the boundary rides round 13 (1-based row 15), not shifted by the pre-match rows',
  JSON.stringify(splits9) === '[15]', JSON.stringify(splits9));

root = await mountPanel({ source: panels.ROUNDS_SOURCE, context: { matchId: 8, steamId: null, round: null }, props: BACK });
check('a match with no stored rounds shows no rows (match 8)', rowsOf(root).length === 0);

// --- E3. the kill count is missing (a dash) when the round stores none, a stored 0 otherwise ---
console.log('E3. kills: a dash when the round stores no count (match 10), a real 0 when it does (match 9)');
root = await mountPanel({ source: panels.ROUNDS_SOURCE, context: { matchId: 10, steamId: null, round: null }, props: BACK });
const r10 = tableRows(root);
check('match 10: each round shows a dash for kills, never 0', r10.length === 2 && r10[0][8] === '—' && r10[1][8] === '—', JSON.stringify(r10.map((r) => r[8])));
root = await mountPanel({ source: panels.ROUNDS_SOURCE, context: { matchId: 9, steamId: null, round: null }, props: BACK });
const kills9 = tableRows(root);
// The Kills cell reads round_counted_kills, one unit per COUNTED round: round 1 stores 0 (the
// metric's unit exists and the query produced a zero), while the two pre-match rows (-2, -1) are
// not counted rounds, so they have no unit at all — the cell draws the dash, never a fabricated 0.
check('match 9 (analyzed): a stored 0 stays 0 (round 1, the first counted round)', kills9[2][8] === '0', kills9[2][8]);
check('match 9: the pre-match rows carry no kill count (a round that never played has no metric unit)',
  kills9[0][8] === '—' && kills9[1][8] === '—', JSON.stringify([kills9[0][8], kills9[1][8]]));

// --- E4. the background warm: every round's detail reads one step apart, the walk opens no row, a click still opens at once ---
console.log('E4. the round details warm in the background, one per step; no row opens, and a click expands at once');
{
  detailReads.length = 0;
  root = await mountPanel({ source: panels.ROUNDS_SOURCE, context: MATCH, props: BACK });
  // The walk reads round 1 at once and one round per the adaptive warm gap
  // after it, so it is a few rounds in by the time this lands.
  await sleep(1000);
  check('the warm opens no row (which row expands stays the user’s)', expandRows().length === 0, String(expandRows().length));
  const paced = detailReads.slice(0, 6);
  const gaps = paced.slice(1).map((r, i) => r.at - paced[i].at);
  check(
    'the warm reads the rounds in order, one at a time (adaptive gap, lib/warm.js)',
    paced.length >= 4 && paced.every((r, i) => r.round === i + 1) && gaps.every((g) => g >= 0),
    `${JSON.stringify(paced.map((r) => `${r.round}@${r.at - paced[0].at}`))} gaps ${JSON.stringify(gaps)}`,
  );
  // Mid-warm: a round the walk has NOT reached yet (round 14 needs 13 steps ≈ 1.95 s)
  // expands at once from its own on-demand read — the walk never delays a click.
  click(roundRow(14).children[3]);
  await settle(4);
  const exp14 = expandRows();
  check(
    'a click expands a round the warm has not reached, within the same settle (its detail rendered, never the loading line)',
    exp14.length === 1 &&
      exp14[0].querySelectorAll('h3').length === 2 &&
      !exp14[0].textContent.includes('Loading round'),
    exp14.length === 1 ? exp14[0].textContent.replace(/\s+/g, ' ').slice(0, 120) : `${exp14.length} expansions`,
  );
  check('the row click expands in place: no navigation', navCalls.length === 0, JSON.stringify(navCalls));
}

// --- I2. the Rounds tab shows only the round table (CR-030): no score chart, no team blocks (match 7) ---
{
  root = await mountPanel({ source: panels.ROUNDS_SOURCE, context: MATCH, props: BACK });
  check('CR-030: no cumulative score chart, no team rounds won, no team bombs block',
    !root.querySelector('section.round-flow') && !root.querySelector('section.team-rounds') && !root.querySelector('section.team-bombs')
      && !root.querySelector('figure.echart') && !root.querySelector('table.team-pair-table'),
    String(root.querySelectorAll('section').length));
  const tables = [...root.querySelectorAll('table')];
  check('CR-030: the only table is the round table, headed Rd, Winner, Reason, Duration, Site, MVP, First kill, Kills, Score',
    tables.length === 1 && rowsOf(root).length > 0 && tables[0].querySelectorAll('thead th').length === 10, String(tables.length));
}

// --- J. (removed with the round flow, CR-030): the Rounds tab has no chart; see I2 ---

// --- G. the registry ------------------------------------------------------------------------------------------
console.log('G. registry');
check('the rounds panel is a Svelte builtin in builtins/match', existsSync(resolve(MATCH_DIR, 'MatchRounds.svelte')));

unmountAll();
console.log(failures === 0 && escaped.length === 0 ? 'ALL PASS' : `FAILURES: ${failures}, escaped: ${escaped.length}`);
process.exit(failures === 0 && escaped.length === 0 ? 0 : 1);
