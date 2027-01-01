// The stream-rule equivalence pin: the producer's STORED outputs for the
// two rules Replay used to run itself — analytics.DropWindows (the
// analysis stream's per-drop ground-visibility windows) and
// analytics.ActionIntervals (its plant/defuse attempt pairing) — must
// equal what today's JS rules answer over the same stored inputs. The Go
// sides are ports of these functions; either side drifting from the
// other fails here (and the Go unit tests pin the ports' cases).
//
// The fixture is generated from the golden demo by internal/integration
// TestStreamRuleEquivalenceCapture:
//
//	SPECTRA_STREAM_RULES_UPDATE=1 ../scripts/heavy-test go test ./internal/integration -run '^TestStreamRuleEquivalenceCapture$' -count=1
//
// Run: node --test src/lib/replay/streamrules.test.js  (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { buildDropWindows } from './drops.js';
import { actionIntervals } from './bomb.js';

// storedRounds: the stored rounds (startTick, roundEndTick = the next start - 1,
// the last round open to the end of the fixture) for a list of round_start rows.
const storedRounds = (starts) => {
  const sorted = starts.slice().sort((a, b) => a.tick - b.tick);
  return sorted.map((s, i) => ({ number: s.round, startTick: s.tick, roundEndTick: i + 1 < sorted.length ? sorted[i + 1].tick - 1 : 1e6 }));
};

const fx = JSON.parse(
  readFileSync(fileURLToPath(new URL('../../../test/fixtures/stream-rule-inputs.json', import.meta.url)), 'utf8'),
);

test('the stored drop windows are drops.js buildDropWindows over the same rows', () => {
  const drops = fx.dropWindows.drops.map((d) => ({
    kind: 'weapon_drop',
    id: d.id,
    tick: d.tick,
    round: d.round,
    weapon: d.weapon,
    x: d.x,
    y: d.y,
  }));
  const pickups = fx.dropWindows.pickups.map((p) => ({
    kind: 'weapon_pickup',
    tick: p.tick,
    round: p.round,
    weapon: p.weapon,
    cat: p.cat,
  }));
  const roundStarts = fx.dropWindows.roundStarts.map((t) => ({ round: 0, tick: t }));
  assert.ok(drops.length > 0, 'the capture carries drops');
  assert.ok(pickups.length > 0, 'the capture carries pickups');
  const js = buildDropWindows({ drops, pickups, rounds: storedRounds(roundStarts) });
  const stored = new Map(fx.dropWindows.windows.map((w) => [w.id, w]));
  assert.equal(js.size, stored.size, 'the two rules window the same number of drops');
  for (const d of drops) {
    const w = stored.get(d.id);
    const answer = js.get(d) || null;
    if (!w) {
      assert.equal(answer, null, `drop ${d.id}: neither rule windows it`);
      continue;
    }
    assert.ok(answer, `drop ${d.id}: stored window ${JSON.stringify(w)} has no JS answer`);
    assert.equal(answer.from, w.from, `drop ${d.id}: window start`);
    assert.equal(answer.to, w.to ?? Infinity, `drop ${d.id}: window end (null = unbounded = Infinity)`);
  }
});

test('the stored bomb intervals are bomb.js actionIntervals over the same rows', () => {
  const rows = fx.bombActions.rows.map((r) => ({ kind: r.kind, tick: r.tick, round: r.round, attacker: r.attacker }));
  assert.ok(rows.length > 0, 'the capture carries lifecycle rows');
  assert.ok(fx.bombActions.intervals.length > 0, 'the capture carries paired attempts');
  assert.deepEqual(actionIntervals(rows), fx.bombActions.intervals);
});
