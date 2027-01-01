// Tests for the canonical dropped-gun/util evidence module
// (lib/replay/drops.js): THE ground-drop reconstruction rule — position
// evidence, pickup termination, round-end cleanup (the death-marker /
// dropped-C4 parity), duplicate-name best-evidence matching and the
// missing-position never-guess rule.
// Run: node --test src/lib/drops.test.js   (from frontend/; the lib test
// glob src/lib/*.test.js picks it up too).
import test from 'node:test';
import assert from 'node:assert/strict';

import { hasDropPos, dropEvidenceAt, dropWindow, buildDropWindows } from './replay/drops.js';

// storedRounds: the stored rounds (startTick, roundEndTick = the next start - 1,
// the last round open to the end of the fixture) for a list of round_start rows.
const storedRounds = (starts) => {
  const sorted = starts.slice().sort((a, b) => a.tick - b.tick);
  return sorted.map((s, i) => ({ number: s.round, startTick: s.tick, roundEndTick: i + 1 < sorted.length ? sorted[i + 1].tick - 1 : 1e6 }));
};

// Row factories — the normalized landmark-row shape (kind/round/tick/
// weapon plus x/y aliased from the stored positions; missing evidence
// = null).
const wdrop = (tick, weapon = 'AK-47', round = 7, x = 300, y = 400) => ({
  kind: 'weapon_drop',
  tick,
  round,
  weapon,
  x,
  y,
  z: 12,
});
const wpickup = (tick, weapon = 'AK-47', round = 7, x = 500, y = 600) => ({
  kind: 'weapon_pickup',
  // The stored classification (extract dropCat): membership in the drop
  // layer follows it — a pickup row without a drop-layer cat never
  // terminates a drop (see the 'other' case below).
  cat: 'gun',
  tick,
  round,
  weapon,
  x,
  y,
  z: 8,
});
const roundEnd = (tick, round = 7) => ({ kind: 'round_end', tick, round, x: null, y: null });
const roundStart = (tick, round = 8) => ({ kind: 'round_start', tick, round, x: null, y: null });

const bundle = (over = {}) => ({ drops: [], pickups: [], rounds: storedRounds([]), ...over });

// --- position evidence -------------------------------------------------------

test('nothing dropped at/before T → null', () => {
  assert.equal(dropEvidenceAt(bundle(), 1000), null);
  // A drop strictly AFTER T never anchors the frame (scrub before it).
  assert.equal(dropEvidenceAt(bundle({ drops: [wdrop(1000)] }), 999), null);
});

test('a drop without a stored position draws nothing — never extrapolated', () => {
  // The zero-vector convention (extract posPtrs → null x/y): the row
  // exists but there is nowhere honest to draw it.
  const noPos = { kind: 'weapon_drop', tick: 100, round: 7, weapon: 'AK-47', x: null, y: null };
  assert.equal(dropEvidenceAt(bundle({ drops: [noPos] }), 500), null);
  assert.equal(hasDropPos(noPos), false);
  // …while the stored position wins as soon as it exists.
  const pos = wdrop(100);
  assert.equal(hasDropPos(pos), true);
  const ev = dropEvidenceAt(bundle({ drops: [pos] }), 500);
  assert.ok(ev && ev.state === 'dropped');
  assert.equal(ev.x, 300);
  assert.equal(ev.y, 400);
  assert.equal(ev.z, 12, 'z rides along for the elevation indicator');
  assert.equal(ev.row, pos, 'the row rides along (weapon/cat/ammo for the renderer)');
});

// --- pickup termination ------------------------------------------------------

test('a same-name pickup after the drop and ≤ T hides it', () => {
  const d = wdrop(100);
  const ev = { drops: [d], pickups: [wpickup(400)] };
  assert.ok(dropEvidenceAt(ev, 399), 'on the ground until the pickup');
  assert.equal(dropEvidenceAt(ev, 400), null, 'gone AT the pickup tick');
  assert.equal(dropEvidenceAt(ev, 900), null, 'still gone later in the round');
});

test('a pickup whose stored cat is "other" never terminates a drop', () => {
  // Membership follows the stored cat (pickupInLayer): knife, C4 and
  // armour acquisitions are stored facts only — even a same-name one
  // (defensive: the classification is name-derived, so this can only
  // disagree if a future cat and name part ways).
  const d = wdrop(100);
  const other = { ...wpickup(400), cat: 'other' };
  assert.ok(dropEvidenceAt({ drops: [d], pickups: [other] }, 900), 'an "other" pickup leaves the drop on the ground');
  assert.equal(dropWindow(d, { rounds: storedRounds([]), pickups: [other] }).to, Infinity, 'and never closes its window');
});

test('the pickup must be AFTER the drop and at/before T', () => {
  const d = wdrop(500);
  // A pickup BEFORE the drop (a restock earlier in the round) cannot
  // terminate a drop that happened later.
  assert.ok(dropEvidenceAt({ drops: [d], pickups: [wpickup(400)] }, 900));
  // A pickup strictly AFTER T is future evidence — still on the ground now.
  assert.ok(dropEvidenceAt({ drops: [d], pickups: [wpickup(600)] }, 550));
});

test('only the SAME weapon name and round terminates', () => {
  const d = wdrop(100, 'AK-47');
  // Different gun picked up — this drop is untouched.
  assert.ok(dropEvidenceAt({ drops: [d], pickups: [wpickup(400, 'AWP')] }, 900));
  // Same name, ANOTHER round — never cross-round matching.
  assert.ok(dropEvidenceAt({ drops: [d], pickups: [wpickup(400, 'AK-47', 8)] }, 900));
});

// --- round scoping (the round-end cleanup parity) ----------------------------

test('the drop vanishes AT the next round_start — the win is not its end', () => {
  const ev = { drops: [wdrop(100)], pickups: [], rounds: storedRounds([roundStart(1500, 8)]) };
  assert.ok(dropEvidenceAt(ev, 1499), 'on the ground inside the round');
  assert.equal(dropEvidenceAt(ev, 1500), null, 'gone AT the next round_start tick');
  // Back into the round on a reverse scrub: re-derived, nothing sticky.
  assert.ok(dropEvidenceAt(ev, 1400));
});

test('a round_end is no cut: the drop stays on the ground through the win', () => {
  const ev = {
    drops: [wdrop(100)],
    pickups: [],
    rounds: storedRounds([roundStart(1800, 8)]),
  };
  assert.ok(dropEvidenceAt(ev, 1500), 'the round_end tick does not cut the drop');
});

test('a round_start BEFORE the drop is no terminator, another round stays out', () => {
  const ev = {
    drops: [wdrop(1600)], // stamped after the previous round's next-start (the C4-tail shape)
    pickups: [],
    rounds: storedRounds([roundStart(1500, 7)]),
  };
  assert.ok(dropEvidenceAt(ev, 1700), 'the earlier round_start cannot kill a later drop');
});

// --- post-round stamps (the golden demo's round-2 tail) ----------------------
// The golden demo's round 2 `round_end` (14930) sits ON the bomb_explode
// tick, while the C4 kill + the deagle `weapon_drop` are stamped at 14963 —
// AFTER the win — and the next `round_start` is 15378. The round owns every
// tick up to 15378, so the canonical cut (roundcut.js roundCutTick: the next
// round_start) bounds the gun at 15378. Ticks verified against the library DB
// + golden tick dump (2026-11-12).

test('a post-round drop stays visible until the NEXT round_start (golden round-2 tail)', () => {
  const ev = {
    drops: [wdrop(14963, 'Desert Eagle', 2)],
    pickups: [],
    rounds: storedRounds([roundStart(15378, 3)]),
  };
  assert.equal(dropEvidenceAt(ev, 14962), null, 'before its own tick nothing draws');
  assert.ok(dropEvidenceAt(ev, 14963), 'draws from its own tick');
  assert.ok(dropEvidenceAt(ev, 15000), 'round-over tail: the gun really is on the ground');
  assert.ok(dropEvidenceAt(ev, 15377), '…right up to the tick before the next round_start');
  assert.equal(
    dropEvidenceAt(ev, 15378),
    null,
    'gone AT the next round_start — not for the rest of the replay',
  );
  assert.equal(dropEvidenceAt(ev, 20000), null, '…and for the rest of the replay');
  // Backward scrub re-derives — pure, nothing sticky.
  assert.ok(dropEvidenceAt(ev, 15000), 'a backwards scrub re-draws the drop');
});

test('dropWindow / buildDropWindows: the post-round window ends at the next round_start', () => {
  const d = wdrop(14963, 'Desert Eagle', 2);
  const ev = {
    drops: [d],
    pickups: [],
    rounds: storedRounds([roundStart(15378, 3)]),
  };
  assert.deepEqual(
    dropWindow(d, ev),
    { from: 14963, to: 15378 },
    'the win at 14930 predates the drop — the next round_start is the cut',
  );
  const w = buildDropWindows(ev).get(d);
  assert.deepEqual(w, { from: 14963, to: 15378 }, 'buildDropWindows derives the same window');
  assert.ok(15000 >= w.from && 15000 < w.to, 'visible in the round-over tail');
  assert.ok(!(15378 >= w.from && 15378 < w.to), 'gone AT 15378 (half-open)');
  // The equivalence the renderer's O(1) window test relies on, on this shape.
  for (const t of [14962, 14963, 15000, 15377, 15378, 15379]) {
    const got = dropEvidenceAt(
      { drops: [d], pickups: [], rounds: ev.rounds },
      t,
    );
    assert.equal(!!got, t >= w.from && t < w.to, `dropEvidenceAt ≡ window at ${t}`);
  }
});

test('a drop landing on its round’s win stays through the post-round time, clears at the next freeze time', () => {
  // The cut is the next round_start (the end of the post-round extra time),
  // so a drop that lands on the round's win is still on the ground until the
  // next round's freeze time begins. Half-open [from, to).
  const d = wdrop(14930, 'Desert Eagle', 2);
  const ev = {
    drops: [d],
    pickups: [],
    rounds: storedRounds([roundStart(15378, 3)]),
  };
  assert.deepEqual(dropWindow(d, ev), { from: 14930, to: 15378 });
  assert.equal(dropEvidenceAt(ev, 14930).state, 'dropped', 'visible on its own tick');
  assert.equal(dropEvidenceAt(ev, 15377).state, 'dropped', 'still visible through the post-round time');
  assert.equal(dropEvidenceAt(ev, 15378), null, 'gone AT the next freeze time');
});

// --- duplicate-name best-evidence matching -----------------------------------

test('duplicates: the marker follows the LAST drop at/before T', () => {
  const first = wdrop(100, 'AK-47');
  const second = wdrop(800, 'AK-47', 7, 900, 950);
  const ev = { drops: [first, second], pickups: [] };
  assert.equal(dropEvidenceAt(ev, 500).row, first, 'before the second death: the first AK');
  assert.equal(dropEvidenceAt(ev, 800).row, second, 'from the second death on: the newer AK');
  assert.equal(dropEvidenceAt(ev, 800).x, 900, 'at the newer drop position');
});

test('duplicates: one same-name pickup kills the EARLIER drop only', () => {
  // The documented best-evidence rule: the pickup hides the drop the
  // marker is currently on (the latest at/before T); a drop AFTER the
  // pickup is untouched by it.
  const first = wdrop(100);
  const pickup = wpickup(400);
  const second = wdrop(800, 'AK-47', 7, 900, 950);
  const ev = { drops: [first, second], pickups: [pickup] };
  assert.equal(dropEvidenceAt(ev, 399).row, first, 'first still on the ground pre-pickup');
  assert.equal(dropEvidenceAt(ev, 500), null, 'pickup consumed the visible (first) drop');
  assert.equal(dropEvidenceAt(ev, 800).row, second, 'a NEW drop after the pickup shows again');
});

test('the renderer call shape: one row per query — every live drop answers', () => {
  // drawDrops iterates the 'wdrop' rows and queries EACH as the
  // bundle's only drops entry (each dropped item is its own marker —
  // unlike the single C4). Both same-name drops coexist on the map
  // while neither was picked up.
  const first = wdrop(100);
  const second = wdrop(800, 'AK-47', 7, 900, 950);
  const rounds = storedRounds([roundStart(1500, 8)]);
  const q = (row, pickups, tick) =>
    dropEvidenceAt({ drops: [row], pickups, rounds }, tick);
  assert.ok(q(first, [], 500), 'the first drop is on the ground at 500');
  assert.ok(q(second, [], 900), 'the second drop is on the ground at 900');
  assert.ok(q(first, [], 900), '…and the FIRST one is still lying there too');
  // The round cut applies to every row independently.
  assert.equal(q(first, [], 1500), null, 'gone AT the next round_start tick');
  assert.equal(q(second, [], 1500), null);
  // A pickup hides exactly the rows it postdates; a later drop survives.
  const pickups = [wpickup(400)];
  assert.equal(q(first, pickups, 500), null, 'pickup after the first drop hides it');
  assert.ok(q(second, pickups, 900), 'the pickup predates the second drop — it stays');
  // Before its own tick a later drop draws nothing.
  assert.equal(q(second, [], 700), null);
});
