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

const ALWAYS = () => true;
const NEVER = () => false;
const hasOwn = (o, k) => Object.prototype.hasOwnProperty.call(o, k);

// radarGateFor(view, overrides) → the radar's per-slot gate for a view. The hide
// source is view.teamHiddenOf(slot) unless overrides.teamHiddenOf is given. The
// card rule, the enemy ranges and the opponent-dead override are always the
// view's own.
export function radarGateFor(view, overrides = {}) {
  const v = view || {};
  return radarPresenceFor({
    playerConnected: v.playerConnected || ALWAYS,
    hiddenOf: hasOwn(overrides, 'teamHiddenOf') ? overrides.teamHiddenOf : v.teamHiddenOf || NEVER,
    enemyRanges: v.enemyRanges || (() => []),
    opponentDead: v.opponentDead || NEVER,
  });
}

// teamTintFor(view, overrides) → (slot) => 'hidden' | 'shown' | null, the renderer's
// team tint (renderer setTeamTint). null while no team is hidden (every draw keeps its
// side colour), and for a slot in neither card column. Once a team is hidden, the hidden
// team's slots read 'hidden' and the shown team's slots 'shown'. The hide source is the
// same one the radar gate reads (view.teamHiddenOf, or the override). It is evaluated at
// each call, so a toggle the view makes is read without a re-push.
export function teamTintFor(view, overrides = {}) {
  const v = view || {};
  const hiddenOf = hasOwn(overrides, 'teamHiddenOf') ? overrides.teamHiddenOf : v.teamHiddenOf || NEVER;
  const cg = v.cardGroups || {};
  const teamOf = teamOfSlot(cg);
  const slots = [...(cg.left || []), ...(cg.right || [])];
  return (slot) => {
    if (!teamOf(slot)) return null;
    if (!slots.some((s) => hiddenOf(s))) return null;
    return hiddenOf(slot) ? 'hidden' : 'shown';
  };
}

// composeRendererInputs(view, overrides) → the inputs scene.start takes (the
// order of the push is scene.js's, not this function's). view is the replay's
// value bag: every input the live view derives from its own state, as a value
// or a thunk. The live view calls this with no overrides. The export calls it
// with a named override set (exportHost.js exportSceneOverrides), and every
// key not in that set is the same view value the live push reads.
//
// Override keys (each one replaces the view value of the same name):
//   skipFreeze, sideInsets, teamHiddenOf (the radar's hide source; also the
//   renderer's team tint, teamTintOf),
//   cameraMode, dropLayers, overlayLayers, trails, overlaysVisible, cardState.
export function composeRendererInputs(view, overrides = {}) {
  const v = view || {};
  const pick = (k, derived) => (hasOwn(overrides, k) ? overrides[k] : derived);
  return {
    rounds: v.rounds,
    skipFreeze: pick('skipFreeze', v.skipFreeze),
    pack: v.pack,
    radarImg: v.radarImg,
    packTf: v.packTf,
    layerImgs: v.layerImgs,
    layerTiles: v.layerTiles,
    doorGeom: v.doorGeom,
    elevation: v.elevation,
    world: v.world,
    decoyPlan: v.decoyPlan,
    blindRows: v.blindRows,
    chatLines: v.chatLines,
    iconObj: v.iconObj,
    playerColors: v.playerColors,
    speaking: v.speakIdx ? v.speakingFor : null,
    radarPresence: radarGateFor(v, overrides),
    teamTintOf: teamTintFor(v, overrides),
    enemyRangesOf: v.enemyRanges || null,
    // The reveal (the opponent-dead override, the same view thunk radarGateFor reads, never
    // overridden): while it is true for a hidden slot, that slot's question mark is not drawn.
    opponentDeadOf: v.opponentDead || null,
    playerConnected: v.playerConnected,
    sideInsets: pick('sideInsets', v.sideInsets),
    stateIndex: v.stateIndex,
    sideIndex: v.sideIndex,
    bullets: v.bullets,
    cameraMode: pick('cameraMode', v.cameraMode),
    dropLayers: pick('dropLayers', v.dropLayers),
    overlayLayers: pick('overlayLayers', v.overlayLayers),
    trails: pick('trails', v.trails),
    overlaysVisible: pick('overlaysVisible', v.overlaysVisible),
    cardState: pick('cardState', v.cardState),
  };
}
