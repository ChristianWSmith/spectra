<script>
  import { Popover } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { groupBy, openReplay, sideBySteam, plural, S } from 'spectra/helpers';
  import { matchTab } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import {
  roundSideClassOf,
  DASH,
  fmtMs,
  fmtZeroDash,
  roundClock,
  roundIndexLabel,
  roundScoreLabel,
  roundsByNumber,
  entryLoopAround,
} from 'spectra/helpers';

  // Utility throw log: the kind, thrower and round filters, the count, and one
  // summary row per round (throw count and kind mix). A round expands on click
  // to its throws. The filter state lives in the composer (filt / setFilt).
  let {
    spectra,
    context,
    rows = [],
    rounds = [],
    players = [],
    sideSwitches = 0,
    tickRate = 64,
    loopSecs = 5,
    back = '',
    filt,
    setFilt,
  } = $props();

  const origin = () => back || matchTab(context.matchId, 'utility');
  const rbn = $derived(roundsByNumber(rounds));
  const teamBySteam = $derived(sideBySteam(players));
  const effTick = (r) => (r.throwTick > 0 ? r.throwTick : r.tick);

  const kindOptions = $derived([...new Set(rows.map((r) => r.kind).filter(Boolean))].sort());
  // The kinds checked in the kind multi-select ([] = every kind).
  const kinds = $derived(Array.isArray(filt.kindF) ? filt.kindF : filt.kindF ? [filt.kindF] : []);
  const kindSummary = $derived(kinds.length === 0 ? S.utility.allKinds : kinds.join(', '));
  // The kind popover's open state is transient, like every popover.
  let kindOpen = $state(false);
  let kindAnchor = $state(null);
  let kindTrigger = $state(null);
  function toggleKind(k) {
    update({ kindF: kinds.includes(k) ? kinds.filter((x) => x !== k) : [...kinds, k] });
  }
  function closeKinds() {
    kindOpen = false;
    kindTrigger?.focus();
  }

  const filtered = $derived(
    rows.filter(
      (r) =>
        (kinds.length === 0 || kinds.includes(r.kind)) &&
        (filt.throwerF === '' || r.thrower === filt.throwerF),
    ),
  );

  const groups = $derived.by(() => {
    const m = groupBy(filtered, (r) => r.round);
    return [...m.entries()].sort((a, b) => a[0] - b[0]);
  });

  const roundOptions = $derived(groups.map(([round]) => round));

  // What the round select shows: the recorded choice while it still exists, else
  // "All rounds" (no round is preselected).
  const roundValue = $derived(
    filt.roundSel !== '' &&
      filt.roundSel !== 'all' &&
      roundOptions.some((n) => String(n) === filt.roundSel)
      ? filt.roundSel
      : 'all',
  );

  const shownGroups = $derived(
    roundValue === 'all' ? groups : groups.filter(([round]) => String(round) === roundValue),
  );

  // The kind mix of a round: counts per kind, the kinds present only, in the
  // order of KIND_ORDER (unknown kinds after, by name).
  const KIND_ORDER = ['smoke', 'molotov', 'flash', 'he', 'decoy', 'incendiary'];
  const kindRank = (k) => (KIND_ORDER.indexOf(k) < 0 ? KIND_ORDER.length : KIND_ORDER.indexOf(k));
  function kindMix(list) {
    const counts = new Map();
    for (const r of list) if (r.kind) counts.set(r.kind, (counts.get(r.kind) || 0) + 1);
    return [...counts.entries()].sort(
      (a, b) => kindRank(a[0]) - kindRank(b[0]) || a[0].localeCompare(b[0]),
    );
  }

  // The rounds whose throws are expanded, by round number. Transient, like the
  // kind popover: a round starts collapsed.
  let openRounds = $state({});
  function toggleRound(round) {
    openRounds = { ...openRounds, [round]: !openRounds[round] };
  }

  function update(patch) {
    setFilt({ ...filt, ...patch });
  }

  const playerCls = roundSideClassOf(() => ({ players, sideSwitches, rounds }));

  function affectedCount(json) {
    if (!json) return 0;
    try {
      const a = JSON.parse(json);
      return Array.isArray(a) ? a.length : 0;
    } catch {
      return 0;
    }
  }

  function coordCell(r) {
    const x = r.throwX;
    const y = r.throwY;
    if (!Number.isFinite(x) || !Number.isFinite(y)) return DASH;
    if (x === 0 && y === 0) return DASH;
    return '(' + Math.round(x) + ', ' + Math.round(y) + ')';
  }

  function replayRow(r) {
    const t = effTick(r);
    openReplay(spectra, context.matchId, {
      tick: t,
      loop: entryLoopAround(t, tickRate, loopSecs),
      follow: r.thrower || undefined,
      back: origin(),
    });
  }

</script>

<div class="util-throwlog">
  <h2>{S.utility.throwLogHead}</h2>
  <div class="util-filters toolbar">
    <span class="util-field util-kind-host" bind:this={kindAnchor}>
      <span class="field-label">{S.utility.colKind}</span>
      <button
        type="button"
        class="input multi-trigger"
        class:multi-open={kindOpen}
        bind:this={kindTrigger}
        aria-haspopup="true"
        aria-expanded={kindOpen}
        onclick={() => (kindOpen = !kindOpen)}
      >
        {kindSummary}
      </button>
      <Popover open={kindOpen} anchor={kindAnchor} onClose={closeKinds} onOutside={() => (kindOpen = false)}>
        <div class="util-kind-pop" role="group" aria-label={S.utility.colKind}>
          {#each kindOptions as k (k)}
            <label class="filt-check">
              <input type="checkbox" checked={kinds.includes(k)} onchange={() => toggleKind(k)} />
              {k}
            </label>
          {/each}
        </div>
      </Popover>
    </span>
    <label class="util-field" for="util-thrower">
      <span class="field-label">{S.utility.colThrower}</span>
      <select
        class="input"
        id="util-thrower"
        value={filt.throwerF}
        onchange={(e) => update({ throwerF: e.currentTarget.value })}
      >
        <option value="">{S.utility.allPlayers}</option>
        {#each players as p (p.steamId)}
          <option value={p.steamId}>{p.name}</option>
        {/each}
      </select>
    </label>
    <label class="util-field" for="util-round">
      <span class="field-label">{S.utility.colRound}</span>
      <select
        class="input"
        id="util-round"
        value={roundValue}
        onchange={(e) => update({ roundSel: e.currentTarget.value })}
      >
        <option value="all">{S.utility.allRounds}</option>
        {#each roundOptions as n (n)}
          <option value={String(n)}>{roundScoreLabel(rounds, n)}</option>
        {/each}
      </select>
    </label>
    <span class="muted">
      {filtered.length}{S.utility.ofSeparator}{rows.length}{S.utility.grenadeWord}{plural(rows.length)}
    </span>
  </div>
  {#if groups.length === 0}
    <EmptyNote>{S.utility.noMatch}</EmptyNote>
  {:else}
    <div class="util-table">
      <div class="util-lists">
        {#each shownGroups as [round, list] (round)}
          {@const open = !!openRounds[round]}
          <div class="util-round" class:open>
            <button
              type="button"
              class="util-round-head"
              aria-expanded={open}
              onclick={() => toggleRound(round)}
            >
              <span class="codicon {open ? 'codicon-chevron-down' : 'codicon-chevron-right'}" aria-hidden="true"></span>
              <span class="util-round-label">{roundScoreLabel(rounds, round)}</span>
              <span class="util-round-count muted">
                {list.length}{S.utility.grenadeWord}{plural(list.length)}
              </span>
              <span class="util-mix">
                {#each kindMix(list) as [k, n] (k)}
                  <span class="chip util-kind {k}">{k} {n}</span>
                {/each}
              </span>
            </button>
          {#if open}
          <div class="util-cols">
            <span>{S.utility.colPlay}</span>
            <span>{S.utility.colKind}</span>
            <span>{S.utility.colThrower}</span>
            <span>{S.utility.colTime}</span>
            <span>{S.utility.colDamage}</span>
            <span>{S.utility.colBlind}</span>
            <span>{S.utility.colAffected}</span>
            <span>{S.utility.colPosition}</span>
          </div>
          <ul class="util-nades">
            {#each list as r, i (r.tick + ':' + i)}
              {@const name = r.throwerName || r.thrower}
              <li class="util-nade">
                <span class="util-actions">
                  <button
                    class="btn small ghost"
                    title={r.thrower ? S.utility.watchThrowFollow + name : S.utility.watchThrowTitle}
                    aria-label={r.thrower ? S.utility.watchThrowFollow + name : S.utility.watchThrowTitle}
                    onclick={() => replayRow(r)}
                  >
                    <span class="codicon codicon-play"></span>
                  </button>
                </span>
                <span class="chip util-kind {r.kind}">{r.kind}</span>
                <ProfileLink
                  steam={r.thrower}
                  name={name || DASH}
                  nav={spectra.navigate}
                  variant="name-link"
                  cls="util-thrower {playerCls(r.round, r.thrower, r.throwerName)}"
                  title={S.utility.openPrefix + name + S.utility.profileSuffix}
                />
                <span
                  class="mono muted util-tick"
                  title={S.utility.tickPrefix +
                    effTick(r) +
                    S.utility.timeIntoRound +
                    roundIndexLabel(rbn.get(r.round) ?? r.round)}
                >
                  {roundClock(effTick(r), rbn.get(r.round), tickRate)}
                </span>
                <span class="util-num" title={S.utility.titleDamageDealt}>
                  {fmtZeroDash(r.damage, S.utility.unitDamage)}
                </span>
                <span class="util-num muted" title={S.utility.titleTotalBlind}>
                  {r.flashMsTotal > 0 ? fmtMs(r.flashMsTotal) : DASH}
                </span>
                <span class="util-num muted" title={S.utility.titleAffected}>
                  {fmtZeroDash(affectedCount(r.affected), S.utility.unitAffected)}
                </span>
                <span class="util-coord muted mono" title={S.utility.titleCoords}>{coordCell(r)}</span>
              </li>
            {/each}
          </ul>
          {/if}
          </div>
        {/each}
      </div>
    </div>
  {/if}
</div>
