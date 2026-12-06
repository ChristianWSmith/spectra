import { test } from 'node:test';
import assert from 'node:assert/strict';
import { econColumns, econValue, lossPips, verdictRanks, BUY_CLASSES } from './econ.js';

// Golden-demo shaped rows: equip/money pairs straight from the stored
// economy view, including the rows where the side's cash is smaller than
// the free spawn-issued default pistols it still holds (those are what
// used to push net worth below equipment value).
const goldenish = [
  { name: 'pistol round, free pistols held', equipCT: 4000, moneyCT: 600, equipT: 3600, moneyT: 1400 },
  { name: 'full buy spent to $100', equipCT: 11700, moneyCT: 1000, equipT: 20300, moneyT: 100 },
  { name: 'spend-to-zero side', equipCT: 21150, moneyCT: 750, equipT: 25700, moneyT: 15400 },
  { name: 'no cash at all', equipCT: 12000, moneyCT: 0, equipT: 0, moneyT: 0 },
];

test('net worth = equipment value + unspent money at the same freeze end', () => {
  for (const r of goldenish) {
    for (const key of ['ct', 't']) {
      const { equip, net } = econColumns(r, key);
      const cash = Number(key === 'ct' ? r.moneyCT : r.moneyT) || 0;
      assert.equal(equip, Number(key === 'ct' ? r.equipCT : r.equipT));
      assert.equal(net, equip + cash, `${r.name} (${key})`);
    }
  }
});

test('invariant: net worth is never below equipment value', () => {
  for (const r of goldenish) {
    for (const key of ['ct', 't']) {
      const { equip, net } = econColumns(r, key);
      assert.ok(
        net >= equip,
        `${r.name} (${key}): net ${net} < equip ${equip}`,
      );
    }
  }
  // Regression guard: the free spawn-issued default-pistol value must NOT
  // enter net worth. Subtracting it (the old formula) dropped net below
  // equipment value on every golden-demo row whose cash was smaller than
  // the value of the granted pistols the side still held — e.g. $600 of
  // cash against $1000 of USP-S (round 13 CT).
  for (const free of [0, 200, 600, 1000]) {
    const { equip, net } = econColumns({ equipCT: 4400, moneyCT: 600, freePistolCT: free }, 'ct');
    assert.equal(net, 5000, `free pistols (${free}) must not change net worth`);
    assert.ok(net >= equip, `equip ${equip} > net ${net}`);
  }
});

test('characterization: missing or non-numeric samples read 0', () => {
  assert.deepEqual(econColumns({}, 'ct'), { equip: 0, net: 0 });
  assert.deepEqual(econColumns({ equipCT: 'x', moneyCT: NaN }, 'ct'), { equip: 0, net: 0 });
  assert.deepEqual(econColumns({ equipT: 5000, moneyT: 250 }, 'ct'), { equip: 0, net: 0 });
  assert.deepEqual(econColumns({ equipT: 5000, moneyT: 250 }, 't'), { equip: 5000, net: 5250 });
});

test('characterization: econValue picks the metric (non-equip reads net worth)', () => {
  const r = { equipCT: 4000, moneyCT: 600 };
  assert.equal(econValue(r, 'ct', 'equip'), 4000);
  assert.equal(econValue(r, 'ct', 'networth'), 4600);
  assert.equal(econValue(r, 'ct', ''), 4600); // only two metrics exist
  assert.equal(econValue(r, 't', 'equip'), 0);
});

// lossPips — the five-rung loss-bonus ladder behind the buy-types
// table's Loss CT/T pip stacks (store applyLossBonuses: base $1400,
// +$500 per consecutive loss, max 4 → every stored value is one of
// $1400/$1900/$2400/$2900/$3400). The formula is the lead ruling's
// clamp(round((v − 1400) / 500) + 1, 0…5); the render site (Economy)
// must never re-derive it.
test('lossPips: the stored bonus ladder maps onto its five rungs', () => {
  assert.equal(lossPips(1400), 1);
  assert.equal(lossPips(1900), 2);
  assert.equal(lossPips(2400), 3);
  assert.equal(lossPips(2900), 4);
  assert.equal(lossPips(3400), 5);
});

test('lossPips: out-of-ladder and unparseable values never guess a step', () => {
  // Below the base (a corrupted/non-positive value) → zero filled pips.
  assert.equal(lossPips(0), 0);
  assert.equal(lossPips(-500), 0);
  // Above the max clamps to the full stack, never a sixth pip.
  assert.equal(lossPips(3900), 5);
  assert.equal(lossPips(10000), 5);
  // Garbage reads 0 rather than a fabricated bonus.
  assert.equal(lossPips(undefined), 0);
  assert.equal(lossPips(null), 0);
  assert.equal(lossPips('x'), 0);
  assert.equal(lossPips(NaN), 0);
  // A numeric string coerces (the wire carries numbers, but a route/JSON
  // round-trip may hand one over as text).
  assert.equal(lossPips('1900'), 2);
});

// verdictRanks: the winner's buy rank against the loser's; no winner, or an unknown class, has no rank.
test('verdictRanks ranks by the strict buy hierarchy (full > force > hero > eco > pistol)', () => {
  assert.deepEqual(BUY_CLASSES, ['pistol', 'eco', 'hero', 'force', 'full']);
  assert.deepEqual(verdictRanks({ winner: 'ct', classCT: 'full', classT: 'force' }), [4, 3]);
  assert.deepEqual(verdictRanks({ winner: 't', classCT: 'full', classT: 'eco' }), [1, 4]);
  assert.deepEqual(verdictRanks({ winner: 'ct', classCT: 'pistol', classT: 'full' }), [0, 4]);
  assert.deepEqual(verdictRanks({ winner: 'ct', classCT: 'unknown', classT: 'full' }), [null, 4]);
  assert.equal(verdictRanks({ winner: '', classCT: 'full', classT: 'full' }), null);
  // Hero vs every other class: favourite over eco and pistol, underdog against force and full,
  // even against hero (owner brief 2026-12-06).
  assert.deepEqual(verdictRanks({ winner: 'ct', classCT: 'hero', classT: 'eco' }), [2, 1]);
  assert.deepEqual(verdictRanks({ winner: 't', classCT: 'hero', classT: 'pistol' }), [0, 2]);
  assert.deepEqual(verdictRanks({ winner: 'ct', classCT: 'force', classT: 'hero' }), [3, 2]);
  assert.deepEqual(verdictRanks({ winner: 't', classCT: 'hero', classT: 'full' }), [4, 2]);
  assert.deepEqual(verdictRanks({ winner: 'ct', classCT: 'hero', classT: 'hero' }), [2, 2]);
});
