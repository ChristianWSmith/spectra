<script>
  // TeamColumn — one team's card stack beside the replay render area:
  // the team name (colored by the side that team is ON AT THE PLAYHEAD)
  // with the per-team voice mute beside it, then five PlayerCards.
  //
  // Prop contract — the caller precomputes everything; this component
  // only lays it out:
  //   teamName        display name (teams.teamNames — demo clan name,
  //                   synthesized name, or the neutral Team 1 / Team 2)
  //   finalSide       'ct' | 't' | '' — the side the TEAM finished on: the
  //                   name takes its team colour (team-a / team-b, R5), which
  //                   never flips at halftime; '' = neutral, no guessed colour
  //   side            'ct' | 't' | '' — CURRENT side at the playhead →
  //                   every card's side tint; '' = unknown → neutral
  //   players         one entry per player = PlayerCard's props EXCEPT
  //                   `side` (the column owns it and overrides), e.g.
  //                   {player, playerColor, speaking, muted, dead, follow,
  //                   state, reloadProgress, stats, icons, iconURLs,
  //                   onToggleMute, onFollow}; order
  //                   is the caller's (roster slot order by default)
  //   teamMuted       every player on the team voice-muted → the team
  //                   mute button's state
  //   onToggleTeamMute()  team mute toggle (caller applies setMutedMany
  //                   and re-derives each card's `muted`); it sits inside
  //                   the team's volume popover, which the mute button opens
  //   teamVolume      0..100 — the team's voice slider in that popover (the
  //                   caller composes it with each player's own volume)
  //   onSetTeamVolume(pct)  slider input
  //   teamHidden      true = the team is hidden on the radar (its players are
  //                   drawn only while visible to the enemy team); the eye
  //                   button's pressed state
  //   onToggleTeamHidden()  the eye button's toggle (the caller owns the state)
  //
  // Layout: the card stack carries a gutter (~10px past the card) as
  // padding so the player-color rings (box-shadow, 3px past the card)
  // paint fully inside the column instead of clipping at its edge, and a
  // 12px stack gap keeps a neighbour's ring from touching the next card;
  // when the parent gives the column a definite height the stack scrolls
  // instead of breaking the replay layout. scrollbar-gutter: stable
  // reserves the scrollbar's track up front, so a scrollbar
  // appearing/disappearing can never change the column's content width
  // (a rewrap cascade is exactly the card jitter this stack must not
  // have).
  import PlayerCard from './PlayerCard.svelte';
  import VoicePopover from './VoicePopover.svelte';
  import { teamNameClass, hiddenFinalSideOf } from '../teams.js';
  import { onMount } from 'svelte';
  import { expOn } from '../replay/expflags.js';
  import { frameProbe } from '../replay/frameprobe.js';
  import * as S from '../strings/index.js'; // chrome copy (strings-audit Check B)

  let {
    teamName = '',
    finalSide = '',
    side = '',
    players = [],
    teamMuted = false,
    onToggleTeamMute = () => {},
    teamVolume = 100,
    onSetTeamVolume = () => {},
    teamHidden = false,
    onToggleTeamHidden = () => {},
    // The column's card tint while a team is hidden ('hidden' | 'shown' | null), passed to each card.
    tint = null,
  } = $props();

  // Roster identity keys the each-block; a row without a steam id falls
  // back to its index (stable while the caller keeps roster order).
  const keyOf = (p, i) => (p && p.player && p.player.steamId ? p.player.steamId : i);

  // DEV-ONLY (expflags `cardmut`): count DOM mutations under the column per
  // target/attribute into probe marks (`cm.<node>.<attr>`), so the probe
  // report shows which card bindings change every frame. Inert otherwise.
  let colEl = null;
  onMount(() => {
    if (!expOn('cardmut') || !colEl || typeof MutationObserver === 'undefined') return;
    const obs = new MutationObserver((recs) => {
      for (const r of recs) {
        const t = r.target;
        const node = (typeof t.className === 'string' ? t.className : t.nodeName || '').split(' ')[0] || t.nodeName;
        const key = `cm.${node}.${r.type === 'attributes' ? r.attributeName : r.type}`;
        frameProbe.mark(key);
      }
    });
    obs.observe(colEl, { subtree: true, childList: true, attributes: true, characterData: true });
    return () => obs.disconnect();
  });
</script>

<div class="tc-col" bind:this={colEl}>
  <div class="tc-head">
    <span
      class="tc-name {teamNameClass(finalSide, side, hiddenFinalSideOf(finalSide, tint))}"
      title={teamName}>{teamName}</span
    >
    <button
      type="button"
      class="btn small ghost tc-hide"
      class:warn={teamHidden}
      aria-pressed={teamHidden}
      aria-label={S.fill(S.replay.teamHideAria, { name: teamName })}
      title={S.fill(teamHidden ? S.replay.showTeamTitle : S.replay.hideTeamTitle, { name: teamName })}
      onclick={onToggleTeamHidden}
      ><span class="codicon {teamHidden ? 'codicon-eye-closed' : 'codicon-eye'}" aria-hidden="true"></span></button
    >
    <!-- preload: TeamColumn is rendered only by the replay view, so the
         team panel is pre-warmed (mounted hidden, shown on click) — the
         same stutter fix as the transport popovers. -->
    <VoicePopover
      name={teamName}
      muted={teamMuted}
      volume={teamVolume}
      preload
      onToggleMute={onToggleTeamMute}
      onSetVolume={onSetTeamVolume}
    >
      {#snippet trigger(v)}
        <button
          type="button"
          class="btn small ghost tc-mute"
          class:warn={teamMuted}
          aria-pressed={teamMuted}
          aria-expanded={v.open}
          aria-haspopup="true"
          aria-label={S.fill(S.common.teamColumnMuteLabel, { name: teamName })}
          title={S.fill(S.replay.voiceVolumeTitle, { name: teamName })}
          bind:this={v.ref.el}
          onclick={v.toggle}
          onmousedown={(e) => {
            // Middle-press: no browser autoscroll; the mute toggles on auxclick.
            if (e.button === 1) e.preventDefault();
          }}
          onauxclick={(e) => {
            // Middle-click toggles team mute without opening the popover.
            if (e.button !== 1) return;
            e.preventDefault();
            onToggleTeamMute();
          }}
          ><span class="codicon {teamMuted ? 'codicon-mute' : 'codicon-unmute'}" aria-hidden="true"></span></button
        >
      {/snippet}
    </VoicePopover>
  </div>
  <div class="tc-cards">
    {#each players as p, i (keyOf(p, i))}
      <PlayerCard {...p} {side} {tint} />
    {/each}
  </div>
</div>

<style>
  /* tc- = TeamColumn's one prefix (AGENTS.md CSS rule). The team NAME takes
     the team identity class (.team-a / .team-b, keyed by the final side);
     the cards below it keep the live side tint. */
  .tc-col {
    display: flex;
    flex-direction: column;
    /* The ~200px card column from the spec (214px incl. gutters): a
       default width the parent may override (grid tracks stretch past
       it, flex rows shrink it) — never a hard floor. */
    width: 214px;
    min-width: 0;
    max-width: 240px;
    min-height: 0;
    max-height: 100%;
  }

  .tc-head {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 10px 4px;
  }

  .tc-name {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 600;
    font-size: var(--fs-section);
  }

  .tc-mute,
  .tc-hide {
    flex: none;
    padding: 0 5px;
    line-height: 1;
  }

  .tc-cards {
    display: flex;
    flex-direction: column;
    flex: 1 1 auto;
    gap: 12px;
    /* The gutter the player-color rings paint into (~10px past the
       card) — rings stay inside the column instead of clipping at its
       edge. Top padding keeps the first ring clear of the team name. */
    padding: 10px;
    overflow-y: auto;
    /* Reserve the scrollbar track whether or not it is showing: a
       scrollbar appearing mid-playback must not narrow the cards (a
       width change would rewrap their rows — the jitter the fixed card
       heights are there to prevent). */
    scrollbar-gutter: stable;
    min-height: 0;
  }
</style>
