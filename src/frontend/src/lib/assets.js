import { plural } from './fmt.js';
import * as S from './strings/index.js';
// assets.js — THE shared CS2 asset-extraction driver: ONE call into the
// app's single extraction entry point (MapPackService.ExtractAll, the same
// runCS2Extraction the CLI runs), the kind labels the ONE progress widget
// (StatusChip) renders, the spectra:asset-progress family each kind's
// payloads carry, and the aggregated outcome wording. Settings' CS2 assets
// section and the launch prompt (MapPackPrompt.svelte) both run it — one
// home for the per-kind aggregation and the result message, so the two
// surfaces can never drift apart.
//
// The Go side serializes extraction (mappack's extractMu), so a run started
// here simply queues behind Replay's background icon auto-extract or another
// surface's run. Valve IP stays local — see internal/mappack.
import { extractAll, onAssetProgress, errText } from './services.js';
// The held failure line behind the floating indicator (Q2): extractAll is
// wrapped runWork('assets', …) inside services.js, but THIS function resolves
// {error} instead of rejecting, so the aggregated outcome is reported here —
// the one place it is computed.
import { reportWorkError } from './workstate.svelte.js';

// The four kinds in screen order. `label` is the step text of the kind;
// `family` is the payload family its progress events carry (mappackservice.go's
// shared emitter, the RUN_ORDER key of the overall read); `failKey` prefixes the
// kind's entry in the aggregated error; `noun` is the singular result word ("3 maps").
// count/errors read the kind's result from the ExtractAll report, `by` being
// the steps keyed by their Go step name (cs2extract.go stepName*).
const ASSET_FAMILIES = [
  {
    family: 'map-packs',
    label: 'map data',
    failKey: 'map data',
    noun: 'map',
    // Map data = the radar packs (the count) plus the sight-line geometry the
    // encounter work reads, which the same kind reports on failure.
    count: (by) => by['map packs']?.count || 0,
    errors: (by) => [...(by['map packs']?.errors || []), ...(by['render geometry']?.errors || [])],
  },
  {
    family: 'icons',
    label: 'icons',
    failKey: 'icons',
    noun: 'icon',
    // The step's count is everything it wrote (equipment, notice and map logos).
    count: (by) => by.icons?.count || 0,
    errors: (by) => by.icons?.errors || [],
  },
  {
    family: 'sounds',
    label: 'sounds',
    failKey: 'sounds',
    noun: 'sound',
    count: (by) => by.sounds?.count || 0,
    errors: (by) => by.sounds?.errors || [],
  },
  {
    // The weapon stats (weapons.json): one unit, announced with a zero call
    // and closed with done == total (cs2extract.go stepWeapons).
    family: 'weapons',
    label: 'weapon data',
    failKey: 'weapons',
    noun: 'weapon',
    count: (by) => by.weapons?.count || 0,
    errors: (by) => by.weapons?.errors || [],
  },
];

// PROMOTE_FAMILY is the payload family of the promote announcement
// (cs2extract.go runCS2Extraction): it carries no items and only moves the
// run into its finishing step, which closes the whole read.
export const PROMOTE_FAMILY = 'promote';

// FINISHING_LABEL is the step label for the promote step: the staged run is
// being applied. The step carries no count.
export const FINISHING_LABEL = 'finishing';

// THE overall read progress (one value for the whole run, both surfaces).
// RUN_ORDER is the run's steps in order, keyed by payload family. Each step
// takes a share of the whole read, in seconds measured on one fresh run of
// seven selected maps (map data 124.7 s, icons 0.3 s, sounds 3.3 s, weapons
// 0.3 s, promote instant; the cleanup after promote was not timed). Map data
// is per selected map, since its work is one job per map.
const RUN_ORDER = ['map-packs', 'icons', 'sounds', 'weapons', PROMOTE_FAMILY];
const MAP_SECONDS = 18;
const STEP_SECONDS = { icons: 1, sounds: 4, weapons: 1, [PROMOTE_FAMILY]: 1 };
// The step label per family, and the kind (Settings and the prompt's kind rows)
// a step reads: '' for the promote step, which reads no kind.
const RUN_LABEL = { 'map-packs': 'map data', icons: 'icons', sounds: 'sounds', weapons: 'weapon data', [PROMOTE_FAMILY]: FINISHING_LABEL };
const RUN_KIND = { 'map-packs': 'maps', icons: 'icons', sounds: 'sounds', weapons: 'weapons', [PROMOTE_FAMILY]: '' };
// The whole read never reads 100% before the promote closes it.
const RUN_CEILING = 0.99;

// createRunProgress is the pure reducer behind the one overall value. feed()
// takes each spectra:asset-progress payload; the step index only moves
// forward, and a step's own fraction only rises within that step, so the
// value is monotone and a stale or concurrent family's payload can never
// move it back. value() is 0..1 and reaches 1 only when the promote step
// closes (the run is applied). A step's zero call (done 0) is its
// announcement: it moves the step before any file is opened or any work
// token awaited.
export function createRunProgress() {
  let mapCount = 0; // the map-data denominator, once the run announces it
  let idx = -1; // RUN_ORDER index of the running step (-1 = not started)
  // The running step's own count (maps, for the label) and, for map data, its
  // weighted part stream (stage 'part', which moves the value).
  let cur = { done: 0, total: 0, partDone: 0, partTotal: 0 };
  let finished = false;
  const weight = (key) => (key === 'map-packs' ? MAP_SECONDS * mapCount : STEP_SECONDS[key]);
  const frac = () => {
    if (RUN_ORDER[idx] === 'map-packs' && cur.partTotal > 0) return Math.min(1, cur.partDone / cur.partTotal);
    return cur.total > 0 ? Math.min(1, cur.done / cur.total) : 0;
  };
  const value = () => {
    if (finished) return 1;
    const w = RUN_ORDER.map(weight);
    const sum = w.reduce((a, b) => a + b, 0);
    if (!(sum > 0) || idx < 0) return 0;
    let done = 0;
    for (let i = 0; i < idx; i++) done += w[i];
    done += w[idx] * frac();
    return Math.min(RUN_CEILING, done / sum);
  };
  return {
    feed(p) {
      const i = RUN_ORDER.indexOf(p?.family);
      if (i < 0 || finished) return;
      const key = RUN_ORDER[i];
      if (i < idx) return; // a finished step's late payload
      // The map count is the job stream's total only: a part payload's total is weighted.
      if (key === 'map-packs' && p.stage !== 'part' && p.total > 0) mapCount = p.total;
      if (i > idx) {
        idx = i;
        cur = { done: 0, total: 0, partDone: 0, partTotal: 0 };
      }
      if (p.total > 0 && p.stage === 'part') {
        cur.partTotal = p.total;
        cur.partDone = Math.max(cur.partDone, Math.min(p.done, p.total));
      } else if (p.total > 0 && p.stage !== 'part') {
        cur.total = p.total;
        cur.done = Math.max(cur.done, Math.min(p.done, p.total));
      }
      if (key === PROMOTE_FAMILY && frac() >= 1) finished = true;
    },
    value,
    // The running step (the first one before any payload): its label, the
    // kind it reads ('' once its own count closes), and its own count.
    snapshot() {
      const key = RUN_ORDER[Math.max(idx, 0)];
      const closed = cur.total > 0 && cur.done >= cur.total && key !== PROMOTE_FAMILY;
      return {
        value: value(),
        family: key,
        label: RUN_LABEL[key],
        kind: closed ? '' : RUN_KIND[key],
        done: idx < 0 ? 0 : cur.done,
        total: idx < 0 ? 0 : cur.total,
      };
    },
  };
}

// runDetail is the one details line for a snapshot: the step's name, its own
// count once it has a denominator, and the finishing text on the promote step.
export function runDetail(snap) {
  if (!snap) return '';
  if (snap.family === PROMOTE_FAMILY) return S.common.cs2Finishing;
  const base = S.fill(S.common.cs2StepDetail, { step: snap.label });
  return snap.total > 0 ? `${base} ${S.fill(S.common.cs2StepCount, { done: snap.done, total: snap.total })}` : base;
}

// extractAllAssets runs the ONE in-app extraction (extractAll: a single call,
// the same steps the CLI runs) under the caller's busy gate. onProgress
// receives the overall read as a snapshot ({value, label, kind, detail}) on
// the start, on every payload, and once more with null when the call ends
// (success, failure or rejection), so both surfaces render one value from one
// place and clear it the same way. Every kind is reported even when an
// earlier one fails, and a rejected call fails every kind with its error.
// Resolves with:
//   msg    — "Extracted 3 maps, 120 icons, 45 sounds." ("" when
//            nothing succeeded or any kind failed: the run is all-or-nothing), and
//   notes  — non-failing findings from the map steps (may be empty),
//   error  — the aggregated failure text ("" when every kind succeeded),
//            or "Nothing extracted." when no kind reported anything.
// The caller owns the busy flag, the post-run refreshes and the screen's
// rules — this function only runs the call and aggregates.
export async function extractAllAssets({ dir = '', onProgress = () => {} } = {}) {
  const run = createRunProgress();
  const emit = () => {
    const snap = run.snapshot();
    onProgress({ value: snap.value, label: snap.label, kind: snap.kind, detail: runDetail(snap) });
  };
  emit();
  const off = onAssetProgress((p) => {
    run.feed(p);
    emit();
  });
  let report = null;
  let runError = '';
  try {
    report = await extractAll(dir);
  } catch (e) {
    runError = errText(e) || 'extraction failed';
  } finally {
    off();
    onProgress(null);
  }
  const by = Object.fromEntries(((report && report.steps) || []).map((s) => [s.name, s]));
  const done = [];
  const failed = [];
  for (const fam of ASSET_FAMILIES) {
    if (runError) {
      failed.push(`${fam.failKey}: ${runError}`);
      continue;
    }
    const n = fam.count(by);
    const errs = fam.errors(by);
    if (n > 0) done.push(`${n} ${fam.noun}${plural(n)}`);
    if (errs.length) failed.push(`${fam.failKey}: ${errs[0]}`);
    else if (n === 0) failed.push(`${fam.failKey}: nothing extracted`);
  }
  // The run is atomic (Go stages it and promotes only when every step
  // succeeded): a failed step or a failed promote means NOTHING was applied,
  // so no success message is shown for the families that did finish.
  // Notes are findings that do not fail the run (a pool map that did not
  // extract, a map whose previous data was kept); they are shown as notes.
  const notes = [...(by['map packs']?.notes || []), ...(by['render geometry']?.notes || [])];
  const promoteError = (report && report.promoteError) || '';
  if (promoteError) failed.push(promoteError);
  const msg = done.length && !failed.length ? `Extracted ${done.join(', ')}.` : '';
  const error = failed.length
    ? `${failed.join('; ')}.`
    : !done.length && !failed.length
      ? 'Nothing extracted.'
      : '';
  // Failures are never hidden (Q2): a partial or total failure rides the
  // indicator's error line until the user dismisses it. Silent success —
  // the callers' result lines and notes stay their own business.
  if (error) reportWorkError(error);
  return { msg, error, notes };
}
