import { test } from 'node:test';
import assert from 'node:assert/strict';
import { econColumns, econValue, gearLoadout, gearLoadoutLines, isKnifeOrC4, lossPips, verdictRanks, BUY_CLASSES } from './econ.js';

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

test('missing or non-numeric samples are null, never 0; a real 0 stays 0', () => {
  assert.deepEqual(econColumns({}, 'ct'), { equip: null, net: null });
  assert.deepEqual(econColumns({ equipCT: 'x', moneyCT: NaN }, 'ct'), { equip: null, net: null });
  assert.deepEqual(econColumns({ equipT: 5000, moneyT: 250 }, 'ct'), { equip: null, net: null });
  assert.deepEqual(econColumns({ equipT: 5000, moneyT: null }, 't'), { equip: 5000, net: null });
  assert.deepEqual(econColumns({ equipT: 0, moneyT: 0 }, 't'), { equip: 0, net: 0 });
  assert.deepEqual(econColumns({ equipT: 5000, moneyT: 250 }, 't'), { equip: 5000, net: 5250 });
});

test('characterization: econValue picks the metric (non-equip reads net worth)', () => {
  const r = { equipCT: 4000, moneyCT: 600 };
  assert.equal(econValue(r, 'ct', 'equip'), 4000);
  assert.equal(econValue(r, 'ct', 'networth'), 4600);
  assert.equal(econValue(r, 'ct', ''), 4600); // only two metrics exist
  assert.equal(econValue(r, 't', 'equip'), null);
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

// gearLoadout — the gear table's item order and filter.
const names = (list) => list.map((it) => it.name);
const it = (name, qty = 1) => ({ name, qty });

test('gearLoadout: T order is primary, secondary, armor, kit, Zeus, utility', () => {
  const got = gearLoadout([
    it('Flashbang'), it('Defuse Kit'), it('Zeus x27'), it('Kevlar + Helmet'), it('Glock-18'), it('AK-47'),
  ]);
  assert.deepEqual(names(got), ['AK-47', 'Glock-18', 'Kevlar + Helmet', 'Defuse Kit', 'Zeus x27', 'Flashbang']);
});

test('gearLoadout: every category lands in its own slot, the M249, Negev and shotguns are primaries', () => {
  const got = gearLoadout([
    it('HE Grenade'), it('Decoy Grenade'), it('Incendiary Grenade'), it('Molotov'), it('Smoke Grenade'), it('Flashbang'),
    it('Kevlar Vest'), it('Defuse Kit'), it('Zeus x27'), it('R8 Revolver'), it('CZ75 Auto'),
    it('M249'), it('Negev'), it('Nova'), it('XM1014'), it('Sawed-Off'), it('MAG-7'),
  ]);
  assert.deepEqual(names(got).slice(0, 6), ['M249', 'Negev', 'Nova', 'XM1014', 'Sawed-Off', 'MAG-7']);
  assert.deepEqual(names(got).slice(6, 8), ['R8 Revolver', 'CZ75 Auto']);
  assert.deepEqual(names(got).slice(8, 9), ['Kevlar Vest']);
  assert.deepEqual(names(got).slice(9, 10), ['Defuse Kit']);
  assert.deepEqual(names(got).slice(10, 11), ['Zeus x27']);
  assert.deepEqual(names(got).slice(11), ['HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade']);
});

// gearLoadoutLines — the two lines of a loadout cell: guns and armour, then the rest.
test('gearLoadoutLines: guns and armour on the first line, the rest under them, each in gearLoadout order', () => {
  const items = [it('Flashbang', 2), it('Zeus x27'), it('Kevlar + Helmet'), it('AK-47'), it('Defuse Kit')];
  const t = gearLoadoutLines(items, 't');
  assert.deepEqual(names(t.top), ['AK-47', 'Kevlar + Helmet']);
  assert.deepEqual(names(t.rest), ['Defuse Kit', 'Zeus x27', 'Flashbang']);
  assert.equal(t.rest[2].qty, 2);
  // The CT side reads right to left from the midline: each line reverses, nothing moves between them.
  const ct = gearLoadoutLines(items, 'ct');
  assert.deepEqual(names(ct.top), ['Kevlar + Helmet', 'AK-47']);
  assert.deepEqual(names(ct.rest), ['Flashbang', 'Zeus x27', 'Defuse Kit']);
});

test('gearLoadoutLines: a player with nothing on one line gets an empty line, never a blank one', () => {
  assert.deepEqual(gearLoadoutLines([it('Smoke Grenade')], 't'), { top: [], rest: [it('Smoke Grenade')] });
  assert.deepEqual(gearLoadoutLines([it('Glock-18')], 't'), { top: [it('Glock-18')], rest: [] });
  assert.deepEqual(gearLoadoutLines([], 'ct'), { top: [], rest: [] });
  assert.deepEqual(gearLoadoutLines([it('Knife'), it('C4')], 't'), { top: [], rest: [] });
});

test('gearLoadout: stable within a category, and the qty travels with its item', () => {
  const got = gearLoadout([it('Galil AR', 1), it('AK-47', 1), it('Smoke Grenade', 2), it('Molotov', 1), it('Flashbang', 2)]);
  assert.deepEqual(names(got), ['Galil AR', 'AK-47', 'Flashbang', 'Smoke Grenade', 'Molotov']);
  assert.equal(got[2].qty, 2);
  // Equal category keys keep the input order (the query's item-name order).
  const same = gearLoadout([it('P250'), it('Glock-18'), it('P2000')]);
  assert.deepEqual(names(same), ['P250', 'Glock-18', 'P2000']);
});

test('gearLoadout: the C4 and every knife are removed, the rest keeps its order', () => {
  const got = gearLoadout([
    it('Knife'), it('C4'), it('AK-47'), it('weapon_knife_karambit'), it('weapon_knife_m9_bayonet'),
    it('Bayonet'), it('Karambit'), it('Shadow Daggers'), it('Butterfly Knife'), it('weapon_c4'), it('planted_c4'),
    it('Smoke Grenade'),
  ]);
  assert.deepEqual(names(got), ['AK-47', 'Smoke Grenade']);
});

test('gearLoadout: an unknown item goes last in T order and first (the outer edge) for CT, never dropped', () => {
  const items = [it('Mystery Thing'), it('AK-47'), it('Flashbang')];
  assert.deepEqual(names(gearLoadout(items)), ['AK-47', 'Flashbang', 'Mystery Thing']);
  assert.deepEqual(names(gearLoadout(items, 'ct')), ['Mystery Thing', 'Flashbang', 'AK-47']);
});

test('gearLoadout: the CT side is the exact reverse of the T side, within categories too', () => {
  const items = [it('Galil AR'), it('AK-47'), it('Glock-18'), it('Kevlar Vest'), it('Defuse Kit'), it('Zeus x27'), it('Molotov'), it('Flashbang'), it('Mystery')];
  const t = names(gearLoadout(items, 't'));
  assert.deepEqual(names(gearLoadout(items, 'ct')), [...t].reverse());
  assert.deepEqual(names(gearLoadout(items, 'ct')).slice(-1), ['Galil AR']);
  assert.equal(gearLoadout(items).length, names(gearLoadout(items, 'ct')).length);
});

test('gearLoadout: no items is an empty list, and the input is not mutated', () => {
  assert.deepEqual(gearLoadout(undefined), []);
  assert.deepEqual(gearLoadout(null, 'ct'), []);
  assert.deepEqual(gearLoadout([it('C4')]), []);
  const items = [it('Flashbang'), it('AK-47')];
  gearLoadout(items, 'ct');
  assert.deepEqual(names(items), ['Flashbang', 'AK-47']);
});

test('isKnifeOrC4 matches the C4 and knife spellings, not the guns', () => {
  for (const n of ['C4', 'planted_c4', 'weapon_c4', 'Knife', 'weapon_knife', 'weapon_knife_butterfly', 'Bayonet', 'M9 Bayonet', 'Karambit']) {
    assert.equal(isKnifeOrC4(n), true, n);
  }
  for (const n of ['AK-47', 'Zeus x27', 'Kevlar + Helmet', 'Defuse Kit', 'Smoke Grenade', 'Unknown']) {
    assert.equal(isKnifeOrC4(n), false, n);
  }
});

import { verdictOutcome, rolesByTeam } from './econ.js';
test('verdictOutcome reads the buy classes of a decided round', () => {
  assert.equal(verdictOutcome({ winner: 'ct', classCT: 'full', classT: 'eco' }), 'favorite');
  assert.equal(verdictOutcome({ winner: 't', classCT: 'full', classT: 'eco' }), 'upset');
  assert.equal(verdictOutcome({ winner: 'ct', classCT: 'eco', classT: 'eco' }), 'even');
  assert.equal(verdictOutcome({ winner: 'ct', classCT: 'unknown', classT: 'eco' }), 'unknown');
  assert.equal(verdictOutcome({ winner: '', classCT: 'full', classT: 'eco' }), 'noWinner');
});
test('rolesByTeam counts each team’s favourite and underdog rounds, with the wins', () => {
  const rounds = [1, 2].map((n) => ({ number: n, winner: 'ct', winnerTeam: 'ct' }));
  const rows = [{ round: 1, winner: 'ct', classCT: 'full', classT: 'eco' }];
  const roles = rolesByTeam(rows, rounds, 0);
  assert.deepEqual(roles.ct.fav, { n: 1, won: 1 });
  assert.deepEqual(roles.t.und, { n: 1, won: 0 });
  assert.deepEqual(roles.ct.und, { n: 0, won: 0 });
});
