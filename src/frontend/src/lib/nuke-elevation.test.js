// Guard for de_nuke's elevation regions — the DERIVED ones (region data
// only; no rule logic lives here — lib/replay/layers.js is the canonical
// evaluator this test drives).
//
// Since the derivation landed, extraction computes every map's
// elevation_regions from the local install's collision geometry and
// writes them into the DATA-DIR pack ($XDG_DATA_HOME/spectra/maps/<map>/
// meta.json). The repo-shipped pack (frontend/public/maps) carries NONE —
// pinned below. So this file has two halves:
//
//  1. the repo copy must ship no elevation_regions (never hand-authored,
//     never committed);
//  2. (skip-if-absent) the DERIVED data-dir regions must reproduce the
//     2026-11-08 in-game setpos_exact verdicts — the 50 samples below are
//     transcribed from that session (the raw capture is not in the repo,
//     so the samples live here as constants). Every measured boundary
//     point marks with the right verdict (Above → ⊥ 'above', Below → 'T'
//     below), including the six y≈−1360 Below-south points the old
//     single box (y ≥ −1350) missed entirely — the regression that
//     motivated the split.
//
// The structural half is shape-INDEPENDENT on purpose: a derived set is
// not a fixed list of rectangles, so what is pinned is the contract every
// derivation must satisfy — grid-aligned boxes, one threshold set per
// connected structure (first-match can then never flip a verdict inside
// it), scope bounds taken from the map's own floor bands, and the
// first-match ordering rule the renderer reads by.
//
// Run: node --test src/lib/nuke-elevation.test.js   (from frontend/;
// the lib test glob src/lib/*.test.js picks it up too).
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, existsSync } from 'node:fs';
import { homedir } from 'node:os';

import { elevationFor } from './replay/layers.js';

// The data-dir pack, resolved like the app resolves it (internal/data:
// XDG_DATA_HOME wins, then ~/.local/share).
const dataRoot = process.env.XDG_DATA_HOME || `${homedir()}/.local/share`;
const derivedMetaPath = `${dataRoot}/spectra/maps/de_nuke/meta.json`;
const derived = existsSync(derivedMetaPath)
  ? JSON.parse(readFileSync(derivedMetaPath, 'utf8')).elevation_regions
  : null;

const repoMeta = JSON.parse(
  readFileSync(new URL('../../public/maps/de_nuke/meta.json', import.meta.url), 'utf8'),
);

test('the repo-shipped pack carries no elevation_regions (regions are derived at extraction)', () => {
  assert.equal(repoMeta.elevation_regions, undefined);
});

// --- measured boundary samples (setpos_exact, 2026-11-08) ------------------
// [label, x, y, z]; z is the surface the sample was taken at: Above
// samples stand ON the structure (rafter −127.97, catwalk −586..−640),
// Below samples stand UNDER it (rafter −392..−416, catwalk −767.97).
const ABOVE = 'above';
const BELOW = 'below';
const samples = [
  // Rafter — Above (z −127.96875): the three strips of the C open south.
  ['rafter above north', 305.03125, -292.03125, -127.96875, ABOVE],
  ['rafter above north', 974.96875, -280.062134, -127.96875, ABOVE],
  ['rafter above north', 974.908752, -318.750366, -127.96875, ABOVE],
  ['rafter above north', 305.03125, -315.444702, -127.96875, ABOVE],
  ['rafter above east', 974.962769, -280.03125, -127.96875, ABOVE],
  ['rafter above east', 991.954651, -945.927246, -127.96875, ABOVE],
  ['rafter above east', 957.220154, -950.458618, -127.96875, ABOVE],
  ['rafter above east', 960.447632, -280.03125, -127.96875, ABOVE],
  ['rafter above west', 305.039703, -292.03125, -127.96875, ABOVE],
  ['rafter above west', 288.02948, -947.970703, -127.96875, ABOVE],
  ['rafter above west', 319.834534, -949.710632, -127.96875, ABOVE],
  ['rafter above west', 317.417969, -292.050171, -127.96875, ABOVE],
  // Rafter — Below: 2-point edge lines traced from underneath.
  ['rafter below north', 917.312317, -334.028625, -401.594849, BELOW],
  ['rafter below north', 352.033295, -331.067261, -413.96875, BELOW],
  ['rafter below east', 956.072571, -432.054688, -415.96875, BELOW],
  ['rafter below east', 959.927917, -977.904846, -415.96875, BELOW],
  ['rafter below west', 328.044983, -352.03125, -415.96875, BELOW],
  ['rafter below west', 336.552887, -824.686768, -391.96875, BELOW],
  // Catwalk — Above.
  ['catwalk above south', 943.968689, -1317.96875, -639.96875, ABOVE],
  ['catwalk above south', 340.081451, -1317.944092, -639.96875, ABOVE],
  ['catwalk above south', 340.06897, -1259.744629, -632.96875, ABOVE],
  ['catwalk above south', 943.936035, -1267.994141, -639.96875, ABOVE],
  ['catwalk above east', 937.192566, -265.287842, -639.96875, ABOVE],
  ['catwalk above east', 884.037476, -260.088013, -639.96875, ABOVE],
  ['catwalk above east', 882.390747, -1317.967529, -639.96875, ABOVE],
  ['catwalk above east', 943.926331, -1317.9198, -639.96875, ABOVE],
  ['catwalk above west', 396.050079, -553.06189, -585.96875, ABOVE],
  ['catwalk above west', 340.03125, -557.389587, -632.96875, ABOVE],
  ['catwalk above west', 340.03125, -1317.947876, -639.96875, ABOVE],
  ['catwalk above west', 394.612305, -1316.102783, -639.96875, ABOVE],
  ['catwalk above overhang', 883.546875, -332.046021, -597.96875, ABOVE],
  ['catwalk above overhang', 800.648682, -330.916138, -639.96875, ABOVE],
  ['catwalk above overhang', 800.057983, -259.451477, -639.96875, ABOVE],
  ['catwalk above overhang', 883.836548, -259.813965, -639.96875, ABOVE],
  // Catwalk — Below (all z −767.96875).
  ['catwalk below south', 943.968384, -1276.04187, -767.96875, BELOW],
  ['catwalk below south', 943.967163, -1359.96875, -767.96875, BELOW],
  ['catwalk below south', 337.112762, -1359.968628, -767.96875, BELOW],
  ['catwalk below south', 340.03125, -1260.016602, -767.96875, BELOW],
  ['catwalk below east', 881.845703, -272.03125, -767.96875, BELOW],
  ['catwalk below east', 943.937378, -272.049133, -767.96875, BELOW],
  ['catwalk below east', 943.96875, -1359.959106, -767.96875, BELOW],
  ['catwalk below east', 881.94043, -1359.945557, -767.96875, BELOW],
  ['catwalk below west', 401.506958, -1359.96875, -767.96875, BELOW],
  ['catwalk below west', 394.050354, -560.053162, -767.96875, BELOW],
  ['catwalk below west', 340.048187, -560.046265, -767.96875, BELOW],
  ['catwalk below west', 337.093109, -1359.96875, -767.96875, BELOW],
  ['catwalk below overhang', 882.169617, -272.03064, -767.96875, BELOW],
  ['catwalk below overhang', 816.040527, -272.03125, -767.96875, BELOW],
  ['catwalk below overhang', 816.102722, -337.398682, -767.96875, BELOW],
  ['catwalk below overhang', 884.168579, -337.922607, -767.96875, BELOW],
];

// The six Below-south samples at y ≈ −1360 — the concrete regression:
// the OLD catwalk box (y: −1350, h: 1153.4) contained NONE of them, so
// they claimed no box at all and drew no mark. The south edge must be
// snapped to −1360 (or further south) in whatever rect claims them.
const regressionSix = [
  [943.967163, -1359.96875],
  [337.112762, -1359.968628],
  [943.96875, -1359.959106],
  [881.94043, -1359.945557],
  [401.506958, -1359.96875],
  [337.093109, -1359.96875],
];

const containsXY = (r, x, y) => x >= r.x && x < r.x + r.w && y >= r.y && y < r.y + r.h;
const scopeOf = (r) => ({
  reference_z: r.reference_z,
  above: r.above,
  below: r.below,
  ...('z_min' in r ? { z_min: r.z_min } : {}),
  ...('z_max' in r ? { z_max: r.z_max } : {}),
});

// Closed-interval touch: a shared edge counts as touching, interiors may
// overlap — but a positive gap on BOTH axes separates.
function touch(a, b) {
  return (
    Math.max(a.x, b.x) <= Math.min(a.x + a.w, b.x + b.w) &&
    Math.max(a.y, b.y) <= Math.min(a.y + a.h, b.y + b.h)
  );
}

// The regions claiming one sample point — the structure whose verdicts
// the sample pins. Flood-filled over touch(), regardless of thresholds,
// so a threshold change inside a connected structure is visible.
function structureAt(regions, x, y) {
  const seed = regions.findIndex((r) => containsXY(r, x, y));
  if (seed < 0) return null;
  const seen = new Set([seed]);
  const queue = [seed];
  while (queue.length) {
    const i = queue.pop();
    for (let j = 0; j < regions.length; j++) {
      if (!seen.has(j) && touch(regions[i], regions[j])) {
        seen.add(j);
        queue.push(j);
      }
    }
  }
  return [...seen].map((i) => regions[i]);
}

const derivedRegions = () => {
  assert.ok(derived, `derived regions absent — run a CS2 extraction first (${derivedMetaPath})`);
  return derived;
};

// --- 1. every measured point marks with the right verdict -------------------

test('derived regions: measured boundary samples mark Above ⊥ / Below T', { skip: !derived }, () => {
  const regions = derivedRegions();
  assert.equal(samples.length, 50);
  for (const [label, x, y, z, want] of samples) {
    assert.equal(
      elevationFor(x, y, z, regions),
      want,
      `${label}: elevationFor(${x}, ${y}, ${z})`,
    );
  }
});

test('derived regions: the six y≈−1360 Below-south samples are claimed and mark T', { skip: !derived }, () => {
  const regions = derivedRegions();
  for (const [x, y] of regressionSix) {
    assert.ok(
      regions.some((r) => containsXY(r, x, y)),
      `(${x}, ${y}) not inside any derived region`,
    );
    assert.equal(elevationFor(x, y, -767.96875, regions), 'below', `(${x}, ${y})`);
  }
});

// --- 2. shape-independent contract of every derived set ---------------------

test('derived regions: grid-aligned boxes with sane thresholds', { skip: !derived }, () => {
  const regions = derivedRegions();
  assert.ok(regions.length > 0, 'the derivation produced nothing for de_nuke');
  const PITCH = 16; // the sampling grid pitch (mappack/elevation.go)
  for (const [i, r] of regions.entries()) {
    const at = `region[${i}] ${JSON.stringify(scopeOf(r))}`;
    for (const k of ['x', 'y', 'w', 'h', 'reference_z', 'above', 'below']) {
      assert.ok(Number.isInteger(r[k]), `${at}: ${k} = ${r[k]} must be an integer`);
    }
    assert.ok(r.w >= PITCH && r.h >= PITCH, `${at}: degenerate box ${r.w}×${r.h}`);
    assert.equal(r.x % PITCH, 0, `${at}: x off the grid`);
    assert.equal(r.y % PITCH, 0, `${at}: y off the grid`);
    assert.equal(r.w % PITCH, 0, `${at}: w off the grid`);
    assert.equal(r.h % PITCH, 0, `${at}: h off the grid`);
    assert.equal(r.above, r.below, `${at}: symmetric thresholds`);
    assert.ok(r.above >= 1, `${at}: above = ${r.above} needs headroom`);
    // Floor scope comes from the map's own verticalsections bands only.
    if ('z_min' in r || 'z_max' in r) {
      const bound = 'z_min' in r ? r.z_min : r.z_max;
      assert.ok(bound === -495, `${at}: scope bound ${bound} is not the map's band boundary`);
    }
  }
});

test('derived regions: one threshold set per connected structure (no first-match flip)', { skip: !derived }, () => {
  const regions = derivedRegions();
  // Sample a structure from each measured cluster: whatever rect claims
  // the point, its whole touching component must carry ONE threshold set.
  const anchors = [
    samples[0],  // rafter, north strip
    samples[12], // rafter, from below
    samples[18], // catwalk, south
    samples[41], // catwalk, from below
  ];
  for (const [, x, y] of anchors) {
    const struct = structureAt(regions, x, y);
    assert.ok(struct && struct.length > 0, `(${x}, ${y}) claims no region`);
    const first = JSON.stringify(scopeOf(struct[0]));
    for (const r of struct) {
      assert.equal(JSON.stringify(scopeOf(r)), first,
        `threshold flip inside one connected structure at (${x}, ${y}): ${first} vs ${JSON.stringify(scopeOf(r))}`);
    }
  }
});

test('derived regions: first-match ordering (scoped first, then ascending area)', { skip: !derived }, () => {
  const regions = derivedRegions();
  const key = (r) => [
    'z_min' in r || 'z_max' in r ? 0 : 1,
    r.w * r.h,
    r.x,
    r.y,
    r.reference_z,
    r.above,
  ];
  for (let i = 1; i < regions.length; i++) {
    const a = key(regions[i - 1]);
    const b = key(regions[i]);
    let cmp = 0;
    for (let k = 0; k < a.length; k++) {
      if (a[k] !== b[k]) { cmp = a[k] < b[k] ? -1 : 1; break; }
    }
    assert.ok(cmp <= 0, `region[${i}] out of order: ${JSON.stringify(regions[i - 1])} then ${JSON.stringify(regions[i])}`);
  }
});
