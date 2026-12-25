// composer — the one place the replay's renderer inputs are composed. Live and
// export both call the same functions here, so a rule cannot exist twice: where
// the two must differ, the caller passes a different argument (an override),
// never a second copy of the rule.
//
// No Svelte runes and no DOM globals: every input is a value or a thunk.

import { radarShowsSlot } from './teamhide.js';
import { rosterSteamIds } from './exportSettings.js';

// columnOfSlot(cardGroups, slot) → 'left' | 'right' | null: the live card column
// a roster slot stands in. The left column is the CT side, the right the T side.
export function columnOfSlot(cardGroups, slot) {
  const left = (cardGroups && cardGroups.left) || [];
  const right = (cardGroups && cardGroups.right) || [];
  return left.includes(slot) ? 'left' : right.includes(slot) ? 'right' : null;
}

// teamOfSlot(cardGroups) → (slot) => 'ct' | 't' | null: the same column rule
// expressed as the team key (left = ct, right = t).
export function teamOfSlot(cardGroups) {
  const teamOf = { left: 'ct', right: 't' };
  return (slot) => {
    const col = columnOfSlot(cardGroups, slot);
    return col ? teamOf[col] : null;
  };
}

// teamOfPlayers(players, cardGroups) → Map steamId -> 'ct' | 't', from the live
// card columns (slots). A player in neither column has no team.
export function teamOfPlayers(players, cardGroups) {
  const teamOf = teamOfSlot(cardGroups);
  const out = new Map();
  (players || []).forEach((p, slot) => {
    const sid = rosterSteamIds([p])[0];
    const team = teamOf(slot);
    if (sid && team) out.set(sid, team);
  });
  return out;
}

// radarPresenceFor(deps) → (slot, tick) => boolean, the radar's per-slot gate
// (renderer setSlotPresence). The card presence rule (playerConnected) is the
// base. A shown slot is then drawn. A hidden slot (hiddenOf) is drawn only
// inside one of its enemy-visibility ranges, or while every opposing player is
// dead (opponentDead). The live view and the export call this same function;
// they differ only in hiddenOf (the live per-column hide vs the export's
// settings.visibility.teams, see exportHost.js).
//   playerConnected(slot, tick)  the card rule
//   hiddenOf(slot)               truthy when the slot's team is hidden
//   enemyRanges(slot, tick)      the slot's enemy-visibility ranges
//   opponentDead(slot, tick)     the opponent-dead override
export function radarPresenceFor({ playerConnected, hiddenOf, enemyRanges, opponentDead }) {
  return (slot, tick) => {
    if (!playerConnected(slot, tick)) return false;
    if (!hiddenOf(slot)) return true;
    return radarShowsSlot(true, enemyRanges(slot, tick), tick, opponentDead(slot, tick) === true);
  };
}
