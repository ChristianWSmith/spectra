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
  // `map` (optional, null by default) adds a leftmost map cell; only the utility library passes it.
  // The utility library reuses this row for its pins (lib/throwfacts.js pinRowOf): `matchName` adds a
  // leading match cell (the score line; `matchHref` makes it a link, `matchNote` a muted note), `showPlay`
  // / `showTime` / `showPin` drop the play, clock and pin cells, and `onopen` makes the row a
  // button that opens the pin's popup (a click on a control inside the row does not open it).
  import ProfileLink from './ProfileLink.svelte';
  import MatchCells from './MatchCells.svelte';
  import ThrowChips from './ThrowChips.svelte';
  import * as S from '../strings/index.js';
  import { DASH, roundClock } from '../fmt.js';
  import { roundIndexLabel } from '../rounds.js';
  import { utilRowCells } from '../utilcells.js';
  import { setposCommand } from '../throwfacts.js';
  import { copyText } from '../clipboard.js';
  import { isUtilPinned, refreshUtilPins, toggleUtilPin, utilPinsLoaded } from '../utilitypins.svelte.js';

  let {
    r,
    tickRate = null,
    rounds = null,
    cls = '',
    matchLead = null,
    showTime = true,
    showPlay = true,
    showPin = true,
    map = null,
    matchId = null,
    matchName = null,
    matchHref = null,
    matchNote = '',
    onopen = null,
    navigate = () => {},
    report = () => {},
    onReplay = () => {},
  } = $props();

  // The stored throw tick; null when the demo did not record one (the time and replay read a dash, never the detonation tick).
  const effTick = $derived(r.throwTick > 0 ? r.throwTick : null);
  const name = $derived(r.throwerName || r.thrower);
  const cmd = $derived(setposCommand(r.throw?.pos, r.throw?.ang));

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
  // The value cells (kind, damage, blind, affected, zones) are shared with the utility library's popup header.
  const cells = $derived(utilRowCells(r));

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
  // The row opens its pin when it is a button: a click or key on a control inside the row (the
  // play, copy, pin or name buttons) belongs to that control and does not open the row.
  function rowClick(e) {
    if (!onopen || e.target.closest('button, a')) return;
    onopen();
  }
  function rowKey(e) {
    if (!onopen || e.target !== e.currentTarget) return;
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      onopen();
    }
  }
</script>

<tr
  class="util-nade"
  class:util-nade-open={!!onopen}
  role={onopen ? 'button' : undefined}
  tabindex={onopen ? 0 : undefined}
  aria-haspopup={onopen ? 'dialog' : undefined}
  onclick={rowClick}
  onkeydown={rowKey}
>
  {#if map != null}
    <td class="util-map">{map || DASH}</td>
  {/if}
  {#if showPlay}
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
  {/if}
  {#if matchName != null}
    <td class="util-match">
      {#if matchHref}
        <button class="btn small ghost" title={S.utility.libOpenMatch} onclick={() => navigate(matchHref)}>{matchName}</button>
      {:else}
        <span class="muted">{matchName}</span>
      {/if}
      {#if matchNote}<span class="chip util-match-note muted">{matchNote}</span>{/if}
    </td>
  {/if}
  {#if matchLead}
    <MatchCells {...matchLead} {navigate} />
    <td class="mono">{r.round}</td>
  {/if}
  <td><span class="chip util-kind {r.kind}">{cells.kind}</span></td>
  <td>
    <ProfileLink
      steam={r.thrower}
      name={name || DASH}
      nav={navigate}
      variant="name-link"
      cls="util-thrower {cls}"
      title={S.utility.openPrefix + name + S.utility.profileSuffix}
    />
    <ThrowChips t={r.throw} />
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
    {cells.damage}
  </td>
  <td class="num util-num muted" title={S.utility.titleTotalBlind}>
    {cells.blind}
  </td>
  <td class="num util-num muted" title={S.utility.titleAffected}>
    {cells.affected}
  </td>
  <td class="util-zone muted" title={S.utility.titleDetonation}>{cells.detZone}</td>
  <td class="util-pos muted" title={S.utility.titlePosition}>
    <span class="util-pos-cell">
      <span>{cells.throwZone}</span>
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
      {#if pinnable && showPin}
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
  .util-nade-open {
    cursor: pointer;
  }
  .util-match-note {
    margin-left: 0.25rem;
  }
</style>
