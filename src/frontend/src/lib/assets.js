import { plural } from './fmt.js';
// assets.js — THE shared CS2 asset-extraction driver: the three-family
// sequence (map data → icons → sounds), the step
// labels the ONE progress widget (StatusChip) renders, the
// spectra:asset-progress family each step's payloads carry, and the
// aggregated outcome wording. Settings' CS2 assets section and the
// launch prompt (MapPackPrompt.svelte) both run it — one home for the
// step order, the per-family aggregation and the result message, so the
// two surfaces can never drift apart.
//
// All three extractors serialize on the Go side (mappack's extractMu),
// so a run started here simply queues behind Replay's background icon
// auto-extract or another surface's run. Valve IP stays local — see
// internal/mappack.
import { extractMapPacks, extractIcons, extractSounds, extractWeaponData, errText } from './services.js';
// The held failure line behind the floating indicator (Q2): the three
// extractors are wrapped runWork('assets', …) inside services.js, but
// THIS function resolves {error} instead of rejecting, so the aggregated
// outcome is reported here — the one place it is computed.
import { reportWorkError } from './workstate.svelte.js';

// The three families in extraction order. `label` is the step text the
// caller shows while the family runs; `family` is the payload family
// that step's extractor emits on spectra:asset-progress (mappackservice.go's
// shared emitter — all three emit now), which the renderers gate their
// determinate bar on through assetFamilyForStep; `failKey` prefixes that
// family's entry in the aggregated error; `noun` is the singular result
// word ("3 maps", "1 icon").
const ASSET_FAMILIES = [
  {
    family: 'map-packs',
    label: 'map data',
    failKey: 'map data',
    noun: 'map',
    run: (dir) => extractMapPacks(dir),
    count: (out) => (out && out.maps ? out.maps.length : 0),
    errors: (out) => (out && out.errors) || [],
  },
  {
    family: 'icons',
    label: 'icons',
    failKey: 'icons',
    noun: 'icon',
    run: (dir) => extractIcons(dir),
    // count = the equipment + notice set PLUS the map logos (Go's
    // IconManifest splits them: Count stays equipment-only for
    // Settings' "Equipment" row, MapCount carries the maps), so
    // "Extracted N icons" never under-reports what this family wrote.
    count: (out) => ((out && out.count) || 0) + ((out && out.mapCount) || 0),
    errors: (out) => (out && out.note ? [out.note] : []),
  },
  {
    family: 'sounds',
    label: 'sounds',
    failKey: 'sounds',
    noun: 'sound',
    run: (dir) => extractSounds(dir),
    count: (out) => (out && out.count) || 0,
    errors: (out) => (out && out.note ? [out.note] : []),
  },
  {
    // The weapon stats (weapons.json) come from the same install, through
    // the same shared extraction the CLI runs (cs2extract.go). No progress
    // payload: the step is one read, so the renderers keep the indeterminate bar.
    family: 'weapons',
    label: 'weapons',
    failKey: 'weapons',
    noun: 'weapon',
    run: (dir) => extractWeaponData(dir),
    count: (out) => (out && out.count) || 0,
    errors: (out) => (out && out.errors) || [],
  },
];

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

// extractAllAssets runs the three extractions SEQUENTIALLY (one call
// into the shared Go lock at a time) under the caller's busy gate:
// onStep(label) fires before each family starts (the caller clears the
// label when the run ends), and every part is attempted even when an
// earlier one fails. Resolves with:
//   msg    — "Extracted 3 maps, 120 icons, 45 sounds." ("" when
//            nothing succeeded), and
//   error  — the aggregated failure text ("" when every part succeeded),
//            or "Nothing extracted." when no family reported anything.
// The caller owns the busy flag, the progress subscription and the
// post-run refreshes — this function only sequences and aggregates.
export async function extractAllAssets({ dir = '', onStep = () => {} } = {}) {
  const done = [];
  const failed = [];
  for (const fam of ASSET_FAMILIES) {
    onStep(fam.label);
    try {
      const out = await fam.run(dir);
      const n = fam.count(out);
      const errs = fam.errors(out);
      if (n > 0) done.push(`${n} ${fam.noun}${plural(n)}`);
      if (errs.length) failed.push(`${fam.failKey}: ${errs[0]}`);
      else if (n === 0) failed.push(`${fam.failKey}: nothing extracted`);
    } catch (e) {
      failed.push(`${fam.failKey}: ${errText(e)}`);
    }
  }
  const msg = done.length ? `Extracted ${done.join(', ')}.` : '';
  const error = failed.length
    ? `${failed.join('; ')}.`
    : !done.length && !failed.length
      ? 'Nothing extracted.'
      : '';
  // Failures are never hidden (Q2): a partial or total failure rides the
  // indicator's error line until the user dismisses it. Silent success —
  // the callers' result lines and notes stay their own business.
  if (error) reportWorkError(error);
  return { msg, error };
}
