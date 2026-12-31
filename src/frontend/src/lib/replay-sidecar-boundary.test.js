// The Replay data boundary RATCHET (SIDECAR.md, owner addendum 2026-12-13):
// Replay reads nothing but the replay sidecar. The services.js functions its
// import closure may use are the PERMANENT allow-list below — none of them a
// SQLite read — and this test makes every such dependency explicit and blocks
// new ones.
//
// The walk starts at lib/views/Replay.svelte and follows relative imports
// (static, re-export, side-effect and dynamic `import()`) through JS and
// .svelte files. services.js is a boundary node: it is recorded as an
// importer target and its imports are not followed (the bindings import
// lives there by design). Rules:
//
//   1. no direct import of the generated bindings or @wailsio/runtime
//      outside services.js: the backend is reached through services.js only;
//   2. services.js is imported by named bindings only (no default or
//      namespace import), and every name imported by the closure is in
//      SERVICE_RATCHET; an entry the closure no longer imports is stale;
//   3. every fetch( in the closure (and in services.js) targets
//      /api/sidecar/ or a static-asset route, or is listed in FETCH_RATCHET
//      (stale entries fail as well); a non-literal fetch argument is an error
//      unless it resolves to a string-literal assignment in the same file.
//
// Run: node --test src/lib/replay-sidecar-boundary.test.js (from frontend/).
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, existsSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const FRONTEND = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const ENTRY = 'src/lib/views/Replay.svelte';
const SERVICES = 'src/lib/services.js';

// Static routes Replay may fetch: map-pack assets, door geometry, icon and
// sound manifests and banks (static game assets, owner ruling 1).
const ALLOWED_FETCH_PREFIXES = [
  '/api/sidecar/',
  '/api/mappack/',
  '/api/doorgeom/',
  '/api/icons/',
  '/api/sounds/',
  '/maps/', // bundled map transform metadata (static)
];

// services.js functions the Replay closure may import — the permanent
// allow-list of NON-SQLite services. Each entry carries its reason:
// voice already reads the sidecar, prefs are the Wails kvstore, and the
// rest is event glue or pure helpers. Every 'allowed' row is a NON-DATA
// read under the sidecar one-to-one rule: static game assets,
// Replay-owned UI state and app glue are not data reads and fall outside
// it by definition.
const SERVICE_RATCHET = {
  getMatchAnnotations: { wave: 'allowed', reason: 'the match notes the signed-in install wrote (annotation records), no sidecar or analysis read' },
  saveAnnotationRecord: { wave: 'allowed', reason: 'writes one note of the signed-in install (annotation service)' },
  deleteAnnotationRecord: { wave: 'allowed', reason: 'deletes one note of the signed-in install (annotation service)' },
  deleteAnnotationDocument: { wave: 'allowed', reason: 'deletes the signed-in install notes on a match (annotation service)' },
  deleteOtherAnnotationDocument: { wave: 'allowed', reason: 'deletes another annotator notes on a match, from the notes panel (annotation service)' },
  exportAnnotationBundle: { wave: 'allowed', reason: 'writes the signed-in install notes on a match to a file the owner picked (annotation service)' },
  chooseNotesFile: { wave: 'allowed', reason: 'native open dialog for a notes file the owner picks (dialog glue), no data read' },
  previewAnnotationBundle: { wave: 'allowed', reason: 'stages and checks a notes file for the match loaded in the replay; writes nothing to the database (annotation service)' },
  commitAnnotationBundle: { wave: 'allowed', reason: 'writes a previewed notes file to the match loaded in the replay, after the owner confirms (annotation service)' },
  cancelAnnotationBundle: { wave: 'allowed', reason: 'drops the staging of a previewed notes file (annotation service), no data read' },
  getAnnotatorIdentity: { wave: 'allowed', reason: 'the install annotator nickname and id (app prefs)' },
  startVoiceNote: { wave: 'allowed', reason: 'starts a voice note recording from the input device (voice service, capture source); no data read' },
  stopVoiceNote: { wave: 'allowed', reason: 'ends a voice note recording and stores it as an annotation media file (voice service); no data read' },
  discardRecording: { wave: 'allowed', reason: 'drops the recording in progress and releases the device (voice service); no data read' },
  getRecordingStatus: { wave: 'allowed', reason: 'the recorder state (elapsed, level) of the running recording (voice service); no data read' },
  setAnnotatorNickname: { wave: 'allowed', reason: 'stores the annotator nickname (app prefs)' },
  getReplayMeta: { wave: 'allowed', reason: 'replay meta from the sidecar meta.json alone (match facts, roster, rounds)' },
  saveExport: { wave: 'allowed', reason: 'native save dialog glue (save.js); Go streams the URL through app HTTP routes, no DB read' },
  saveFile: { wave: 'allowed', reason: 'native save dialog, no data read' },
  writeFile: { wave: 'allowed', reason: 'writes the bytes the user chose, no data read' },
  subscribeMetricProgress: { wave: 'allowed', reason: 'metric job progress event subscription, no data read' },
  onMetricDone: { wave: 'allowed', reason: 'metric job done event subscription, no data read' },
  subscribeWorkHold: { wave: 'allowed', reason: 'work-state event subscription, no data read' },
  onSpatialPrefChanged: { wave: 'allowed', reason: 'spatial-audio pref change event subscription (replays re-apply attenuation live), no data read' },
  subscribeEncounterBuild: { wave: 'allowed', reason: 'encounter-build event subscription, no data read' },
  getVoicePresence: { wave: 'allowed', reason: 'voice header reads the replay sidecar meta.json' },
  getGameSettings: { wave: 'allowed', reason: 'extracted CS2 game values (game_settings: the HE blast reach), not match data; the replay draws no HE circle until it is read' },
  tileDetailNote: { wave: 'allowed', reason: 'export note: the replay map\'s radar tile detail, read from the maps folder, no DB read' },
  getVoiceIndex: { wave: 'allowed', reason: 'voice index reads the replay sidecar voice streams' },
  getPref: { wave: 'allowed', reason: 'UI prefs from the Wails kvstore (JSON file, not SQLite); Replay-owned keys in lib/replay/prefs.js' },
  setPref: { wave: 'allowed', reason: 'UI prefs to the Wails kvstore (JSON file, not SQLite)' },
  errText: { wave: 'allowed', reason: 'pure error-string helper, no data read' },
  onEvent: { wave: 'allowed', reason: 'Wails event subscription, no data read' },
  onLibraryChanged: { wave: 'allowed', reason: 'library-changed event subscription (the live analysis refresh re-reads meta.json), no data read' },
  onAnalysisDone: { wave: 'allowed', reason: 'analysis-done event subscription (the live refresh after a recompute), no data read' },
  onAssetsChanged: { wave: 'allowed', reason: 'asset-change event subscription, no data read' },
  subscribeJobProgress: { wave: 'allowed', reason: 'job progress event subscription, no data read' },
  startExport: { wave: 'allowed', reason: 'export session start (ExportService binding via services.js), no data read' },
  finishExport: { wave: 'allowed', reason: 'export session finish (ExportService binding via services.js), no data read' },
  cancelExport: { wave: 'allowed', reason: 'export session cancel (ExportService binding via services.js), no data read' },
  exportWindowIO: { wave: 'allowed', reason: 'export window bridge (open/close the second export window, its job events, Window.Close), no data read' },
};

// Fetch targets outside the allowed prefixes, keyed by file (or
// services.js:<export>). Each names the wave that removes it.
// Files whose fetch URL is handed in by a caller (fetch(url) on a parameter):
// the caller's URL is the static-asset manifest entry. Each names the reason.
const FETCH_DELEGATED = {
  'src/lib/replay/soundbank.js': 'fetchFn(url): URLs are the /api/sounds/ manifest entries (static asset)',
  'src/lib/components/radartiles.js': 'loadTileSet: base is /api/mappack/<map> or the bundled /maps/<map> (static map pack)',
  'src/lib/components/mapxform.js': 'loadMapPack: base is /api/mappack/<map> or the bundled /maps/<map> (static map pack)',
};

// Replay reads its floors from the analysis stream, and the zone editor's floor
// picker read (zonefloors.js) lives outside services.js, so no fetch is left in
// the closure's services.js. The one entry is the dev-only export probe in
// Replay.svelte (/api/probe/export and /api/probe/export-result, probesink.go);
// it runs only with ?probe=1 and is never a data read.
const FETCH_RATCHET = {
  'src/lib/views/Replay.svelte': { head: '/api/probe/', reason: 'dev-only export probe routes (probesink.go), off unless ?probe=1' },
  // A note's picture upload: a write of the install's own image, normalised by the Go side (not a data read).
  'src/lib/annotations/api.js': { head: '/api/annotation-media/', reason: 'uploads a note picture (POST, the Go side normalises it); the picture is shown by its <img> src' },
  // A voice note's bytes, fetched by hash to decode with WebAudio (GET, the install's own stored recording).
  'src/lib/annotations/voice.js': { head: '/api/annotation-media/', reason: 'fetches a stored voice note by hash (GET) to decode and play it; the bytes are the install\'s own recording' },
};

// ---- module walk -----------------------------------------------------------

const isFile = (p) => existsSync(p) && statSync(p).isFile();

function resolveRelative(fromAbs, spec) {
  const base = path.resolve(path.dirname(fromAbs), spec);
  for (const c of [base, `${base}.js`, `${base}.mjs`, `${base}.svelte`, path.join(base, 'index.js')]) {
    if (isFile(c)) return c;
  }
  throw new Error(`unresolved relative import '${spec}' from ${rel(fromAbs)}`);
}

const rel = (abs) => path.relative(FRONTEND, abs).split(path.sep).join('/');
const isRelative = (spec) => spec.startsWith('./') || spec.startsWith('../');
const isBackend = (spec) => spec.includes('/bindings/') || spec.startsWith('@wailsio/');

// Source text with comments blanked (string and template literals kept), so
// prose such as "import the store" or "fetch(" in a comment is never read as
// code. A `//` inside a string literal is not a comment.
function stripComments(src) {
  return src.replace(
    /("(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|`(?:\\.|[^`\\])*`)|\/\*[\s\S]*?\*\/|\/\/[^\n]*/g,
    (m, str) => (str ? str : ' '),
  );
}

// Parses an import clause ("a, { b as c }", "* as ns", "d") into the export
// names it takes and whether it takes a default or namespace binding.
function parseClause(clause) {
  const c = clause.trim();
  const named = [];
  const brace = c.match(/\{([\s\S]*)\}/);
  if (brace) {
    for (const part of brace[1].split(',')) {
      const name = part.trim().split(/\s+as\s+/)[0].trim();
      if (name) named.push(name);
    }
  }
  const namespace = /\*\s*as\s+[\w$]+/.test(c);
  const head = c.replace(/\{[\s\S]*\}/, '').replace(/\*\s*as\s+[\w$]+/, '').replace(/,/g, '').trim();
  return { named, namespace, isDefault: head.length > 0 };
}

// Every import edge in one source text: { spec, clause | null, dynamic }.
function importEdges(src) {
  const edges = [];
  const stat = /\bimport\s+([^;'"`]*?)\s*from\s*(['"])([^'"\n]+)\2/g;
  const reexp = /\bexport\s+(\{[^;'"`]*?\}|\*(?:\s*as\s+[\w$]+)?)\s*from\s*(['"])([^'"\n]+)\2/g;
  const side = /\bimport\s*(['"])([^'"\n]+)\1/g;
  const dyn = /\bimport\s*\(\s*([^)]*?)\s*\)/g;
  let m;
  while ((m = stat.exec(src))) edges.push({ spec: m[3], clause: m[1] });
  while ((m = reexp.exec(src))) edges.push({ spec: m[3], clause: m[1] });
  while ((m = side.exec(src))) edges.push({ spec: m[2], clause: null });
  while ((m = dyn.exec(src))) {
    const lit = m[1].match(/^(['"`])([^'"`$]*)\1$/);
    if (lit) edges.push({ spec: lit[2], clause: null });
    else edges.push({ spec: null, clause: null, nonLiteral: m[1] });
  }
  return edges;
}

// Walks the closure from ENTRY. Returns { files: Map<abs, src>, edges }.
function walkClosure() {
  const entry = path.join(FRONTEND, ENTRY);
  const servicesAbs = path.join(FRONTEND, SERVICES);
  const files = new Map();
  const imports = []; // { from, spec, target, named, namespace, isDefault, dynamic }
  const problems = { binding: [], dynamic: [], serviceShape: [], walk: [] };
  const queue = [entry];
  const seen = new Set([entry]);
  while (queue.length) {
    const abs = queue.shift();
    const src = stripComments(readFileSync(abs, 'utf8'));
    files.set(abs, src);
    for (const e of importEdges(src)) {
      if (e.nonLiteral !== undefined) {
        problems.dynamic.push(`${rel(abs)}: non-literal dynamic import(${e.nonLiteral})`);
        continue;
      }
      if (isBackend(e.spec)) {
        if (abs !== servicesAbs) {
          problems.binding.push(`${rel(abs)} imports '${e.spec}' directly; the backend is reached through ${SERVICES} only`);
        }
        continue;
      }
      if (!isRelative(e.spec)) continue; // svelte, npm packages: not a data path
      const target = resolveRelative(abs, e.spec);
      const parsed = e.clause === null ? { named: [], namespace: false, isDefault: false } : parseClause(e.clause);
      imports.push({ from: abs, target, ...parsed });
      if (target === servicesAbs) {
        if (!files.has(servicesAbs)) files.set(servicesAbs, stripComments(readFileSync(servicesAbs, 'utf8')));
        if (parsed.namespace || parsed.isDefault) {
          problems.serviceShape.push(`${rel(abs)} imports ${SERVICES} by default or namespace; name the functions it takes`);
        }
        continue; // boundary node: its own imports are not followed
      }
      if (!seen.has(target)) {
        seen.add(target);
        queue.push(target);
      }
    }
  }
  if (!files.has(servicesAbs)) {
    // services.js is always reached through the view; the walk must see it.
    problems.walk.push(`closure does not reach ${SERVICES}: the walk is broken`);
  }
  return { files, imports, problems, servicesAbs };
}

// ---- fetch scan --------------------------------------------------------------

// The URL head a fetch( call requests, or null when it cannot be read.
// Returns { head } | { nonLiteral: text }.
function fetchHead(src, afterParen) {
  const rest = src.slice(afterParen).replace(/^\s+/, '');
  const q = rest[0];
  if (q === '`' || q === "'" || q === '"') {
    const body = rest.slice(1);
    const end = q === '`' ? body.search(/\$\{|`/) : body.indexOf(q);
    if (end <= 0) return { nonLiteral: rest.slice(0, 40) };
    return { head: body.slice(0, end) };
  }
  const ident = rest.match(/^([A-Za-z_$][\w$]*)\s*[,)]/);
  if (ident) {
    // fetch(url): the URL is a same-file string-literal assignment.
    const assign = new RegExp(`\\b${ident[1].replace(/\$/g, '\\$')}\\s*=\\s*(\`|'|")`);
    const m = assign.exec(src);
    if (m) return fetchHead(src, m.index + m[0].length - 1);
  }
  return { nonLiteral: rest.slice(0, 40) };
}

// True when the fetch( at [start, argStart) is a method definition
// (`fetch(x) {`) or a `function fetch(` declaration.
function isDeclaredFetch(src, start, argStart) {
  if (/function\s+$/.test(src.slice(Math.max(0, start - 12), start))) return true;
  let depth = 0;
  for (let i = argStart - 1; i < src.length; i++) {
    if (src[i] === '(') depth++;
    else if (src[i] === ')' && --depth === 0) return /^\s*\{/.test(src.slice(i + 1, i + 40));
  }
  return false;
}

// Spans of code where a parameter named fetch shadows the global: from the
// parameter to the end of the body that follows it.
function shadowSpans(src) {
  const spans = [];
  const re = /[(,]\s*fetch\s*[,)]/g;
  let m;
  while ((m = re.exec(src))) {
    const open = src.indexOf('{', m.index);
    if (open < 0) continue;
    let depth = 0;
    for (let i = open; i < src.length; i++) {
      if (src[i] === '{') depth++;
      else if (src[i] === '}' && --depth === 0) {
        spans.push([m.index, i + 1]);
        break;
      }
    }
  }
  return spans;
}

// All fetch( call sites in one file: { key, head } or { key, nonLiteral }.
function fetchSites(abs, src) {
  const out = [];
  const isServices = abs === path.join(FRONTEND, SERVICES);
  const decls = [];
  if (isServices) {
    const re = /^(?:export\s+)?(?:async\s+)?(?:function\s+([\w$]+)|const\s+([\w$]+))/gm;
    let d;
    while ((d = re.exec(src))) decls.push({ at: d.index, name: d[1] || d[2] });
  }
  // A `fetch` that is a method, a declared function, or a parameter shadowing
  // the global is not a network call here: its URL is the caller's (checked
  // at the caller, or FETCH_DELEGATED).
  const shadows = shadowSpans(src);
  const re = /(?<![\w$.])fetch\s*\(/g;
  let m;
  while ((m = re.exec(src))) {
    if (shadows.some(([a, b]) => m.index >= a && m.index < b)) continue;
    if (isDeclaredFetch(src, m.index, m.index + m[0].length)) continue;
    let key = rel(abs);
    if (isServices) {
      const owner = [...decls].reverse().find((x) => x.at <= m.index);
      key = `services.js:${owner ? owner.name : '(module)'}`;
    }
    const r = fetchHead(src, m.index + m[0].length);
    out.push({ key, ...r });
  }
  return out;
}

// ---- tests -------------------------------------------------------------------

const { files, imports, problems, servicesAbs } = walkClosure();

test('the Replay closure is walked and reaches services.js', () => {
  assert.ok(files.size > 50, `closure has ${files.size} files; expected the Replay module graph`);
  assert.deepEqual(problems.walk, []);
});

test('no direct bindings or Wails runtime import outside services.js', () => {
  assert.deepEqual(problems.binding, []);
  assert.deepEqual(problems.dynamic, []);
});

test('services.js is imported by named bindings only, and every name is ratcheted', () => {
  assert.deepEqual(problems.serviceShape, []);
  const reached = new Map();
  for (const imp of imports) {
    if (imp.target !== servicesAbs) continue;
    for (const name of imp.named) {
      if (!reached.has(name)) reached.set(name, []);
      reached.get(name).push(rel(imp.from));
    }
  }
  const added = [...reached.keys()].filter((n) => !(n in SERVICE_RATCHET));
  assert.deepEqual(
    added.map((n) => `${n} (imported by ${reached.get(n).join(', ')})`),
    [],
    'new services.js import: add it to SERVICE_RATCHET with its wave, or do not import it from Replay',
  );
  const stale = Object.keys(SERVICE_RATCHET).filter((n) => !reached.has(n));
  assert.deepEqual(stale, [], 'stale SERVICE_RATCHET entries: the closure no longer imports them; delete them');
});

test('every SERVICE_RATCHET entry names a wave and a reason', () => {
  const waves = new Set(['S2', 'S3', 'S4', 'S5', 'S6', 'allowed']);
  for (const [name, e] of Object.entries(SERVICE_RATCHET)) {
    assert.ok(waves.has(e.wave), `${name}: wave ${e.wave} is not S2..S6 or allowed`);
    assert.ok(e.reason && !e.reason.includes('\n'), `${name}: needs a one-line reason`);
  }
});

test('fetch targets are sidecar or static-asset routes, or FETCH_RATCHET entries', () => {
  const sites = [];
  for (const abs of files.keys()) sites.push(...fetchSites(abs, files.get(abs)));
  const unreadable = sites.filter((s) => s.nonLiteral !== undefined && !(s.key in FETCH_DELEGATED));
  assert.deepEqual(
    unreadable.map((s) => `${s.key}: ${s.nonLiteral}`),
    [],
    'fetch( with an argument the test cannot read: use a literal or template URL, or FETCH_DELEGATED',
  );
  const bad = [];
  const hit = new Set();
  for (const s of sites) {
    if (s.nonLiteral !== undefined) {
      hit.add(s.key);
      continue;
    }
    if (ALLOWED_FETCH_PREFIXES.some((p) => s.head.startsWith(p))) continue;
    const r = FETCH_RATCHET[s.key];
    if (r && s.head.startsWith(r.head)) {
      hit.add(s.key);
      continue;
    }
    bad.push(`${s.key} fetches '${s.head}'`);
  }
  assert.deepEqual(bad, [], 'fetch outside the allowed routes: add a FETCH_RATCHET entry, or remove the fetch');
  const stale = Object.keys(FETCH_RATCHET).filter((k) => !hit.has(k));
  assert.deepEqual(stale, [], 'stale FETCH_RATCHET entries: the closure no longer fetches them; delete them');
  const staleDelegated = Object.keys(FETCH_DELEGATED).filter((k) => !hit.has(k));
  assert.deepEqual(staleDelegated, [], 'stale FETCH_DELEGATED entries: delete them');
});
