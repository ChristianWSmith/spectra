<script>
  import { DASH } from '../fmt.js';
  import { teamClass } from '../teams.js';
  import SideChip from './SideChip.svelte';
  // Winner cell — the shared "who won this round" chip for the match
  // details tables (Match's Rounds tab, Economy's buy-types table). The
  // markup is the EXISTING side chip (`.chip.side {winner}` — already
  // side-colored by public/style.css); only the TEXT differs: the
  // resolved TEAM name when the caller could resolve one, otherwise the
  // bare side label exactly as before.
  //
  // Resolution happens in the CALLER: the team is the stored rounds.winner_team
  // (roundWinnerTeam) and the name is lib/teams.js teamNames of that key, because
  // only the caller holds the match's rounds and name map.
  // This component deliberately does no parity arithmetic: an empty
  // `name` (unknown winner side, unresolved round) falls back to the
  // bare chip — never a guessed team name.
  //
  //   name    — resolved team display name ('' → fall back to the side)
  //   team    — 'ct' | 't' | '': the winning team's key (the stored winner_team).
  //             A resolved name is the team, so it takes the team colour
  //             (team-a / team-b, R5), never the side tint.
  //   winner  — 'ct' | 't' | '' (the round's winner side, for the bare side
  //             chip; '' → the neutral 'none' chip with '—')
  //   title   — optional hover title on the chip
  let { name = '', team = '', winner = '', title = undefined } = $props();
  const teamed = $derived(!!name && !!teamClass(team));
</script>

{#if teamed || name}
  <span class="chip keep-case {teamed ? teamClass(team) : `side ${winner || 'none'}`}" {title}>{name}</span>
{:else if winner}
  <SideChip side={winner} {title} />
{:else}
  <span class="chip side none" {title}>{DASH}</span>
{/if}
