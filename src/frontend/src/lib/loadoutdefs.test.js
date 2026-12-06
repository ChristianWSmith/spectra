// loadoutdefs.test.js — the pure arithmetic and validation behind the
// four side-specific buy thresholds (Analysis rules → loadout cards +
// LoadoutEditor). Distinct from loadout.test.js, which covers
// lib/replay/loadout.js (the held-item/main-weapon rules).
// Run from frontend/: node --test src/lib/loadoutdefs.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  LOADOUT_CATEGORIES,
  TEAM_SIZE,
  MAX_UTILITY,
  catalogMap,
  loadoutValue,
  maxQty,
  qtyIssue,
  orderIssue,
} from './loadoutdefs.js';

const CATALOG = [
  { id: 'AK-47', category: 'primary', price: 2700 },
  { id: 'MP9', category: 'primary', price: 1250 },
  { id: 'Glock-18', category: 'secondary', price: 200 },
  { id: 'Five-SeveN', category: 'secondary', price: 500 },
  { id: 'Kevlar + Helmet', category: 'armor', price: 1000 },
  { id: 'Kevlar', category: 'armor', price: 650 },
  { id: 'Flashbang', category: 'utility', price: 200 },
  { id: 'Smoke Grenade', category: 'utility', price: 300 },
  { id: 'HE Grenade', category: 'utility', price: 300 },
  { id: 'Molotov', category: 'utility', price: 400 },
  { id: 'Decoy Grenade', category: 'utility', price: 50 },
  { id: 'Defuse Kit', category: 'kit', price: 400 },
];
const byId = catalogMap(CATALOG);

test('the category order the editor renders in is fixed and complete', () => {
  assert.deepEqual(LOADOUT_CATEGORIES, ['primary', 'secondary', 'armor', 'utility', 'kit']);
});

test('loadoutValue sums price × qty and is null when a price is unknown', () => {
  assert.equal(loadoutValue([], byId), 0);
  assert.equal(
    loadoutValue(
      [
        { id: 'AK-47', qty: 1 },
        { id: 'Kevlar + Helmet', qty: 1 },
        { id: 'Flashbang', qty: 2 },
        { id: 'Smoke Grenade', qty: 1 },
      ],
      byId,
    ),
    2700 + 1000 + 200 * 2 + 300,
  );
  // An id the catalog does not price is UNKNOWN, never a fabricated 0.
  assert.equal(loadoutValue([{ id: 'No Such Gun', qty: 1 }], byId), null);
});

test('maxQty: weapons, armor and the kit are one; a flashbang two; other grenades one', () => {
  assert.equal(maxQty({ id: 'AK-47', category: 'primary' }), 1);
  assert.equal(maxQty({ id: 'Kevlar', category: 'armor' }), 1);
  assert.equal(maxQty({ id: 'Defuse Kit', category: 'kit' }), 1);
  assert.equal(maxQty({ id: 'Flashbang', category: 'utility' }), 2);
  assert.equal(maxQty({ id: 'flashbang', category: 'utility' }), 2); // id spelling
  assert.equal(maxQty({ id: 'Smoke Grenade', category: 'utility' }), 1);
  assert.equal(maxQty({ id: 'Molotov', category: 'utility' }), 1);
  assert.equal(maxQty(null), 1);
});

test('qtyIssue: the per-item cap and the four-grenade ceiling', () => {
  assert.equal(qtyIssue([]), null);
  assert.equal(
    qtyIssue([
      { id: 'Flashbang', category: 'utility', qty: 2 },
      { id: 'Smoke Grenade', category: 'utility', qty: 1 },
      { id: 'Molotov', category: 'utility', qty: 1 },
    ]),
    null,
  );
  // A third flashbang breaks its own cap before the total is even looked at.
  assert.deepEqual(
    qtyIssue([{ id: 'Flashbang', category: 'utility', qty: 3 }]),
    { kind: 'item', id: 'Flashbang', max: 2 },
  );
  // Two flashes + three singles: legal per item, the ceiling says no.
  assert.deepEqual(
    qtyIssue([
      { id: 'Flashbang', category: 'utility', qty: 2 },
      { id: 'Smoke Grenade', category: 'utility', qty: 1 },
      { id: 'HE Grenade', category: 'utility', qty: 1 },
      { id: 'Molotov', category: 'utility', qty: 1 },
    ]),
    { kind: 'utility', max: MAX_UTILITY },
  );
  // Weapons never count toward the grenade ceiling.
  assert.equal(
    qtyIssue([
      { id: 'AK-47', category: 'primary', qty: 1 },
      { id: 'Glock-18', category: 'secondary', qty: 1 },
      { id: 'Kevlar + Helmet', category: 'armor', qty: 1 },
      { id: 'Defuse Kit', category: 'kit', qty: 1 },
    ]),
    null,
  );
});

// The stored halves: T force = Galil AR (1800), T full = AK-47 + helmet
// (3700); CT force = MP9 (1250), CT full = MP9 + helmet (2250).
const LOADOUTS = {
  force: {
    t: [{ id: 'Galil AR', qty: 1 }],
    ct: [{ id: 'MP9', qty: 1 }],
  },
  full: {
    t: [
      { id: 'AK-47', qty: 1 },
      { id: 'Kevlar + Helmet', qty: 1 },
    ],
    ct: [
      { id: 'MP9', qty: 1 },
      { id: 'Kevlar + Helmet', qty: 1 },
    ],
  },
};
const FIXTURE_BY_ID = catalogMap([
  ...CATALOG,
  { id: 'Galil AR', category: 'primary', price: 1800 },
]);

test('orderIssue: lowering Full below Force on the same side is refused', () => {
  // 1900 sits between the stored CT force (1250) and full (2250) — legal.
  assert.equal(
    orderIssue({
      side: 'ct',
      tier: 'full',
      items: [{ id: 'MP9', qty: 1 }, { id: 'Kevlar', qty: 1 }],
      loadouts: LOADOUTS,
      byId: FIXTURE_BY_ID,
    }),
    null,
  );

  const below = orderIssue({
    side: 'ct',
    tier: 'full',
    items: [{ id: 'Glock-18', qty: 1 }], // 200 < 1250 (the stored CT force)
    loadouts: LOADOUTS,
    byId: FIXTURE_BY_ID,
  });
  assert.deepEqual(below, { code: 'full-below-force', side: 'ct', tier: 'full' });
});

test('orderIssue: raising Force above the stored Full is refused (both directions)', () => {
  const above = orderIssue({
    side: 'ct',
    tier: 'force',
    items: [{ id: 'Kevlar + Helmet', qty: 1 }, { id: 'AK-47', qty: 1 }], // 3700 > 2250
    loadouts: LOADOUTS,
    byId: FIXTURE_BY_ID,
  });
  assert.deepEqual(above, { code: 'force-above-full', side: 'ct', tier: 'force' });

  // Exactly equal is legal (Full ≥ Force, not strictly greater).
  assert.equal(
    orderIssue({
      side: 'ct',
      tier: 'force',
      items: [{ id: 'MP9', qty: 1 }, { id: 'Kevlar + Helmet', qty: 1 }], // 1250 + 1000 = 2250
      loadouts: LOADOUTS,
      byId: FIXTURE_BY_ID,
    }),
    null,
  );
});

test('orderIssue: an un-priceable side is never pre-judged (the backend owns it)', () => {
  assert.equal(
    orderIssue({
      side: 't',
      tier: 'force',
      items: [{ id: 'Galil AR', qty: 1 }],
      loadouts: LOADOUTS,
      byId: byId, // Galil AR unpriced here
    }),
    null,
  );
  assert.equal(orderIssue({ side: 'ct', tier: 'full', items: [], loadouts: null, byId }), null);
});

test('the team threshold is five players’ worth of one loadout', () => {
  assert.equal(TEAM_SIZE, 5);
  const v = loadoutValue([{ id: 'MP9', qty: 1 }, { id: 'Kevlar + Helmet', qty: 1 }], FIXTURE_BY_ID);
  assert.equal(v * TEAM_SIZE, (1250 + 1000) * 5);
});
