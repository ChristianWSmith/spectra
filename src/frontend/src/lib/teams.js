// Team display names, team identity colors and display-order helpers.
// Pure functions — no services.
//
// Sides ("ct"/"t") switch at halftime, so a side never names a TEAM: show
// the demo's clan name when the extract recorded one (MatchSummary
// ctName/tName — teams.name is keyed by the side the team finished on), otherwise
// synthesize a name after one of its players, in the golden demo's style:
// `team_<playerName>` (e.g. team_kRaSnaL). Only when no player on a side
// has a recorded side at all (a known data-quality gap) do we fall back to
// the neutral 'Team 1' / 'Team 2' fallback (strings/match.js) as a last resort:
// a side label never names a team (owner ruling R2).
//
// CROSS-LAYER TWIN: Go's report.synthTeamNames (internal/report/report.go)
// implements the same synthesis for surfaces with store access, and the
// MatchService.GetTeamNames getter serves it to the frontend. The Go
// fixture is TestSynthTeamNames (internal/report/report_test.go); this
// file's fixture is src/lib/teams.test.js — same inputs/outputs, same
// tie-break. Keep the three in sync or the labels diverge per surface.

import { sideAtRound } from './sideparity.js';
import { match as matchStrings } from './strings/index.js';

// pickPlayer chooses the player used to name one side's team: the lowest
// SteamID on that side (then name). Deterministic by design — callers pass
// scoreboards the user may have re-sorted, so input order must not matter
// (SteamID64s share a length, so string compare orders them numerically).
export function pickPlayer(players, side) {
  let best = null;
  for (const p of players || []) {
    if (!p || p.side !== side || !p.name) continue;
    if (!best) {
      best = p;
      continue;
    }
    const id = p.steamId || '';
    const bestId = best.steamId || '';
    if (id < bestId || (id === bestId && p.name < best.name)) best = p;
  }
  return best;
}

// synthTeamName returns `team_<playerName>` for the players on side
// ("ct" | "t"), or '' when no player on that side records a side.
export function synthTeamName(players, side) {
  const p = pickPlayer(players, side);
  return p ? `team_${p.name}` : '';
}

// teamNames resolves the display names of a match's two teams from a
// summary row (demo clan names, may be empty) plus the scoreboard rows:
// demo name → synthesized player-derived name → neutral Team 1/Team 2, per side.
// Returns { ct, t } — both always non-empty.
export function teamNames({ ctName = '', tName = '', players = [] } = {}) {
  return {
    ct: ctName || synthTeamName(players, 'ct') || matchStrings.summaryTeam1,
    t: tName || synthTeamName(players, 't') || matchStrings.summaryTeam2,
  };
}

// --- Team identity colors ----------------------------------------------------
// A TEAM has its own colour (owner ruling R5): team-a (lime, --team-a) or
// team-b (magenta, --team-b). The team colour; A/B is assigned by which side
// the team finished on (CT → team-a, T → team-b). The colour stays with the
// team all match, whatever side it plays: side swaps at halftime never move
// it, and CT / T colours stay side data only (side-ct / side-t, sideClassOf below).
// The classes live in public/style.css beside the tokens.

// teamClass maps the side a team finished on ('ct' | 't') to its team colour
// class (A/B only; the side picks the colour, it is not the team's colour);
// an unknown side yields '' — missing data never gets a guessed colour.
export function teamClass(finalSide) {
  return finalSide === 'ct' ? 'team-a' : finalSide === 't' ? 'team-b' : '';
}

// resolveSide is the ONE name → final-side lookup shared by the two name
// color helpers below: steam id first, exact display name as the fallback
// (round/chat rows may carry only a name). Unresolvable → '' — best
// effort, no guessing.
export function resolveSide(players, steamId, name) {
  let side = '';
  if (steamId) {
    const byId = (players || []).find((p) => p && p.steamId === steamId);
    if (byId) side = byId.side || '';
  }
  if (!side && name) {
    const byName = (players || []).find((p) => p && p.name === name);
    if (byName) side = byName.side || '';
  }
  return side;
}

// playerTeamClass resolves ONE PER-MATCH name surface (a scoreboard row,
// a roster, a top-stat card) to its team's colour class: the player's
// finish side through teamClass. Unresolvable → '' — best effort, no guessing.
export function playerTeamClass(players, steamId, name) {
  return teamClass(resolveSide(players, steamId, name));
}

// sideClassOf maps a side to the canonical SIDE color class (style.css
// `:root .side-ct/.side-t` — the side spellings, not the team-identity
// pair, per the "For SIDE semantics keep .ct/.t/.side-*" note there).
export function sideClassOf(side) {
  return side === 'ct' ? 'side-ct' : side === 't' ? 'side-t' : '';
}

// roundCutClasses is THE class set of a round button cut corner to corner
// (the shared .rcut look in public/style.css, used by the replay/match round
// ribbon, the Economy curve strip and the Utility chart ribbons): the
// upper-left half is the winning TEAM's colour (rcut-team-a / rcut-team-b, by
// teamClass of the team's final side), the lower-right half is the SIDE that
// team played that round (rcut-side-ct / rcut-side-t, by sideClassOf of the
// round winner's side). The caller passes the two canonical values:
// winnerSide ('ct' | 't' | '') and winnerTeamSide (the winning team's final side,
// from sideparity teamKeyAt / winnerTeamKey, '' when unknown). An unknown half
// gets no class, so the CSS paints it neutral: never a guessed colour.
export function roundCutClasses(winnerSide, winnerTeamSide) {
  const team = teamClass(winnerTeamSide);
  const side = sideClassOf(winnerSide);
  return ['rcut', team && 'rcut-' + team, side && 'rcut-' + side].filter(Boolean).join(' ');
}

// playerSideAt resolves the SIDE a player had in one round — 'ct' | 't',
// or '' when either step is unknown (never a guessed side): the exact
// name lookup (resolveSide above) first, then the canonical round parity
// (sideparity.sideAtRound) maps the round number through the counted-
// round eras. This is THE side VALUE behind both the per-round color
// (playerSideClassAt below) and the chat tag (fmt.chatTag via fmt.chatLine
// — `[T]`/`[CT]` name the speaker's SIDE, Terrorist/CT), so a row's color
// and its tag can never disagree.
export function playerSideAt(players, sideSwitches, rounds, roundNumber, steamId, name) {
  const side = resolveSide(players, steamId, name);
  if (!side) return '';
  return sideAtRound(rounds, sideSwitches, roundNumber, side) || '';
}

// playerSideClassAt resolves ONE PER-ROUND name surface (a round's MVP,
// first blood, kill row, thrower) to the color of the side that player
// had IN THAT ROUND — the round-scoped twin of playerTeamClass,
// built on the same side VALUE as playerSideAt: same name lookup, then
// sideparity.sideAtRound maps the round number through the counted-round
// eras. When the round cannot be resolved (no rounds list yet) it falls
// back to the per-MATCH team colour — the aggregate color, never a
// guessed side for this round; an unresolvable player yields ''. The
// classes are the side spellings (`.side-ct` / `.side-t`), so they read
// against the side chips in the same row rather than against a team's
// identity color. (The chat TAG takes no team-colour fallback: a label
// never shows a side the round didn't resolve — fmt.chatTag gets '' and
// renders no bracket.)
export function playerSideClassAt(players, sideSwitches, rounds, roundNumber, steamId, name) {
  const at = playerSideAt(players, sideSwitches, rounds, roundNumber, steamId, name);
  // Round resolved → this round's SIDE color; otherwise the player's
  // team colour (A/B by finish side; the surface's aggregate look — still never a
  // guess of this round's side); unknown player → ''.
  return sideClassOf(at) || teamClass(resolveSide(players, steamId, name));
}
