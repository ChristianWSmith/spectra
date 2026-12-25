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
// CROSS-LAYER TWIN: Go's store.synthCaptains (internal/store/team_captains.go)
// picks the same representative at INGEST into team_captains, and the
// backend's reads (GetMatch, GetPlayerHistory) resolve `team_<player>`
// from that stored table — this file is the twin for display-only surfaces
// that read a roster instead (the library Matchup column, the heatmap event
// list). The Go fixture is internal/store/team_captains_test.go; this
// file's fixture is src/lib/teams.test.js — same inputs/outputs, same
// tie-break. Keep them in sync or the labels diverge per surface.

import { match as matchStrings } from './strings/index.js';
import { DASH } from './fmt.js';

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

// scoreline is THE match score line — the team names around the final score,
// `team_X 13–7 team_Y`, exactly as the Match header shows it (that header
// needs the names and the score as separate coloured spans, so it composes
// from teamNames and the score itself). Every surface showing a whole score
// line calls this; never re-spell the shape at a call site. The scores are the
// match's final ones (scoreCT/scoreT on a match row). A missing score is a dash, never 0 or "null".
export function scoreline({ ctName = '', tName = '', scoreCt = null, scoreT = null, players = [] } = {}) {
  const { ct, t } = teamNames({ ctName, tName, players });
  const score = (s) => (s == null ? DASH : s);
  return `${ct} ${score(scoreCt)}–${score(scoreT)} ${t}`;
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

// playerTeamClass resolves a player's NAME to its team's colour class: the
// player's finish side through teamClass. Every player and team name in the
// Match view takes this colour (fixed for the whole match, whatever side the
// player held in a round); a side colour marks the side itself, never a name.
// Used for rounds, chat and event rows too (a bot keeps its name; its team's colour
// is known when its name matches a roster row). Unresolvable → '' — no guessing.
export function playerTeamClass(players, steamId, name) {
  return teamClass(resolveSide(players, steamId, name));
}

// sideClassOf maps a side to the canonical SIDE color class (style.css
// `:root .side-ct/.side-t` — the side spellings, not the team-identity
// pair, per the "For SIDE semantics keep .ct/.t/.side-*" note there).
export function sideClassOf(side) {
  return side === 'ct' ? 'side-ct' : side === 't' ? 'side-t' : '';
}

// --- Hidden-team colour rule (owner rule) ------------------------------------
// While a team is hidden, every team-coloured surface follows it: the HIDDEN team
// is red (the `team-hidden` class, --team-hidden = HIDDEN_TEAM_RED), the SHOWN team
// takes the colour of the side it is on, and a side colour the hidden team
// occupies turns red. With no team hidden nothing changes. The hidden team is named
// by its FINAL side ('ct' | 't' | ''): team identity is stable across halftime,
// the side it holds is not. An unknown input gives '' (never a guessed colour).

// hiddenFinalSideOf(finalSide, tint) → the hidden team's final side, read from a
// column's card tint ('hidden' = this column's team is hidden, 'shown' = the other
// team is, null = nothing hidden).
export function hiddenFinalSideOf(finalSide, tint) {
  if (finalSide !== 'ct' && finalSide !== 't') return '';
  if (tint === 'hidden') return finalSide;
  if (tint === 'shown') return finalSide === 'ct' ? 't' : 'ct';
  return '';
}

// teamIdentityRole(finalSide, hiddenFinalSide) → the colour role of a TEAM-identity
// surface: 'hidden' (this team is the hidden one: red), 'shown' (the other team: it
// takes the side colour of the side it is on), or '' (nothing hidden / unknown).
export function teamIdentityRole(finalSide, hiddenFinalSide) {
  if (finalSide !== 'ct' && finalSide !== 't') return '';
  if (hiddenFinalSide !== 'ct' && hiddenFinalSide !== 't') return '';
  return finalSide === hiddenFinalSide ? 'hidden' : 'shown';
}

// sideRole(side, hiddenSide) → the colour role of a SIDE surface: 'hidden' when the
// side is occupied by the hidden team (hiddenSide = the side the hidden team holds
// in that surface's context, '' when unknown or nothing is hidden), 'side' for the
// side's own colour, '' for an unknown side.
export function sideRole(side, hiddenSide) {
  if (side !== 'ct' && side !== 't') return '';
  return hiddenSide === side ? 'hidden' : 'side';
}

// teamNameClass(finalSide, side, hiddenFinalSide) → the text colour class of a team
// name: 'team-hidden' for the hidden team, the side class of the side the shown team
// is on (side = its CURRENT side), else the team identity class (teamClass).
export function teamNameClass(finalSide, side, hiddenFinalSide) {
  const role = teamIdentityRole(finalSide, hiddenFinalSide);
  if (role === 'hidden') return 'team-hidden';
  if (role === 'shown') return sideClassOf(side);
  return teamClass(finalSide);
}

// roundCutClasses is THE class set of a round button cut corner to corner
// (the shared .rcut look in public/style.css, used by the replay/match round
// ribbon, the Economy curve strip and the Utility chart ribbons): the
// upper-left half is the winning TEAM's colour (rcut-team-a / rcut-team-b, by
// teamClass of the team's final side), the lower-right half is the SIDE that
// team played that round (rcut-side-ct / rcut-side-t, by sideClassOf of the
// round winner's side). The caller passes the two canonical values:
// winnerSide ('ct' | 't' | '') and winnerTeamSide (the winning team's final side,
// from the stored rounds.winner_team / round_player_sides.team, '' when unknown). An unknown half
// gets no class, so the CSS paints it neutral: never a guessed colour.
// hiddenFinalSide (optional, the hidden-team rule above): with a team hidden, the team half is
// rcut-team-hidden (red) or rcut-team-shown (the side fill of the winner's side, which the shown
// team played), and the side half is rcut-side-hidden (red) only when the hidden team won the round.
export function roundCutClasses(winnerSide, winnerTeamSide, hiddenFinalSide = '') {
  const teamRole = teamIdentityRole(winnerTeamSide, hiddenFinalSide);
  const sideHere = hiddenFinalSide && winnerTeamSide === hiddenFinalSide ? winnerSide : '';
  const team =
    teamRole === 'hidden' ? 'rcut-team-hidden' : teamRole === 'shown' ? 'rcut-team-shown' : teamClass(winnerTeamSide) && 'rcut-' + teamClass(winnerTeamSide);
  const side = sideRole(winnerSide, sideHere) === 'hidden' ? 'rcut-side-hidden' : sideClassOf(winnerSide) && 'rcut-' + sideClassOf(winnerSide);
  return ['rcut', team, side].filter(Boolean).join(' ');
}

// playerSideAt resolves the SIDE a player held in one round — 'ct' | 't', or ''
// when unknown (never a guessed side). The side is the stored per-round sample
// (round_player_sides, the import's fact: meta.roundSides in Replay), looked up by
// the player's SteamID (or, when the row carries only a name, the roster's exact name).
// It is the side VALUE behind the chat tag (fmt.chatTag: `[T]`/`[CT]`
// name the speaker's SIDE). Name colours never read it: they are the team's
// (playerTeamClass). roundSides is [{round, steamId, side}].
export function playerSideAt(players, roundSides, roundNumber, steamId, name) {
  let sid = steamId || '';
  if (!sid && name) {
    const byName = (players || []).find((p) => p && p.name === name);
    if (byName) sid = byName.steamId || '';
  }
  if (!sid) return '';
  const hit = (Array.isArray(roundSides) ? roundSides : []).find((rs) => rs && rs.round === roundNumber && rs.steamId === sid);
  return hit && (hit.side === 'ct' || hit.side === 't') ? hit.side : '';
}


// cutClassesOf is one round's corner-cut ribbon classes from the STORED round fields: `winner` is the side
// that won (rounds.winner) and `winnerTeam` the winning team's final side (rounds.winner_team, stamped by the
// TeamSides derivation). The lower-right half is the side that won; the upper-left is the team's colour.
// A missing winner_team leaves that half neutral (never a parity guess).
export function cutClassesOf(winner, winnerTeam) {
  const side = winner === 'ct' || winner === 't' ? winner : '';
  const team = winnerTeam === 'ct' || winnerTeam === 't' ? winnerTeam : '';
  return roundCutClasses(side, team);
}

// The team blocks of a player list: CT, then T, then anyone with no side (side ''), each block
// keeping the list's order, and a block with no row is dropped. A panel passes its rows already
// sorted, so each block keeps the table's sort.
const TEAM_SIDES = ['ct', 't'];
export function teamBlocks(rows) {
  return [...TEAM_SIDES, ''].map((side) => ({
    side,
    rows: rows.filter((p) => (side === '' ? !TEAM_SIDES.includes(p.side) : p.side === side)),
  })).filter((b) => b.rows.length > 0);
}
