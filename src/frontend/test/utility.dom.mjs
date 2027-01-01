import { freshCache } from './copy-closure.mjs';
import { warm, compileIdle } from './compile-worker-node.mjs';
await warm();
// jsdom driver for Utility: the damage bars' design-language channels
// (COLOR = the side each team held IN THAT round via the stored round sides,
// with the era flip visible across the halftime switch; PATTERN = team
// identity: retired by owner ruling R-F, team colour only, no stripe overlay), the blind-time chart's TWIN channels and its honest
// label (C8), the owner's zero → em-dash rule (damage / affected / blind
// time read "—" at 0 while the throw-log count stays numeric), the
// coordinate carve-out over the THROW origin (dashes only when BOTH
// components are 0 — an unpaired row has no origin and dashes), the
// throw-based cells (a paired row's clock/tooltip/▶ stamp/labels show the
// PAIRED THROW's tick, an unpaired row dashes — never the detonation's tick
// and never an interpolated throw time), the dead site column's removal
// (markup + CSS), the retired events button, the icon-only throw ▶ as the
// row's LEADING cell (tick + the loop-length loop — LOOP_SECS, 5 s — + the thrower as the camera follow — never a filter), the
// C9 hint-line removal, and the C7 consolidation: ONE card carrying the
// filters + count — W17 (owner, 2026-11-16) moved it to the FRONT of
// the view (reversing C7's bottom-card ruling) and made the two summary
// charts hide themselves when the filter leaves them nothing to draw —
// with the round scope in ONE <select> that preselects the first round
// with throws and offers "All rounds" (owner answer Q1, 2026-11-16 — it
// replaced the per-round toggle row) whose throw lists render for
// exactly the round(s) in scope.
//
// jsdom is a declared devDependency; from frontend/ run:
//   node --test test/utility.dom.mjs
// (must be run with frontend/ as the working directory; the same file also
// runs under `node --conditions browser test/utility.dom.mjs` — it pins the
// browser condition itself so `svelte` resolves to the client build)
import { reachesSvelte } from './bundle-reach.mjs';
import { registerHooks } from 'node:module';
import { aliasHelpers } from './helpers-alias.mjs';

// svelte's package exports pick the SERVER build without the `browser`
// condition (mount() then throws "lifecycle_function_unavailable"), so the
// driver adds it for every svelte specifier before anything imports one.
const stub = (name) => pathToFileURL(join('test', 'stubs', name)).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, {
        ...context,
        conditions: ['browser', ...(context.conditions || [])],
      });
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

const { JSDOM } = await import('jsdom');
const { compile, compileModule } = await import('svelte/compiler');
const { readFileSync, writeFileSync, mkdirSync, realpathSync } = await import('node:fs');
const { dirname, join, resolve } = await import('node:path');
const { pathToFileURL } = await import('node:url');
const { DatabaseSync } = await import('node:sqlite');

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement',
  'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement',
  'HTMLSelectElement', 'SVGElement', 'SVGSVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment',
  'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver',
  'DOMParser',
]) {
  if (!(k in dom.window)) continue;
  try {
    globalThis[k] = dom.window[k];
  } catch {
    Object.defineProperty(globalThis, k, {
      value: dom.window[k],
      configurable: true,
      writable: true,
    });
  }
}
globalThis.window = dom.window;
globalThis.document = dom.window.document;
globalThis.navigator = dom.window.navigator;

const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

// --- bundling (as econ-util-panels.dom.mjs): the ComponentFrame mount ---------
const cacheDir = freshCache('utility');
mkdirSync(cacheDir, { recursive: true });
const panelStub = join(cacheDir, 'panels-stub.js');
writeFileSync(panelStub, 'export function builtinPanelById() { return null; }\nexport function builtinChromeById() { return \'panel\'; }\n');
const compiled = new Map();
let seq = 0;
function bundle(absPath) {
  if (compiled.has(absPath)) return compiled.get(absPath);
  const out = join(cacheDir, `${String(++seq).padStart(2, '0')}-${absPath.split('/').pop()}.js`);
  compiled.set(absPath, out);
  const src = aliasHelpers(readFileSync(absPath, 'utf8'), absPath).replace(/(from |import\()'(\.{1,2}\/[^']+)'/g, (whole, lead, rel) => {
    const target = resolve(dirname(absPath), rel);
    if (target.endsWith('.svelte')) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    if (target.endsWith('.svelte.js')) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    if (target.endsWith('builtins/panels.js')) return `${lead}'${pathToFileURL(panelStub).href}'`;
    // A .js that reaches the stubbed registry through its own imports (resolve.js) is
    // bundled too, so its import of the registry is rewritten.
    if (target.endsWith('.js') && reachesSvelte(target)) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    return `${lead}'${pathToFileURL(target).href}'`;
  });
  writeFileSync(out, absPath.endsWith('.svelte') ? compile(src, { filename: absPath, generate: 'client' }).js.code
    : /\.svelte\.js$/.test(absPath) ? compileModule(src, { filename: absPath, generate: 'client' }).js.code : src);
  return out;
}
const harnessBundle = bundle(resolve('test/match-panels.harness.svelte'));
const { mount, unmount, flushSync } = await import('svelte');
// The Utility composer is a Svelte builtin: its source is the .svelte file.
// The Utility tab as the Match tab draws it: the summary panel, the Charts content group and the Log content
// group, each a child by its builtin id (MatchTabs' utility pane).
const utilpanels = {
  TABS_SOURCE: `<script>
  let { spectra, back = '', filters = null, onfilters = null, expandRound = null, kinds = null } = $props();
</script>
<spectra.Child name="match-utility-summary" props={{ back }} />
<spectra.Child name="match-utility-charts-view" props={{ back }} />
<spectra.Child name="match-utility-log-view" props={{ back, filters, onfilters, expandRound, kinds }} />`,
};
const Harness = (await import(pathToFileURL(harnessBundle).href)).default;
const viewstate = await import(pathToFileURL(bundle(resolve('src/lib/viewstate.svelte.js'))).href); // the panels' copy: one instance

// --- the data: an in-memory database built from the store's own DDL ----------
// The view reads through componentQuery (the same SQL the Go store runs), so the
// fixture below is stored as rows and the SQL answers from them.
const DDL = readFileSync(resolve(realpathSync(import.meta.dirname), '..', '..', 'internal', 'store', 'schema.sql'), 'utf8');
const TABLES = ['matches', 'rounds', 'players', 'player_stats', 'teams', 'utility_events', 'events', 'round_player_sides', 'event_zones', 'kill_credit'];
function openDb() {
  const db = new DatabaseSync(':memory:');
  for (const t of TABLES) {
    const m = new RegExp('CREATE TABLE IF NOT EXISTS ' + t + ' \\([\\s\\S]*?\\n\\);').exec(DDL);
    if (!m) throw new Error('no DDL for ' + t);
    db.exec(m[0]);
  }
  return db;
}
function answerSql(db, sql) {
  const objs = db.prepare(sql).all();
  return { columns: objs.length ? Object.keys(objs[0]) : [], rows: objs.map((o) => Object.values(o)) };
}
// The metric catalog the section O summary reads by name (UtilSummary's rows): each row's metric is
// defined here, so its read resolves to a real state instead of 'unknown metric'.
const SUMMARY_METRIC_NAMES = [
  'match_flashes_thrown', 'match_smokes_thrown', 'match_he_thrown', 'match_molotovs_thrown',
  'match_decoys_thrown', 'match_util_nades', 'match_flash_success_rate', 'match_enemies_blinded_per_flash',
  'match_enemy_blind_time_per_flash', 'match_blind_kills', 'match_flash_assists', 'match_he_damage_per_he',
  'match_util_dmg', 'match_util_flash_ms', 'match_flashed_times', 'team_flashes', 'team_flash_time',
  'match_unused_smoke_total', 'match_unused_he_total', 'match_unused_molotov_total',
  'match_unused_incendiary_total', 'match_unused_decoy_total', 'match_unused_utility_total',
  'team_round_util_damage', 'team_round_util_blind_ms', 'team_round_smokes_thrown',
];
// The team-by-round metrics (the Go statements' counting over the throw rows): the value of one throw.
const TEAM_ROUND_VALUE = {
  team_round_util_damage: (r) => r.damage,
  team_round_util_blind_ms: (r) => r.flashMsTotal,
  team_round_smokes_thrown: (r) => (r.kind === 'smoke' ? 1 : 0),
};
// One metric's rows over every round: subject = the roster side (the team's final side), dim = the round.
function teamRoundRows(name) {
  const side = new Map(scoreboard.map((p) => [p.steamId, p.side]));
  const out = [];
  for (const round of rounds) {
    for (const key of ['ct', 't']) {
      let value = 0;
      for (const r of rows) if (r.round === round.number && side.get(r.thrower) === key) value += TEAM_ROUND_VALUE[name](r);
      out.push({ subjectKey: key, dim: String(round.number), value });
    }
  }
  return out;
}
const SUMMARY_METRICS = SUMMARY_METRIC_NAMES.map((name, i) => ({
  id: 1001 + i, name, title: name, scope: name.startsWith('team_') && !name.startsWith('team_round_') ? 'team' : 'match',
  format: '', doc: '', origin: 'builtin', expr: '', shortName: '', denominator: '', pluginId: '',
}));
// The stored running round score (match_round_score): one row per (team's final side, round) through the
// round, the team that won each round through the one switch after round 12 (rounds.winner_team).
const ROUND_SCORE_METRIC = {
  id: 1990, name: 'match_round_score', title: 'match_round_score', scope: 'match', format: 'int', doc: '', origin: 'builtin',
  expr: '', shortName: '', denominator: '', pluginId: '',
};
function runningScoreRows() {
  const out = [];
  let ct = 0;
  let t = 0;
  for (const round of rounds) {
    const side = round.winner;
    if (side === 'ct' || side === 't') {
      const team = round.number <= 12 ? (side === 'ct' ? 't' : 'ct') : side;
      if (team === 'ct') ct++;
      else t++;
    }
    out.push({ subjectKey: 'ct', dim: String(round.number), value: ct }, { subjectKey: 't', dim: String(round.number), value: t });
  }
  return out;
}
const reads = {
  listMetrics: async () => [...SUMMARY_METRICS, ROUND_SCORE_METRIC],
  // The summary's metrics are stored and fresh for the match: each row has one value per roster player.
  // The team-by-round metrics the charts read have one row per (team's final side, round), 0 included.
  // __metricGate (section O) holds the team-by-round reads until its test opens it, to pin the charts' first paint.
  // __metricGate (section O) holds the team-by-round reads until its test opens it, to pin the charts' first paint.
  getMetricValuesForMatch: async (matchId, metricIds) => {
    const defOf = (metricId) => [...SUMMARY_METRICS, ROUND_SCORE_METRIC].find((m) => m.id === metricId);
    if (metricIds.some((id) => defOf(id) && TEAM_ROUND_VALUE[defOf(id).name]) && globalThis.__metricGate) await globalThis.__metricGate();
    return metricIds.flatMap((metricId) => {
      const def = defOf(metricId);
      if (def && def.name === 'match_round_score') return runningScoreRows().map((x) => ({ metricId, ...x, valueKey: '' }));
      if (def && TEAM_ROUND_VALUE[def.name]) return teamRoundRows(def.name).map((x) => ({ metricId, ...x, valueKey: '' }));
      return scoreboard.map((p) => ({ metricId, subjectKey: p.steamId, value: 1, valueKey: '' }));
    });
  },
  getMetricValuesForRound: async () => [],
  getMetricValuesForPlayer: async () => [],
  getMetricComputeState: async () => [],
  getMetricStates: async () => SUMMARY_METRICS.map((m) => ({ metricId: m.id, state: 'fresh' })),
  // __utilityError (section I) makes the data read FAIL — the load-failure path
  // the frame's dismissible error is pinned against; unset it for plain reads.
  // __utilityGate (section O) holds a read until its test opens it, to pin the first paint.
  componentQuery: async (sql) => {
    if (globalThis.__utilityGate) await globalThis.__utilityGate(sql);
    return globalThis.__utilityError ? { err: String(globalThis.__utilityError) } : answerSql(globalThis.__utilityDb, sql);
  },
};
let evSeq = 0;
function buildDb() {
  const db = openDb();
  evSeq = 0;
  db.prepare("INSERT INTO matches (id, sha256, tick_rate, side_switches) VALUES (?, 'fixture', ?, ?)").run(match.id, match.tickRate, match.sideSwitches);
  for (const r of rounds) {
    db.prepare('INSERT INTO rounds (match_id, number, winner, winner_team, start_tick, win_tick) VALUES (?, ?, ?, ?, ?, ?)').run(match.id, r.number, r.winner, winnerTeamOf(r), r.startTick, r.winTick);
  }
  db.exec("UPDATE rounds SET round_end_tick = COALESCE((SELECT MIN(n.start_tick) FROM rounds n WHERE n.match_id = rounds.match_id AND n.start_tick > rounds.start_tick) - 1, (SELECT m.duration_ticks FROM matches m WHERE m.id = rounds.match_id), 0)");
  for (const p of scoreboard) {
    db.prepare('INSERT INTO players (match_id, steam_id, name, side, is_bot) VALUES (?, ?, ?, ?, 0)').run(match.id, p.steamId, p.name, p.side);
    db.prepare('INSERT INTO player_stats (match_id, steam_id, name, side, score) VALUES (?, ?, ?, ?, 0)').run(match.id, p.steamId, p.name, p.side);
    // The roster orders by kill events (the fold columns are gone): one kill
    // event per kill the fixture gives the player.
    for (let k = 0; k < p.kills; k++) {
      evSeq += 1;
      db.prepare("INSERT INTO events (match_id, seq, round, kind, attacker, victim) VALUES (?, ?, 1, 'kill', ?, '')").run(match.id, evSeq, p.steamId);
      // The rounds and roster reads count the stored kill credit (kill_credit), not the raw kill rows.
      db.prepare('INSERT INTO kill_credit (match_id, seq, counts_as_kill, team_kill, counts_as_death, is_leaver_self_kill, assist_kind) VALUES (?, ?, 1, 0, 0, 0, \'\')').run(match.id, evSeq);
    }
  }
  db.prepare('INSERT INTO teams (match_id, side, name) VALUES (?, ?, ?)').run(match.id, 'ct', teams.ct);
  db.prepare('INSERT INTO teams (match_id, side, name) VALUES (?, ?, ?)').run(match.id, 't', teams.t);
  for (const r of rows) {
    db.prepare(
      'INSERT INTO utility_events (match_id, seq, tick, throw_tick, round, thrower, thrower_name, kind, throw_x, throw_y, det_x, det_y, damage, flash_ms, affected, site, trajectory_ref) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)',
    ).run(
      match.id, r.seq, r.tick, r.throwTick, r.round, r.thrower, r.throwerName, r.kind,
      r.throwX, r.throwY, r.detX, r.detY, r.damage, r.flashMsTotal, r.affected, r.site || '', '',
    );
  }
  return db;
}


const sleep = async (ms = 40) => {
  await new Promise((r) => setTimeout(r, ms));
  await compileIdle();
};

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}

// --- Fixture ----------------------------------------------------------------
// 13 counted rounds, sideSwitches=1 → the switch lands AFTER round 12, so
// round 1 is era 0 (Alpha, the final-CT team, played T) and round 13 is
// era 1 (sides back to the final sides) — the era flip the bar colors
// must show. carol throws nothing (the throw-log count's 0-match case).
const rounds = Array.from({ length: 13 }, (_, i) => ({
  number: i + 1,
  winner: 'ct',
  reason: 'CTWin',
  startTick: i * 2000,
  winTick: (i + 1) * 2000 - 500,
  roundEndTick: (i + 1) * 2000 - 1,
  freezeEndTick: i * 2000 + 160,
}));
// The winning team (rounds.winner_team, written by the TeamSides derivation in analysis): the team on the winning side that round. Through
// the one switch after round 12 the CT side was the other team, so a CT win before it is the T team's; after it
// the sides are back to the final sides (the same rule as runningScoreRows).
function winnerTeamOf(r) {
  if (r.winner !== 'ct' && r.winner !== 't') return '';
  return r.number <= 12 ? (r.winner === 'ct' ? 't' : 'ct') : r.winner;
}
const scoreboard = [
  { steamId: 'A', name: 'alice', side: 'ct', kills: 1 },
  { steamId: 'B', name: 'bob', side: 't', kills: 1 },
  { steamId: 'C', name: 'carol', side: 'ct', kills: 1 },
];
// Utility rows (the utility view's rows over utility_events):
// `site` is carried on purpose — the extractor never writes it and the
// column is retired, so the field must be IGNORED (no .util-site cell
// renders). Every row carries its THROW-side facts in the store's row
// order (effective throw tick within a round): row 1 is the UNPAIRED
// fallback (throwTick 0 + zeroed throw coordinates — exactly what the
// service sends when no throw paired: its tick cells dash, never the
// detonation tick nor an interpolated throw time, and its place cell dashes). The paired rows' detX/detY deliberately DIFFER from their
// throwX/throwY, so a pin over the rendered cell proves the THROW
// position is what shows and the stored detonation coordinates never do.
const rows = [
  // round 1 — era 0: Alpha (final CT) on T, Beta (final T) on CT.
  // UNPAIRED: detonation facts only (its stored det (5, 12) is not shown).
  { seq: 1, tick: 1500, round: 1, thrower: 'A', throwerName: 'alice', kind: 'he', throwTick: 0, throwX: 0, throwY: 0, detX: 5, detY: 12, damage: 40, flashMsTotal: 0, affected: '["B"]', site: 'A' },
  // Paired flash: its throw (1650) LEADS its detonation (1700), so every
  // throw-based cell must read 1650, never 1700. Its 1500 ms is also the
  // ONE non-zero value behind the blind-time chart (section K).
  { seq: 2, tick: 1700, round: 1, thrower: 'A', throwerName: 'alice', kind: 'flash', throwTick: 1650, throwX: 8, throwY: 15, detX: 10, detY: 20, damage: 0, flashMsTotal: 1500, affected: '', site: '' },
  // zero damage + zero affected + the both-zero coordinate carve-out,
  // on the THROW coordinates (0, 0 dashes).
  { seq: 3, tick: 2000, round: 1, thrower: 'A', throwerName: 'alice', kind: 'he', throwTick: 1960, throwX: 0, throwY: 0, detX: 0, detY: 0, damage: 0, flashMsTotal: 0, affected: '', site: 'A' },
  // round 13 — era 1: sides back to the final sides.
  { seq: 4, tick: 25500, round: 13, thrower: 'B', throwerName: 'bob', kind: 'smoke', throwTick: 25410, throwX: -95, throwY: 295, detX: -100, detY: 300, damage: 30, flashMsTotal: 0, affected: '["A","B"]', site: '' },
];
const match = { id: 3, tickRate: 64, sideSwitches: 1 };
const teams = { ct: 'Alpha', t: 'Beta' };

async function settle(n = 12) {
  for (let i = 0; i < n; i++) {
    await sleep(25);
    flushSync();
  }
}
let inst = null;
async function show(extra = {}) {
  // The Charts subtab is its own content group (UtilCharts); the Log is UtilLogView, the default.
  if (inst) {
    unmount(inst);
    inst = null;
  }
  globalThis.__utilityDb = buildDb();
  viewstate.resetViewState();
  const target = document.createElement('div');
  document.body.appendChild(target);
  inst = mount(Harness, {
    target,
    props: {
      source: utilpanels.TABS_SOURCE,
      builtinDir: 'src/lib/builtins/util',
      context: { matchId: match.id, steamId: null, round: null },
      props: { back: 'match/3/utility', ...extra },
      reads,
      nav: (h) => (globalThis.__nav = (globalThis.__nav || []).concat(h)),
    },
  });
  await settle();
  return target;
}

// jsdom ships no ResizeObserver: the charts' EChart binds one on mount.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const root = await show();
const $ = (sel) => root.querySelector(sel);
const $$ = (sel) => [...root.querySelectorAll(sel)];
const titleOf = (rect) => rect.querySelector('title')?.textContent || '';
// SVG elements expose className as SVGAnimatedString, not a string.
const cls = (el) => (el ? el.getAttribute('class') || '' : '');

console.log('A. damage bars: COLOR = the TEAM (team-a yellow, team-b magenta; owner ruling R5)');
// Scoped to the damage card: the blind-time chart (C8) carries its own
// .util-bar rects and .util-dot legend, addressed in its own section.
// The bars are an EChart (drawn by ECharts, no per-bar DOM), so the per-round values are not
// readable here; this section checks the chart's presence, its summary and the legend colours.
const dmgCard = $('.util-card-damage');
check('the damage chart is an EChart (its plot carries the one-sentence summary as its name)',
  dmgCard?.querySelector('.plot[role="img"]')?.getAttribute('aria-label') === 'Team utility damage per round');
// Team colour (T19): the round ribbon under the chart cuts each round corner to corner: the winning team
// (rcut-team-a or rcut-team-b) upper-left and the side it played lower-right; never a bare side class. The legend is gone (T21), so the ribbon carries the colour.
const ribbonCells = (card) => [...(card?.querySelectorAll('.util-ribbon-cell') || [])];
check('damage ribbon: one cell per round, each cut to a team half (or neutral for no winner), never a bare side class',
  ribbonCells(dmgCard).length > 0 &&
    ribbonCells(dmgCard).every((c) => !c.classList.contains('ct') && !c.classList.contains('t')) &&
    ribbonCells(dmgCard).some((c) => c.classList.contains('rcut-team-a') || c.classList.contains('rcut-team-b')),
  ribbonCells(dmgCard).map((c) => c.className).join(' | ') || 'no ribbon');
check('damage ribbon: a round with a known winner shows its side half (lower-right) too; the cut never guesses',
  ribbonCells(dmgCard).some((c) => c.classList.contains('rcut-side-ct') || c.classList.contains('rcut-side-t')) &&
    ribbonCells(dmgCard).every((c) => !c.classList.contains('rcut-side-ct') || !c.classList.contains('rcut-side-t')),
  ribbonCells(dmgCard).map((c) => c.className).join(' | ') || 'no ribbon');

console.log('B. damage bars: no pattern overlay (owner ruling R-F: team colour only, no stripes)');
check('no SVG pattern def in the damage chart', !$('.util-card-damage pattern'));
check('no stripe overlay rects in the damage chart', $$('.util-card-damage .util-bar-stripe').length === 0);
console.log('C. legend removed under the damage chart (T21); the chart keeps its own EChart legend');
check('no separate legend under the damage chart', !$('.util-card-damage .util-legend') && !$('.util-card-damage .util-dot'));
check('no striped legend dot anywhere in the damage card', !$('.util-card-damage .striped'));

console.log('M. the round strip under the charts is gone (T26); each chart carries its own round ribbon (T19/T23)');
check('no shared round strip under the charts', !$('.util-summary .round-strip'));
const dmgLabels = ribbonCells(dmgCard).map((c) => c.textContent.trim());
check('the damage ribbon has a cell for round 13, labelled by its round', dmgLabels.includes('13'), dmgLabels.join(',') || 'no ribbon');
check('the two charts remain', !!$('.util-card-damage') && !!$('.util-card-blind'));
// A click on a chart bar behaves exactly like the ribbon button below it: EChart
// carries the optional onselect click relay and the bars hand it the round from
// the chart's own roundNumbers category axis into openRound (source pins — an
// ECharts hit-test click cannot be simulated in jsdom).
{
  const echartSrc = readFileSync('src/lib/components/EChart.svelte', 'utf8');
  check(
    'EChart carries the optional onselect click relay (registered on mount, removed on destroy)',
    /onselect = null/.test(echartSrc) &&
      /chart\.on\('click', onChartClick\)/.test(echartSrc) &&
      /chart\.off\('click', onChartClick\)/.test(echartSrc),
    'no onselect relay in EChart.svelte',
  );
  const barsSrc = readFileSync('src/lib/builtins/util/UtilBars.svelte', 'utf8');
  check(
    'the utility bars pass a clicked bar to openRound through roundNumbers[dataIndex] (the ribbon’s own path)',
    /onselect=\{\(p\) =>/.test(barsSrc) &&
      /roundNumbers\[p\.dataIndex\]/.test(barsSrc) &&
      /openRound\(r\)/.test(barsSrc),
    'UtilBars.svelte has no bar-click onselect',
  );
}

// --- C7 as revised by W17: the consolidation ----------------------------
// The throw-log card (filters, count, ONE round selector) now LEADS the
// view — owner, 2026-11-16, reversing the 2026-11-15 C7 bottom-card
// ruling — and the two summary charts follow it, each hiding itself
// when the filter leaves it nothing to draw. This section pins the new
// chrome AND doubles as the preamble for every row check below: the
// selector preselects the first round with throws (the owner's Q1
// answer), so the driver switches it to "All rounds" before E…K read
// every row.
console.log('D. C7/W17 structure (MA2-01: summary, bars, then throw log LAST): filters + round selector inside, first throwing round preselected');
// The kind filter is a popover multi-select: open its trigger, check the kinds wanted, then close it.
const setKinds = async (kinds) => {
  const trig = $('.util-kind-host > button');
  if (!$('.util-kind-pop')) trig.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
  await sleep();
  for (const cb of $$('.util-kind-pop input[type=checkbox]')) {
    const want = kinds.includes(cb.parentElement.textContent.trim());
    if (cb.checked !== want) {
      cb.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
      // A user's clicks land apart: let the panel re-render between two toggles.
      await sleep();
    }
  }
  await sleep();
};
const setSel = async (el, value) => {
  el.value = value;
  el.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep();
};
const panels = $$('.frame-panel:not(.frame-composer)');
check(
  'five panels: the M8 utility summary table, the three summary charts, and the throw log (last)',
  panels.length === 5,
  panels.map((p) => p.className).join(' | '),
);
check(
  'the order is summary, then damage, blind and smokes bars, then the throw log (MA2-01; reverses the W17 log-first placement)',
  panels[0]?.querySelector('table.utility-summary') &&
    panels[1]?.querySelector('.util-card-damage') &&
    panels[2]?.querySelector('.util-card-blind') &&
    panels[3]?.querySelector('.util-card-smokes') &&
    panels[4]?.querySelector('.util-throwlog'),
  panels.map((p) => p.className).join(' | ') || 'no panels',
);
check(
  'the kind AND thrower selectors sit INSIDE the card (CR-062: the round selector is gone)',
  !!$('.util-throwlog .util-kind-host') && !!$('.util-throwlog #util-thrower') && !$('#util-round'),
);
check(
  'the live count rides with them (one .util-filters, inside the card)',
  $$('.util-filters').length === 1 && !!$('.util-throwlog .util-filters .muted'),
);
check(
  'the per-round group cards are gone (no .util-group / .util-groups)',
  !$('.util-group') && !$('.util-groups'),
);
// CR-062: the round selector is removed; every round is always listed.
check(
  'no round selector: the throw log has no #util-round and lists every round',
  !$('#util-round') && $$('.util-round').length === 2,
  `${$$('.util-round').length} heads`,
);
// R-UTL: one summary row per round, collapsed by default. Each row reads its
// round label, its throw count and the kind mix (kinds present only, in order).
let heads = $$('.util-round');
check(
  'All rounds → one summary row per round, both collapsed, no throw rows drawn',
  heads.length === 2 && heads.every((h) => h.getAttribute('aria-expanded') === 'false') && $$('.util-nade').length === 0,
  `${heads.length} heads / ${$$('.util-nade').length} rows`,
);
const mixOf = (h) => [...h.querySelectorAll('.util-mix .util-kind')].map((c) => c.textContent.trim()).join(',');
check(
  'the round 1 summary: "RD1 | 0-1" (CT won round 1, and the team that finished on T played CT then), 3 grenades, kind mix flash 1, he 2',
  heads[0]?.querySelector('.util-round-label')?.textContent.trim() === 'RD1 | 0-1' &&
    heads[0]?.querySelector('.util-round-count')?.textContent.trim() === '3 grenades' &&
    mixOf(heads[0]) === 'flash 1,he 2',
  heads[0] ? `${heads[0].textContent.replace(/\s+/g, ' ')} / ${mixOf(heads[0])}` : 'no head',
);
check(
  'the round 13 summary: 1 grenade, kind mix smoke 1',
  heads[1]?.querySelector('.util-round-count')?.textContent.trim() === '1 grenade' && mixOf(heads[1]) === 'smoke 1',
  heads[1] ? mixOf(heads[1]) : 'no head',
);
// One round expands at a time (rowexpand.js). Expand round 1 (the first head) so the row-level checks
// below (E…H2) read its three throws; round 13 is checked on its own after the filter section (I).
async function clickRow(el) {
  el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
  await sleep();
}
await clickRow(heads[0]);
check(
  'round 1 expanded → its throws in one table (3 rows); the round 13 head stays collapsed',
  $$('.util-throws').length === 1 && $$('.util-nade').length === 3 && heads[1]?.getAttribute('aria-expanded') === 'false',
  `${$$('.util-throws').length} tables / ${$$('.util-nade').length} rows`,
);

console.log('E. zero → em dash: damage / affected / blind-time cells (value cells only)');
const nadeCells = (sel) => $$('.util-nade ' + sel).map((el) => el.textContent.trim());
const dmgCells = nadeCells('[title="damage dealt"]');
const affCells = nadeCells('[title^="affected players"]');
check(
  'damage cells: "40 dmg"/"30 dmg" stay, 0s read —',
  JSON.stringify(dmgCells) === JSON.stringify(['40 dmg', '—', '—']),
  JSON.stringify(dmgCells),
);
check(
  'affected cells: 1 aff / 2 aff stay, 0s read —',
  JSON.stringify(affCells) === JSON.stringify(['1 aff', '—', '—']),
  JSON.stringify(affCells),
);
check(
  'the blind-time precedent still dashes its own 0s',
  nadeCells('[title="total blind time"]').some((t) => t === '—') &&
    nadeCells('[title="total blind time"]').includes('1.5s'),
  JSON.stringify(nadeCells('[title="total blind time"]')),
);

console.log('F. positions: zone names (the fixture stores no zone linkage, so every zone dashes) and no copy button without a throw contract');
const throwPos = nadeCells('.util-pos');
const detPos = nadeCells('.util-zone');
check(
  'the throw position and detonation position cells dash, and no coordinate text renders',
  JSON.stringify(throwPos) === JSON.stringify(['—', '—', '—']) &&
    JSON.stringify(detPos) === JSON.stringify(['—', '—', '—']) &&
    !$('.util-coord'),
  JSON.stringify([throwPos, detPos]),
);
// The copy button is the .util-pos button that is not the pin (UtilLogRow: the copy button carries the
// codicon-copy icon and no util-pin class; the pin button is util-pin).
check('no setpos copy button without a recorded position and angle', !$('.util-pos button:not(.util-pin)'));

console.log('G. the dead site column is gone (markup + CSS)');
check('no .util-site cell renders (the fixture even carries site values)', !$('.util-site'));
// The ▶ LEADS the row (owner ruling): .util-actions is the row's FIRST
// child, before the kind chip — the class stays, so every selector over
// it still resolves.
const leadNade = $('.util-nade');
check(
  "the actions cell is the row's FIRST child (▶ precedes the kind chip)",
  !!leadNade &&
    leadNade.firstElementChild?.classList.contains('util-actions') &&
    !!leadNade.querySelector('.util-actions button') &&
    leadNade.children[1]?.querySelector('.util-kind'),
  leadNade ? [...leadNade.children].map((c) => c.className).join(' | ') : 'no .util-nade row',
);
check(
  'no button says "events" (retired with "buttons seek, never filter")',
  !$$('button').some((b) => /events/i.test(b.textContent)),
  $$('button').map((b) => b.textContent.trim()).join(' | '),
);
check(
  'the throw ▶ is still there — icon-only play (its "replay" label text is gone)',
  !!$$('.util-actions button').length &&
    $$('.util-actions button').every(
      (b) => b.textContent.trim() === '' && !!b.querySelector('.codicon-play'),
    ) &&
    $$('.util-actions button').every((b) => (b.getAttribute('title') || '').startsWith('Watch this throw')),
  $$('.util-actions button').map((b) => `${b.textContent.trim()}[${b.getAttribute('title')}]`).join(' | '),
);

console.log("H. the throw ▶ seeks + follows the THROWER (icon-only, no filter)");
// The FIRST row is the UNPAIRED fixture row (throwTick 0): with no stored throw tick the
// ▶ has no tick to seek to, so it navigates nowhere (the paired row's ▶ is pinned in H2).
const throwBtn = $('.util-nade .util-actions button');
check('a throw ▶ rendered', !!throwBtn, 'no .util-actions button');
check(
  'throw ▶ icon-only play with the follow-aware title',
  !!throwBtn && throwBtn.textContent.trim() === '' && !!throwBtn.querySelector('.codicon-play') &&
    throwBtn.getAttribute('title') === 'Watch this throw — follow alice',
  throwBtn?.getAttribute('title'),
);
check(
  'throw ▶ carries an aria-label naming the event + follow (no tick — labels identify the event)',
  throwBtn?.getAttribute('aria-label') === 'Watch this throw — follow alice',
  throwBtn?.getAttribute('aria-label'),
);
const navsBeforeThrow = (globalThis.__nav || []).length;
throwBtn.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
await sleep();
const navThrow = (globalThis.__nav || [])[(globalThis.__nav || []).length - 1];
check(
  'throw ▶ on an unpaired row (no stored throw tick) navigates nowhere: no detonation tick is invented',
  (globalThis.__nav || []).length === navsBeforeThrow,
  navThrow ?? 'no navigation',
);

console.log('H2. throw-based cells: a paired row shows its THROW tick, an unpaired row dashes (never the detonation’s)');
const cellRow = (i) => $$('.util-nade')[i];
// The flash row pairs throw 1650 with detonation 1700 — every throw-based
// cell must read 1650, and the clock discriminates (0:26 vs 0:27).
const pairedTick = cellRow(1)?.querySelector('.util-tick');
check(
  'paired row: clock + tooltip read the THROW tick (0:26 / "tick 1650 …"), not the detonation’s 1700',
  pairedTick?.textContent.trim() === '0:26' &&
    pairedTick?.getAttribute('title') === 'tick 1650 — time into round 1',
  `${pairedTick?.textContent} [${pairedTick?.getAttribute('title')}]`,
);
const pairedBtn = cellRow(1)?.querySelector('.util-actions button');
check(
  'paired row: the ▶ title + aria-label keep the shipped event-identifying wording (no tick)',
  pairedBtn?.getAttribute('title') === 'Watch this throw — follow alice' &&
    pairedBtn?.getAttribute('aria-label') === 'Watch this throw — follow alice',
  `${pairedBtn?.getAttribute('title')} / ${pairedBtn?.getAttribute('aria-label')}`,
);
pairedBtn?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
await sleep();
const navPaired = (globalThis.__nav || [])[(globalThis.__nav || []).length - 1];
check(
  'paired row: ▶ stamps tick=1650 with the loop around IT (1330,1970) + follow — never the detonation tick',
  !!navPaired &&
    navPaired.includes('tick=1650') &&
    navPaired.includes('loop=1330,1970') &&
    navPaired.includes('follow=A') &&
    !navPaired.includes('tick=1700'),
  navPaired || 'no navigation',
);
// The unpaired row's own clock/tooltip (its ▶ is pinned in H above): with no stored throw tick the
// clock and tooltip dash (UtilLogRow effTick), and the detonation tick is never shown in their place.
const unpairedTick = cellRow(0)?.querySelector('.util-tick');
check(
  'unpaired row (no throw tick): clock + tooltip dash (— / —), never the detonation tick (0:23 / "tick 1500 …")',
  unpairedTick?.textContent.trim() === '—' &&
    unpairedTick?.getAttribute('title') === '—',
  `${unpairedTick?.textContent} [${unpairedTick?.getAttribute('title')}]`,
);

console.log('I. the throw-log count stays NUMERIC when nothing matches (the table’s N)');
const before = $('.util-filters .muted')?.textContent.trim();
check('initially "4 of 4 grenades"', /^4 of 4 grenades$/.test(before || ''), before || 'missing');
const throwerSel = $('#util-thrower');
throwerSel.value = 'C'; // carol threw nothing
throwerSel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
await sleep();
const after = $('.util-filters .muted')?.textContent.trim();
check(
  'filtered to 0 matches → "0 of 4 grenades" (0 NOT dashed)',
  /^0 of 4 grenades$/.test(after || ''),
  after || 'missing',
);
// Restore the filter: sections K/L run over the full data set (and the
// count's own restore is a pin — the card must come back, not stick).
throwerSel.value = '';
throwerSel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
await sleep();
check(
  'clearing the filter restores "4 of 4 grenades"',
  /^4 of 4 grenades$/.test($('.util-filters .muted')?.textContent.trim() || ''),
  $('.util-filters .muted')?.textContent.trim() || 'missing',
);

console.log('I2. rounds expand independently: a click on round 13 keeps round 1 open; Enter on a head toggles it');
// The filter section rebuilt the table (carol had no throws, so the rows left and came back): re-read the heads.
heads = $$('.util-round');
const r1Open = heads[0]?.getAttribute('aria-expanded') === 'true';
await clickRow(heads[1]);
check(
  'round 13 expanded (its one throw, 30 dmg) and round 1 still open: several rows may be open',
  heads[1]?.getAttribute('aria-expanded') === 'true' &&
    heads[0]?.getAttribute('aria-expanded') === (r1Open ? 'true' : 'false') &&
    $$('.util-throws').length === (r1Open ? 2 : 1) &&
    nadeCells('[title="damage dealt"]').includes('30 dmg'),
  `${heads[0]?.getAttribute('aria-expanded')} / ${heads[1]?.getAttribute('aria-expanded')} / ${$$('.util-nade').length} rows`,
);
const rowsWithBoth = $$('.util-nade').length;
heads[1]?.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
await sleep();
check(
  'Enter on the open round head collapses it and leaves the other rounds as they were',
  heads[1]?.getAttribute('aria-expanded') === 'false' &&
    heads[0]?.getAttribute('aria-expanded') === (r1Open ? 'true' : 'false') &&
    $$('.util-nade').length === rowsWithBoth - 1,
  `${heads[1]?.getAttribute('aria-expanded')} / ${$$('.util-nade').length} rows`,
);
heads[0]?.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
await sleep();
check(
  'Enter on the round 1 head toggles it (the keyboard toggles like a click)',
  heads[0]?.getAttribute('aria-expanded') === (r1Open ? 'false' : 'true') && $$('.util-nade').length === (r1Open ? 0 : 3),
  `${heads[0]?.getAttribute('aria-expanded')} / ${$$('.util-nade').length} rows`,
);

console.log('J. C9: the "▶ seeks to the throw" hint line is deleted');
check(
  'no hint text renders anywhere in the view',
  !root.textContent.includes('seeks to the throw'),
  root.textContent.replace(/\s+/g, ' ').slice(0, 160),
);
check('no .util-hint element is left', !$('.util-hint'));

// --- C8: the blind-time chart ------------------------------------------
// The flash-effectiveness totals card is gone; its replacement is the
// damage chart's comparative twin over the stored per-throw blind
// milliseconds — same geometry, same colour channel (team colour, no stripe), and an
// honest label (total blind time from this team's flashes, NOT an
// enemy-only figure).
console.log('K. C8: the blind-time chart replaces the flash-effectiveness card');
const blindCard = $('.util-card-blind');
check(
  'the card exists under its own heading',
  !!blindCard && blindCard.querySelector('h2')?.textContent.trim() === 'Blind time per round',
  blindCard ? blindCard.querySelector('h2')?.textContent.trim() : 'no card',
);
check(
  'the blind-time chart is an EChart named by its summary',
  blindCard?.querySelector('.plot[role="img"]')?.getAttribute('aria-label') === 'Team blind time per round',
);
check(
  'the blind ribbon: each round cut to a team half (T23, rcut-team-a / rcut-team-b), never a bare side class',
  ribbonCells(blindCard).length > 0 &&
    ribbonCells(blindCard).every((c) => !c.classList.contains('ct') && !c.classList.contains('t')) &&
    ribbonCells(blindCard).some((c) => c.classList.contains('rcut-team-a') || c.classList.contains('rcut-team-b')),
  ribbonCells(blindCard).map((c) => c.className).join(' | ') || 'no ribbon',
);
check(
  'no stripe overlay in the blind-time chart either',
  $$('.util-card-blind .util-bar-stripe').length === 0 && !$('.util-card-blind pattern'),
);
// T22 / T25: the INFERRED chip and the legend under the blind-time chart are removed.
check('blind time: no INFERRED chip and no legend under the chart', !$('.util-card-blind .badge-inferred') && !$('.util-card-blind .util-legend') && !$('.util-card-blind .util-dot'));
check('damage: no COMPUTED chip under the chart (T18)', !$('.util-card-damage .badge-computed'));
// Empty state (W17, owner 2026-11-16): a filter with no blind time
// HIDES the whole blind card — no placeholder line, no chart of
// zero-height bars — while the damage chart keeps drawing (kind=he
// carries damage, so damageBars.any stays true).
// CR3-052: the kind filter starts with every kind checked and shown (the trigger reads All kinds).
await setKinds(['flash', 'he', 'smoke']);
check(
  'CR3-052: the Kind filter starts with every kind checked (trigger: All kinds)',
  $('.util-kind-host > button')?.textContent.trim() === 'All kinds' &&
    $$('.util-kind-pop input[type=checkbox]').length === 3 &&
    $$('.util-kind-pop input[type=checkbox]').every((cb) => cb.checked),
  $('.util-kind-host > button')?.textContent.trim() || 'no trigger',
);
await setKinds(['he']);
check(
  'the charts are the match, not the filter: a kind filter with no blind time leaves the blind card drawn (no placeholder)',
  !!$('.util-card-blind') &&
    !root.textContent.includes('No blind time in this selection.') &&
    !!$('.util-card-damage'),
  `blind=${!!$('.util-card-blind')} damage=${!!$('.util-card-damage')}`,
);
// CR3-052: every kind starts checked, so checking all of them again is the no-filter state.
await setKinds(['flash', 'he', 'smoke']);
check(
  'clearing the filter (every kind checked again) leaves the blind-time chart drawn',
  !!$('.util-card-blind .plot[role="img"]'),
  $('.util-card-blind') ? 'card present' : 'no card',
);

// --- C7, the lists half --------------------------------------------------
console.log('L. round scope: "All rounds" lists every round, one round narrows to it (one empty state)');
check(
  'All rounds → one round table with a row per round (2 rounds)',
  $$('table.util-rounds').length === 1 && $$('.util-round').length === 2,
  `${$$('table.util-rounds').length} tables / ${$$('.util-round').length} rounds`,
);
// The ONE empty state: a filter matching nothing. The "turn on a round"
// line died with the per-round toggle row (owner answer Q1) — the
// selector's own option list only ever carries throwing rounds, so no
// selection can empty the list on its own. W17 (owner, 2026-11-16): a
// filter with nothing to plot hides BOTH summary cards entirely (no
// drawable data = damageBars.any / flashBars.any false) — this is the
// damage card's hide case, the kind=he case above being the blind
// card's.
throwerSel.value = 'C';
throwerSel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
await sleep();
check(
  'no grenades in the filter → its own line, the summary charts stay (they are the match), and the retired "Turn on a round" copy never renders',
  ($('.util-throwlog')?.textContent || '').includes('No grenades match the current filters.') &&
    $$('.util-nade').length === 0 &&
    !!$('.util-card-damage') &&
    !!$('.util-card-blind') &&
    !($('.util-throwlog')?.textContent || '').includes('Turn on a round'),
  ($('.util-throwlog')?.textContent || '').replace(/\s+/g, ' ').slice(0, 160),
);
throwerSel.value = '';
throwerSel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
await sleep();
check(
  'clearing the filter restores both summary cards (data is back)',
  !!$('.util-card-damage') && !!$('.util-card-blind'),
  `${!!$('.util-card-damage')} / ${!!$('.util-card-blind')}`,
);

console.log('M. stylesheet pins (jsdom has no layout — the rules are the pins)');
const css = readFileSync('public/style-m3a.css', 'utf8');
const ruleBody = (sel) => {
  const i = css.indexOf(sel);
  if (i < 0) return null;
  const open = css.indexOf('{', i);
  if (open < 0) return null;
  const close = css.indexOf('}', open);
  return close < 0 ? null : css.slice(open + 1, close);
};
check(
  '.util-bar.side-ct/.side-t fill the side tokens (the color channel)',
  /fill:\s*var\(--ct\)/.test(ruleBody('.util-bar.side-ct {') || '') &&
    /fill:\s*var\(--t\)/.test(ruleBody('.util-bar.side-t {') || ''),
  'side-color fill rules missing',
);
check(
  '.util-bar stays neutral (the unresolvable-round fallback)',
  /fill:\s*var\(--muted\)/.test(ruleBody('.util-bar {') || ''),
  'neutral fallback missing',
);
check(
  'the stripe token and the striped legend rule are gone (team colour only)',
  !css.includes('--util-stripe') && !css.includes('.util-dot.striped') && !css.includes('.util-stripe-line'),
  'stripe CSS still present',
);
check(
  'the .util-site rule is gone (the throw table is a DataTable now; its play cell leads, pinned in G)',
  !css.includes('.util-site'),
  '',
);
check(
  'the summary charts stack: ONE .util-summary rule, one column (the 2-col layout is gone)',
  (css.match(/\.util-summary\b/g) || []).length === 1 &&
    /grid-template-columns:\s*1fr/.test(ruleBody('.util-summary {') || ''),
  `occurrences: ${(css.match(/\.util-summary\b/g) || []).length}`,
);
// Comments may NAME a retired rule (the throw-log block explains that
// .util-group* and the .util-toggle* row died) — the checks below are
// over the rules themselves.
const cssRules = css.replace(/\/\*[\s\S]*?\*\//g, '');
check(
  'the retired toggle rules are gone (.util-toggles / .util-toggle* — the round selector replaced them)',
  !cssRules.includes('.util-toggles') &&
    !cssRules.includes('.util-toggle') &&
    !cssRules.includes('.util-toggle-label'),
  'a per-round toggle rule survived in public/style-m3a.css',
);
check(
  'the retired rules are gone (.util-hint, .util-group*, .util-flash-*)',
  !cssRules.includes('.util-hint') &&
    !cssRules.includes('.util-group') &&
    !cssRules.includes('.util-flash'),
);

// ---------------------------------------------------------------------------
// Section N: a failed load is dismissible IN PLACE (PRODUCT.md "Every
// error indication is dismissible"). The ✕ is the canonical idiom — a
// `btn small` with `codicon-close` INSIDE the `p.error[role="alert"]`,
// clearing the state variable — and the view keeps rendering (its
// throw-log card, filters and count stay mounted): no navigation, no
// remount.
console.log('N. failed load: the error is dismissible in place (✕ clears it, view stays)');
{
  globalThis.__utilityError = 'utility backend down';
  const errRoot = await show(); // fresh mount with the failing read
  const errP = errRoot.querySelector('p.error[role="alert"]');
  check(
    'failure renders the alert with its message',
    !!errP && errP.textContent.includes('utility backend down'),
    errP ? errP.textContent.trim() : 'no p.error',
  );
  check(
    'the ✕ rides INSIDE the alert (btn small + codicon-close)',
    !!errP?.querySelector('button.btn.small .codicon-close'),
    errP ? errP.innerHTML.slice(0, 160) : '',
  );
  check(
    'the throw-log card still renders (filters + count inside, nothing unmounted)',
    !!errRoot.querySelector('.util-throwlog .util-filters'),
    errRoot.textContent.replace(/\s+/g, ' ').slice(0, 120),
  );
  // Each panel reports its own failed read to its frame's banner, so every ✕ is clicked.
  for (const b of errRoot.querySelectorAll('p.error[role="alert"] button.btn.small')) {
    b.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  }
  await sleep();
  check(
    '✕ clears the error in place (view + throw log still mounted)',
    !errRoot.querySelector('p.error[role="alert"]') && !!errRoot.querySelector('.util-throwlog .util-filters'),
    errRoot.textContent.replace(/\s+/g, ' ').slice(0, 120),
  );
  globalThis.__utilityError = 0;
}

// ---------------------------------------------------------------------------
// Section O: first paint. The five reads are untracked (queryAsReady), so the Utility frame draws at once with
// pending markers and no load-busy; each section fills in as its own read lands.
console.log('O. first paint: the frame draws at once, and each read fills in its section as it lands');
{
  const gateOf = () => {
    let open;
    const p = new Promise((r) => (open = r));
    return { p, open };
  };
  const gates = { util: gateOf(), rounds: gateOf(), match: gateOf(), teams: gateOf(), roster: gateOf(), metric: gateOf() };
  const gateKey = (sql) =>
    /FROM utility_events/.test(sql) ? 'util'
    : /FROM rounds/.test(sql) ? 'rounds'
    : /FROM matches/.test(sql) ? 'match'
    : /FROM teams/.test(sql) ? 'teams'
    : /FROM player_stats/.test(sql) ? 'roster'
    : null;
  globalThis.__utilityGate = async (sql) => {
    const k = gateKey(sql);
    if (k) await gates[k].p;
  };
  globalThis.__metricGate = () => gates.metric.p;
  const held = await show();
  check('O the frame is drawn with its throw log and filters, with no load-busy',
    !!held.querySelector('.util-throwlog .util-filters') && held.querySelectorAll('.load-busy').length === 0,
    String(held.querySelector('.load-busy')?.className));
  check('O the throw log shows a pending marker, not the "no grenades" note, while its read is held',
    !!held.querySelector('.util-throwlog .pending-dot') && !held.textContent.includes('No grenades match'));
  check('O the two bar charts reserve their cards with pending markers while their stored values are held',
    !!held.querySelector('.util-card-damage .pending-dot') && !!held.querySelector('.util-card-blind .pending-dot'));
  check('O the summary table draws its frame (metric rows) before its roster arrives',
    !!held.querySelector('table.utility-summary') && held.querySelectorAll('table.utility-summary tbody th.metric-label').length > 0);
  gates.util.open();
  await settle();
  check('O the throw log fills in when the grenade read lands (no pending marker), while the rounds are still held',
    !held.querySelector('.util-throwlog .pending-dot') && !held.textContent.includes('No grenades match'));
  gates.rounds.open();
  gates.match.open();
  gates.teams.open();
  gates.roster.open();
  gates.metric.open();
  await settle();
  check('O every section is filled in once all five reads land: no pending marker left',
    held.querySelectorAll('.pending-dot').length === 0, String(held.querySelectorAll('.pending-dot').length));
  check('O the held frame has no load-busy after the reads land', held.querySelectorAll('.load-busy').length === 0);
  globalThis.__utilityGate = null;
  globalThis.__metricGate = null;
}

console.log('K. a route request (openUtilityLog): ?kinds=smoke&round=13 opens the log filtered, round 13 expanded');
// show() mounts a fresh panel: the queries below read that mount (kroot), not the first one.
const kroot = await show({ kinds: 'smoke', expandRound: 13 });
const kAll = (sel) => [...kroot.querySelectorAll(sel)];
const reqHeads = kAll('.util-round');
check(
  'kinds=smoke: only round 13 (its smoke throw) is listed, and it is expanded',
  reqHeads.length === 1 &&
    reqHeads[0]?.getAttribute('data-round') === '13' &&
    reqHeads[0]?.getAttribute('aria-expanded') === 'true' &&
    kAll('.util-nade').length === 1 &&
    kroot.querySelector('.util-kind-host > button')?.textContent.trim() === 'smoke',
  `${reqHeads.map((h) => h.getAttribute('aria-expanded')).join(',')} / ${kAll('.util-nade').length} rows / ${kroot.querySelector('.util-kind-host > button')?.textContent.trim()}`,
);
check(
  'the count follows the preset: "1 of 4 grenades"',
  /^1 of 4 grenades$/.test(kroot.querySelector('.util-filters .muted')?.textContent.trim() || ''),
  kroot.querySelector('.util-filters .muted')?.textContent.trim() || 'missing',
);
const mroot = await show({ kinds: 'he,molotov,incendiary', expandRound: 1 });
const mHeads = [...mroot.querySelectorAll('.util-round')];
check(
  'kinds=he,molotov,incendiary with round 1: only round 1 is listed (its HE and molotov throws), and it is expanded',
  mHeads.length === 1 && mHeads[0]?.getAttribute('data-round') === '1' && mHeads[0]?.getAttribute('aria-expanded') === 'true',
  mHeads.map((h) => h.getAttribute('aria-expanded')).join(','),
);

// A request also clears the thrower filter (the round's throws must really show): a filter naming no one
// hides the smoke, and the link's request brings it back.
const tRoot = await show({ kinds: 'smoke', expandRound: 13, filters: { kindOff: [], throwerF: 'nobody', roundSel: '' } });
check(
  'a link request clears a thrower filter that names no one: round 13 and its smoke show again',
  [...tRoot.querySelectorAll('.util-round')].length === 1 && tRoot.querySelectorAll('.util-nade').length === 1,
  `${tRoot.querySelectorAll('.util-round').length} rounds / ${tRoot.querySelectorAll('.util-nade').length} rows`,
);
// The charts are not filtered by a link's preset: the log's request is the log's own, so the smokes card still
// draws beside the damage card (a smokes-only filter would have emptied the damage card).
const cRoot = await show({ sub: 'charts', kinds: 'smoke', expandRound: 13 });
check(
  'the charts are not filtered by a link preset: the damage and smokes cards are both drawn',
  !!cRoot.querySelector('.util-card-damage') && !!cRoot.querySelector('.util-card-smokes'),
  String(cRoot.querySelector('.util-card-damage')?.className),
);
// A round button under each chart asks the log for that chart's grenades, with the round.
const linkOf = async (cls) => {
  const root = await show({ sub: 'charts' });
  globalThis.__nav = [];
  root.querySelector(`.${cls} .util-ribbon-cell`)?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
  await settle();
  return (globalThis.__nav || []).at(-1) || '';
};
const smokeLink = await linkOf('util-card-smokes');
check('a round button under the smokes chart opens the log for smokes with its round', /\/utility\/log\?kinds=smoke&round=\d+$/.test(smokeLink), smokeLink);
const blindLink = await linkOf('util-card-blind');
check('a round button under the blind chart opens the log for flashes with its round', /\/utility\/log\?kinds=flash&round=\d+$/.test(blindLink), blindLink);
const damageLink = await linkOf('util-card-damage');
check('a round button under the damage chart opens the log for HE and molotov with its round', /\/utility\/log\?kinds=he%2Cmolotov&round=\d+$|\/utility\/log\?kinds=he,molotov&round=\d+$/.test(damageLink), damageLink);

// --- Z. a zone-set change re-reads the throw log ---------------------------------------
// The log's zones are the stored event_zones linkages, resolved against the ACTIVE set when the
// statement runs — and this panel stays mounted across navigation, so its effect must re-run on
// the change (the zone epoch), or the mounted log keeps the retired labels and assignments.
console.log('Z. a zone-set write re-reads the throw log (the zones re-link), a plain re-render does not');
{
  const root = await show();
  const zoneCells = () => [...root.querySelectorAll('.util-nade .util-zone')].map((el) => el.textContent.trim());
  // Count the log's own read: its SQL is the one over utility_events, and __utilityGate runs
  // for every componentQuery call (it is null after section O).
  let logReads = 0;
  globalThis.__utilityGate = async (sql) => {
    if (/FROM utility_events/.test(sql)) logReads++;
  };
  // A re-render that is NOT a zone-set change: opening a round draws its throw rows.
  root.querySelector('tr.util-round')?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
  await settle();
  check('Z the expanded round lists its throws with every detonation zone dashed (no linkage stored)',
    JSON.stringify(zoneCells()) === JSON.stringify(['—', '—', '—']), JSON.stringify(zoneCells()));
  check('Z a plain re-render (a round opened) re-reads nothing', logReads === 0, String(logReads));
  // The write: Go commits it, then announces it — the event the log's epoch listens for.
  const db = globalThis.__utilityDb;
  const seqs = db.prepare('SELECT seq FROM utility_events ORDER BY seq LIMIT 2').all().map((r) => r.seq);
  for (const [i, seq] of seqs.entries()) {
    db.prepare("INSERT INTO event_zones (match_id, src, seq, role, zone, zone_key) VALUES (?, 'utility', ?, 'det', ?, ?)").run(
      match.id, seq, i === 0 ? 'Cheetah' : 'Long', i,
    );
  }
  const { fire } = await import('./stubs/wails-runtime.mjs');
  fire('spectra:zone-sets-changed', {});
  await settle();
  check('Z the write re-runs the log read (the zone epoch moves it)', logReads === 1, String(logReads));
  check('Z the re-linked log shows the new set\'s detonation zones',
    JSON.stringify(zoneCells()) === JSON.stringify(['Cheetah', 'Long', '—']), JSON.stringify(zoneCells()));
  globalThis.__utilityGate = null;
}

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
if (inst) unmount(inst);
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
