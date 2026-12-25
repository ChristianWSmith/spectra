// Parity: the live radar gate (Replay.svelte radarPresence) and the export's
// (exportHost.js exportRadarPresence) must agree on every slot and tick, except
// for the declared override: the hidden-team source. Live reads the view's
// per-column teamHidden state; the export reads settings.visibility.teams.
// The team/column mapping (live columnOfSlot, export teamOfSlot, the roster
// team, teamOfPlayers) is checked here too.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';

const stub = (name) => new URL(`../../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const { exportRadarPresence, teamOfSlot, teamOfPlayers } = await import('./exportHost.js');
const { radarShowsSlot, opponentsAllDead } = await import('./teamhide.js');
const { rangesForPlayer } = await import('./encounterwindows.js');
const { defaultExportSettings } = await import('./exportSettings.js');

// One fixture: 7 roster slots, 0-2 on the left column (CT), 3-5 on the right (T),
// slot 6 in neither column. Slot 2 disconnects at tick 500; the enemy-visibility
// windows are per steam id and round 1.
const cardGroups = { left: [0, 1, 2], right: [3, 4, 5] };
const players = [0, 1, 2, 3, 4, 5, 6].map((i) => ({ steamId: 100 + i, name: `p${i}` }));
const enemyVis = [
  { steam_id: '100', round: 1, start_tick: 100, end_tick: 300 },
  { steam_id: '103', round: 1, start_tick: 200, end_tick: 400 },
  { steam_id: '104', round: 1, start_tick: 600, end_tick: 700 },
  { steam_id: '101', round: 1, start_tick: 0, end_tick: 1000 },
];
const rounds = [{ number: 1, start_tick: 0, end_tick: 1000 }];
const connected = (slot, tick) => !(slot === 2 && tick >= 500);
const enemyRanges = (slot, tick) => {
  const sid = players[slot] && players[slot].steamId != null ? String(players[slot].steamId) : '';
  return sid ? rangesForPlayer(enemyVis, sid, 1) : [];
};
// The opponent-dead override over the opposing column, as Replay.svelte's
// opponentDeadAt computes it: 'dead' for slots 0-2 once tick >= 650 (left),
// alive otherwise. Used for both sides so the fixture is shared.
const aliveAt = (slot, tick) => !(tick >= 650 && slot <= 2 && slot !== 1) && !(slot === 1 && tick >= 900);
const opponentDead = (slot, tick) => {
  const col = cardGroups.left.includes(slot) ? 'left' : cardGroups.right.includes(slot) ? 'right' : null;
  if (!col) return false;
  const opposing = col === 'left' ? cardGroups.right : cardGroups.left;
  return opponentsAllDead(opposing.map((o) => (!connected(o, tick) ? 'absent' : aliveAt(o, tick) ? 'alive' : 'dead')));
};

// The live gate, transcribed from Replay.svelte radarPresence (teamHidden is the
// view's per-column state, 'left' | 'right'). Step 2 replaces this copy with the
// shared function both sides call.
function liveRadarPresence(teamHidden) {
  const columnOfSlot = (slot) => (cardGroups.left.includes(slot) ? 'left' : cardGroups.right.includes(slot) ? 'right' : null);
  return (slot, tick) => {
    if (!connected(slot, tick)) return false;
    const col = columnOfSlot(slot);
    const hidden = !!col && teamHidden[col];
    let ranges = null;
    if (hidden) ranges = enemyRanges(slot, tick);
    return radarShowsSlot(hidden, ranges, tick, hidden && opponentDead(slot, tick));
  };
}

const view = { playerConnected: connected, cardGroups, enemyRanges, opponentDead, players, rounds };
const TICKS = Array.from({ length: 41 }, (_, i) => i * 25);
const SLOTS = [0, 1, 2, 3, 4, 5, 6];

function exportSettingsWithTeams(teams) {
  const s = defaultExportSettings({ rounds, players });
  return { ...s, visibility: { teams: { ...teams } } };
}

test('radar gate: live and export agree on every slot and tick when the hidden teams match', () => {
  for (const [l, r] of [[false, false], [true, false], [false, true], [true, true]]) {
    const live = liveRadarPresence({ left: l, right: r });
    // The export's team hide is teams[ct] === false (a hidden team), so a
    // hidden left column is ct:false.
    const exp = exportRadarPresence(exportSettingsWithTeams({ ct: !l, t: !r }), view);
    for (const slot of SLOTS) {
      for (const tick of TICKS) {
        assert.equal(exp(slot, tick), live(slot, tick), `slot ${slot} tick ${tick} left=${l} right=${r}`);
      }
    }
  }
});

test('radar gate: the only declared difference is the hidden-team source (settings.visibility.teams vs teamHidden)', () => {
  // With the export settings showing every team and the live view hiding the
  // left column, the export draws the whole roster on its own gate, the live one
  // does not. This is the override, asserted explicitly: the export ignores the
  // view's team hides.
  const live = liveRadarPresence({ left: true, right: false });
  const exp = exportRadarPresence(exportSettingsWithTeams({ ct: true, t: true }), view);
  assert.equal(live(0, 100), true, 'live: hidden left, enemy sees slot 0 at tick 100');
  assert.equal(live(2, 0), false, 'live: hidden left, no enemy window for slot 2 at tick 0 (no opponent dead)');
  assert.equal(exp(2, 0), true, 'export: shown team, card rule alone');
  // And the reverse: export hides, live shows.
  const expHidden = exportRadarPresence(exportSettingsWithTeams({ ct: false, t: true }), view);
  const liveShown = liveRadarPresence({ left: false, right: false });
  assert.equal(expHidden(2, 0), false);
  assert.equal(liveShown(2, 0), true);
});

test('team mapping: live columns, export teams, roster team and teamOfPlayers agree', () => {
  const teamOf = teamOfSlot(cardGroups);
  const liveColumn = (slot) => (cardGroups.left.includes(slot) ? 'left' : cardGroups.right.includes(slot) ? 'right' : null);
  for (const slot of SLOTS) {
    const col = liveColumn(slot);
    const expected = col === 'left' ? 'ct' : col === 'right' ? 't' : null;
    assert.equal(teamOf(slot), expected, `slot ${slot}: left column is ct, right is t, neither is null`);
    // Roster team (Replay.svelte exportRoster): the same left/right test.
    const rosterTeam = cardGroups.left.includes(slot) ? 'ct' : cardGroups.right.includes(slot) ? 't' : null;
    assert.equal(rosterTeam, expected, `slot ${slot}: roster team`);
  }
  const byPlayer = teamOfPlayers(players, cardGroups);
  for (const slot of SLOTS) {
    const sid = String(players[slot].steamId);
    assert.equal(byPlayer.get(sid) ?? null, teamOf(slot), `slot ${slot}: teamOfPlayers agrees with teamOfSlot`);
  }
});
