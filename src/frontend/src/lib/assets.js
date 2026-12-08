import { plural } from './fmt.js';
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

// The four kinds in screen order. `label` is the step text the caller shows
// while the kind runs; `family` is the payload family its progress events
// carry (mappackservice.go's shared emitter), which the renderers gate their
// determinate bar on through assetFamilyForStep; `failKey` prefixes the kind's
// entry in the aggregated error; `noun` is the singular result word ("3 maps").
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

// FINISHING_LABEL is the step label for the time after the last family's
// closing payload while the run is applied: the sounds and weapons closes are
// followed by silence until promote, so the label says so instead of a stale
// "Reading sounds 100%". It belongs to no payload family (assetFamilyForStep
// returns '' for it), so no bar or count is ever driven by it.
export const FINISHING_LABEL = 'finishing';

// PROMOTE_FAMILY is the payload family of the promote announcement
// (cs2extract.go runCS2Extraction): it carries no items and only moves the
// label to FINISHING_LABEL.
export const PROMOTE_FAMILY = 'promote';

// FINISH_AFTER are the families whose closing payload is the last word before
// a silent tail (sounds, then weapons; promote follows).
const FINISH_AFTER = ['sounds', 'weapons'];

// assetFamilyForStep maps a step label (what onStep fired before each
// awaited family) to the spectra:asset-progress family its payloads
// carry — THE step→family gate both renderers use, so the determinate
// bar only ever shows numbers for the family actually running: a stale
// payload from the previous step, or a concurrent run's payload for
// another family, never drives it. Unknown/empty step → '' (no family
// matches → the indeterminate bar).
export function assetFamilyForStep(label) {
  return ASSET_FAMILIES.find((f) => f.label === label)?.family || '';
}

// extractAllAssets runs the ONE in-app extraction (extractAll: a single call,
// the same steps the CLI runs) under the caller's busy gate. The call runs the
// kinds in order, so onStep(label) fires with the kind's label when its first
// progress payload arrives (map data is armed before the call); the caller
// clears the label when the run ends. Every kind is reported even when an
// earlier one fails, and a rejected call fails every kind with its error.
// Resolves with:
//   msg    — "Extracted 3 maps, 120 icons, 45 sounds." ("" when
//            nothing succeeded or any kind failed: the run is all-or-nothing), and
//   notes  — non-failing findings from the map steps (may be empty),
//   error  — the aggregated failure text ("" when every kind succeeded),
//            or "Nothing extracted." when no kind reported anything.
// The caller owns the busy flag, the post-run refreshes and the screen's
// rules — this function only runs the call and aggregates.
export async function extractAllAssets({ dir = '', onStep = () => {} } = {}) {
  let current = '';
  const enter = (label) => {
    if (label === current) return;
    current = label;
    onStep(label);
  };
  enter(ASSET_FAMILIES[0].label);
  const off = onAssetProgress((p) => {
    if (p?.family === PROMOTE_FAMILY) {
      enter(FINISHING_LABEL);
      return;
    }
    const fam = ASSET_FAMILIES.find((f) => f.family === p?.family);
    if (!fam) return;
    const closing = p.total > 0 && p.done >= p.total;
    enter(closing && FINISH_AFTER.includes(fam.family) ? FINISHING_LABEL : fam.label);
  });
  let report = null;
  let runError = '';
  try {
    report = await extractAll(dir);
  } catch (e) {
    runError = errText(e) || 'extraction failed';
  } finally {
    off();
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
