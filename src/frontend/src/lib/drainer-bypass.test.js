// Guard against drainer bypasses in services.js. Every backend binding call
// must sit in a read route (the drainer, via recordIn/recordRead/drainerRead/
// readSQL/readRecordIn), be a named write action, or be the drainer's own
// config. Sidecar-only reads (the voice index, meta.json) take sidecarRead: the
// read cache with no drainer. A read that reaches the database by any other
// path fails here. Source-grep, so it needs no Wails stubs. Run: node --test src/lib/drainer-bypass.test.js
// (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const src = readFileSync(new URL('./services.js', import.meta.url), 'utf8');

// Sidecar-only reads. Two forms: a fetch of the /api/sidecar HTTP routes (the
// named helpers in services.js are the only ones allowed there; the replay's own
// meta/state/positions fetches live in lib/replay), and the voice index reads,
// which are bindings that read meta.json and the voice index, never the
// database. Both stay OFF the drainer and take sidecarRead (cachedRead with no
// drainer). The audit (2026-12-02) found that every binding read formerly kept
// on cachedRead as "sidecar" touches the store, so none of those is sidecar-only.
const SIDECAR_FETCH = /fetch\(\s*`\/api\/sidecar\//;
const SIDECAR_HELPERS = ['fetchSidecarMeta'];
const SIDECAR_ONLY = ['getVoicePresence', 'getVoicePlayers', 'getVoiceLanes', 'getVoiceIndex'];

// The drainer's own config (the createMetricValueDrainer fetch closures).
const DRAINER_OWNED = ['metricValues'];

// The fetch closure of runQuery's drainer read (readSQL). It is the one place
// QueryService.Run is called, and it is reached only through readSQL's thunk.
const DRAINER_FETCHES = ['runAndRecord'];

// Writes, dialogs, job starts and other non-read actions. Each is listed on
// purpose; a new binding call in an export that is neither a route nor listed
// here fails the guard.
const ACTIONS = [
  'importDialog', 'importPaths', 'cancelJob', 'cancelUserKindRuns', 'reprocess', 'deleteMatch', 'evictDemoCopy',
  'setDemoDirs', 'resetDemoDirs', 'chooseDemoDir', 'setDemoCopyOnImport', 'setParallelWork',
  'setMemoryHeadroom', 'setFirstReserve',
  // The CS2 data archive: an export and an import are runs (a file written, the data folder changed), and
  // the file dialogs and the default file name are live answers, not database reads.
  'exportCS2Data', 'importCS2Data', 'cs2DataDefaultName', 'chooseCS2DataFile',
  // The start question before a user-started CS2 read: a live answer from the budget's memory rule,
  // not a database read, so it is never queued behind the drainer.
  'lowMemoryWarning',
  // Voice notes: the input device list and the recorder's commands and status live in the capture
  // source (internal/capture) and the recording file, never the database. Listing devices and asking
  // the recorder for its state are live answers; starting, stopping and discarding are commands.
  'getAudioInput', 'setAudioInputDevice', 'startVoiceNote', 'stopVoiceNote', 'startTestRecording', 'stopTestRecording',
  'getRecordingStatus', 'discardRecording',
  // The start-up notice of a session that ended during heavy work: a live answer from the app's
  // marker state (heavymarker.go), not a database read, and the close that tells the backend so.
  'getCrashNotice', 'dismissCrashNotice',
  // The start-up notice of a session that ended during heavy work: a live answer from the app's marker
  // state (heavymarker.go), not a database read, and the close that tells the backend it is closed.
  'getCrashNotice', 'dismissCrashNotice',
  // Export session control: create, finish and cancel an export session and its file (commands, like cancelJob).
  'startExport', 'finishExport', 'cancelExport',
  // Two-window export bridge: opens and closes the export window, arms the main-window close guard,
  // and passes job snapshots and cancel requests through the Go relay. Not a database read.
  'exportWindowIO',
  'deleteDemoFile', 'freeAllDemoCopies', 'setAnalysisConfig', 'recomputeAll',
  'checkForUpdateNow', 'installUpdate', 'cancelUpdate', 'restartForUpdate', 'skipUpdateVersion', 'saveMetric', 'deleteMetric',
  'setMetricEnabled', 'saveBuiltinMetric', 'restoreBuiltinMetric', 'cancelMetric',
  'saveComponent', 'deleteComponent', 'saveBuiltinOverride', 'deleteBuiltinOverride',
  'saveZoneSet', 'copyZoneSet', 'deleteZoneSet', 'setActiveZoneSet', 'clearActiveZoneSet', 'restoreZoneSet',
  'setPlacements', 'resetPlacements', 'saveQuery', 'updateQuery', 'deleteQuery',
  'deleteQueryHistory', 'clearQueryHistory', 'recordHistory', 'cancelQuery', 'installPlugin', 'setPluginEnabled', 'removePlugin',
  'saveReportTemplate', 'deleteReportTemplate', 'saveBuiltinReport', 'restoreBuiltinReport',
  'setCS2Dir', 'chooseCS2Dir', 'extractAll', 'setMapsSelected', 'setTileDetail', 'renderMaps', 'setHighResRadar', 'pinUtility', 'unpinUtility',
  'choosePluginFile', 'recordPluginRefs', 'saveFile', 'writeFile', 'saveExport', 'setPref',
  'deletePref',
  // The notes (annotation records) and the annotator identity: read and written straight from the
  // store, uncached on purpose. A save or delete from another copy of the demo emits the change event,
  // and the next read must show it; a cached list would not. The reads are the store's own answers.
  'getMatchAnnotations', 'saveAnnotationRecord', 'deleteAnnotationRecord', 'deleteAnnotationDocument',
  'deleteOtherAnnotationDocument',
  'getAnnotatorIdentity', 'setAnnotatorNickname',
  // The bundle export and import: written straight to the file the owner picked, never cached. The
  // import's preview stages the file; its commit writes; the orphan list is read straight from the store.
  'exportAnnotationBundle', 'chooseNotesFile', 'previewAnnotationBundle', 'commitAnnotationBundle',
  'cancelAnnotationBundle', 'listOrphanAnnotationDocuments', 'deleteOrphanAnnotationDocument',
  'deleteOrphanAnnotationDocuments',
  // The Saving dialog's "Quit anyway": a deliberate direct call, not a
  // lazy route read — it exists to force a quit the drain refused.
  'quitAnyway',
  // The CS2 run state (in memory, not the database): the getter a view reads
  // once when it opens mid-run, then the spectra:asset-run events. Uncached on purpose.
  'onAssetRun',
  // The poll of the same getter while a run is active (services.js runPoller): it is the backup for
  // events Wails queues at idle priority. Uncached on purpose.
  'runPoller',
];

// Every route a read may take. cachedRead is not one: it is the outer layer of
// drainerRead and of sidecarRead, and only those two may call it. The drainer
// routes are DRAINER_ROUTES; sidecarRead is the one sidecar-only route.
const DRAINER_ROUTES = /\b(recordIn|recordRead|drainerRead|readSQL|readRecordIn)\(/;
const ROUTES = /\b(recordIn|recordRead|drainerRead|readSQL|readRecordIn|sidecarRead)\(/;
const BINDING_CALL = /\b[A-Z][A-Za-z]*Service\.[A-Z]\w*\(/g;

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

// name -> { name, code } for every top-level declaration, exported or not.
const decls = [];
for (const chunk of declarations(src)) {
  const m = /^(?:export )?(?:async )?(?:function|const|let|var|class) (\w+)/.exec(chunk);
  if (!m) continue;
  decls.push({ name: m[1], exported: /^export /.test(chunk), code: codeOf(chunk) });
}
const byName = new Map(decls.map((d) => [d.name, d]));
const bindingCalls = (code) => [...code.matchAll(BINDING_CALL)].map((m) => ({ at: m.index, text: m[0] }));
// A binding call is a lazy fetch only when it is the body of a thunk (`=> X.Y(`).
// A direct call (return X.Y(...), const v = X.Y(...)) is a read outside a route.
const isThunkBody = (code, at) => /=>\s*$/.test(code.slice(0, at));

test('every binding call is a route thunk, a listed write action, or the drainer config', () => {
  const bypasses = [];
  for (const { name, code } of decls) {
    const calls = bindingCalls(code);
    if (!calls.length) continue;
    if (ACTIONS.includes(name) || DRAINER_OWNED.includes(name) || DRAINER_FETCHES.includes(name)) continue;
    const routeAt = code.search(ROUTES);
    const ok = routeAt >= 0 && calls.every((c) => c.at > routeAt && isThunkBody(code, c.at));
    if (!ok) bypasses.push(name);
  }
  assert.deepEqual(bypasses, [], `bypass reads in services.js: ${bypasses.join(', ')}`);
});

test('cachedRead is called only from drainerRead and sidecarRead', () => {
  const callers = decls
    .filter((d) => d.name !== 'cachedRead' && /\bcachedRead\(/.test(d.code))
    .map((d) => d.name)
    .sort();
  assert.deepEqual(callers, ['drainerRead', 'sidecarRead'], 'cachedRead has two callers: drainerRead, sidecarRead');
});

test('runAndRecord is the fetch of runQuery\'s drainer read and nothing else', () => {
  const callers = decls
    .filter((d) => d.name !== 'runAndRecord' && /\brunAndRecord\(/.test(d.code))
    .map((d) => d.name);
  assert.deepEqual(callers, ['runQuery'], 'runAndRecord is called only from runQuery');
  assert.match(byName.get('runQuery').code, /readSQL\(sql, \(\) => runAndRecord\(/, 'runQuery reads through readSQL');
});

test('sidecarRead is called only by the sidecar-only voice reads', () => {
  const callers = decls
    .filter((d) => d.name !== 'sidecarRead' && /\bsidecarRead\(/.test(d.code))
    .map((d) => d.name)
    .sort();
  assert.deepEqual(callers, [...SIDECAR_ONLY].sort(), 'sidecarRead has the sidecar-only reads as its callers');
});

test('the sidecar-only voice reads call a binding through sidecarRead, never the drainer', () => {
  for (const name of SIDECAR_ONLY) {
    const d = byName.get(name);
    assert.ok(d && d.exported, `${name} is an exported voice read`);
    assert.match(d.code, /\bsidecarRead\(/, `${name} takes sidecarRead`);
    assert.ok(!DRAINER_ROUTES.test(d.code), `${name} must not route through the drainer`);
    const calls = bindingCalls(d.code);
    assert.ok(calls.length > 0, `${name} calls its voice binding`);
    assert.ok(calls.every((c) => isThunkBody(d.code, c.at)), `${name} calls its binding lazily, inside sidecarRead`);
  }
});

test('only the named sidecar helpers fetch /api/sidecar, and none calls a binding', () => {
  const fetchers = decls
    .filter((d) => /\bfetch\(\s*`\/api\/sidecar\//.test(d.code))
    .map((d) => d.name)
    .sort();
  assert.deepEqual(fetchers, [...SIDECAR_HELPERS].sort(), 'an unnamed sidecar fetch in services.js');
  for (const name of SIDECAR_HELPERS) {
    assert.deepEqual(bindingCalls(byName.get(name).code), [], `${name} calls no binding`);
  }
});

test('an exported function calls a binding directly only when it is a named write action', () => {
  const direct = decls
    .filter((d) => d.exported && !ACTIONS.includes(d.name) && bindingCalls(d.code).some((c) => !isThunkBody(d.code, c.at)))
    .map((d) => d.name);
  assert.deepEqual(direct, [], `exported reads calling a binding directly: ${direct.join(', ')}`);
});

test('no sidecar fetch also calls a binding', () => {
  for (const d of decls) {
    if (!SIDECAR_FETCH.test(d.code) && !/\bfetch\(\s*`\/api\/sidecar/.test(d.code)) continue;
    assert.deepEqual(bindingCalls(d.code), [], `${d.name} reads the sidecar and must not call a binding`);
  }
});

test('getReplayMeta reads the sidecar meta alone (no database read)', () => {
  const code = byName.get('getReplayMeta').code;
  assert.deepEqual(bindingCalls(code), [], 'getReplayMeta calls no binding itself');
  assert.doesNotMatch(code, /\bgetMatch\(/, 'the match facts are the sidecar meta, not a database read');
  assert.doesNotMatch(code, /\bgetPlayerRefs\(/, 'the roster is the sidecar meta, not a database read');
  assert.doesNotMatch(code, /\bgetTeamNames\(/, 'the team names are the sidecar meta, not a database read');
  assert.match(code, /\bfetchSidecarMeta\(id\)/, 'the sidecar meta is the one read');
  assert.ok(ROUTES.test(byName.get('getMatch').code), 'getMatch is a drainer route');
  assert.ok(ROUTES.test(byName.get('getPlayerRefs').code), 'getPlayerRefs is a drainer route');
  assert.match(byName.get('fetchSidecarMeta').code, /fetch\(`\/api\/sidecar\/\$\{id\}\/meta`\)/, 'meta.json route');
});

test('the allowlists name only exports that exist and call a binding', () => {
  for (const name of ACTIONS) {
    assert.ok(byName.has(name), `${name} is declared`);
    assert.ok(bindingCalls(byName.get(name).code).length > 0, `${name} calls a binding (stale allowlist entry otherwise)`);
  }
});

test('no action export is also routed as a read', () => {
  for (const name of ACTIONS) {
    assert.ok(!ROUTES.test(byName.get(name)?.code || ''), `${name} must not route through the drainer`);
  }
});
