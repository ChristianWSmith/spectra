import * as S from './strings/index.js';
// assets.js — THE shared CS2 asset-extraction driver: ONE call into the
// app's single extraction entry point (MapPackService.ExtractAll, the same
// runCS2Extraction the CLI runs), the overall progress value the ONE progress
// widget (StatusChip) renders, the spectra:asset-progress family each step's
// payloads carry, and the aggregated outcome wording. Settings' CS2 assets
// section and the launch prompt (MapPackPrompt.svelte) both run it — one
// home for the per-step aggregation and the result message, so the two
// surfaces can never drift apart.
//
// The Go side serializes extraction (mappack's extractMu), so a run started
// here simply queues behind Replay's background icon auto-extract or another
// surface's run. Valve IP stays local — see internal/mappack.
import { extractAll, renderMaps, cancelRenderMap, onAssetProgress, onAssetRun, settleAssetRun, holdAssetRunPoll, errText } from './services.js';
import { createRenderQueue } from './renderqueue.js';
import { invalidateTiles } from './components/radartiles.js';
// The held failure line behind the floating indicator (Q2): extractAll is
// wrapped runWork('assets', …) inside services.js, but THIS function resolves
// {error} instead of rejecting, so the aggregated outcome is reported here —
// the one place it is computed.
import { reportWorkError } from './workstate.svelte.js';

// The four steps in run order. `family` is the payload family its progress
// events carry (mappackservice.go's shared emitter, the RUN_ORDER key of the
// overall read); `failKey` names the step in an aggregated error, the one place
// an error may say what failed.
// count/errors read the kind's result from the ExtractAll report, `by` being
// the steps keyed by their Go step name (cs2extract.go stepName*).
const ASSET_FAMILIES = [
  {
    family: 'map-packs',
    failKey: 'map data',
    // Map data = the radar packs (the count) plus the sight-line geometry the
    // encounter work reads, which the same kind reports on failure.
    count: (by) => by['map packs']?.count || 0,
    errors: (by) => [...(by['map packs']?.errors || []), ...(by['render geometry']?.errors || [])],
    // A run with no maps selected skips both map steps: nothing is a failure.
    skipped: (by) => Boolean(by['map packs']?.skipped),
  },
  {
    family: 'icons',
    failKey: 'icons',
    // The step's count is everything it wrote (equipment and notice
    // glyphs — the map logos ride the map-pack pass, one per map).
    count: (by) => by.icons?.count || 0,
    errors: (by) => by.icons?.errors || [],
  },
  {
    family: 'sounds',
    failKey: 'sounds',
    count: (by) => by.sounds?.count || 0,
    errors: (by) => by.sounds?.errors || [],
  },
  {
    // The weapon stats: one unit, announced with a zero call
    // and closed with done == total (cs2extract.go stepWeapons).
    family: 'weapons',
    failKey: 'weapons',
    count: (by) => by.weapons?.count || 0,
    errors: (by) => by.weapons?.errors || [],
  },
];

// PROMOTE_FAMILY is the payload family of the promote announcement
// (cs2extract.go runCS2Extraction): it carries no items and only moves the
// run into its finishing step, which closes the whole read.
export const PROMOTE_FAMILY = 'promote';

// The run's steps in order, keyed by payload family. The overall value and
// the rows come from the Go run state (onAssetRun: weighted there, see
// assetrun.go); this order only names the step the label says.
const RUN_ORDER = ['map-packs', 'icons', 'sounds', 'weapons', PROMOTE_FAMILY];

// createRunLabel is the pure reducer behind the one details line: which step
// is running and its own count, from the spectra:asset-progress payloads. The
// step index only moves forward, and a finished step's late payload never moves
// it back. It carries no progress value: the overall value is Go's.
export function createRunLabel() {
  let idx = -1; // RUN_ORDER index of the running step (-1 = not started)
  let cur = { done: 0, total: 0 }; // the running step's own count
  let finished = false;
  return {
    feed(p) {
      const i = RUN_ORDER.indexOf(p?.family);
      if (i < 0 || finished || i < idx) return;
      if (i > idx) {
        idx = i;
        cur = { done: 0, total: 0 };
      }
      // The map part stream is weighted, not a count: it names no step item.
      if (p.stage !== 'part' && p.total > 0) {
        cur.total = p.total;
        cur.done = Math.max(cur.done, Math.min(p.done, p.total));
      }
      if (RUN_ORDER[i] === PROMOTE_FAMILY && p.total > 0 && p.done >= p.total) finished = true;
    },
    // The running step (the first one before any payload) and its own count.
    snapshot() {
      return {
        family: RUN_ORDER[Math.max(idx, 0)],
        done: idx < 0 ? 0 : cur.done,
        total: idx < 0 ? 0 : cur.total,
      };
    },
  };
}

// runDetail is the one details line for a snapshot: the read as a whole, and
// the finishing text on the promote step. It names no step of the read.
export function runDetail(snap) {
  if (!snap) return '';
  if (snap.family === PROMOTE_FAMILY) return S.common.cs2Finishing;
  return S.common.mapPackExtracting;
}

// createMapRenderQueue is the one high-res render queue of the CS2 data dialog
// (renderqueue.js), wired to the real calls: one RenderMaps call for every map
// waiting at once (the budget decides how many draw at a time), the run state of
// the call (the events and the poll, and the call's own final answer), the poll
// held while the call runs, a queued map's cancel (CancelRenderMap), and the cached
// tiles dropped as each map ends (a failed map keeps its old tiles: Go changes
// nothing on failure).
export function createMapRenderQueue({ afterMap = () => {} } = {}) {
  return createRenderQueue({
    renderBatch: (names, cs2Dir) => renderMaps(cs2Dir, names),
    cancelMap: (name) => cancelRenderMap(name),
    holdRun: holdAssetRunPoll,
    onRun: onAssetRun,
    settle: settleAssetRun,
    errText,
    afterMap: (name) => {
      invalidateTiles();
      afterMap(name);
    },
  });
}

// extractAllAssets runs the ONE in-app extraction (extractAll: a single call,
// the same steps the CLI runs) under the caller's busy gate. onProgress
// receives the overall read as a snapshot ({value, detail}) on
// the start, on every payload, and once more with null when the call ends
// (success, failure or rejection), so both surfaces render one value from one
// place and clear it the same way. Every step is reported even when an
// earlier one fails, and a rejected call fails every step with its error.
// Resolves with:
//   msg    — "CS2 data read." ("" when
//            nothing succeeded or any kind failed: the run is all-or-nothing), and
//   notes  — non-failing findings from the map steps (may be empty),
//   error  — the aggregated failure text ("" when every kind succeeded),
//            or "Nothing extracted." when no kind reported anything.
// The caller owns the busy flag, the post-run refreshes and the screen's
// rules — this function only runs the call and aggregates.
export async function extractAllAssets({ dir = '', onProgress = () => {} } = {}) {
  const label = createRunLabel();
  // The Go run state (null before the run is announced): the overall value and the rows.
  let run = null;
  let ended = false; // a late getter answer never reopens a finished run
  const emit = () => {
    onProgress({
      value: run ? run.fraction : 0,
      detail: runDetail(label.snapshot()),
      items: run ? run.items : [],
    });
  };
  emit();
  const offLabel = onAssetProgress((p) => {
    label.feed(p);
    emit();
  });
  const offRun = onAssetRun((snap) => {
    // Only this read's own run: an export or import (kind from Go) has its own list elsewhere.
    if (ended || snap?.kind !== 'read') return;
    run = snap;
    emit();
  });
  let report = null;
  let runError = '';
  const releasePoll = holdAssetRunPoll();
  try {
    report = await extractAll(dir);
  } catch (e) {
    runError = errText(e) || 'extraction failed';
  } finally {
    await settleAssetRun((report && report.run) || null);
    releasePoll();
    ended = true;
    offLabel();
    offRun();
    onProgress(null);
  }
  const by = Object.fromEntries(((report && report.steps) || []).map((s) => [s.name, s]));
  let stepsDone = 0;
  const failed = [];
  for (const fam of ASSET_FAMILIES) {
    if (runError) {
      failed.push(`${fam.failKey}: ${runError}`);
      continue;
    }
    const n = fam.count(by);
    const errs = fam.errors(by);
    if (n > 0) stepsDone += 1;
    if (errs.length) failed.push(`${fam.failKey}: ${errs[0]}`);
    else if (n === 0 && !fam.skipped?.(by)) failed.push(`${fam.failKey}: nothing extracted`);
  }
  // The run is atomic (Go stages it and promotes only when every step
  // succeeded): a failed step or a failed promote means NOTHING was applied,
  // so no success message is shown for the families that did finish.
  // Notes are findings that do not fail the run (a pool map that did not
  // extract, a map whose previous data was kept); they are shown as notes.
  const notes = [...(by['map packs']?.notes || []), ...(by['render geometry']?.notes || [])];
  // A read refused at the start (another read or a video export runs): no
  // step ran, and the refusal is the whole answer.
  const refused = (report && report.error) || '';
  if (refused) failed.push(refused);
  const promoteError = (report && report.promoteError) || '';
  if (promoteError) failed.push(promoteError);
  // The run's database update (applied after the files are promoted) failed: show it like a promote failure.
  const dbError = (report && report.dbError) || '';
  if (dbError) failed.push(dbError);
  const msg = stepsDone && !failed.length ? S.common.cs2ReadDone : '';
  // A refusal already ends with its full sentence, so it stands alone.
  let error = '';
  if (refused) error = refused;
  else if (failed.length) error = `${failed.join('; ')}.`;
  else if (!stepsDone) error = 'Nothing extracted.';
  // Failures are never hidden (Q2): a partial or total failure rides the
  // indicator's error line until the user dismisses it. Silent success —
  // the callers' result lines and notes stay their own business.
  if (error) reportWorkError(error);
  // status is the CS2 data's status from the same answer (ExtractAllOutcome.status), null when absent.
  return { msg, error, notes, status: (report && report.status) || null };
}
