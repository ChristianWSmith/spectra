<script>
  // UtilLogRow: one grenade row of the utility throw log (builtins/util/UtilLog.svelte) and of the
  // heatmap selection popup (HeatEventsPreview). The row reads the throw log's row shape (utilRow /
  // logRowOf in throwfacts.js): the thrower and the throw chips, the detonation time, damage, blind
  // ms, players affected, the detonation zone and the throw zone with the copy button that puts the
  // throw's setpos/setang console pair on the clipboard. `matchLead` (the match-standard inputs:
  // score line, map link, import date) adds the leading match columns the popup shows through
  // MatchCells, since its rows span matches (the play button stays
  // first in both shapes); the throw log passes null and keeps its own columns, `showTime` (default
  // true) between the thrower and the numbers — the popup drops the clock (its rows carry a round
  // number instead).
  import ProfileLink from './ProfileLink.svelte';
  import MatchCells from './MatchCells.svelte';
  import * as S from '../strings/index.js';
  import { DASH, fmtMs, fmtZeroDash, roundClock } from '../fmt.js';
  import { roundIndexLabel } from '../rounds.js';
  import { utilKindLabel } from '../heatkinds.js';
  import { parseJsonArray } from '../helperdefs.js';
  import { throwChips, dirGlyph, setposCommand } from '../throwfacts.js';
  import { copyText } from '../clipboard.js';
  import { isUtilPinned, refreshUtilPins, toggleUtilPin, utilPinsLoaded } from '../utilitypins.svelte.js';

  let {
    r,
    tickRate = null,
    rounds = null,
    cls = '',
    matchLead = null,
    showTime = true,
    matchId = null,
    navigate = () => {},
    report = () => {},
    onReplay = () => {},
  } = $props();

  // The stored throw tick; null when the demo did not record one (the time and replay read a dash, never the detonation tick).
  const effTick = $derived(r.throwTick > 0 ? r.throwTick : null);
  const name = $derived(r.throwerName || r.thrower);
  const chips = $derived(throwChips(r.throw));
  const cmd = $derived(setposCommand(r.throw?.pos, r.throw?.ang));

  const CHIP_TEXT = {
    left: S.utility.chipLeft,
    middle: S.utility.chipMiddle,
    right: S.utility.chipRight,
    standing: S.utility.chipStanding,
    crouching: S.utility.chipCrouching,
    jumping: S.utility.chipJumping,
    still: S.utility.chipStill,
    walking: S.utility.chipWalking,
    running: S.utility.chipRunning,
  };
  const DIR_TEXT = {
    f: S.utility.dirForward,
    fl: S.utility.dirForwardLeft,
    l: S.utility.dirLeft,
    bl: S.utility.dirBackLeft,
    b: S.utility.dirBack,
    br: S.utility.dirBackRight,
    r: S.utility.dirRight,
    fr: S.utility.dirForwardRight,
  };

  // The copied state flashes the check on the copy button for a moment, as the throw log did.
  let copied = $state(false);
  let copiedTimer = null;
  function copySetup() {
    if (!cmd) return;
    copyText(cmd).then(
      () => {
        copied = true;
        clearTimeout(copiedTimer);
        copiedTimer = setTimeout(() => (copied = false), 1500);
      },
      (e) => report(e),
    );
  }
  const zoneCell = (zone) => zone || DASH;

  // The pin toggle (the utility library): a throw is pinned by its match, tick, thrower and kind.
  // A row with no recorded throw tick, or no match (matchId null), has no pin to name.
  const pinnable = $derived(matchId != null && !!r.thrower);
  const pinned = $derived(pinnable && effTick != null && isUtilPinned(matchId, effTick, r.thrower, r.kind));
  $effect(() => {
    if (pinnable && !utilPinsLoaded()) refreshUtilPins();
  });
  function togglePin() {
    if (!pinnable || effTick == null) return;
    toggleUtilPin(matchId, effTick, r.thrower, r.kind).catch((e) => report(e));
  }
</script>

<tr class="util-nade">
  <td class="util-actions">
    <button
      class="btn small ghost"
      title={r.thrower ? S.utility.watchThrowFollow + name : S.utility.watchThrowTitle}
      aria-label={r.thrower ? S.utility.watchThrowFollow + name : S.utility.watchThrowTitle}
      disabled={effTick == null}
      onclick={() => onReplay(r, effTick)}
    >
      <span class="codicon codicon-play"></span>
    </button>
  </td>
  {#if matchLead}
    <MatchCells {...matchLead} {navigate} />
    <td class="mono">{r.round}</td>
  {/if}
  <td><span class="chip util-kind {r.kind}">{utilKindLabel(r.kind)}</span></td>
  <td>
    <ProfileLink
      steam={r.thrower}
      name={name || DASH}
      nav={navigate}
      variant="name-link"
      cls="util-thrower {cls}"
      title={S.utility.openPrefix + name + S.utility.profileSuffix}
    />
    {#each chips as c (c.aspect)}
      {#if c.aspect === 'direction' && dirGlyph(c.value)}
        {@const g = dirGlyph(c.value)}
        <span class="chip util-dir" title={DIR_TEXT[c.value]} aria-label={DIR_TEXT[c.value]}>
          <span class="codicon codicon-{g.icon}" style:transform={g.transform} aria-hidden="true"></span>
        </span>
      {:else if c.aspect !== 'direction'}
        <span class="chip util-throw-chip">{CHIP_TEXT[c.value]}</span>
      {/if}
    {/each}
  </td>
  {#if showTime}
  <td
    class="mono muted util-tick"
    title={effTick == null ? DASH : S.utility.tickPrefix + effTick + S.utility.timeIntoRound + roundIndexLabel(rounds?.get(r.round) ?? r.round)}
  >
    {effTick == null ? DASH : roundClock(effTick, rounds?.get(r.round), tickRate)}
  </td>
  {/if}
  <td class="num util-num" title={S.utility.titleDamageDealt}>
    {fmtZeroDash(r.damage, S.utility.unitDamage)}
  </td>
  <td class="num util-num muted" title={S.utility.titleTotalBlind}>
    {r.flashMsTotal > 0 ? fmtMs(r.flashMsTotal) : DASH}
  </td>
  <td class="num util-num muted" title={S.utility.titleAffected}>
    {fmtZeroDash(parseJsonArray(r.affected).length, S.utility.unitAffected)}
  </td>
  <td class="util-zone muted" title={S.utility.titleDetonation}>{zoneCell(r.detZone)}</td>
  <td class="util-pos muted" title={S.utility.titlePosition}>
    <span class="util-pos-cell">
      <span>{zoneCell(r.throwZone)}</span>
      {#if cmd}
        <button
          class="btn small ghost"
          title={copied ? S.utility.copiedSetpos : S.utility.copySetpos}
          aria-label={copied ? S.utility.copiedSetpos : S.utility.copySetpos}
          onclick={copySetup}
        >
          <span class="codicon {copied ? 'codicon-check' : 'codicon-copy'}" aria-hidden="true"></span>
        </button>
      {/if}
      {#if pinnable}
        <button
          class="btn small ghost util-pin"
          class:pinned
          title={effTick == null ? S.utility.pinUnpaired : pinned ? S.utility.unpinThrow : S.utility.pinThrow}
          aria-label={effTick == null ? S.utility.pinUnpaired : pinned ? S.utility.unpinThrow : S.utility.pinThrow}
          aria-pressed={pinned}
          disabled={effTick == null}
          onclick={togglePin}
        >
          <span class="codicon {pinned ? 'codicon-pinned' : 'codicon-pin'}" aria-hidden="true"></span>
        </button>
      {/if}
    </span>
  </td>
</tr>

<style>
  .util-pos-cell {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
  }
  .util-pin.pinned {
    color: var(--accent);
    background: var(--accent-12);
    box-shadow: inset 0 0 0 1px var(--accent-40);
  }
  .util-dir .codicon {
    display: inline-block;
    font-size: 0.9em;
  }
</style>
