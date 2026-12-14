import { aliasHelpers } from './helpers-alias.mjs';
import { warm, compileIdle } from './compile-worker-node.mjs';
await warm();
// The death cells draw one skull per death from the icon manifest (teamcounter_skull).
// Serve a manifest with that key so the icon path runs; every other fetch passes through.
const passFetch = globalThis.fetch;
globalThis.fetch = (url, opts) =>
  String(url).endsWith('/api/icons/manifest.json')
    ? Promise.resolve(
        new Response(
          JSON.stringify({
            extracted: true,
            count: 1,
            icons: {
              teamcounter_skull: '/api/icons/teamcounter_skull_png.png',
              'AK-47': '/api/icons/ak47_png.png',
              'Galil AR': '/api/icons/galilar_png.png',
            },
          }),
          { status: 200, headers: { 'content-type': 'application/json' } },
        ),
      )
    : passFetch(url, opts);
// jsdom driver for the match-details table consistency pass: the Rounds
// tab table and the Economy buy-types table (the far-left watch columns
// and their round-level ▶ stamping, side-colored TEAM names in the
// Winner cells via components/WinnerCell,
// the loss-bonus pip stacks, the `.split-before` side-switch boundary
// row via rounds.separatorFlags, the retired yellow pistol pip) and the
// EconCurve per-money-era stroke colors (one <path> per team per money
// era, GAPped at every money-reset boundary — the line is never drawn
// across one) — plus the Match HEADER row (Watch replay parked far LEFT
// of the meta line, the "first half" segment cut, the half-score wiring
// removed) and the Economy summary stat-card drill's ROUND-LEVEL watch
// loop (tick + nav.entryLoopSpan round span, never an event pad anchor).
//
// The driver builds a SELF-CONTAINED mirror of src/lib (every transitive
// .js copied, every transitive .svelte compiled, services.js + the Wails
// bindings stubbed, scripted through globalThis.__svc / __kv), then mounts
// the REAL Match.svelte with routeTab — the cheapest honest harness that
// covers both tables: Match hosts them as tabs.
//
// jsdom is a declared devDependency; from frontend/ run:
//   node --test test/econ-tables.dom.mjs
// (must be run with frontend/ as the working directory)
import { registerHooks } from 'node:module';

// storedVerdict is the verdict the analyze pass stores for one side against the other side's class
// (analytics.buyVerdict): favorite, underdog or even by the buy hierarchy, null when a class is unknown.
const BUY_ORDER_FIXTURE = { pistol: 0, eco: 1, hero: 2, force: 3, full: 4 };
function storedVerdict(own, opp) {
  if (!(own in BUY_ORDER_FIXTURE) || !(opp in BUY_ORDER_FIXTURE)) return null;
  const a = BUY_ORDER_FIXTURE[own], b = BUY_ORDER_FIXTURE[opp];
  return a > b ? 'favorite' : a < b ? 'underdog' : 'even';
}

// svelte's package exports pick the SERVER build without the `browser`
// condition (mount() then throws "lifecycle_function_unavailable"), so the
// driver adds it for every svelte specifier before anything imports one.
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, {
        ...context,
        conditions: ['browser', ...(context.conditions || [])],
      });
    }
    return nextResolve(specifier, context);
  },
});

const { JSDOM } = await import('jsdom');
const { compile, compileModule } = await import('svelte/compiler');
const { readFileSync, writeFileSync, mkdirSync, readdirSync, statSync, realpathSync } = await import('node:fs');
const { dirname, join, normalize, relative } = await import('node:path');
const { pathToFileURL } = await import('node:url');
// The stored-row oracle below resolves per-team keys with the TeamSides side-switch
// rule (rules.TeamKeyAt in Go, pinned by internal/rules sideparity_test.go): the team
// key of the side a round's row names, 'ct' | 't' for the team's FINAL side, null for
// an unknown side. A test-only oracle; the product reads the stored team stamps.
const teamKeyAt = (side, index, counted, switches) => {
  if (side !== 'ct' && side !== 't') return null;
  const n = Math.trunc(counted);
  const s = Math.max(0, Math.trunc(switches));
  let era = 0;
  for (let k = 1; k <= s; k++) {
    const flip = k === 1 ? 12 : 27 + 3 * (k - 2);
    if (flip > 0 && flip < n && flip <= index) era++;
  }
  const eras = Math.max(1, s + 1);
  const flipped = Math.abs(eras - 1 - era) % 2 === 1;
  const ctSide = flipped ? 't' : 'ct'; // the side the final-CT team held in this era
  return ctSide === side ? 'ct' : 't';
};

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement',
  'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment',
  'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'KeyboardEvent', 'MouseEvent', 'MutationObserver',
  'DOMParser', 'localStorage',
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

// jsdom ships no ResizeObserver: the Heatmaps tab's HeatmapLayer binds
// clientWidth, which Svelte's size binding observes the moment that tab
// mounts (the help-buttons header-`?` walk visits every match tab).
// Inert — this harness has no layout to report and no check reads a
// size; the observer is only there so the mount does not throw.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

const dir = join('.dom-cache', 'econ-tables');
const LIB = 'src/lib';

// --- The self-contained mirror of src/lib ----------------------------------

const svelteCompile = (src, filename, out) => {
  writeFileSync(out, compile(src, { filename, generate: 'client' }).js.code);
};

// Binding specifiers resolve to one stub module; `.svelte` specifiers to
// their compiled `.js` sibling in the mirror. Applied to compiled .svelte
// output AND copied .js sources.
function rebase(content, outRel) {
  const outPath = join(dir, outRel);
  return content
    .replace(/(['"])([^'"]*bindings\/[^'"]*)\1/g, (q, quote) => {
      let rel = relative(dirname(outPath), join(dir, 'wails-bindings.js'));
      if (!rel.startsWith('.')) rel = './' + rel;
      return quote + rel + quote;
    })
    .replace(/(['"])([^'"]+)\.svelte\1/g, (q, quote, base) => quote + base + '.js' + quote);
}

// The union of every name the lib imports from services.js — the stub
// must export them all statically (ESM link errors otherwise). Every
// getter resolves scripted data (globalThis.__svc) or [] — the views
// all guard their rows with `(x || [])`.
function serviceNames() {
  const names = new Set();
  const walk = (d) => {
    for (const f of readdirSync(d)) {
      const p = join(d, f);
      if (statSync(p).isDirectory()) walk(p);
      else if (/\.(js|svelte)$/.test(f) && !p.includes('/generated/')) {
        const s = readFileSync(p, 'utf8');
        // re-exports too: builtinhelpers.js re-exports the services a built-in takes
        for (const m of s.matchAll(/(?:import|export)\s*\{([^}]*)\}\s*from\s*'[^']*services\.js'/g)) {
          m[1].split(',').forEach((x) => {
            x = x.trim().split(/\s+as\s+/)[0].trim();
            if (x) names.add(x);
          });
        }
      }
    }
  };
  walk(LIB);
  return [...names].sort();
}

function servicesStub() {
  const names = serviceNames().filter((n) => n !== 'errText');
  const lines = [
    'const d = () => globalThis.__svc || {};',
    'const has = (k) => Object.prototype.hasOwnProperty.call(d(), k);',
    "export const errText = (e) => (e == null ? 'unknown error' : String((e && e.message) || e));",
  ];
  for (const n of names) {
    // A subscription (onMetricDone, subscribeMetricProgress, ...) returns its
    // unsubscribe function, as the real service does: a no-op unless scripted.
    if (/^(on|subscribe)[A-Z]/.test(n)) {
      lines.push(
        `export const ${n} = (...args) => {\n` +
          `  const raw = has('${n}') ? d().${n} : null;\n` +
          `  if (typeof raw === 'function') raw(...args);\n` +
          `  return () => {};\n` +
          `};`,
      );
      continue;
    }
    // A scripted Error is the FAILURE sentinel: that getter returns a
    // rejected promise (section I drives the views' error indications;
    // the fixtures above only ever script data). A scripted FUNCTION is
    // a live read (args in, value out) — what the pref reads need,
    // since ONE getter serves every kvstore key (getPref('…')).
    lines.push(
      `export const ${n} = (...args) => {\n` +
        `  const raw = has('${n}') ? d().${n} : [];\n` +
        `  const v = typeof raw === 'function' ? raw(...args) : raw;\n` +
        `  return v instanceof Error ? Promise.reject(v) : Promise.resolve(v);\n` +
        `};`,
    );
  }
  return lines.join('\n') + '\n';
}

const bindingsStub = `
export const KVStoreService = {
  Get: (k) => Promise.resolve(globalThis.__kv ? globalThis.__kv[k] : undefined),
  Set: (k, v) => {
    if (globalThis.__kv) globalThis.__kv[k] = v;
    return Promise.resolve();
  },
  Delete: (k) => {
    if (globalThis.__kv) delete globalThis.__kv[k];
    return Promise.resolve();
  },
};
// Only Heatmaps calls into it, and never during a mount here; a Proxy
// keeps any method linkable without enumerating them.
export const AnalyticsService = new Proxy({}, { get: () => () => Promise.resolve(null) });
`;

const built = new Set();
function build(rel) {
  if (built.has(rel)) return;
  built.add(rel);
  const abs = join(LIB, rel);
  const src = aliasHelpers(readFileSync(abs, 'utf8'), abs);
  if (rel === 'services.js') {
    mkdirSync(dirname(join(dir, rel)), { recursive: true });
    writeFileSync(join(dir, rel), servicesStub());
    return;
  }
  // The build's generated panel sources are TEXT (their imports are data, not
  // edges of this graph): copied as they are.
  if (rel.includes('generated/')) {
    mkdirSync(dirname(join(dir, rel)), { recursive: true });
    writeFileSync(join(dir, rel), src);
    return;
  }
  const imports = [];
  for (const m of src.matchAll(/(?:from\s*|import\s*)['"]([^'"]+)['"]/g)) imports.push(m[1]);
  if (rel.endsWith('.svelte')) {
    const outRel = rel.replace(/\.svelte$/, '.js');
    mkdirSync(dirname(join(dir, outRel)), { recursive: true });
    const code = compile(src, { filename: rel, generate: 'client' }).js.code;
    writeFileSync(join(dir, outRel), rebase(code, outRel));
  } else if (rel.endsWith('.svelte.js')) {
    // a runes module (the load state): compiled as a module, so its $state runs
    mkdirSync(dirname(join(dir, rel)), { recursive: true });
    writeFileSync(join(dir, rel), compileModule(src, { filename: rel, generate: 'client' }).js.code);
  } else {
    mkdirSync(dirname(join(dir, rel)), { recursive: true });
    writeFileSync(join(dir, rel), rebase(src, rel));
  }
  for (const spec of imports) {
    if (!spec.startsWith('.')) continue; // 'svelte…', '@wailsio/runtime'
    const target = normalize(join(dirname(rel), spec));
    if (!target.startsWith('..')) build(target);
  }
}

mkdirSync(dir, { recursive: true });
writeFileSync(join(dir, 'wails-bindings.js'), bindingsStub);
build('views/Match.svelte'); // hosts both tables as tabs (Rounds / Economy)

const harnessSrc = `<script>
  import Match from './views/Match.js';
</script>
<Match id={3} routeTab={globalThis.__routeTab} routeSub={globalThis.__routeSub} routeRound={globalThis.__routeRound} nav={(h) => (globalThis.__nav = (globalThis.__nav || []).concat(h))} openDocs={(s) => (globalThis.__docs = (globalThis.__docs || []).concat(s))} />`;
const harnessOut = join(dir, 'harness.js');
svelteCompile(harnessSrc, 'harness.svelte', harnessOut);

const { mount, unmount } = await import('svelte');
const mod = await import(pathToFileURL(harnessOut).href);

// R-SUB: the Economy tab shows one panel per sub-tab. A section clicks the sub-tab it reads.
const econSub = async (r, label) => {
  [...r.querySelectorAll('[role="tab"]')].find((b) => b.textContent.trim() === label)?.click();
  await sleep();
};
const sleep = async (ms = 40) => {
  await new Promise((r) => setTimeout(r, ms));
  await compileIdle();
};

// moneyResetAt: whether counted round `number` opens a money era (the Go cadence, rules.MoneyResetIndexes).
const moneyResetAt = (number) => {
  const idx = number - 1;
  return idx === 12 || (idx >= 24 && (idx - 24) % 3 === 0);
};

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}

let inst = null;
async function showMatch(data, { routeTab = 'Rounds', routeSub = '', routeRound = null, kv = {} } = {}) {
  if (inst) {
    unmount(inst);
    inst = null;
  }
  globalThis.__svc = data;
  globalThis.__kv = kv;
  globalThis.__routeTab = routeTab;
  globalThis.__routeSub = routeSub;
  globalThis.__routeRound = routeRound;
  const target = document.createElement('div');
  document.body.appendChild(target);
  inst = mount(mod.default, { target });
  await sleep();
  return target;
}

// --- Fixture ---------------------------------------------------------------
// The shape both tables see: 3 LEGACY pre-match rows (two warmups + the
// knife — the negative indices a pre-reprocess match still carries; the
// row flags themselves died with the discard) ahead of 13 counted rounds
// — MR12 regulation with the halftime side switch REACHED (sideSwitches=1
// lands after counted round 12), so round 13 is era 1. Team names are
// keyed by FINAL side: Alpha finished CT, Beta finished T.
const preMatch = [
  { number: -3, winner: 'ct', reason: 'CTWin' },
  { number: -2, winner: 't', reason: 'TerroristsWin' },
  { number: -1, winner: 'ct', reason: 'CTWin' },
];
const WINNERS = { 5: '' }; // one undecided round → bare chip fallback
const counted = (n) =>
  Array.from({ length: n }, (_, i) => {
    const number = i + 1;
    const winner = WINNERS[number] ?? (number === 1 || number === 13 ? 'ct' : number % 2 ? 't' : 'ct');
    return {
      number,
      winner,
      reason: winner === 'ct' ? 'CTWin' : winner === 't' ? 'TerroristsWin' : '',
      durationS: 95,
      bombSite: '',
      mvp: '',
      mvpName: '',
      equipCT: 4000 + i * 100,
      equipT: 3800 + i * 100,
      firstKillSteam: '',
      firstKillName: '',
      firstDeathSteam: '',
      firstDeathName: '',
      kills: 10,
      startTick: 1000 + i * 2000,
      endTick: 2900 + i * 2000,
      freezeEndTick: 1160 + i * 2000,
    };
  });

const economyRows = (n) =>
  Array.from({ length: n }, (_, i) => {
    const number = i + 1;
    const winner = WINNERS[number] ?? (number === 1 || number === 13 ? 'ct' : number % 2 ? 't' : 'ct');
    return {
      round: number,
      winner,
      wonCT: winner === 'ct',
      wonT: winner === 't',
      classCT: number % 2 ? 'full' : 'eco',
      classT: number % 2 ? 'eco' : 'force',
      classWhyCT: 'two rifles held over',
      classWhyT: 'low buy after a loss',
      equipCT: 4000 + i * 100,
      equipT: 3800 + i * 100,
      moneyCT: 1500,
      moneyT: 2000,
      netWorthCT: 4000 + i * 100 + 1500,
      netWorthT: 3800 + i * 100 + 2000,
      moneyReset: number === 13,
      inferredCT: true,
      inferredT: true,
      pistolRound: number === 1 || number === 13,
    };
  });

// The STORED round-grain deaths behind the table's CT Deaths / T Deaths
// columns (ruling 41: builtin raw_player_round_deaths, bound :match_id and
// :round — one row per player per round, dim = the side the player was
// sampled on). The view sums those rows per side. Hand-shaped so every
// pinned cell is hand-computed: alice dies TWICE in rounds 1 and 13 and
// once otherwise, bob dies once every round. Sides follow the halftime
// switch (sideSwitches=1 → rounds 1-12 alice CT / bob T, round 13 alice
// T / bob CT), so round 13's cells prove the sum keys on the ROUND'S
// SIDE, never on the player's final side.
const playerRoundsFor = (countedN) =>
  Array.from({ length: countedN }, (_, i) => {
    const n = i + 1;
    const aliceSide = n <= 12 ? 'ct' : 't';
    const bobSide = n <= 12 ? 't' : 'ct';
    return [
      { round: n, steamId: 'A', name: 'alice', side: aliceSide, deaths: n === 1 || n === 13 ? 2 : 1 },
      { round: n, steamId: 'B', name: 'bob', side: bobSide, deaths: n === 2 ? 0 : 1 },
    ];
  }).flat();
// The stored round read's rows for one round: the metric's shape (subject
// = steam id, dim = side, value = deaths), from the fixture above.
const DEATHS_DEF_ID = 120;
// The round economy series (raw_round_econ_series, dim equip): the gear table's side totals.
// Each round's stored equip value is round_economy.equip_value, the same row the fixture inserts.
const ECON_ROUND_DEF_ID = 199;
const ECON_ROUND_DEF = Object.freeze({
  id: ECON_ROUND_DEF_ID,
  name: 'raw_round_econ_series',
  title: 'Round economy series (raw SQL)',
  shortName: '',
  scope: 'match',
  subject: 'side',
  format: 'currency',
  doc: 'Formula: per side per round, equip = round_economy.equip_value.',
});
const econRoundRows = (round, countedN) => {
  const e = economyRows(countedN)[round - 1];
  if (!e) return [];
  return [
    { metricId: ECON_ROUND_DEF_ID, subjectKey: 'ct', dim: 'equip', value: e.equipCT, valueKey: '' },
    { metricId: ECON_ROUND_DEF_ID, subjectKey: 't', dim: 'equip', value: e.equipT, valueKey: '' },
  ];
};
// The match-grain side deaths (match_round_side_deaths: subject = side, dim = round): each side's players' deaths
// summed per round. A side with no sampled player in a round has no row.
const deathsMatchRows = (countedN) => {
  const sums = new Map();
  for (const r of playerRoundsFor(countedN)) {
    const key = r.round + '|' + r.side;
    sums.set(key, { round: r.round, side: r.side, value: (sums.get(key)?.value ?? 0) + r.deaths });
  }
  return [...sums.values()].map((x) => ({ metricId: DEATHS_DEF_ID, subjectKey: x.side, dim: String(x.round), value: x.value, valueKey: '' }));
};
// The team-keyed role metrics (team_role_win_rate, team_role_rounds; dim = favorite | underdog | even), the
// stored rule of BUY_ROLE_ROUNDS per team: a round with a winner and both buy classes known; the team on each side
// is the stored one (the first era's CT side is the team that finished T, rounds after the switch keep their side).
const TEAM_ROLE_RANK = { pistol: 0, eco: 1, hero: 2, force: 3, full: 4 };
const teamRoleAgg = (countedN, switches) => {
  const agg = {};
  for (const e of economyRows(countedN)) {
    const firstEra = !(switches > 0 && e.round > 12);
    const ctTeam = firstEra ? 't' : 'ct';
    const tTeam = ctTeam === 'ct' ? 't' : 'ct';
    if (e.winner !== 'ct' && e.winner !== 't') continue;
    const rc = TEAM_ROLE_RANK[e.classCT];
    const rt = TEAM_ROLE_RANK[e.classT];
    if (rc === undefined || rt === undefined) continue;
    const winTeam = e.winner === 'ct' ? ctTeam : tTeam;
    for (const [team, own, opp] of [[ctTeam, rc, rt], [tTeam, rt, rc]]) {
      const role = own > opp ? 'favorite' : own < opp ? 'underdog' : 'even';
      const k = team + '|' + role;
      agg[k] ??= { team, role, n: 0, won: 0 };
      agg[k].n += 1;
      if (winTeam === team) agg[k].won += 1;
    }
  }
  return Object.values(agg);
};
const TEAM_ROLE_WIN_ID = 197;
const TEAM_ROLE_ROUNDS_ID = 198;
const TEAM_ROLE_WINS_ID = 200;
const TEAM_ROLE_DEFS = Object.freeze([
  { id: TEAM_ROLE_WIN_ID, name: 'team_role_win_rate', title: 'Round win % by favourite, underdog and even (team)', shortName: '', scope: 'match', subject: 'team', format: 'percent', doc: 'Formula: team role win rate.' },
  { id: TEAM_ROLE_ROUNDS_ID, name: 'team_role_rounds', title: 'Rounds by favourite, underdog and even (team)', shortName: '', scope: 'match', subject: 'team', format: 'int', doc: 'Formula: team role rounds.' },
  { id: TEAM_ROLE_WINS_ID, name: 'team_role_wins', title: 'Rounds won by favourite, underdog and even (team)', shortName: '', scope: 'match', subject: 'team', format: 'int', doc: 'Formula: team role wins.' },
]);
const teamRoleValues = (ids, countedN, switches) =>
  teamRoleAgg(countedN, switches).flatMap((a) => [
    ...((ids || []).includes(TEAM_ROLE_WIN_ID) ? [{ metricId: TEAM_ROLE_WIN_ID, subjectKey: a.team, dim: a.role, value: a.won / a.n, valueKey: '' }] : []),
    ...((ids || []).includes(TEAM_ROLE_ROUNDS_ID) ? [{ metricId: TEAM_ROLE_ROUNDS_ID, subjectKey: a.team, dim: a.role, value: a.n, valueKey: '' }] : []),
    ...((ids || []).includes(TEAM_ROLE_WINS_ID) ? [{ metricId: TEAM_ROLE_WINS_ID, subjectKey: a.team, dim: a.role, value: a.won, valueKey: '' }] : []),
  ]);
const DEATHS_DEF = Object.freeze({
  id: DEATHS_DEF_ID,
  name: 'match_round_side_deaths',
  title: 'Deaths by side and round',
  shortName: '',
  scope: 'match',
  subject: 'side',
  format: 'int',
  doc: 'Formula: sum of the deaths of the players sampled on that side in the round — addressed per match, subject = side, dim = round.',
});

const match = {
  id: 3,
  map: 'de_mirage',
  tickRate: 64,
  scoreCT: 13,
  scoreT: 11,
  halfCT: 8,
  halfT: 4,
  sideSwitches: 1,
  warningsCount: 0,
  status: 'ready',
  playbackTimeS: 2400,
  patchVersion: 14089, // the flattened demo-header value (1.40.8.9)
  frames: 150000,
  size: 1000000,
  encryptedMessages: 0,
};
const scoreboard = [
  // The raw fields the Q2 conversions must NOT read anymore sit beside
  // their metric twins on purpose: bob's raw assists=5 renders as the
  // honest dash because no assists row exists for him.
  // Open K / Open D (the old Opening K/D halves) render from the
  // metrics with no openingKills/openingDeaths fields on the row at
  // all — they are metric columns since w13d.
  {
    steamId: 'A', name: 'alice', side: 'ct', kills: 20, deaths: 12, assists: 4,
    adr: 90, mvps: 3, utilityDamage: 150,
  },
  {
    steamId: 'B', name: 'bob', side: 't', kills: 18, deaths: 13, assists: 5,
    adr: 85, mvps: 2, utilityDamage: 120,
  },
];
const summary = { id: 3, ctName: 'Alpha', tName: 'Beta' };

// The SEEDED fixed cells'/cards' named-slot catalog (owner rulings
// 2026-11-17 and 2026-11-18): the scoreboard K/D/DMG/Util/MVPs cells,
// the roster K/D/A triple + ADR chip and the Overview top cards' NUMBERS
// all read their seed rows, so the default fixture carries the
// definitions those named slots resolve BY NAME. Ids are explicit: the
// 101–105 block predates the card slots, and 106–116 belong to the
// Economy seeds (106/107/113–116) and the identity cards (108–112), so
// the three card slots take 117–119. shortName/format mirror the schema
// seeds (the metric column headers read shortName).
const SEED_FIELDS = Object.freeze({
  match_kills: ['kills', 101, 'K', 'int'],
  match_deaths: ['deaths', 102, 'D', 'int'],
  match_total_damage: ['totalDamage', 103, 'DMG', 'int'],
  match_util_dmg: ['utilityDamage', 104, 'Util', 'int'],
  match_mvps: ['mvps', 105, 'MVPs', 'int'],
  match_assists: ['assists', 117, 'A', 'int'],
  match_adr: ['adr', 118, 'ADR', 'float1'],
  match_entry_kills: ['entryKills', 119, 'Open K', 'int'],
});
const SEED_DEFS = Object.entries(SEED_FIELDS).map(([name, [, id, short, format]]) => ({
  id,
  name,
  title: name,
  shortName: short,
  scope: 'match',
  format,
  doc: `Formula: sum(player_stats.${name}) — the ${name} slot's seed`,
}));
// The canonical read over the CURRENT scoreboard fixture: one row per
// requested seed id × player whose raw field the seed sums (equal by
// construction — that very column is the seed's input), keyed by
// subjectKey. A scripted FUNCTION (the stub's live-read shape — the
// call is getMetricValuesForMatch(matchID, ids), so ids is arg 2), so a
// section that swaps getScoreboard gets rows for ITS players without
// re-scripting the read.
const seedValues = (matchID, ids) => {
  const sb = (globalThis.__svc && globalThis.__svc.getScoreboard) || [];
  const nameById = new Map(SEED_DEFS.map((d) => [d.id, d.name]));
  const out = [];
  for (const id of ids || []) {
    const name = nameById.get(id);
    const field = name ? SEED_FIELDS[name]?.[0] : '';
    if (!field) continue;
    for (const p of sb) {
      const v = p[field];
      if (Number.isFinite(v)) out.push({ metricId: id, subjectKey: p.steamId, value: v, n: 13 });
    }
  }
  return out;
};

// The ECONOMY card seed families' rows (plan §8 M8 rows + the view-aggregate
// relocation, ME8 audit): the force card's team_force_wins / team_force_rounds
// count pairs (its headline percent pools them) and the lost card's lost_equip
// total. The driver computes each value with the SAME view aggregate the cards
// used before the migration (an independent in-driver port over economyRows
// below — the real teamKeyAt for the per-team keys) and serves it as the STORED
// row; exact equivalence of the SEEDED expressions to this oracle is pinned in
// Go (internal/metrics econ_equivalence_test.go), the rendered strings in
// section M8. Match-subject rows carry subjectKey ''; team rows the team key.
// The Rounds pane's expansion reads these stored metrics (MatchRounds: the running round score; RoundGrid: the
// per-player kill, assist and death counts). The catalog must list them, or the pane shows "No metric named". This
// harness stores no values for them, so the pane's score and count cells render as dashes.
const ROUND_PANE_DEFS = Object.freeze([
  { id: 150, name: 'match_round_score', title: 'Round score', shortName: '', scope: 'match', subject: 'team', format: '', doc: 'Formula: the running round score per side.' },
  { id: 151, name: 'match_round_player_kills', title: 'Round kills', shortName: '', scope: 'match', subject: 'player', format: 'int', doc: 'Formula: kills per player per round.' },
  { id: 152, name: 'match_round_player_assists', title: 'Round assists', shortName: '', scope: 'match', subject: 'player', format: 'int', doc: 'Formula: assists per player per round.' },
  { id: 153, name: 'match_round_player_deaths', title: 'Round deaths', shortName: '', scope: 'match', subject: 'player', format: 'int', doc: 'Formula: deaths per player per round.' },
]);

const ECON_SEED_DEFS = Object.freeze([
  {
    id: 117, name: 'team_pistol_won', title: 'Pistol rounds won', shortName: '',
    scope: 'match', subject: 'team', format: 'int',
    doc: 'Formula: count of that team’s pistol rounds won — addressed per team',
  },
  {
    id: 113, name: 'team_force_wins', title: 'Force rounds won', shortName: '',
    scope: 'match', subject: 'team', format: 'int',
    doc: 'Formula: count of that team’s force rounds won — addressed per team',
  },
  {
    id: 114, name: 'team_force_rounds', title: 'Force rounds', shortName: '',
    scope: 'match', subject: 'team', format: 'int',
    doc: 'Formula: count of that team’s own force rounds — addressed per team',
  },
  {
    id: 115, name: 'match_lost_equip', title: 'Lost equipment', shortName: '',
    scope: 'match', subject: 'match', format: 'currency',
    doc: 'Formula: total freeze-end equip lost across decided rounds — addressed per match',
  },
  {
    id: 118, name: 'team_force_win_rate', title: 'Force win %', shortName: '',
    scope: 'match', subject: 'team', format: 'percent',
    doc: 'Formula: force-buy rounds won ÷ that team’s force-buy rounds — addressed per team',
  },
  {
    id: 120, name: 'team_buy_class_win_rate', title: 'Buy class win %', shortName: '',
    scope: 'match', subject: 'team', format: 'percent',
    doc: 'Formula: rounds won ÷ rounds played in each buy class by that team, dim = class — addressed per team',
  },
  {
    id: 121, name: 'team_buy_class_rounds', title: 'Rounds by buy class', shortName: '',
    scope: 'match', subject: 'team', format: 'int',
    doc: 'Formula: count of rounds that team played in each buy class, dim = class — addressed per team',
  },
  {
    id: 122, name: 'team_buy_class_avg_equip', title: 'Average equipment by buy class', shortName: '',
    scope: 'match', subject: 'team', format: 'currency',
    doc: 'Formula: mean equipment of that team side in each buy class, dim = class — addressed per team',
  },
  {
    id: 119, name: 'team_eco_force_win_rate', title: 'Team eco and force win %', shortName: '',
    scope: 'match', subject: 'team', format: 'percent',
    doc: 'Formula: rounds won on eco or force sides ÷ rounds played on them — addressed per team',
  },
]);
const econSeedValues = (ids, countedN, switches) => {
  const rows = economyRows(countedN);
  let held = 0, won = 0, sum = 0, n = 0;
  // The retired force/lost view computation, in-driver: per-team force
  // counts (teamKeyAt per row — a round both teams force-bought counts
  // for each) and the lost-equip halves (the loser's freeze-end equip
  // credits the team behind the loser side).
  const force = { ct: { won: 0, total: 0 }, t: { won: 0, total: 0 } };
  const lost = { ct: 0, t: 0 };
  const pistolWon = { ct: 0, t: 0 };
  const ecoForce = { ct: { won: 0, total: 0 }, t: { won: 0, total: 0 } };
  const forceOnly = { ct: { won: 0, total: 0 }, t: { won: 0, total: 0 } };
  let lostTotal = 0;
  // The team-keyed buy-class tallies (team_buy_class_*, dim = class): decided rounds only, per team and class.
  const buyClass = {};
  for (let i = 0; i < rows.length; i++) {
    const r = rows[i];
    if (r.pistolRound) {
      const side = r.winner === 'ct' ? 'ct' : r.winner === 't' ? 't' : '';
      if (side) {
        won++;
        const winKey = teamKeyAt(side, i, rows.length, switches);
        if (winKey) pistolWon[winKey]++;
        const next = rows[i + 1];
        if (next && (side === 'ct' ? next.wonCT : next.wonT)) held++;
      }
    }
    // The eco-or-force and force tallies (team_eco_force_win_rate, team_force_win_rate): the SQL's
    // denominator counts every eco / force row, decided or not (LEFT JOIN rounds), so this runs
    // before the undecided-round skip below.
    for (const side of ['ct', 't']) {
      const cls = side === 'ct' ? r.classCT : r.classT;
      if (cls !== 'eco' && cls !== 'force') continue;
      const key = teamKeyAt(side, i, rows.length, switches);
      if (!key) continue;
      const won = side === 'ct' ? r.wonCT : r.wonT;
      ecoForce[key].total++;
      if (won) ecoForce[key].won++;
      if (cls === 'force') {
        forceOnly[key].total++;
        if (won) forceOnly[key].won++;
      }
    }
    let win, lose;
    if (r.winner === 'ct') { win = r.equipCT; lose = r.equipT; }
    else if (r.winner === 't') { win = r.equipT; lose = r.equipCT; }
    else continue;
    for (const side of ['ct', 't']) {
      const cls = side === 'ct' ? r.classCT : r.classT;
      const key = cls ? teamKeyAt(side, i, rows.length, switches) : null;
      if (!key) continue;
      const bc = (buyClass[`${key}|${cls}`] ??= { team: key, dim: cls, rounds: 0, won: 0, equip: 0, equipN: 0 });
      bc.rounds++;
      if (r.winner === side) bc.won++;
      const e = side === 'ct' ? r.equipCT : r.equipT;
      if (e != null) { bc.equip += e; bc.equipN++; }
    }
    sum += (win || 0) - (lose || 0);
    n++;
    for (const side of [r.classCT === 'force' ? 'ct' : '', r.classT === 'force' ? 't' : ''].filter(Boolean)) {
      const key = teamKeyAt(side, i, rows.length, switches);
      if (!key) continue;
      force[key].total++;
      if (side === 'ct' ? r.wonCT : r.wonT) force[key].won++;
    }
    const loserSide = r.winner === 'ct' ? 't' : 'ct';
    const loserEquip = loserSide === 'ct' ? r.equipCT || 0 : r.equipT || 0;
    const loserKey = teamKeyAt(loserSide, i, rows.length, switches);
    if (loserKey) { lost[loserKey] += loserEquip; lostTotal += loserEquip; }
  }
  const out = [];
  for (const id of ids || []) {
    if (id === 106) out.push({ metricId: 106, subjectKey: '', value: won ? held / won : 0, n: rows.length });
    if (id === 107) out.push({ metricId: 107, subjectKey: '', value: n ? sum / n : 0, n: rows.length });
    if (id === 113) for (const k of ['ct', 't']) out.push({ metricId: 113, subjectKey: k, value: force[k].won, n: rows.length });
    if (id === 114) for (const k of ['ct', 't']) out.push({ metricId: 114, subjectKey: k, value: force[k].total, n: rows.length });
    if (id === 115) out.push({ metricId: 115, subjectKey: '', value: lostTotal, n: rows.length * 2 });
    if (id === 116) for (const k of ['ct', 't']) out.push({ metricId: 116, subjectKey: k, value: lost[k], n: rows.length });
    if (id === 117) for (const k of ['ct', 't']) out.push({ metricId: 117, subjectKey: k, value: pistolWon[k], n: rows.length });
    // A team with no force rounds (or no eco/force rounds) stores a NULL rate, as the SQL NULLIF does.
    if (id === 118) for (const k of ['ct', 't']) out.push({ metricId: 118, subjectKey: k, value: forceOnly[k].total ? forceOnly[k].won / forceOnly[k].total : null, n: forceOnly[k].total });
    if (id === 119) for (const k of ['ct', 't']) out.push({ metricId: 119, subjectKey: k, value: ecoForce[k].total ? ecoForce[k].won / ecoForce[k].total : null, n: ecoForce[k].total });
    for (const bc of Object.values(buyClass)) {
      if (id === 120) out.push({ metricId: 120, subjectKey: bc.team, dim: bc.dim, value: bc.won / bc.rounds, n: bc.rounds });
      if (id === 121) out.push({ metricId: 121, subjectKey: bc.team, dim: bc.dim, value: bc.rounds, n: bc.rounds });
      if (id === 122) out.push({ metricId: 122, subjectKey: bc.team, dim: bc.dim, value: bc.equipN ? bc.equip / bc.equipN : null, n: bc.equipN });
    }
  }
  return out;
};

// The five M1 IDENTITY card seeds' FIELD map (plan §8 identity rows):
// each name → the raw column its argmax records over (the ORACLE below
// re-derives the winner from the fixture's scoreboard; the engine reads
// the same column).
const IDENTITY_FIELDS = Object.freeze({
  match_top_fragger: 'kills',
});
// The five M1 IDENTITY card seeds (plan §8 identity rows): the Overview
// top cards read these stored rows since their Phase-7 migration
// (2026-11-18) — the seed picks WHO (valueKey). Since owner item 5 the
// card LABEL comes from the def too (the dialog's overview table lists
// `title`), so the fixture's titles mirror the schema seeds byte for
// byte ('Top fragger' … — never `title: name`). Ids continue the
// 100-series.
const IDENTITY_TITLES = Object.freeze({
  top_fragger: 'Top fragger',
});
const IDENTITY_SEED_DEFS = Object.freeze(
  Object.entries(IDENTITY_FIELDS).map(([name, field], i) => ({
    id: 108 + i,
    name,
    title: IDENTITY_TITLES[name],
    shortName: '',
    scope: 'match',
    subject: 'match',
    format: 'identity',
    doc: `Formula: argmax(player_stats.${field}) — the card's selection; N = the pool`,
  })),
);
// The argmax ORACLE over the CURRENT scoreboard fixture — the engine's
// ratified rule restated in-driver (doc.go "Identity values"): the
// highest value wins and TIES break on the player key ASCENDING. The
// retired card code took the FIRST view row instead (strict `>`), so
// where the two disagree the SEED wins — that is what the migration
// pins. A row whose field is not a finite number sits outside the pool
// (the store always writes the column; a sparse fixture row is not a
// candidate), and an empty pool emits NO row (the empty-set rule —
// never a fabricated winner).
const argmaxIdentity = (sb, field) => {
  const pool = sb.filter((p) => Number.isFinite(p[field]));
  let best = null;
  for (const p of pool) {
    const v = p[field];
    if (!best || v > best.v || (v === best.v && String(p.steamId) < String(best.steam))) {
      best = { steam: p.steamId, v };
    }
  }
  return best ? { ...best, pool: pool.length } : null;
};
const identitySeedValues = (ids) => {
  const sb = (globalThis.__svc && globalThis.__svc.getScoreboard) || [];
  const nameById = new Map(IDENTITY_SEED_DEFS.map((d) => [d.id, d.name]));
  const out = [];
  for (const id of ids || []) {
    const field = IDENTITY_FIELDS[nameById.get(id) || ''];
    if (!field) continue;
    const win = argmaxIdentity(sb, field);
    if (win) out.push({ metricId: id, subjectKey: '', valueKey: win.steam, value: win.v, n: win.pool });
  }
  return out;
};

// The component queries the Economy and Utility builtins run are answered from
// an in-memory database built from the same fixture rows, with the store's own
// DDL (the store's schema.sql), so the SQL the builtins send is the SQL that runs.
const { DatabaseSync } = await import('node:sqlite');
const STORE_DDL = readFileSync(join(realpathSync(import.meta.dirname), '..', '..', 'internal', 'store', 'schema.sql'), 'utf8');
function econDb(countedN, switches) {
  const tables = ['matches', 'rounds', 'round_entries', 'round_economy', 'round_loss_bonus', 'round_free_pistols', 'round_classifications', 'round_side_classes', 'round_player_sides', 'round_player_freeze_equip', 'round_player_freeze_gear', 'players', 'player_stats', 'teams', 'events', 'kill_credit'];
  const db = new DatabaseSync(':memory:');
  for (const t of tables) {
    const m = new RegExp('CREATE TABLE IF NOT EXISTS ' + t + ' \\([\\s\\S]*?\\n\\);').exec(STORE_DDL);
    if (!m) throw new Error('no DDL for ' + t);
    db.exec(m[0]);
  }
  const run = (sql, ...args) => db.prepare(sql).run(...args);
  // The stored winner keys (ingest stamps them): the match's team that scored more, and each round's winning team
  // through the one switch after counted round 12 (rules.TeamKeyAt): before the switch side ct is team t.
  run("INSERT INTO matches (id, sha256, tick_rate, score_ct, score_t, side_switches, winner_team) VALUES (3, 'fixture', 64, 13, 11, ?, 'ct')", switches);
  const eco = economyRows(countedN);
  const cnt = counted(countedN);
  // The stored loss bonus per side (round_loss_bonus.loss_count / loss_bonus, the LossBonus analysis
  // derivation): the count BEFORE each round, the bonus a loss pays on it. The fixture
  // seeds no side samples, so no switch is detected and each side keeps its own count.
  const lossStored = (() => {
    const count = { ct: 1, t: 1 };
    return cnt.map((r) => {
      const before = { ct: count.ct, t: count.t };
      if (r.winner === 'ct') { count.ct = Math.max(0, count.ct - 1); count.t = Math.min(4, count.t + 1); }
      else if (r.winner === 't') { count.t = Math.max(0, count.t - 1); count.ct = Math.min(4, count.ct + 1); }
      const bonus = (c) => 1400 + 500 * Math.min(c, 4);
      return { ct: { count: before.ct, bonus: bonus(before.ct) }, t: { count: before.t, bonus: bonus(before.t) } };
    });
  })();
  cnt.forEach((r, i) => {
    const firstEra = !(switches > 0 && r.number > 12);
    const winnerTeam = r.winner !== 'ct' && r.winner !== 't' ? '' : firstEra ? (r.winner === 'ct' ? 't' : 'ct') : r.winner;
    // The stored money-era start (rounds.money_reset, the TeamSides stamp): the money-reset cadence
    // (rules.MoneyResetIndexes): counted index 12, then 24 and every 3 OT rounds.
    run('INSERT INTO rounds (match_id, number, winner, winner_team, money_reset, start_tick, end_tick, equip_ct, equip_t) VALUES (3, ?, ?, ?, ?, ?, ?, ?, ?)', r.number, r.winner, winnerTeam, moneyResetAt(r.number) ? 1 : 0, r.startTick, r.endTick, r.equipCT, r.equipT);
    const e = eco[i];
    // The stored team behind each side (round_economy.team, the TeamSides stamp): the team that played the side.
    const teamCT = teamKeyAt('ct', i, cnt.length, switches);
    const teamT = teamKeyAt('t', i, cnt.length, switches);
    run("INSERT INTO round_economy (match_id, round, side, equip_value, money_sampled_sum, spent, team) VALUES (3, ?, 'ct', ?, ?, 0, ?)", r.number, e.equipCT, e.moneyCT, teamCT);
    run("INSERT INTO round_economy (match_id, round, side, equip_value, money_sampled_sum, spent, team) VALUES (3, ?, 't', ?, ?, 0, ?)", r.number, e.equipT, e.moneyT, teamT);
    run("INSERT INTO round_loss_bonus (match_id, round, side, loss_count, loss_bonus) VALUES (3, ?, 'ct', ?, ?)", r.number, lossStored[i].ct.count, lossStored[i].ct.bonus);
    run("INSERT INTO round_loss_bonus (match_id, round, side, loss_count, loss_bonus) VALUES (3, ?, 't', ?, ?)", r.number, lossStored[i].t.count, lossStored[i].t.bonus);
    run('INSERT INTO round_classifications (match_id, round, label, explanation) VALUES (3, ?, ?, ?)', r.number, e.pistolRound ? 'pistol' : '', e.classWhyCT);
    run("INSERT INTO round_side_classes (match_id, round, side, class, why, verdict) VALUES (3, ?, 'ct', ?, ?, ?)", r.number, e.classCT, e.classWhyCT, storedVerdict(e.classCT, e.classT));
    run("INSERT INTO round_side_classes (match_id, round, side, class, why, verdict) VALUES (3, ?, 't', ?, ?, ?)", r.number, e.classT, e.classWhyT, storedVerdict(e.classT, e.classCT));
    // The gear expansion's reads: the freeze-end roster values and the loadouts
    // (round_player_freeze_equip ⋈ round_player_freeze_gear — one row per item
    // type). alice outranks bob on value, so each side sorts by value. Two
    // missing-data shapes are seeded deliberately: round 2 has NO row for bob
    // (the whole t side is absent → the pair pads with dashes and its total is
    // the dash), and round 3 has bob's value row with no gear rows (his loadout
    // cell is the dash, never a fabricated item).
    // The C4 and the knife are carried but never shown (the gear table's display
    // filter); B's Zeus shows between the rifle and the grenade (the T order).
    const GEAR = {
      A: [['AK-47', 1], ['Flashbang', 2], ['Kevlar + Helmet', 1], ['Knife', 1], ['C4', 1]],
      B: [['Galil AR', 1], ['Smoke Grenade', 1], ['Zeus x27', 1]],
    };
    const VALUE = { A: 3600, B: 1400 };
    for (const [steam, all] of Object.entries(GEAR)) {
      if (steam === 'B' && r.number === 2) continue;
      // Round 3: bob holds only a knife and the C4, so his loadout is the dash.
      const items = steam === 'B' && r.number === 3 ? [['Knife', 1], ['C4', 1]] : all;
      run(
        'INSERT INTO round_player_freeze_equip (match_id, round, steam_id, side, equip) VALUES (3, ?, ?, ?, ?)',
        r.number, steam, steam === 'A' ? 'ct' : 't', VALUE[steam],
      );
      for (const [item, qty] of items) {
        run(
          'INSERT INTO round_player_freeze_gear (match_id, round, steam_id, item, qty) VALUES (3, ?, ?, ?, ?)',
          r.number, steam, item, qty,
        );
      }
    }
    // A BOT's freeze-end rows: the roster join filters them out (the roster
    // rule — a roster snapshot, not an event record), so the expansion never
    // lists this player however complete its gear is.
    run(
      'INSERT INTO round_player_freeze_equip (match_id, round, steam_id, side, equip) VALUES (3, ?, ?, ?, ?)',
      r.number, 'BOT', 'ct', 5000,
    );
    run(
      'INSERT INTO round_player_freeze_gear (match_id, round, steam_id, item, qty) VALUES (3, ?, ?, ?, ?)',
      r.number, 'BOT', 'AWP', 1,
    );
  });
  let seq = 0;
  for (const p of scoreboard) {
    run('INSERT INTO players (match_id, steam_id, name, side, is_bot) VALUES (3, ?, ?, ?, 0)', p.steamId, p.name, p.side);
    run('INSERT INTO player_stats (match_id, steam_id, name, side, score) VALUES (3, ?, ?, ?, 0)', p.steamId, p.name, p.side);
    for (let k = 0; k < p.kills; k++) {
      seq += 1;
      run("INSERT INTO events (match_id, seq, round, kind, attacker, victim) VALUES (3, ?, 1, 'kill', ?, '')", seq, p.steamId);
      // The stored kill credit the roster and rounds reads count (kill_credit): each fixture kill is a counted kill.
      run('INSERT INTO kill_credit (match_id, seq, counts_as_kill, team_kill, counts_as_death, is_leaver_self_kill, assist_kind) VALUES (3, ?, 1, 0, 0, 0, \'\')', seq);
    }
  }
  run("INSERT INTO teams (match_id, side, name) VALUES (3, 'ct', 'Alpha')");
  run("INSERT INTO teams (match_id, side, name) VALUES (3, 't', 'Beta')");
  // The bot roster row the freeze-end inserts above belong to (is_bot = 1).
  run("INSERT INTO players (match_id, steam_id, name, side, is_bot) VALUES (3, 'BOT', 'botty', 'ct', 1)");
  return db;
}
const dbCache = new Map();
const econDbCached = (countedN, switches) => {
  const key = countedN + ':' + switches;
  if (!dbCache.has(key)) dbCache.set(key, econDb(countedN, switches));
  return dbCache.get(key);
};
const answerSql = (db, sql) => {
  const objs = db.prepare(sql).all();
  return { columns: objs.length ? Object.keys(objs[0]) : [], rows: objs.map((o) => Object.values(o)) };
};

const dataFor = (countedN, switches = 1) => ({
  getMatch: { ...match, sideSwitches: switches },
  getMatchSummary: summary,
  getRounds: [...preMatch, ...counted(countedN)],
  getScoreboard: scoreboard,
  getVoicePresence: null,
  // The warnings page shape ({messages,total} — the fetch-capped
  // window + the honest full count, models.WarningListPage).
  getWarnings: { messages: [], total: 0 },
  getRoundClasses: [],
  // The pinned-column reads (stored-metrics design §5): the canonical
  // stored-value read + the compute-state read. Defaults = the seeded
  // fixed cells' rows (SEED_DEFS above) + the two Economy card seeds
  // (ECON_SEED_DEFS) and no state landed (a fresh ROW renders its value
  // whatever the state map says); an unscripted name resolves [] through
  // the stub, and a section that scripts its own catalog/read replaces
  // both wholesale (the sections below).
  listMetrics: [...SEED_DEFS, ...ECON_SEED_DEFS, ...IDENTITY_SEED_DEFS, DEATHS_DEF, ECON_ROUND_DEF, ...TEAM_ROLE_DEFS, ...ROUND_PANE_DEFS],
  getMetricValuesForMatch: (matchID, ids) => [
    ...seedValues(matchID, ids),
    ...econSeedValues(ids, countedN, switches),
    ...identitySeedValues(ids),
    ...((ids || []).includes(DEATHS_DEF_ID) ? deathsMatchRows(countedN) : []),
    ...teamRoleValues(ids, countedN, switches),
  ],
  getMetricComputeState: [],
  getEconomy: economyRows(countedN),
  // The Economy deaths read is the stored round metric (ruling 41), so the
  // record read is EMPTY here: a view that still read player_round_stats
  // would show dashes and fail the CT/T Deaths cells below.
  getPlayerRounds: [],
  componentQuery: (sql) => answerSql(econDbCached(countedN, switches), sql),
  getMetricValuesForRound: (matchID, round, ids) =>
    (ids || []).includes(ECON_ROUND_DEF_ID) ? econRoundRows(round, countedN) : [],
  getTeamNames: { ct: 'Alpha', t: 'Beta' },
  // The kvstore getter: ABSENT keys answer undefined. (The servicesStub
  // defaults an unscripted service to [] — a present-EMPTY pref — which
  // resolvePins would read verbatim as "pin nothing" and blank the
  // overview card set; order/hidden read the same either way: [] and
  // null both resolve their defaults.) Sections that script prefs (N4's
  // hidden set, w25's shape) override this through their spread.
  getPref: () => undefined,
});

// --- Queries ---------------------------------------------------------------
const rowsOf = (table) => [...table.querySelectorAll('tbody tr')];
const headerTexts = (table) =>
  [...table.querySelectorAll('thead th')].map((th) => th.textContent.trim());
// The Winner cell chip: the `.chip.side` span inside the WINNER column —
// column 3 of the buy-types table (Watch · RD · Winner · …), the one
// table this helper serves. Both tables gained the far-left watch column
// (W3a), so the column index matters; the Rounds tab's own winner chips
// are covered by test/match-rounds.dom.mjs (sections A–C).
// The side chip (CT/T) sits BEFORE the WinnerCell team chip, so the team
// chip is the cell's last .chip, not its first.
const winnerChips = (table, winnerCol) =>
  rowsOf(table)
    .filter((tr) => !tr.classList.contains('econ-why-row'))
    .map((tr) => [...tr.querySelectorAll(`td:nth-child(${winnerCol}) .chip`)].at(-1));
const splitRows = (table) =>
  rowsOf(table).filter((tr) => tr.classList.contains('split-before'));
// Round number of a round row (its first .econ-rd button, else the RD
// cell — children[2] behind the far-left watch column).
const roundOf = (tr) => (tr.querySelector('.econ-rd') || tr.children[2]).textContent.trim();

// Winner cell chip of the round row whose RD reads `n` (rows render in
// stored order; legacy negative rows render too — lookups are BY ROUND
// NUMBER, never by position).
const chipFor = (table, n) => {
  const tr = rowsOf(table).filter((r) => !r.classList.contains('econ-why-row'))
    .find((r) => roundOf(r) === String(n));
  return tr ? tr.querySelector('td:nth-child(4) .chip.side') : null;
};
const rowFor = (table, n) =>
  rowsOf(table).filter((r) => !r.classList.contains('econ-why-row')).find((r) => roundOf(r) === String(n));

console.log('A. Rounds tab: far-left watch column, RD header, side-colored TEAM winner names, split-before');
let root = await showMatch(dataFor(13), { routeTab: 'Rounds' });
// The visible table: pre-mounted tabs (warm-hidden) come first in the DOM and hold their own data tables.
const visibleTable = (r) => [...r.querySelectorAll('.data-table:not(.team-pair-table)')].find((t) => !t.closest('.warm-hidden'));
let table = visibleTable(root);
check('rounds table rendered', !!table);
check(
  'round-number header is Round (RD spelled out; matches Economy)',
  headerTexts(table).includes('Round') && !headerTexts(table).includes('№'),
  JSON.stringify(headerTexts(table)),
);
// The far-left watch column, the ▶ nav, the Winner chips and the separator
// on this tab are covered by test/match-rounds.dom.mjs (sections A–C,
// ruling 42 port: pre-match W/K labels, neutral no-winner chip, era-flip
// winners, split after round 12 on match 9). Dropped here as stale.
console.log('B. legacy rows never shift the boundary (the retired pref is gone — no kv scenario)');
root = await showMatch(dataFor(13), { routeTab: 'Rounds' });
table = visibleTable(root);

console.log('C. Rounds tab: 12 counted rounds → trailing suppression (no line at all)');
root = await showMatch(dataFor(12), { routeTab: 'Rounds' });
table = visibleTable(root);
check('no split-before row exists', splitRows(table).length === 0, JSON.stringify(splitRows(table).map(roundOf)));

// C2 (W3a): the Rounds tab's Class column and its per-side chip pins
// are GONE — the table opens with the far-left watch column instead and
// no longer reads getEconomy at all (the classError alert died with it).
// The shared .cmp-class PALETTE rules themselves STAY in m3a/m3b, and
// the cascade checks below pin them exactly as before (the live chips
// spell the same palette `.econ-cls`; no surface emits `.cmp-class` any
// more — the Rounds tab's Class column, the round-detail header and the
// compare columns that did are all gone).
// jsdom has no cascade — the rules are the pins (same idiom as the
// stylesheet pins below). The palette must live ONCE, cover every key
// through `.cmp-class.<key>`, and leave m3b with no per-class value.
const m3a = readFileSync('public/style-m3a.css', 'utf8');
const m3b = readFileSync('public/style-m3b.css', 'utf8');
const paletteRule = (src, sel) => {
  const i = src.indexOf(sel);
  if (i < 0) return null;
  const open = src.indexOf('{', i);
  if (open < 0) return null;
  const close = src.indexOf('}', open);
  return close < 0 ? null : src.slice(open + 1, close);
};
const PALETTE = {
  full: 'var(--chip-full)',
  force: 'var(--chip-force)',
  eco: 'var(--chip-ok)',
  hero: 'var(--chip-hero)',
  pistol: 'var(--chip-pistol)',
  'anti-eco': 'var(--chip-anti-eco)',
  bonus: 'var(--chip-bonus)',
  unknown: 'var(--muted)',
};
for (const [key, color] of Object.entries(PALETTE)) {
  const body = paletteRule(m3a, `.cmp-class.${key} {`);
  check(
    `palette value for ${key} lives at .econ-cls.${key} / .cmp-class.${key} in m3a`,
    !!body && body.includes(color) && m3a.includes(`.econ-cls.${key},`),
    String(body),
  );
}
check(
  'unknown wears the dashed muted chip border (border-color reset to the .chip default)',
  /border-style:\s*dashed/.test(paletteRule(m3a, '.cmp-class.unknown {') || '') &&
    /border-color:\s*var\(--border\)/.test(paletteRule(m3a, '.cmp-class.unknown {') || ''),
  String(paletteRule(m3a, '.cmp-class.unknown {')),
);
check(
  'cascade: the palette selectors are compound (0,2,0) over m3b flat .cmp-class (0,1,0) — palette wins, load order irrelevant',
  /\.cmp-class\.(full|force|eco|hero|pistol|anti-eco|bonus|unknown)\s*\{/.test(m3a) &&
    /\.cmp-class\s*\{/.test(m3b) &&
    // m3b may carry per-class rules for the light and colorblind chip borders, but only as tokens: no literal colour.
    !/\.cmp-class\.[a-z][^{}]*\{[^}]*(#[0-9a-f]{3,8}\b|rgba?\()/i.test(m3b),
  'm3a palette selector or m3b flat rule missing/overridden',
);

console.log('D. Economy tab: per-round table — Rounds title, CT/T Deaths columns, watch column, RD header, TEAM names, loss pips');
root = await showMatch(dataFor(13), { routeTab: 'Economy' });
// R-SUB: the Economy tab shows one panel per sub-tab; the per-round table is the "Economy rounds" one.
[...root.querySelectorAll('[role="tab"]')].find((b) => b.textContent.trim() === 'Economy rounds')?.click();
await sleep();
table = root.querySelector('.econ-table');
check('per-round table rendered', !!table);
check(
  'economy header reads Round',
  headerTexts(table).includes('Round'),
  JSON.stringify(headerTexts(table)),
);
const chips = winnerChips(table, 3);
check(
  'economy round 1 winner = Beta (its TEAM colour, team-b: Beta finished T; R5), era 0',
  chips[0].classList.contains('team-b') && !chips[0].classList.contains('side') && chips[0].textContent.trim() === 'Beta',
  chips[0].className + ' "' + chips[0].textContent.trim() + '"',
);
check(
  'economy round 13 winner = Alpha (its TEAM colour, team-a: Alpha finished CT; R5)',
  chips[12].classList.contains('team-a') && !chips[12].classList.contains('side') && chips[12].textContent.trim() === 'Alpha',
  chips[12].className + ' "' + chips[12].textContent.trim() + '"',
);
check(
  'economy round 5 (no winner) → neutral bare chip',
  chips[4].classList.contains('none') && chips[4].textContent.trim() === '—',
  chips[4] ? chips[4].textContent.trim() : 'missing',
);
check('yellow pistol pip is gone from the table', !root.querySelector('.econ-pip'));
// The Winner column carries the team chip only (no separate CT/T side chip).
check(
  'the Winner column has no CT or T chip beside the team chip (the neutral dash chip for a round with no winner stays)',
  rowsOf(table).filter((tr) => !tr.classList.contains('econ-why-row')).every((tr) => !tr.querySelector('td:nth-child(3) .chip.side.ct, td:nth-child(3) .chip.side.t')),
);
// The team pairs mirror: the CT column (left) reads right-justified with its parts reversed, the T
// column (right) left-justified; headers carry the same alignment as their columns.
{
  const pairRows = rowsOf(table).filter((tr) => !tr.classList.contains('econ-why-row') && !tr.classList.contains('econ-gear-row'));
  const heads = [...table.querySelectorAll('thead th')];
  check(
    'the pair headers are aligned to their side: CT columns right, T columns left, from Buy to Loss',
    heads.slice(3).map((th) => (th.classList.contains('econ-col-left') ? 'L' : th.classList.contains('econ-col-right') ? 'R' : '-')).join('') === 'LRLRLR',
    heads.slice(3).map((th) => th.className).join(' | '),
  );
  check(
    'every pair cell after Winner carries its side’s alignment class',
    pairRows.every((tr) => [3, 5, 7].every((i) => tr.children[i].classList.contains('econ-col-left')) && [4, 6, 8].every((i) => tr.children[i].classList.contains('econ-col-right'))),
  );
  const buyLeft = pairRows[0]?.children[3];
  const buyRight = pairRows[0]?.children[4];
  check(
    'a buy cell’s parts reverse in the CT column: buy class first, then the side chip (the T column keeps side first)',
    buyLeft?.firstElementChild?.classList.contains('econ-cls') && buyLeft?.lastElementChild?.classList.contains('side') &&
      buyRight?.firstElementChild?.classList.contains('side') && buyRight?.lastElementChild?.classList.contains('econ-cls'),
    `${buyLeft?.innerHTML} | ${buyRight?.innerHTML}`,
  );
}
// W3a: the far-left watch column and the RD cell's return stamp.
check(
  'the buy-types table opens with the far-left watch column (sr-only Watch header + one ghost ▶ per row)',
  headerTexts(table)[0] === 'Watch' &&
    rowsOf(table).filter((tr) => !tr.classList.contains('econ-why-row')).length === 13 &&
    rowsOf(table).every((tr) => tr.querySelector('td:first-child button .codicon-play')),
  JSON.stringify([headerTexts(table)[0], rowsOf(table).length]),
);
{
  globalThis.__nav = [];
  rowsOf(table)[0]
    ?.querySelector('td:first-child button')
    ?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  await sleep();
  const ecoNav = (globalThis.__nav || []).slice();
  check(
    'the row ▶ drills the ROUND-level loop WITH the Economy back origin',
    ecoNav.length === 1 &&
      ecoNav[0].includes('/replay/3?') &&
      ecoNav[0].includes('tick=1000') &&
      ecoNav[0].includes('loop=1000,2999') &&
      ecoNav[0].includes('back=match/3/economy'),
    JSON.stringify(ecoNav),
  );
}
{
  // The last round's ▶ loops to the demo's last tick: the end is -1, never a tick.
  globalThis.__nav = [];
  rowsOf(table).at(-1)
    ?.querySelector('td:first-child button')
    ?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  await sleep();
  const lastNav = (globalThis.__nav || []).slice();
  check(
    'the last round’s ▶ loops from its start to -1 (the demo’s last tick)',
    lastNav.length === 1 && /[?&]loop=\d+,-1(&|$)/.test(lastNav[0]),
    JSON.stringify(lastNav),
  );
}
{
  globalThis.__nav = [];
  rowsOf(table)[0]
    ?.querySelector('.econ-rd')
    ?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  await sleep();
  const rdNav = (globalThis.__nav || []).slice();
  check(
    'the RD cell opens the Rounds tab with that round expanded',
    rdNav.length === 1 && rdNav[0] === '/match/3/rounds/rounds?round=1',
    JSON.stringify(rdNav),
  );
}
// W3a loss-bonus pips: five slots per Loss cell, filled to the team's
// stored bonus in that TEAM's colour (fixture: CT 1400 → one filled, T
// 1900 → two), the exact amount kept in the cell title, and the retired
// `econ-pip` class name never resurrected (checked above).
{
  const trs = rowsOf(table).filter((tr) => !tr.classList.contains('econ-why-row'));
  const ctCell = trs[0]?.children[7];
  const tCell = trs[0]?.children[8];
  const filledOf = (cell, cls) =>
    cell ? [...cell.querySelectorAll('.econ-loss-pip')].filter((p) => p.classList.contains(cls)).length : -1;
  check(
    'Loss cells render five pips, filled to the team’s bonus in the team colours (Alpha team-a 1900 → 2, Beta team-b 1900 → 2; round 1 Alpha held T)',
    !!ctCell &&
      !!tCell &&
      ctCell.querySelectorAll('.econ-loss-pip').length === 5 &&
      tCell.querySelectorAll('.econ-loss-pip').length === 5 &&
      filledOf(ctCell, 'team-a') === 2 &&
      filledOf(tCell, 'team-b') === 2 &&
      filledOf(ctCell, 'team-b') === 0 &&
      filledOf(tCell, 'team-a') === 0,
    `ct=${ctCell?.textContent}/${ctCell?.querySelectorAll('.econ-loss-pip').length} t=${tCell?.textContent}`,
  );
  check(
    'the exact dollar amount stays in the Loss cell title (honesty)',
    ctCell?.getAttribute('title') === '$1,900' && tCell?.getAttribute('title') === '$1,900',
    `${ctCell?.getAttribute('title')} | ${tCell?.getAttribute('title')}`,
  );
  // The mirror: the CT loss pips run from the right edge (pip 1 is last in DOM order, so the
  // filled ones are the last), the T pips from the left.
  const filledIdx = (cell, cls) =>
    cell ? [...cell.querySelectorAll('.econ-loss-pip')].flatMap((p, i) => (p.classList.contains(cls) ? [i] : [])) : null;
  check(
    'the CT loss pips fill from the right edge (the filled ones are last in DOM order), the T pips from the left',
    JSON.stringify(filledIdx(ctCell, 'team-a')) === '[3,4]' && JSON.stringify(filledIdx(tCell, 'team-b')) === '[0,1]',
    `ct=${JSON.stringify(filledIdx(ctCell, 'team-a'))} t=${JSON.stringify(filledIdx(tCell, 'team-b'))}`,
  );
}
check(
  'boundary rides the round-13 row',
  splitRows(table).length === 1 && roundOf(splitRows(table)[0]) === '13',
  JSON.stringify(splitRows(table).map(roundOf)),
);
await econSub(root, 'Economy overview');
// The pistol COLUMN bands are gone from the chart (owner, 2026-12-07), and so is
// the strip buttons' pistol highlight (owner, 2026-12-08).
check(
  'the chart draws no pistol band and the strip highlights no pistol round',
  root.querySelectorAll('.econ-pistol-band').length === 0 &&
    root.querySelectorAll('.econ-strip-cell.pistol').length === 0,
  `bands=${root.querySelectorAll('.econ-pistol-band').length} cells=${root.querySelectorAll('.econ-strip-cell.pistol').length}`,
);

// The panel rename, the column swap, the chip removal and the footer
// cut (owner, 2026-11-18) — plus the death VALUES, hand-computed from
// the playerRoundsFor fixture above: round 1 (sides as finished era 0)
// → alice dies twice ON CT and bob once ON T = 2 / 1; round 13 (after
// the halftime switch) → alice dies twice ON T and bob once ON CT =
// 1 / 2, which is what pins the fold as SIDE-keyed rather than
// player-keyed. The chips removed are THIS panel's inferred markers
// (the two Loss-header badges and the footer badge); the summary
// cards' own provenance badges live in the stat-card region and are
// untouched here.
{
  const panel = table?.closest('section');
  // The Economy rounds sub-tab is one panel, so the sub-tab label ("Rounds") names it and the
  // panel draws no heading of its own (the single-panel rule, 2026-12-13).
  const roundsPane = root.querySelector('[data-tab="Economy"] [data-sub="rounds"]');
  check(
    'the Economy rounds panel draws no heading (its sub-tab label names it)',
    !!table && !!roundsPane && !roundsPane.querySelector('h2'),
    roundsPane ? String(roundsPane.querySelector('h2')?.textContent.trim()) : 'no rounds pane',
  );
  const heads = headerTexts(table);
  check(
    'Equip CT / Equip T were replaced by the two team columns: Alpha Deaths / Beta Deaths',
    heads.includes('Alpha Deaths') &&
      heads.includes('Beta Deaths') &&
      !heads.some((h) => h.startsWith('Equip')),
    JSON.stringify(heads),
  );
  check(
    'no inferred chip renders anywhere in the table (both Loss-header badges gone)',
    !table.querySelector('.badge-inferred'),
    table.querySelector('.badge-inferred')?.outerHTML || '',
  );
  check(
    'the explanatory footer under the table is gone',
    !panel?.querySelector('.econ-table-note') &&
      !panel?.textContent.includes('five rungs from $1400'),
    panel?.querySelector('.econ-table-note')?.textContent || 'no footer',
  );
  // Each death cell: its sr-only number (the value, the same text as the title), and
  // one skull icon per death (aria-hidden, so the number alone is what a screen reader reads).
  const deathCells = (n) => {
    const tr = rowFor(table, n);
    if (!tr) return null;
    return [tr.children[5], tr.children[6]].map((td) => ({
      text: td?.querySelector('.sr-only')?.textContent.trim() ?? null,
      title: td?.getAttribute('title') ?? null,
      skulls: td?.querySelectorAll('.econ-skulls img.econ-skull').length ?? 0,
    }));
  };
  const d1 = deathCells(1);
  // The team columns keep their team across the swap: Alpha's buy cell reads its side that round.
  const sideChipOf = (n, col) => rowFor(table, n)?.children[col]?.querySelector('.chip.side')?.textContent.trim() ?? null;
  check(
    'the Alpha buy column reads T in round 1 and CT in round 13 (the side chip shows the side the team held)',
    sideChipOf(1, 3) === 'T' && sideChipOf(13, 3) === 'CT',
    `${sideChipOf(1, 3)}/${sideChipOf(13, 3)}`,
  );
  check(
    'round 1 deaths by team: Alpha (held T) 1 · Beta (held CT) 2 as sr-only numbers and titles (hand-computed from the per-round player rows)',
    !!d1 && d1[0].text === '1' && d1[0].title === '1' && d1[1].text === '2' && d1[1].title === '2',
    JSON.stringify(d1),
  );
  check(
    'round 1 deaths draw one skull per death: Alpha 1 skull, Beta 2 skulls',
    !!d1 && d1[0].skulls === 1 && d1[1].skulls === 2,
    JSON.stringify(d1),
  );
  // Skulls are team-coded: Alpha's (the CT column) in team-a, Beta's (the T column) in team-b.
  const skullTeams = (n) => {
    const tr = rowFor(table, n);
    return [tr?.children[5], tr?.children[6]].map((td) =>
      [...(td?.querySelectorAll('.econ-skulls .icon-tint') || [])].map((el) => (el.classList.contains('team-a') ? 'a' : el.classList.contains('team-b') ? 'b' : '?')).join(''),
    );
  };
  check(
    'round 1 skulls are team-coded: Alpha’s skulls team-a, Beta’s team-b',
    JSON.stringify(skullTeams(1)) === '["a","bb"]',
    JSON.stringify(skullTeams(1)),
  );
  const d13 = deathCells(13);
  // A real zero is an empty cell: round 2's CT-side deaths are 0 (no text, no skulls, no number).
  const zero = rowFor(table, 2)?.children;
  check(
    'round 2: a real zero reads as an empty cell (no text, no skulls), the other team keeps its skull',
    !!zero && zero[5].textContent.trim() === '' && zero[5].querySelectorAll('img').length === 0 &&
      zero[6].querySelectorAll('.econ-skulls img.econ-skull').length === 1,
    `${JSON.stringify(zero?.[5]?.textContent)} ${JSON.stringify(zero?.[6]?.textContent)}`,
  );
  check(
    'round 13 deaths by team: Alpha (CT after the switch) 1 · Beta (T) 2 — each team keeps its own column across the halftime swap',
    !!d13 && d13[0].text === '1' && d13[1].text === '2' && d13[0].skulls === 1 && d13[1].skulls === 2,
    JSON.stringify(d13),
  );
  const deathTitles = [...table.querySelectorAll('thead th')].filter((th) =>
    /Deaths/.test(th.textContent),
  );
  check(
    'both death headers carry the same hover explaining what is counted',
    deathTitles.length === 2 &&
      deathTitles.every((th) => /Deaths suffered by this team/.test(th.getAttribute('title') || '')),
    JSON.stringify(deathTitles.map((th) => th.getAttribute('title'))),
  );
}

// Open round 12's WHY row: it must stay attached ABOVE the boundary line
// (round row → why row → line → next round row).
console.log('D2. Economy overview cards (CR-042, CR-043, CR-044): one card per buy class plus the verdict rates, computed from the stored rows');
globalThis.__nav = [];
await econSub(root, 'Economy overview');
{
  const sumCards = [...root.querySelectorAll('.econ-summary .stat-cell')];
  const norm = (t) => (t || '').replace(/\s+/g, ' ').trim();
  const val = (i) => norm(sumCards[i]?.querySelector('.stat-value')?.textContent);
  const sub = (i) => norm(sumCards[i]?.querySelector('.stat-sub')?.textContent);
  const ttl = (i) => sumCards[i]?.getAttribute('title') ?? '';
  for (const [i, c] of sumCards.entries()) {
    console.log(`    card${i}: value=${JSON.stringify(val(i))} sub=${JSON.stringify(sub(i))} title=${JSON.stringify(ttl(i).slice(0, 60))}`);
  }
  const labels = sumCards.map((c) => norm(c.querySelector('.field-label')?.textContent).replace(/computed|inferred/g, '').trim());
  check('overview cards: Pistol, Eco, Hero, Force, Full buy, Favorite win %, Underdog win %, Even win %',
    JSON.stringify(labels) === JSON.stringify(['Pistol', 'Eco', 'Hero', 'Force', 'Full buy', 'Favorite win %', 'Underdog win %', 'Even win %']), JSON.stringify(labels));
  // The buy-class cards read the stored team_buy_class_* rows (dim = class). The fixture has no pistol-class
  // round, so the Pistol card shows the no-data slot (the yellow dot, no text) for each team; eco, full and
  // force carry the team values. A dash is never a metric state (owner ruling: no data is the yellow dot).
  check('pistol: the yellow no-data dot for each team (no stored pistol-class rows in this fixture)',
    val(0) === 'Alpha Win % Beta Win %' && sumCards[0]?.querySelectorAll('.pending-dot-nodata').length === 2, val(0));
  check('eco: Alpha 4 of 5 rounds (80%), Beta 6 of 7 (85.7%)',
    val(1) === 'Alpha Win % 80% Beta Win % 85.7%', val(1));
  // Hero: the fixture has no hero-class round, so the card shows the honest no-data slot per team.
  check('hero: the yellow no-data dot for each team (no stored hero-class rows in this fixture)',
    val(2) === 'Alpha Win % Beta Win %' && sumCards[2]?.querySelectorAll('.pending-dot-nodata').length === 2, val(2));
  check('full buy: Alpha 1 of 1 (100%), Beta 1 of 5 (20%)',
    val(4) === 'Alpha Win % 100% Beta Win % 20%', val(4));
  // Force: the stored team_buy_class_win_rate per team (Alpha 0%; Beta has no force rounds, a NULL rate: the yellow dot).
  check('force: Alpha 0% · Beta — as paired bars (the stored team win rate in the class)',
    val(3) === 'Alpha Win % 0% Beta Win %' && sumCards[3]?.querySelectorAll('.pair-fill').length === 2 && sumCards[3]?.querySelectorAll('.pending-dot-nodata').length === 1, val(3));
  // The favourite and underdog rates are split per team (CR3-030): each team's wins in the role over its
  // rounds in the role. Round 1 and 13 are full-buy CT rounds; the halftime switch (sideSwitches=1) puts
  // Beta on the CT side in rounds 1-12 and Alpha in round 13. Round 5 has no winner.
  // Favourite: Alpha won 1 of its 7 (round 13), Beta won 1 of its 5 (round 1). Underdog: Alpha won 4 of 5, Beta 6 of 7.
  check('favorite win rate: each team’s wins as favourite over its favourite rounds (Alpha 1 of 7, Beta 1 of 5)',
    val(5) === 'Alpha Win % 14.3% Beta Win % 20%', val(5) + ' / ' + sub(5));
  check('underdog win rate: each team’s wins as underdog over its underdog rounds (Alpha 4 of 5, Beta 6 of 7)',
    val(6) === 'Alpha Win % 80% Beta Win % 85.7%', val(6) + ' / ' + sub(6));
  check('every overview card is computed (its tooltip carries the Formula); none is inferred',
    sumCards.every((c) => (c.getAttribute('title') || '').includes('Formula:')) && !root.querySelector('.econ-summary .badge-inferred'),
    sumCards.map((c) => c.getAttribute('title')).join(' || '));
}

await econSub(root, 'Economy rounds');
table = root.querySelector('.econ-table');
console.log('E. Economy tab: an open econ-why-row stays above the split-before line');
const whyBtn = rowsOf(table)[11].querySelector('.econ-cls');
check('round 12 has a class chip button', !!whyBtn);
whyBtn.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
await sleep();
let order = rowsOf(table).map((tr) =>
  tr.classList.contains('econ-why-row') ? 'why' : roundOf(tr),
);
const wantOrder = [...Array.from({ length: 12 }, (_, i) => String(i + 1)), 'why', '13'];
check(
  'order: … 11 → 12 → why → 13(split-before)',
  order.join(',') === wantOrder.join(','),
  order.join(','),
);
check(
  'the split-before line sits on the row AFTER the why row',
  rowsOf(table).findIndex((tr) => tr.classList.contains('split-before')) === 13,
  String(rowsOf(table).findIndex((tr) => tr.classList.contains('split-before'))),
);
check(
  'the open why row spans every column (colspan 9 behind the new watch column)',
  rowsOf(table)
    .find((tr) => tr.classList.contains('econ-why-row'))
    ?.querySelector('td')
    ?.getAttribute('colspan') === '9',
  String(
    rowsOf(table).find((tr) => tr.classList.contains('econ-why-row'))?.querySelector('td')?.getAttribute('colspan'),
  ),
);

console.log('E2. Economy rounds: the row expansion — one 6-column gear table, roster rule, one at a time');
{
  const roundRow = (n) =>
    rowsOf(table)
      .filter((tr) => !tr.classList.contains('econ-why-row') && !tr.classList.contains('econ-gear-row'))
      .find((tr) => roundOf(tr) === String(n));
  const openGear = () => rowsOf(table).filter((tr) => tr.classList.contains('econ-gear-row'));
  const click = (el) => el?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  const cells = (tr) => [...tr.querySelectorAll('td')].map((td) => td.textContent.replace(/\s+/g, ' ').trim());

  const r1 = roundRow(1);
  check('round 1 starts collapsed', !!r1 && r1.getAttribute('aria-expanded') === 'false', String(r1?.getAttribute('aria-expanded')));
  click(r1);
  await sleep();
  let gear = openGear();
  check('one gear expansion opens under round 1', gear.length === 1, String(gear.length));
  const cell = gear[0]?.querySelector('td');
  check('the expansion spans every column (colspan 9)', cell?.getAttribute('colspan') === '9', String(cell?.getAttribute('colspan')));
  const nt = gear[0]?.querySelector('table.econ-gear');
  check('the gear table is a data-table carrying its own econ-gear class', !!nt && nt.classList.contains('data-table'), String(nt?.className));
  const heads = nt ? [...nt.querySelectorAll('thead th')].map((th) => th.textContent.trim()) : [];
  check(
    'six headers: team · Value · Loadout · Loadout · Value · team',
    heads.length === 6 && heads[1] === 'Value' && heads[2] === 'Loadout' && heads[3] === 'Loadout' && heads[4] === 'Value',
    JSON.stringify(heads),
  );
  check('the outer headers are the two team names', [heads[0], heads[5]].sort().join(',') === 'Alpha,Beta', JSON.stringify([heads[0], heads[5]]));

  const body = nt ? [...nt.tBodies[0].rows] : [];
  // The bot's row is shown (ruling 6B: the bot is in the side total), so the CT side has two rows.
  check('two paired rows (CT: botty, alice) + the totals row', body.length === 3, String(body.length));
  const p1 = cells(body[0] || document.createElement('tr'));
  // Round 1 (sideSwitches=1, era 0): Alpha finished CT and held T; Beta held CT. The columns
  // are teams, so the left column is Alpha (bob, T, $1,400) and the right is Beta (alice, CT, $3,600).
  check(
    'row 1 pairs bob (Alpha, held T) against botty (Beta, held CT, the CT side’s first row by equipment), each with his or her own equipment value',
    p1.length === 6 && p1[0] === 'bob' && p1[5] === 'botty' && p1[1] === '$1,400' && p1[4] === '$5,000',
    JSON.stringify(p1),
  );
  const aliceRow = cells(body[1] || document.createElement('tr'));
  check(
    'row 2 pairs the empty T side against alice (Beta, CT, $3,600)',
    aliceRow.length === 6 && aliceRow[0] === '—' && aliceRow[5] === 'alice' && aliceRow[4] === '$3,600',
    JSON.stringify(aliceRow),
  );
  check(
    'the gear names carry their team colour: Alpha’s column team-a, Beta’s team-b',
    body[0]?.querySelector('td button.name-link')?.classList.contains('team-a') === true &&
      [...body[0]?.querySelectorAll('td button.name-link') || []].at(-1)?.classList.contains('team-b') === true,
    JSON.stringify([...body[0]?.querySelectorAll('td button.name-link') || []].map((b) => b.className)),
  );
  // The CT loadout is the reverse of the canonical order (the midline end is the primary):
  // utility, armor, primary, left to right; the knife and the C4 are never shown.
  const itemsOf = (cell) => [...(cell?.querySelectorAll('.gear-item') || [])].map((el) => el.textContent.replace(/\s+/g, ' ').trim());
  const ctCell = body[0]?.querySelectorAll('td')[2];
  const aliceCell = body[1]?.querySelectorAll('td')[3];
  const ctItems = itemsOf(ctCell);
  const tItems = itemsOf(aliceCell);
  // Loadout icons take the side the team held in round 1: Alpha (left) held T, Beta (right) held CT.
  const tinted = (cell, side) => [...(cell?.querySelectorAll('.icon-tint') || [])].filter((el) => el.classList.contains(side)).length;
  check(
    'loadout icons are side-tinted by the side the player’s team held: the left (T) loadout in side-t, the right (CT) in side-ct',
    tinted(ctCell, 'side-t') === 1 && tinted(ctCell, 'side-ct') === 0 && tinted(aliceCell, 'side-ct') === 1 && tinted(aliceCell, 'side-t') === 0,
    `${tinted(ctCell, 'side-t')}/${tinted(ctCell, 'side-ct')}/${tinted(aliceCell, 'side-ct')}/${tinted(aliceCell, 'side-t')}`,
  );
  // Two lines per loadout: the guns and armour first, the rest (grenades, kit, Zeus) under them.
  // The left column reads right to left from the midline: bob's utility and Zeus sit left of his primary.
  check(
    'bob (left, Alpha) loadout: the primary alone on line one, Zeus and utility under it, reading from the midline',
    ctItems.length === 3 && ctItems[0].includes('Galil AR') && ctItems[1].includes('Smoke Grenade') && ctItems[2].includes('Zeus x27') &&
      ctCell?.querySelectorAll('.gear-line').length === 2 &&
      ctCell?.querySelectorAll('.gear-line')[0]?.querySelectorAll('.gear-item').length === 1,
    JSON.stringify(ctItems),
  );
  check(
    'alice (right, Beta) loadout: the primary and armour on line one, the grenades under them',
    tItems.length === 3 && tItems[0].includes('AK-47') && tItems[1].includes('Kevlar + Helmet') && tItems[2].includes('Flashbang') && tItems[2].includes('×2') &&
      aliceCell?.querySelectorAll('.gear-line')[0]?.querySelectorAll('.gear-item').length === 2 &&
      aliceCell?.querySelectorAll('.gear-line')[1]?.querySelectorAll('.gear-item').length === 1,
    JSON.stringify(tItems),
  );
  check(
    'the knife and the C4 are absent from the gear table',
    !nt.textContent.includes('Knife') && !nt.textContent.includes('C4'),
    (nt.textContent || '').replace(/\s+/g, ' ').slice(0, 200),
  );
  check(
    'the midline split is the loadout pair: each side has its three columns, headers included',
    ['econ-gear-ct', 'econ-gear-ct', 'econ-gear-ct', 'econ-gear-t', 'econ-gear-t', 'econ-gear-t'].every((c, i) => nt.querySelectorAll('thead th')[i]?.classList.contains(c)),
    '',
  );
  check(
    'the player names are the shared name-link button (btn ghost small name-link, as the match tables), one per side',
    nt.querySelectorAll('button.btn.ghost.small.name-link').length === 3,
    String(nt.querySelectorAll('button.name-link').length),
  );
  const tot = cells(body[2] || document.createElement('tr'));
  // The side totals are the stored round_economy.equip_value (round 1: Alpha's T side 3800, Beta's CT side 4000),
  // not the sum of the shown rows (which would be 1400 and 8600 with the bot's row).
  check(
    'the totals row: -, team total, -, -, team total, -',
    tot.length === 6 && tot[0] === '—Team total' && tot[1] === '$3,800' && tot[2] === '—' && tot[3] === '—' && tot[4] === '$4,000' && tot[5] === '—',
    JSON.stringify(tot),
  );
  check(
    'the bot’s row is in the gear table (ruling 6B: bots are in the side totals)',
    gear[0] && gear[0].textContent.includes('botty') && gear[0].textContent.includes('AWP'),
    (gear[0]?.textContent || '').replace(/\s+/g, ' ').slice(0, 200),
  );
  check('round 1 reports expanded', r1.getAttribute('aria-expanded') === 'true', String(r1?.getAttribute('aria-expanded')));

  // One at a time (rowexpand.js): opening another row collapses this one.
  const r3 = roundRow(3);
  click(r3);
  await sleep();
  gear = openGear();
  check(
    'opening round 3 collapses round 1 (ONE expanded row at a time)',
    gear.length === 1 && r1.getAttribute('aria-expanded') === 'false' && r3.getAttribute('aria-expanded') === 'true',
    `${gear.length}/${r1.getAttribute('aria-expanded')}/${r3.getAttribute('aria-expanded')}`,
  );
  const tableOf = (g) => g?.querySelector('table.econ-gear');
  const rowsOfTable = (g) => {
    const t = tableOf(g);
    return t && t.tBodies[0] ? [...t.tBodies[0].rows] : [];
  };
  const p3 = cells(rowsOfTable(gear[0])[0] || document.createElement('tr'));
  check(
    'round 3: bob keeps his value; a loadout of only a knife and the C4 is the dash with no line drawn (never a fabricated item)',
    p3[2] === '—' && p3[1] === '$1,400' && rowsOfTable(gear[0])[0]?.children[2]?.querySelectorAll('.gear-line').length === 0,
    JSON.stringify(p3),
  );

  // Round 2: the whole t side is absent → the pair pads with dashes and the
  // side total is the dash, never $0.
  click(roundRow(2));
  await sleep();
  gear = openGear();
  const body2 = rowsOfTable(gear[0]);
  const pad = cells(body2[0] || document.createElement('tr'));
  const tot2 = cells(body2[body2.length - 1] || document.createElement('tr'));
  check(
    'round 2 pads the absent side (Alpha held T and is missing) with the dash cells',
    pad.length === 6 && pad[0] === '—' && pad[1] === '—' && pad[2] === '—' && pad[4] === '$5,000',
    JSON.stringify(pad),
  );
  check('…and its total is the stored round_economy value (T 3900), never a sum of the rows', tot2[1] === '$3,900' && tot2[4] === '$4,100', JSON.stringify(tot2));

  click(roundRow(2));
  await sleep();
  check('clicking the open row collapses it', openGear().length === 0, String(openGear().length));
}

await econSub(root, 'Economy overview');
console.log('F. EconCurve: one path per team per MONEY era — gaps at resets, one side color each');
const paths = [...root.querySelectorAll('.econ-line')];
check('13 rows × one money reset → 2 teams × 2 eras = 4 paths', paths.length === 4, String(paths.length));
// The stroke is the TEAM colour (owner ruling R5): team-ct (team-a) keeps one colour across both eras.
const sides = paths.map((p) => (p.classList.contains('team-a') ? 'ct' : p.classList.contains('team-b') ? 't' : '?'));
check(
  'stroke team classes: team-ct is team-a in both eras; team-t is team-b in both eras',
  JSON.stringify(sides) === JSON.stringify(['ct', 'ct', 't', 't']),
  JSON.stringify(sides),
);
check('both team lines are solid: no dashed (loser) stroke on any path (CR-041)',
  paths.every((p) => !p.classList.contains('loser')),
  paths.map((p) => p.getAttribute('class')).join(' | '),
);
// GAP geometry: the money reset at index 12 (round 13) splits the rows
// into two segments with NO shared point — each ends on its own last
// column center, the next starts one column pitch later, so the line is
// never drawn across the reset. W and the row count are EconCurve's own
// chart constants for this fixture (viewBox 1000 wide, 13 rows).
const coord = (tok) => tok.replace(/^[ML]/, '');
const tokens = (p) => p.getAttribute('d').trim().split(/\s+/);
const W = 1000;
const NROWS = 13;
const xAt = (i) => ((i + 0.5) / NROWS) * W; // the column CENTER of row i
const xsOf = (p) => tokens(p).map((t) => Number(coord(t).split(',')[0]));
const seg1 = tokens(paths[0]);
const seg2 = tokens(paths[1]);
check(
  'team-ct: seg1 = rows 1-12 (12 pts), seg2 = the lone row 13 as a DOT (M + zero-length L)',
  seg1.length === 12 &&
    seg2.length === 2 &&
    coord(seg2[0]) === coord(seg2[1]) &&
    seg2[0].startsWith('M') &&
    seg2[1].startsWith('L'),
  `seg1=${seg1.length} pts, seg2=${seg2.join(' ')}`,
);
check(
  'team-ct: a GAP, not a shared point — round 12 ends seg1, round 13 opens seg2',
  Math.abs(Math.max(...xsOf(paths[0])) - xAt(11)) < 0.05 &&
    Math.abs(Math.min(...xsOf(paths[1])) - xAt(12)) < 0.05 &&
    Math.max(...xsOf(paths[0])) < Math.min(...xsOf(paths[1])) &&
    coord(seg1.at(-1)) !== coord(seg2[0]),
  `max0=${Math.max(...xsOf(paths[0]))} min1=${Math.min(...xsOf(paths[1]))} xAt(11)=${xAt(11)} xAt(12)=${xAt(12)}`,
);
check(
  'team-t: same gap + lone-row dot (12 + 2 tokens, no shared point)',
  tokens(paths[2]).length === 12 &&
    tokens(paths[3]).length === 2 &&
    coord(tokens(paths[3])[0]) === coord(tokens(paths[3])[1]) &&
    Math.max(...xsOf(paths[2])) < Math.min(...xsOf(paths[3])) &&
    coord(tokens(paths[2]).at(-1)) !== coord(tokens(paths[3])[0]),
  `seg1=${tokens(paths[2]).length} pts, seg2=${tokens(paths[3]).join(' ')}`,
);
check(
  'legend keeps the two identity-colored items (Alpha, Beta)',
  [...root.querySelectorAll('.econ-legend-item')].map((e) => e.textContent.trim()).join(',') === 'Alpha,Beta',
  [...root.querySelectorAll('.econ-legend-item')].map((e) => e.textContent.trim()).join(','),
);
check(
  'legend hint text (solid = match winner …) is gone',
  !root.textContent.includes('solid = match winner') &&
    !root.textContent.includes('match winner undecided'),
);
// The curve's round buttons deep-link THIS table's expansion: the economy
// rounds sub-tab with ?round=N (the reroute off the Rounds tab's round detail).
{
  globalThis.__nav = [];
  root.querySelectorAll('.econ-hit')[0]?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  await sleep();
  const hitNav = (globalThis.__nav || []).slice();
  check(
    'the curve hit-rect opens the economy rounds sub-tab with that round expanded',
    hitNav.length === 1 && hitNav[0] === '/match/3/economy/rounds?round=1',
    JSON.stringify(hitNav),
  );
}
{
  globalThis.__nav = [];
  root.querySelectorAll('.econ-strip-cell')[0]?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  await sleep();
  const stripNav = (globalThis.__nav || []).slice();
  check(
    'the winner-strip button opens the economy rounds sub-tab with that round expanded',
    stripNav.length === 1 && stripNav[0] === '/match/3/economy/rounds?round=1',
    JSON.stringify(stripNav),
  );
}

console.log('F2. EconCurve n=28 (golden nuke shape, sideSwitches=2): resets-only boundaries');
// Remount the Economy tab with 28 counted rows and TWO recorded side
// switches (flips at indexes 12 and 27): the money resets are
// [12, 24, 27] — a strict superset — so the row structure is
// 1-12 | 13-24 | 25-27 | 28: the round-25 gap carries NO side switch
// (same class both sides), the round-28 gap does.
root = await showMatch(dataFor(28, 2), { routeTab: 'Economy' });
const paths28 = [...root.querySelectorAll('.econ-line')];
check('28 rows × 4 money resets → 2 teams × 4 eras = 8 paths', paths28.length === 8, String(paths28.length));
// The team colour (owner ruling R5): each team keeps one colour in every money era, sides ignored.
const cls28 = (p) => (p.classList.contains('team-a') ? 'ct' : p.classList.contains('team-b') ? 't' : '?');
const classes28 = paths28.map(cls28);
check(
  "team classes: team-ct ×4 eras = team-a, team-t ×4 eras = team-b",
  JSON.stringify(classes28) === JSON.stringify(['ct', 'ct', 'ct', 'ct', 't', 't', 't', 't']),
  JSON.stringify(classes28),
);
check(
  'round-25 boundary: SAME class on both sides (the gap is a reset only)',
  classes28[1] === classes28[2],
  `${classes28[1]} vs ${classes28[2]}`,
);
check(
  'round-28 boundary: the class stays the team colour across the side switch (the gap is the reset)',
  classes28[2] === classes28[3],
  `${classes28[2]} vs ${classes28[3]}`,
);
const counts28 = paths28.slice(0, 4).map((p) => tokens(p).length);
const counts28t = paths28.slice(4, 8).map((p) => tokens(p).length);
check(
  'segment structure …1-12 | 13-24 | 25-27 | 28 (token counts 12,12,3,2 per team)',
  JSON.stringify(counts28) === JSON.stringify([12, 12, 3, 2]) &&
    JSON.stringify(counts28t) === JSON.stringify([12, 12, 3, 2]),
  `ct=${JSON.stringify(counts28)} t=${JSON.stringify(counts28t)}`,
);
check(
  'every adjacent pair is a strictly increasing gap (the line never crosses a reset)',
  paths28.slice(0, 4).every((p, i, a) => i === 0 || Math.max(...xsOf(a[i - 1])) < Math.min(...xsOf(p))) &&
    paths28.slice(4, 8).every((p, i, a) => i === 0 || Math.max(...xsOf(a[i - 1])) < Math.min(...xsOf(p))),
);
check(
  'the lone round-28 segment paints as a dot (M + zero-length L)',
  tokens(paths28[3]).length === 2 &&
    coord(tokens(paths28[3])[0]) === coord(tokens(paths28[3])[1]) &&
    tokens(paths28[3])[0].startsWith('M'),
  tokens(paths28[3]).join(' '),
);
check(
  'every segment of both teams is solid (no loser dash; team identity is the colour, CR-041)',
  paths28.every((p) => !p.classList.contains('loser')),
  paths28.map((p) => p.getAttribute('class')).join(' | '),
);

console.log('G. style pin: replay opts OUT of the .view 1400px cap (source pin — jsdom has no layout)');
// The app-dock.dom.mjs precedent: jsdom has no layout, so the rule IS
// the pin. Reads the stylesheet from frontend/ (the driver's cwd).
const css = readFileSync('public/style.css', 'utf8');
const ruleBody = (sel) => {
  const i = css.indexOf(sel);
  if (i < 0) return null;
  const open = css.indexOf('{', i);
  if (open < 0) return null;
  const close = css.indexOf('}', open);
  return close < 0 ? null : css.slice(open + 1, close);
};
const baseView = ruleBody('\n.view {');
check(
  'the shared .view cap stays for every other view (1400px centered)',
  !!baseView && /max-width:\s*1400px/.test(baseView) && /margin:\s*0 auto/.test(baseView),
  baseView ? baseView.trim() : '.view rule not found',
);
const replayView = ruleBody('\n.replay-view {');
check(
  '.replay-view carries max-width: none (the one exemption, same rule as its row layout)',
  !!replayView && /max-width:\s*none/.test(replayView) && /height:\s*calc\(100vh - 32px\)/.test(replayView),
  replayView ? replayView.trim() : '.replay-view rule not found',
);
const miniView = ruleBody('.rp-keepalive-mini .replay-view {');
check(
  'the dock override still fixes the collapsed panel (mini height var, 220px floor / 100% / margin 0)',
  !!miniView &&
    /height:\s*var\(--rp-mini-h,\s*220px\)/.test(miniView) &&
    /width:\s*100%/.test(miniView) &&
    /margin:\s*0/.test(miniView),
  miniView ? miniView.trim() : 'dock rule not found',
);
check(
  'the dock wrapper still fixes the sized box the 100% resolves against (mini width var, 320px floor)',
  /width:\s*var\(--rp-mini-w,\s*320px\)/.test(ruleBody('.rp-keepalive.rp-keepalive-mini {') || ''),
  'no width:var(--rp-mini-w, 320px) on .rp-keepalive.rp-keepalive-mini',
);
const mediaBlock = /@media \(max-width: 1000px\) \{[\s\S]*?\.replay-view \{[^}]*\}/.exec(css);
check(
  'the ≤1000px media rule still flips .replay-view to a column',
  !!mediaBlock && /flex-direction:\s*column/.test(mediaBlock[0]),
  mediaBlock ? mediaBlock[0] : 'media block not found',
);
check(
  'the nested-.view margin rule is untouched',
  /margin-inline:\s*0/.test(ruleBody('\n.view > .view {') || ''),
  '.view > .view rule not found or changed',
);

console.log("H. Match header: Watch replay is the row's FAR-LEFT cell, first-half copy cut, header ? follows the active tab");
root = await showMatch(dataFor(13), { routeTab: 'Rounds' });
const sub = root.querySelector('.match-sub');
check('the header meta row renders', !!sub, 'no .match-sub');
const firstCell = sub?.children[0];
check(
  "Watch replay is the row's FIRST element (details follow to its right)",
  !!firstCell && firstCell.classList.contains('match-replay') && [...sub.children].indexOf(firstCell) === 0,
  sub ? [...sub.children].map((c) => c.className || c.tagName).join(' | ') : 'no .match-sub',
);
const subText = (sub?.textContent || '').replace(/\s+/g, ' ').trim();
check(
  'the details text follows the button (map reads AFTER "Watch replay")',
  subText.indexOf('Watch replay') >= 0 && subText.indexOf('de_mirage') > subText.indexOf('Watch replay'),
  subText.slice(0, 160),
);
check(
  'the button STAYS LABELED with the play glyph (it launches at no tick)',
  !!firstCell && /Watch replay/.test(firstCell.textContent) && !!firstCell.querySelector('.codicon-play'),
  firstCell?.textContent,
);
check('"first half" is gone from the details line', !/first half/i.test(subText), subText.slice(0, 160));
check(
  'the remaining facts survive (map · duration · patch · status)',
  subText.includes('de_mirage') && subText.includes('40m00s') && subText.includes('patch 1.40.8.9') && !!sub.querySelector('.status, .chip'),
  subText.slice(0, 200),
);
// The header `?` (help-buttons wave, 2026-11-15): ONE button in the
// Match header (right of the map logo), targeting the section of the
// ACTIVE tab — MATCH_TAB_SECTIONS in lib/router.js, the very table
// docslockstep.test.js pins against the registered guide, so the
// button's target and the documented coverage are one spelling.
const hdr = root.querySelector('.match-header');
const help = hdr?.querySelector(':scope > button[aria-label="Help for this view"]');
check(
  'the ? is the header’s LAST element, right of the map logo, with the shared labels + question glyph',
  !!help && hdr.lastElementChild === help &&
    !!hdr.querySelector(':scope > .match-logo') &&
    help.getAttribute('title') === 'Help for this view' &&
    help.classList.contains('btn') && !!help.querySelector('.codicon-question'),
  hdr ? [...hdr.children].map((c) => c.className || c.tagName).join(' | ') : 'no header',
);
// The nine MATCH_TABS (router.js), each with its MATCH_TAB_SECTIONS target:
// the shell tabs → understanding-a-match, the analysis tabs
// (Economy, Combat, Utility, Positioning, Aim) →
// match-analysis, Reports → reports. Heatmaps is a sub-section of
// Positioning, not a tab; Weapons is an Aim sub-tab, not a tab.
const TAB_TARGETS = {
  Overview: 'understanding-a-match',
  Scoreboard: 'understanding-a-match',
  Rounds: 'understanding-a-match',
  Economy: 'match-analysis',
  Combat: 'match-analysis',
  Utility: 'match-analysis',
  Positioning: 'match-analysis',
  Aim: 'match-analysis',
  Reports: 'reports',
};
const docsBefore = (globalThis.__docs || []).length;
const tabWalk = [];
for (const [t, want] of Object.entries(TAB_TARGETS)) {
  const tabBtn = [...root.querySelectorAll('nav.tabs .tab')].find((b) => b.textContent.trim() === t);
  if (!tabBtn) {
    tabWalk.push(`${t}→NO TAB BUTTON`);
    continue;
  }
  tabBtn.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  await sleep();
  const b = root.querySelector('.match-header > button[aria-label="Help for this view"]');
  if (!b) {
    tabWalk.push(`${t}→NO ?`);
    continue;
  }
  b.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  await sleep();
  tabWalk.push(`${t}→${(globalThis.__docs || []).at(-1)}`);
}
check(
  'every tab’s ? targets its OWN guide section (the per-tab map, all nine tabs)',
  tabWalk.join(' | ') === Object.entries(TAB_TARGETS).map(([t, s]) => `${t}→${s}`).join(' | '),
  tabWalk.join(' | '),
);
check(
  'the walk fired exactly one openDocs call per tab (the ? is the only opener)',
  (globalThis.__docs || []).length - docsBefore === Object.keys(TAB_TARGETS).length,
  `+${(globalThis.__docs || []).length - docsBefore}`,
);
// Source pins (jsdom applies no CSS): the component-scoped override that
// zeroes the global .match-replay auto-margin (which parks it RIGHT), and
// the removed half-score wiring.
const matchSrc = readFileSync('src/lib/views/Match.svelte', 'utf8');
check(
  'component-scoped style zeroes the auto-margin (the button parks LEFT)',
  /\.match-sub\s+\.match-replay\s*\{[^}]*margin-left:\s*0/.test(matchSrc),
  'no .match-sub .match-replay { margin-left: 0 } rule in Match.svelte',
);
check(
  'the half-score wiring is fully gone (no dead halfScore/displayHalfScore)',
  !matchSrc.includes('halfScore') && !matchSrc.includes('displayHalfScore'),
  '',
);
// The loading lines in Match: the body is a LoadBox (the shared shell
// draws the spinner). The warnings panel is progressive now (Match.svelte
// reads its warnings as a slot): it draws its pending marker in place while
// the list is in flight, not a LoadBox hold. Source pins over the view; the
// widget itself is pinned mounted in library.dom.mjs Section G.
check(
  'Match’s body is a LoadBox; the warnings panel draws its pending marker in place; no inline spinner is left',
  (matchSrc.match(/<StatusChip block detail="Loading…" \/>/g) || []).length === 0 &&
    /warnings == null\}[\s\S]{0,200}<PendingDot/.test(matchSrc) &&
    /<LoadBox [^>]*name="view:match"/.test(matchSrc) &&
    !/role="status">Loading…<\/p>/.test(matchSrc),
  String((matchSrc.match(/<StatusChip block detail="Loading…" \/>/g) || []).length),
);

// ---------------------------------------------------------------------------
// Section I: every error indication in the Match view tree is dismissible
// IN PLACE (PRODUCT.md "### Defaults": an error may gate an action, but the
// user must always be able to clear it without navigating elsewhere). The
// ✕ is the canonical idiom (Match's import-warnings panel): a `btn small`
// with `codicon-close` INSIDE the `p.error[role="alert"]`, clearing the
// state variable. Each sub-check asserts the view stays mounted (its own
// content still rendered) and no navigation happened.
console.log('I. error dismissals: Match top-level, Economy');
const clickEl = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
// A visible alert: an alert in a pre-mounted hidden tab (warm-hidden) is not on screen, so it is not the Economy's.
const visibleAlerts = (r) => [...r.querySelectorAll('p.error[role="alert"]')].filter((p) => !p.closest('.warm-hidden'));
const alertP = (r, needle) => visibleAlerts(r).find((p) => p.textContent.includes(needle));
const dismissInPlace = async (r, needle, stillThere) => {
  const p = alertP(r, needle);
  if (!p) return { found: false, detail: 'no alert with "' + needle + '"' };
  const navBefore = (globalThis.__nav || []).length;
  const btn = p.querySelector('button.btn.small .codicon-close')?.closest('button');
  if (!btn) return { found: true, detail: 'no .btn.small dismiss inside the alert' };
  clickEl(btn);
  await sleep();
  const gone = !alertP(r, needle);
  const mounted = stillThere(r);
  const noNav = (globalThis.__nav || []).length === navBefore;
  return { found: true, gone, mounted, noNav, detail: '' };
};

// (a) Match's TOP-LEVEL error: the warnings read fails after the header
// has landed (match.warningsCount > 0 → the warnings effect runs), so the
// header proves the view is still mounted when the ✕ clears the message.
{
  const d = {
    ...dataFor(13),
    getMatch: { ...match, warningsCount: 1 },
    getWarnings: new Error('warnings backend down'),
  };
  root = await showMatch(d, { routeTab: 'Rounds' });
  const p = alertP(root, 'warnings backend down');
  check('top-level failure renders the alert with its message', !!p, 'no top-level alert');
  check('the ✕ rides INSIDE the alert', !!p?.querySelector('button.btn.small .codicon-close'), p ? p.innerHTML.slice(0, 160) : '');
  check('the match header is still rendered (nothing unmounted)', !!root.querySelector('.match-sub'), '');
  const res = await dismissInPlace(root, 'warnings backend down', (r) => !!r.querySelector('.match-sub'));
  check(
    '✕ clears the top-level error in place (header intact, no navigation)',
    res.gone && res.mounted && res.noNav,
    JSON.stringify(res),
  );
}

// (c) The Economy TAB's own error (Economy.svelte) — its fetch has no
// in-view re-trigger, so the ✕ is its dismissal. (The Rounds tab's
// classError alert died with its Class column in W3a — the tab no
// longer reads getEconomy at all, so there is nothing to fail.)
{
  const d = { ...dataFor(13), componentQuery: new Error('eco backend down') };
  root = await showMatch(d, { routeTab: 'Economy' });
  const p = alertP(root, 'eco backend down');
  check('Economy failure renders its own alert', !!p, 'no Economy alert');
  check('the ✕ rides INSIDE the Economy alert', !!p?.querySelector('button.btn.small .codicon-close'), '');
  // Two of the Economy's child panels fail to resolve and each shows its own
  // alert with its own ✕ (ChildFrame). Each ✕ clears its own panel in place,
  // so dismiss every alert the failure raised, one click at a time.
  const needle = 'eco backend down';
  const alertCount = visibleAlerts(root).filter((p) => p.textContent.includes(needle)).length;
  const results = [];
  for (let i = 0; i < alertCount; i++) {
    results.push(await dismissInPlace(root, needle, (r) => !!r.querySelector('.econ-view')));
  }
  const res = {
    alerts: results.length,
    gone: !alertP(root, needle),
    mounted: results.length > 0 && results.every((x) => x.mounted),
    noNav: results.every((x) => x.noNav),
    detail: results.find((x) => x.detail)?.detail || '',
  };
  check('✕ clears the Economy error in place (its head row intact)', res.gone && res.mounted && res.noNav, JSON.stringify(res));
}

// ---------------------------------------------------------------------------
// Section Q: the import-warnings panel's RENDER CAP. The list renders at
// most WARNINGS_RENDER_CAP (200) <li> whatever a fetch hands it (the
// belt-and-braces twin of the store's fetch cap — store.WarningsFetchLimit,
// same value), and the cap line states the TRUE remainder (total − shown)
// so a huge parse is never a silent truncation (the 170k-warning demo
// froze this view on 170k <li> nodes). The panel only opens for a match
// whose warningsCount > 0 (the content guard upstream), so each fixture
// scripts both the match and the page.
console.log('Q. import-warnings render cap: bounded <li> count + honest "and {n} more" line');
{
  const capLine = (r) =>
    [...r.querySelectorAll('.warnings-panel p.muted')]
      .map((p) => p.textContent.trim())
      .find((t) => t.startsWith('and ')) ?? '';

  // (a) Over the cap: the caller passes MORE rows than the fetch
  // contract allows (300) and a total far beyond the window — exactly
  // the cap's rows render, and the line carries the honest remainder.
  const total = 170894;
  root = await showMatch(
    {
      ...dataFor(13),
      getMatch: { ...match, warningsCount: total },
      getWarnings: { messages: Array.from({ length: 300 }, (_, i) => `flood warning ${i}`), total },
    },
    { routeTab: 'Rounds' },
  );
  await sleep();
  const floodLis = root.querySelectorAll('.warnings-panel li');
  check(
    'over the cap: exactly 200 <li> render (never the caller’s 300)',
    floodLis.length === 200,
    String(floodLis.length),
  );
  const more = capLine(root);
  check(
    'over the cap: the cap line states the TRUE remainder (total − shown)',
    more === 'and 170,694 more',
    more || 'no cap line',
  );

  // (b) At/under the fetch cap: every row renders and NO cap line —
  // there is no remainder to state (nothing hidden, nothing invented).
  const few = ['first warning', 'second warning', 'third warning'];
  root = await showMatch(
    {
      ...dataFor(13),
      getMatch: { ...match, warningsCount: 3 },
      getWarnings: { messages: few, total: 3 },
    },
    { routeTab: 'Rounds' },
  );
  await sleep();
  const fewLis = [...root.querySelectorAll('.warnings-panel li')].map((li) => li.textContent);
  check(
    'under the cap: every row renders, in order',
    fewLis.length === 3 && fewLis[0] === 'first warning' && fewLis[2] === 'third warning',
    JSON.stringify(fewLis),
  );
  check('under the cap: NO cap line (no remainder to state)', capLine(root) === '', capLine(root));

  // (c) The loading leg is untouched by the cap: while the capped fetch
  // is in flight (warnings == null) the panel holds the Loading chip;
  // the content guard upstream means content-less matches never reach
  // this view at all.
  root = await showMatch(
    {
      ...dataFor(13),
      getMatch: { ...match, warningsCount: 1 },
      getWarnings: () => new Promise(() => {}), // in flight for the whole mount
    },
    { routeTab: 'Rounds' },
  );
  // Progressive (Match.svelte): the warnings panel draws its pending marker while the capped fetch is in flight.
  const warnPending = root.querySelector('.warnings-panel .pending-dot');
  check(
    'loading leg: the warnings panel shows its pending marker while the capped fetch is in flight',
    !!warnPending && !root.querySelector('.warnings-panel.load-busy'),
    warnPending ? 'marker present but panel busy' : 'no pending marker inside the warnings panel',
  );
}

// ---------------------------------------------------------------------------
// Section S: the death columns' honest fallback (ruling 41): the stored
// round metric has no rows for the match (not analyzed / no side samples),
// or only NULL values → BOTH cells read the dash, never a fabricated 0 —
// the same absence-is-unknown rule the rest of the view applies.
console.log('S. per-round death columns: no stored round rows (or NULL values) → the honest dash, never 0');
{
  // The variants replace the match's stored side deaths only (the rest of the economy stays as the fixture has it).
  const baseDataFor13 = dataFor(13);
  for (const [label, deathRows] of [
    ['no stored round rows', () => []],
    [
      'NULL stored values',
      () =>
        Array.from({ length: 13 }, (_, i) => i + 1).flatMap((round) => [
          { metricId: DEATHS_DEF_ID, subjectKey: 'ct', dim: String(round), value: null, valueKey: '' },
          { metricId: DEATHS_DEF_ID, subjectKey: 't', dim: String(round), value: null, valueKey: '' },
        ]),
    ],
  ]) {
    const withDeaths = {
      ...baseDataFor13,
      getMetricValuesForMatch: (matchID, ids) => [
        ...baseDataFor13.getMetricValuesForMatch(matchID, ids).filter((r) => r.metricId !== DEATHS_DEF_ID),
        ...((ids || []).includes(DEATHS_DEF_ID) ? deathRows() : []),
      ],
    };
    root = await showMatch(withDeaths, { routeTab: 'Economy' });
    await econSub(root, 'Economy rounds');
    const tableS = root.querySelector('.econ-table');
    const trS = tableS ? rowFor(tableS, 1) : null;
    check(
      `${label}: the table renders with its death columns intact`,
      !!tableS && headerTexts(tableS).includes('Alpha Deaths') && headerTexts(tableS).includes('Beta Deaths'),
      tableS ? JSON.stringify(headerTexts(tableS)) : 'no .econ-table',
    );
    // No data is the yellow dot (a metric state goes through the slot, never a dash text), never a 0.
    const deathNoData = (td) => !!td && td.textContent.trim() === '' && !!td.querySelector('.pending-dot-nodata');
    check(
      `${label}: both death cells carry the yellow no-data dot (never 0)`,
      !!trS && deathNoData(trS.children[5]) && deathNoData(trS.children[6]),
      trS ? `${trS.children[5]?.textContent.trim()} / ${trS.children[6]?.textContent.trim()}` : 'no round-1 row',
    );
  }
}

// ---------------------------------------------------------------------------
// Section T: a link-reached expansion is ROUTE STATE — ?round=N on the economy
// rounds sub-tab opens that round's row on arrival (the deep link the
// overview's round buttons now carry, F0 above).
console.log('T. a ?round=N deep link opens that round’s gear expansion on arrival');
{
  const rootT = await showMatch(dataFor(13), { routeTab: 'Economy', routeSub: 'rounds', routeRound: 3 });
  await sleep();
  await sleep();
  const tableT = rootT.querySelector('.econ-table');
  const gearT = tableT ? rowsOf(tableT).filter((tr) => tr.classList.contains('econ-gear-row')) : [];
  check('the rounds sub-tab opens with exactly one expansion', gearT.length === 1, String(gearT.length));
  const rowT = tableT ? rowFor(tableT, 3) : null;
  check(
    'it is round 3’s row that reports expanded',
    !!rowT && rowT.getAttribute('aria-expanded') === 'true',
    String(rowT?.getAttribute('aria-expanded')),
  );
  check(
    'its gear table holds the round’s loadout (alice’s AK-47)',
    !!gearT[0] && gearT[0].textContent.includes('AK-47') && gearT[0].textContent.includes('alice'),
    (gearT[0]?.textContent || '').replace(/\s+/g, ' ').slice(0, 160),
  );
  check(
    'no OTHER round reports expanded (one at a time, seeded once)',
    [...tableT.querySelectorAll('tr[aria-expanded="true"]')].length === 1,
    String(tableT.querySelectorAll('tr[aria-expanded="true"]').length),
  );
  // Cross-talk pin (the ?round=N routing fix): the SAME route state must not
  // reach the OTHER table. The ?round param belongs to the route that carries
  // it — this Economy route's param seeds this table only — so the pre-mounted
  // Rounds tab (hidden, one tab per PREMOUNT_TAB_STEP_MS) must hold its rows
  // with NOTHING expanded. Before the fix the view handed routeRound to both
  // panels at once, and the hidden Rounds table seeded round 3's expansion
  // from the economy deep link.
  await sleep(1600);
  const paneT = [...rootT.querySelectorAll('.tab-pane')].find((p) => p.dataset.tab === 'Rounds');
  const rowsT = paneT ? paneT.querySelectorAll('tr[aria-expanded]').length : 0;
  const expandT = paneT ? paneT.querySelectorAll('.round-expand').length : -1;
  check(
    'the economy route seeds ONLY its table: the pre-mounted Rounds tab holds its rows with nothing expanded',
    rowsT > 0 && expandT === 0,
    `rows=${rowsT} expansions=${expandT}`,
  );
}

// ---------------------------------------------------------------------------
// Section U: the sub-tab the URL names is scoped to the tab the route
// carries. A tab click sets the local `tab` synchronously, while routeSub
// updates only when the async hashchange lands — so one flush per click
// shows the NEW tab with the OLD tab's sub. `rounds` is the one sub id
// shared by two tabs (Rounds and Economy), so before the fix that stale
// window recorded Economy's `rounds` as Rounds' pick and reset Rounds to
// its default sub-tab on every switch away from Economy (and vice versa).
// The harness models the window honestly: `nav` records the hash but never
// writes it, so routeSub never catches up after the tab click.
console.log('U. a tab click never records the OLD route’s sub as the new tab’s pick');
{
  const stripActive = (r, tabName) => {
    const pane = [...r.querySelectorAll('.tab-pane')].find((p) => p.dataset.tab === tabName);
    const active = pane?.querySelector('.subtabs [role="tab"].active');
    return active ? active.textContent.trim() : null;
  };
  const tabBtn = (r, name) => [...r.querySelectorAll('nav.tabs .tab')].find((b) => b.textContent.trim() === name);

  // 1. The user leaves Rounds on its "Round events" sub-tab.
  root = await showMatch(dataFor(13), { routeTab: 'Rounds', routeSub: 'grid' });
  check('seed: the Rounds tab opens on its URL sub-tab (Round events)',
    stripActive(root, 'Rounds') === 'Round events', String(stripActive(root, 'Rounds')));
  // 2. The user moves to Economy, whose URL names its own `rounds` sub-tab.
  root = await showMatch(dataFor(13), { routeTab: 'Economy', routeSub: 'rounds' });
  check('the Economy tab opens on its URL sub-tab (Economy rounds)',
    stripActive(root, 'Economy') === 'Economy rounds', String(stripActive(root, 'Economy')));
  // 3. The tab click: `tab` flips to Rounds while routeSub still names
  // Economy's `rounds` (the hashchange has not landed). The stale sub must
  // NOT be recorded as Rounds' pick — the strip keeps the remembered one.
  tabBtn(root, 'Rounds')?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  await sleep();
  check('the tab switch keeps the remembered Rounds sub-tab (the old route’s sub never lands in picks)',
    stripActive(root, 'Rounds') === 'Round events', String(stripActive(root, 'Rounds')));
}

// ---------------------------------------------------------------------------
// Section V: the gear warm — every round's gear reads in the background, one
// PREMOUNT_ROW_STEP_MS step apart, with NO row expanded. The warm loads DATA
// only: which row expands stays the user's and the route's (?round=N seeds
// `open`, section T), a round opened mid-warm is never read twice
// (gearStarted), and a warmed row opens at once with no second read.
console.log('V. the economy rounds table warms every round’s gear in the background, one step apart, with no row expanded');
{
  const gearReads = [];
  const base = dataFor(13);
  const data = {
    ...base,
    componentQuery: (sql) => {
      // The gear read only (SQL_GEAR's `f` alias), with the round it names.
      if (sql.includes('round_player_freeze_equip') && /f\.round = -?\d+/.test(sql)) {
        const m = /f\.round = (-?\d+)/.exec(sql);
        gearReads.push({ round: m ? Number(m[1]) : NaN, at: Date.now() });
      }
      return base.componentQuery(sql);
    },
  };
  root = await showMatch(data, { routeTab: 'Economy', routeSub: 'rounds' });
  await sleep(700);
  const tableMid = root.querySelector('.econ-table');
  check(
    'mid-warm: no row is expanded (the warm never opens a row)',
    !!tableMid && tableMid.querySelectorAll('tr[aria-expanded="true"]').length === 0,
    tableMid ? String(tableMid.querySelectorAll('tr[aria-expanded="true"]').length) : 'no .econ-table',
  );
  // 13 rounds × 150 ms ≈ 1.95 s, so the walk has finished its last round by now.
  await sleep(2400);
  const tableV = root.querySelector('.econ-table');
  check(
    'after the warm: still no row expanded',
    !!tableV && tableV.querySelectorAll('tr[aria-expanded="true"]').length === 0,
    tableV ? String(tableV.querySelectorAll('tr[aria-expanded="true"]').length) : 'no .econ-table',
  );
  const readRounds = [...new Set(gearReads.map((r) => r.round))].sort((a, b) => a - b);
  check(
    'every round’s gear reads in the background (rounds 1…13)',
    readRounds.length === 13 && readRounds.every((n, i) => n === i + 1),
    JSON.stringify(readRounds),
  );
  check('each round reads exactly once (a warm load is never issued twice)', gearReads.length === 13, String(gearReads.length));
  const gaps = gearReads.slice(1).map((r, i) => r.at - gearReads[i].at);
  check(
    'the warm paces the reads one step apart (every gap ≥ 120 ms)',
    gaps.length === 12 && gaps.every((g) => g >= 120),
    JSON.stringify(gaps),
  );
  // A warmed row opens at once — its data has been there since the walk passed it.
  clickEl(rowFor(tableV, 1));
  await sleep();
  const gear1 = rowsOf(tableV).filter((tr) => tr.classList.contains('econ-gear-row'));
  check(
    'a warmed row opens immediately, with its loadout (alice’s AK-47)',
    gear1.length === 1 && gear1[0].textContent.includes('AK-47') && gear1[0].textContent.includes('alice'),
    gear1.length === 1 ? gear1[0].textContent.replace(/\s+/g, ' ').slice(0, 140) : `${gear1.length} expansions`,
  );
  check('opening a warmed row issues no second read', gearReads.length === 13, String(gearReads.length));
}

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
if (inst) unmount(inst);
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
