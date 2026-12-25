<script>
// Round progression strip: one cell per round, winner-tinted, click to
// open the round. `current` highlights the round being viewed (Replay's
// playhead round); 0 means "none" — round numbers are never 0. Every
// STORED round is counted play (the extractor discards knife/warmup
// rounds at ingest), so all cells render; a legacy pre-reprocess row
// with a negative index still shows the canonical W/K display label from
// lib/rounds.js roundIndexLabel, never the raw index.
//
// The two teams are labelled ABOVE and BELOW the cells in the scoreline's
// order (the team that finished CT on top, the team that finished T
// below); both labels are centered horizontally over the range of round
// buttons (the wrap hugs the strip — .round-strip-wrap / .round-strip-team
// in public/style.css) and coloured by the team's FINAL side (team-a above,
// team-b below; lib/teams.js teamClass, owner ruling R5). Each cell is cut
// corner to corner (the shared .rcut look, lib/teams.js roundCutClasses): the
// upper-left half is the TEAM that won that round (team-a when the team above
// won, team-b otherwise), the lower-right half the SIDE that team played then.
// The cell also points an arrow toward that team — ▲ toward the team above,
// ▼ toward the team below. The labels and the team halves share the same two
// colours; CT and T colour only the cut's lower-right half, never a label.
// Separators split the row after counted round 12 (the MR12
// halftime), after 24 (the regulation/OT boundary) and
// every 3 OT rounds after that (27, 30, 33, …) — and only while another
// counted round follows, so a match ending on a boundary cell gets no
// dangling marker (the gating lives in ../rounds.js separatorFlags).
  import { DASH, roundsTabHash } from '../helperdefs.js';
import { teamNameClass, roundCutClasses } from '../teams.js';
import { isCounted, roundIndexLabel, separatorFlags } from '../rounds.js';
import * as S from '../strings/index.js'; // chrome copy (strings-audit Check B)

let {
  rounds = [],
  current = 0,
  matchId = 0,
  teamAbove = '',
  teamBelow = '',
  // The hidden-team rule (teams.js): the hidden team's FINAL side ('ct' | 't' | ''), and the side each
  // label's team holds NOW (sideAbove = the team above, sideBelow = the team below). Empty = nothing hidden.
  hiddenFinalSide = '',
  sideAbove = '',
  sideBelow = '',
  // The analysis stream's teams rows (analysisstream.js teamRows; [] while pending):
  // each round's team on each side and its winning team. The strip derives nothing;
  // with no row for a round its arrow and cut stay neutral.
  teams = [],
  nav = () => {},
  // Optional IN-PLACE round picker (Replay's round ribbon): when set, a
  // cell click calls onselect(r.number) instead of navigating to the
  // round page — the host decides what "open round N" means there (a
  // seek, a filter, …). Null (no shipped caller passes it — Replay
  // always supplies one) keeps the canonical
  // nav(buildHash('/match/…/round/…')) behavior — that legacy link now
  // redirects to the Rounds tab.
  onselect = null,
} = $props();

// Per-cell data: the separator marker after this cell (if any), the winning
// team's arrow (the team above is team 'ct', the team that finished CT) and the
// cut colours. Both come from the stored teams rows (TeamSides, through the
// analysis stream): the team on each side of the round and the round's winning
// team. The separator flags come from the canonical gating helper (../rounds.js
// separatorFlags — cadence + counted-gating + trailing suppression).
const cells = $derived.by(() => {
  // Every STORED row renders — the extractor discards knife/warmup
  // rounds at ingest, so there is no visibility pref to read and no
  // render filter to apply (a legacy pre-reprocess row with a negative
  // index renders as a W/K cell below, never hidden half-state).
  // Separator gating over this rendered list — the ONE rule lives in
  // ../rounds.js separatorFlags (counted-gating keeps a legacy negative
  // row from shifting a marker's position, trailing suppression drops
  // the marker after the last counted row).
  const flags = separatorFlags(rounds);
  const byRound = new Map();
  for (const t of teams || []) if (t && Number.isFinite(t.round)) byRound.set(t.round, t);
  return rounds.map((r, i) => {
    // The side the team above (team 'ct') held this round, from the stored row.
    const row = byRound.get(r.number);
    // The winning TEAM: team-a is the team above ('ct'), team-b the other one.
    const winnerTeam = !row || !row.winner ? '' : row.winner === 'ct' ? 'a' : 'b';
    // The round button's cut (the shared .rcut look): upper-left the winning
    // team, lower-right the side it played — the winner's side, and team-a
    // is the team that finished CT. An unknown winner keeps both halves neutral.
    const sideWon = r.winner === 'ct' || r.winner === 't' ? r.winner : '';
    const cut = roundCutClasses(sideWon, winnerTeam ? (winnerTeam === 'a' ? 'ct' : 't') : '', hiddenFinalSide);
    const after = flags[i];
    // Display label from the ONE canonical formatter (../rounds.js
    // roundIndexLabel): counted rounds show their number, negative ingest
    // indices show "K" (knife) / "W" (warmup).
    const label = roundIndexLabel(r);
    // The cell's readable name for title/aria — "Round 12" vs "Warmup
    // round" / "Knife round" — decided by the label letters, never a
    // second formatter.
    const kind =
      label === 'K' ? 'Knife round' : label === 'W' ? 'Warmup round' : `Round ${label}`;
    return { r, after, winnerTeam, label, kind, cut };
  });
});
</script>

<div class="round-strip-wrap">
  {#if teamAbove}
    <!-- Label colours follow the team's FINAL side (teamNameClass, the hidden-team rule): both call
         sites pass teams.ct above and teams.t below. -->
    <div class="round-strip-team above {teamNameClass('ct', sideAbove, hiddenFinalSide)}">{teamAbove}</div>
  {/if}
  <div class="round-strip" aria-label={S.common.roundStripLabel} title={S.common.roundCutKey}>
    {#each cells as { r, after, winnerTeam, label, kind, cut } (r.number)}
      <button
        class="round-cell {cut}"
        class:warmup={!isCounted(r)}
        class:current={current === r.number}
        class:point-up={winnerTeam === 'a'}
        class:point-down={winnerTeam === 'b'}
        title={`${kind} — ${r.winner ? r.winner.toUpperCase() : DASH}${r.reason ? ' · ' + r.reason : ''}`}
        aria-label={kind}
        aria-current={current === r.number ? 'true' : undefined}
        onclick={() =>
          onselect
            ? onselect(r.number)
            : nav(roundsTabHash(matchId, r.number))}
      >
        {#if winnerTeam}<span
            class="round-cell-arrow {winnerTeam === 'a' ? 'up' : 'down'}"
            aria-hidden="true"
          ></span>{/if}
        {label}
      </button>
      {#if after}
        <span class="round-split" aria-hidden="true"></span>
      {/if}
    {/each}
  </div>
  {#if teamBelow}
    <div class="round-strip-team below {teamNameClass('t', sideBelow, hiddenFinalSide)}">{teamBelow}</div>
  {/if}
</div>
