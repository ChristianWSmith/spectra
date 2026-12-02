// Guard against drainer bypasses in services.js. A read wrapper that calls a
// generated binding directly (not through the drainer or a cachedRead) is the
// bypass this stops coming back. Source-grep, so it needs no Wails stubs.
// Run: node --test src/lib/drainer-bypass.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const src = readFileSync(new URL('./services.js', import.meta.url), 'utf8');

// Sidecar reads: stay on cachedRead (owner ruling). They read the sidecar
// files, not the store, so they are outside the drainer's data path.
const SIDECAR_CACHED = [
  'getVoicePresence',
  'getVoicePlayers',
  'getVoiceLanes',
  'getVoiceIndex',
  'getSoundEvents',
  'getSoundEventPresence',
  'getEventKeys',
];

// Mixed read awaiting an owner ruling: getReplayMeta reads the store for the
// match row and players, and the sidecar meta when present. Left as it is.
const PENDING_RULING = ['getReplayMeta'];

// Writes, dialogs, job starts and other non-read actions. Each is listed on
// purpose; a new binding call in an export that is neither a route nor listed
// here fails the guard.
const ACTIONS = [
  'importDialog', 'importPaths', 'cancelJob', 'reprocess', 'deleteMatch', 'evictDemoCopy',
  'setDemoDirs', 'resetDemoDirs', 'chooseDemoDir', 'setDemoCopyOnImport', 'setParallelWork',
  'deleteDemoFile', 'freeAllDemoCopies', 'setAnalysisConfig', 'recomputeAnalysis', 'recomputeAll',
  'checkForUpdateNow', 'runQuery', 'saveFilter', 'deleteSavedFilter', 'saveMetric', 'deleteMetric',
  'setMetricEnabled', 'saveBuiltinMetric', 'restoreBuiltinMetric', 'cancelMetric',
  'saveComponent', 'deleteComponent', 'saveBuiltinOverride', 'deleteBuiltinOverride',
  'setPlacements', 'resetPlacements', 'saveQuery', 'updateQuery', 'deleteQuery',
  'deleteQueryHistory', 'clearQueryHistory', 'installPlugin', 'setPluginEnabled', 'removePlugin',
  'saveReportTemplate', 'deleteReportTemplate', 'saveBuiltinReport', 'restoreBuiltinReport',
  'buildPluginBundle', 'setCS2Dir', 'chooseCS2Dir', 'extractAll', 'extractIcons', 'extractSounds',
  'choosePluginFile', 'saveFile', 'writeFile', 'saveExport', 'setPref',
];

// Every route a read may take. cachedRead alone is not one: it is the outer
// layer of a route, and the sidecar reads use it by ruling.
const ROUTES = /\b(recordIn|recordRead|drainerRead|readSQL|readRecordIn)\(/;
const BINDING_CALL = /\b[A-Z][A-Za-z]*Service\.[A-Z]\w*\(/;

// Split services.js into top-level declarations; a chunk is one declaration
// with its body (up to the next column-0 declaration).
function declarations(text) {
  return text.split(/\n(?=(?:export |function |const |let |var |class |async function ))/);
}

// Whole-line comments are dropped so a commented-out binding name cannot count.
function codeOf(chunk) {
  return chunk
    .split('\n')
    .filter((l) => !/^\s*\/\//.test(l))
    .join('\n');
}

const exported = new Map(); // name -> code of its declaration
for (const chunk of declarations(src)) {
  const m = /^export (?:async )?(?:function|const) (\w+)/.exec(chunk);
  if (m) exported.set(m[1], codeOf(chunk));
}
const callsBinding = (name) => BINDING_CALL.test(exported.get(name) || '');

test('every exported function that calls a binding is a drainer route, a sidecar read, a pending ruling, or a listed action', () => {
  const allowed = new Set([...SIDECAR_CACHED, ...PENDING_RULING, ...ACTIONS]);
  const bypasses = [];
  for (const [name, code] of exported) {
    if (!BINDING_CALL.test(code)) continue;
    if (allowed.has(name)) continue;
    if (ROUTES.test(code)) continue;
    bypasses.push(name);
  }
  assert.deepEqual(bypasses, [], `bypass reads in services.js: ${bypasses.join(', ')}`);
});

test('the sidecar reads stay on cachedRead and call their binding through it', () => {
  for (const name of SIDECAR_CACHED) {
    assert.ok(callsBinding(name), `${name} calls a binding`);
    assert.match(exported.get(name), /\bcachedRead\(/, `${name} is read-cached`);
  }
});

test('the allowlists name only exports that exist and call a binding', () => {
  for (const name of [...ACTIONS, ...PENDING_RULING]) {
    assert.ok(exported.has(name), `${name} is exported`);
    assert.ok(callsBinding(name), `${name} calls a binding (stale allowlist entry otherwise)`);
  }
});

test('no action export is also routed as a read', () => {
  for (const name of ACTIONS) {
    assert.ok(!ROUTES.test(exported.get(name) || ''), `${name} must not route through the drainer`);
  }
});
