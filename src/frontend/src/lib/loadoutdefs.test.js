// loadoutdefs.test.js — the pure arithmetic and validation behind the
// four side-specific buy thresholds (Analysis rules → loadout cards +
// LoadoutEditor). Distinct from loadout.test.js, which covers
// lib/replay/loadout.js (the held-item/main-weapon rules).
// Run from frontend/: node --test src/lib/loadoutdefs.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  LOADOUT_CATEGORIES,
  RADIO_CATEGORIES,
  TEAM_SIZE,
  MAX_UTILITY,
  catalogMap,
  isRadioCategory,
  loadoutValue,
  maxQty,
  pickBlocked,
  pickerRows,
  qtyOf,
  qtyIssue,
  sideAllowed,
  utilityCount,
  orderIssue,
  loadoutOrder,
  loadoutLines,
} from './loadoutdefs.js';
import { gearCategory } from './econ.js';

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

// The extracted purchase side (items_game.txt used_by_classes, verified 2026-12-13): the
// catalog carries it as `side`, so the picker and sideAllowed read the same data.
const T_SIDE = ['Glock-18', 'Tec-9', 'Galil AR', 'AK-47', 'SG 553', 'G3SG1', 'MAC-10', 'Sawed-Off', 'Molotov'];
const CT_SIDE = ['P2000', 'USP-S', 'Five-SeveN', 'FAMAS', 'M4A4', 'M4A1', 'AUG', 'SCAR-20', 'MP9', 'MAG-7',
  'Incendiary Grenade', 'Defuse Kit'];
for (const row of CATALOG) {
  if (T_SIDE.includes(row.id)) row.side = 't';
  else if (CT_SIDE.includes(row.id)) row.side = 'ct';
}
const rowOf = (id) => ({ id, side: T_SIDE.includes(id) ? 't' : CT_SIDE.includes(id) ? 'ct' : '' });
const byId = catalogMap(CATALOG);

test('the category order the editor renders in is fixed and complete', () => {
  assert.deepEqual(LOADOUT_CATEGORIES, ['primary', 'secondary', 'armor', 'utility', 'kit']);
});

test('loadoutValue counts a missing or non-positive quantity as 1, as the Go side does', () => {
  // AK-47 is 2700 in the catalog (see the sum below); a missing or <=0 qty is one AK-47.
  assert.equal(loadoutValue([{ id: 'AK-47' }], byId), 2700);
  assert.equal(loadoutValue([{ id: 'AK-47', qty: 0 }], byId), 2700);
  assert.equal(loadoutValue([{ id: 'AK-47', qty: -3 }], byId), 2700);
  assert.equal(loadoutValue([{ id: 'AK-47', qty: 2 }], byId), 5400);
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

// --- side restrictions, sorting, radio behavior, picker enforcement -------

test('sideAllowed: reads the extracted side; an unsided row is allowed on both', () => {
  for (const id of T_SIDE) {
    assert.equal(sideAllowed(rowOf(id), 't'), true, id);
    assert.equal(sideAllowed(rowOf(id), 'ct'), false, id);
  }
  for (const id of CT_SIDE) {
    assert.equal(sideAllowed(rowOf(id), 'ct'), true, id);
    assert.equal(sideAllowed(rowOf(id), 't'), false, id);
  }
  // Both sides (no extracted side): the Zeus, the armor sets, the shared guns and grenades.
  for (const id of ['Zeus x27', 'Kevlar Vest', 'Kevlar + Helmet', 'AWP', 'Flashbang', 'Smoke Grenade', 'HE Grenade']) {
    assert.equal(sideAllowed(rowOf(id), 't'), true, id);
    assert.equal(sideAllowed(rowOf(id), 'ct'), true, id);
  }
  // A row with no side field at all is offered to both sides (an unknown side is never restricted).
  assert.equal(sideAllowed({ id: '__unsided__' }, 't'), true);
  assert.equal(sideAllowed({ id: '__unsided__' }, 'ct'), true);
  assert.equal(sideAllowed(null, 't'), true);
});

test('pickerRows: side-filtered and sorted price high → low within a category', () => {
  const util = CATALOG.filter((c) => c.category === 'utility');
  // T: the Molotov is offered and leads (400); CT: it is filtered out and
  // the smoke leads. Equal prices keep their catalog order (stable sort).
  assert.deepEqual(
    pickerRows(util, 't', []).map((r) => r.id),
    ['Molotov', 'Smoke Grenade', 'HE Grenade', 'Flashbang', 'Decoy Grenade'],
  );
  assert.deepEqual(
    pickerRows(util, 'ct', []).map((r) => r.id),
    ['Smoke Grenade', 'HE Grenade', 'Flashbang', 'Decoy Grenade'],
  );
  // Primary: AK (T-only) and MP9 (CT-only) never appear together.
  const prim = CATALOG.filter((c) => c.category === 'primary');
  assert.deepEqual(pickerRows(prim, 't', []).map((r) => r.id), ['AK-47']);
  assert.deepEqual(pickerRows(prim, 'ct', []).map((r) => r.id), ['MP9']);
});

test('pickerRows: a saved side-filtered item is shown, never stripped', () => {
  const kit = CATALOG.filter((c) => c.category === 'kit'); // Defuse Kit only
  // CT: offered. T: not offered — unless the draft already saves it, in
  // which case it stays visible (user data) and can only be removed.
  assert.equal(pickerRows(kit, 'ct', []).length, 1);
  assert.equal(pickerRows(kit, 't', []).length, 0);
  assert.deepEqual(
    pickerRows(kit, 't', [{ id: 'Defuse Kit', qty: 1 }]).map((r) => r.id),
    ['Defuse Kit'],
  );
  // Removing it takes it out of the offer too (it cannot be re-picked).
  assert.equal(pickerRows(kit, 't', []).length, 0);
  // The same rule on a radio category: a saved MP9 on the T side stays.
  const prim = CATALOG.filter((c) => c.category === 'primary');
  assert.deepEqual(
    pickerRows(prim, 't', [{ id: 'MP9', qty: 1 }]).map((r) => r.id),
    ['AK-47', 'MP9'],
  );
});

test('radio categories: primary, secondary and armor are single-select', () => {
  assert.deepEqual(RADIO_CATEGORIES, ['primary', 'secondary', 'armor']);
  for (const cat of ['primary', 'secondary', 'armor']) {
    assert.equal(isRadioCategory(cat), true, cat);
  }
  // Grenades and Miscellaneous (kit + zeus) stay multi-select.
  for (const cat of ['utility', 'kit']) {
    assert.equal(isRadioCategory(cat), false, cat);
  }
});

test('maxQty: a draft item carries no category — a flashbang still reports 2', () => {
  // The stored/draft shape is {id, qty} only. Deriving the cap from the
  // id alone is what keeps the "At most N" copy truthful for flashbangs.
  assert.equal(maxQty({ id: 'Flashbang', qty: 2 }), 2);
  assert.equal(maxQty({ id: 'Flashbang', qty: 1 }), 2);
  assert.equal(maxQty({ id: 'Smoke Grenade', qty: 1 }), 1);
  assert.equal(qtyOf([{ id: 'Flashbang', qty: 2 }], 'Flashbang'), 2);
  assert.equal(qtyOf([{ id: 'Flashbang', qty: 2 }], 'Smoke Grenade'), 0);
  assert.equal(qtyOf([], 'Flashbang'), 0);
});

test('pickBlocked: four grenades disable the remaining picks, never an error', () => {
  const four = [
    { id: 'Flashbang', qty: 2 },
    { id: 'Smoke Grenade', qty: 1 },
    { id: 'HE Grenade', qty: 1 },
  ];
  assert.equal(utilityCount(four, byId), MAX_UTILITY);
  const smoke = CATALOG.find((c) => c.id === 'Smoke Grenade');
  const molotov = CATALOG.find((c) => c.id === 'Molotov');
  // An unselected grenade cannot be added any more — the picker says why.
  assert.deepEqual(pickBlocked(molotov, four, byId), { kind: 'utility', max: MAX_UTILITY });
  // A SELECTED item is never blocked: clicking it removes it (legal).
  assert.equal(pickBlocked(smoke, four, byId), null);
  // Before the ceiling everything is pickable, and non-utility never blocks.
  assert.equal(pickBlocked(molotov, [], byId), null);
  assert.equal(pickBlocked(CATALOG.find((c) => c.id === 'AK-47'), four, byId), null);
});

// loadoutOrder — the card order is the economy gear table's order (econ.js gearCompare).
// The catalog ids are the canonical spellings, so each must land in its own category,
// never "unknown" (an unknown id would sort last and read as a missing item).
const CATALOG_CATEGORIES = {
  primary: ['Galil AR', 'FAMAS', 'AK-47', 'M4A4', 'M4A1', 'SG 553', 'AUG', 'SSG 08', 'AWP', 'SCAR-20', 'G3SG1',
    'MP7', 'MP9', 'PP-Bizon', 'MAC-10', 'UMP-45', 'P90', 'MP5-SD', 'Sawed-Off', 'Nova', 'MAG-7', 'XM1014', 'M249', 'Negev'],
  secondary: ['P2000', 'Glock-18', 'P250', 'Desert Eagle', 'Five-SeveN', 'Dual Berettas', 'Tec-9', 'CZ75 Auto', 'USP-S', 'R8 Revolver'],
  armor: ['Kevlar Vest', 'Kevlar + Helmet'],
  kit: ['Defuse Kit'],
  zeus: ['Zeus x27'],
  utility: ['HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade'],
};

test('every catalog id has its economy category, never unknown', () => {
  for (const [cat, ids] of Object.entries(CATALOG_CATEGORIES)) {
    for (const id of ids) assert.equal(gearCategory(id), cat, id);
  }
});

test('loadoutOrder: a shuffled card reads primary, secondary, armor, kit, Zeus, utility', () => {
  const stored = [
    { id: 'Flashbang', qty: 2 }, { id: 'Defuse Kit', qty: 1 }, { id: 'Kevlar + Helmet', qty: 1 },
    { id: 'Zeus x27', qty: 1 }, { id: 'Glock-18', qty: 1 }, { id: 'M4A1', qty: 1 },
  ];
  assert.deepEqual(
    loadoutOrder(stored).map((x) => [x.id, x.qty]),
    [['M4A1', 1], ['Glock-18', 1], ['Kevlar + Helmet', 1], ['Defuse Kit', 1], ['Zeus x27', 1], ['Flashbang', 2]],
  );
});

test('loadoutOrder: within a category the stored order holds; nothing dropped; input not mutated', () => {
  const stored = [{ id: 'MP9', qty: 1 }, { id: 'AK-47', qty: 1 }, { id: 'Mystery', qty: 3 }, { id: 'Galil AR', qty: 1 }];
  const before = JSON.stringify(stored);
  assert.deepEqual(loadoutOrder(stored).map((x) => x.id), ['MP9', 'AK-47', 'Galil AR', 'Mystery']);
  assert.equal(JSON.stringify(stored), before);
  assert.deepEqual(loadoutOrder(undefined), []);
});

// loadoutLines — the card's two lines: the economy gear table's split (econ.js
// splitGearLines) over the card's {id, qty} rows, in loadoutOrder's order and NEVER
// mirrored (a card is a definition, not a table half — the CT gear column's
// right-to-left read is the Economy table's own convention, and it has no side here).
test('loadoutLines: guns and armour on line one, kit/Zeus/grenades under them, in loadoutOrder order', () => {
  const stored = [
    { id: 'Flashbang', qty: 2 }, { id: 'Defuse Kit', qty: 1 }, { id: 'Kevlar + Helmet', qty: 1 },
    { id: 'Zeus x27', qty: 1 }, { id: 'Glock-18', qty: 1 }, { id: 'M4A1', qty: 1 },
  ];
  const before = JSON.stringify(stored);
  const { top, rest } = loadoutLines(stored);
  assert.deepEqual(top.map((x) => [x.id, x.qty]), [['M4A1', 1], ['Glock-18', 1], ['Kevlar + Helmet', 1]]);
  assert.deepEqual(rest.map((x) => [x.id, x.qty]), [['Defuse Kit', 1], ['Zeus x27', 1], ['Flashbang', 2]]);
  // The lines are loadoutOrder's rows, split — nothing dropped, nothing reordered,
  // and no CT mirror (the concatenation reads primary-first, like a T card).
  assert.deepEqual([...top, ...rest].map((x) => x.id), loadoutOrder(stored).map((x) => x.id));
  assert.equal(JSON.stringify(stored), before);
});

test('loadoutLines: a loadout with nothing on one line gets an empty line, never a blank one', () => {
  assert.deepEqual(loadoutLines([{ id: 'Glock-18', qty: 1 }]).rest, []);
  assert.deepEqual(loadoutLines([{ id: 'Smoke Grenade', qty: 1 }]).top, []);
  assert.deepEqual(loadoutLines([]), { top: [], rest: [] });
});
