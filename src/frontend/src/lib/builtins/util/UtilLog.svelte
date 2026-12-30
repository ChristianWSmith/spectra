<script>
  import { DataTable, PendingDot, KindFilter, EmptyNote, openRow, CONTROL_SELECTOR, UtilLogRow } from 'spectra/helpers';
  import { groupBy, playerTeamClass, plural, S, kindMix, toggleIn, filterSummary, replayAround } from 'spectra/helpers';
  import { matchTab, utilKindLabel } from 'spectra/helpers';
  import { roundScoreAt, roundScoreLabel, roundsByNumber } from 'spectra/helpers';

  // Utility throw log: the kind and thrower filters, the count, and one row per round
  // (the throw count and the kind mix). A round row is expandable (the shared rowexpand.js
  // mechanism, as the Rounds and Economy tables; several rounds may be open): its throws show in a table inside it.
  // The filters, the open rounds and the focus request live in the Utility panel (filt /
  // setFilt, open / ontoggle, focus), so a chart's bar can set them from the route.
  let {
    spectra,
    context,
    rows = [],
    rounds = [],
    roundScores = [],
    players = [],
    sideSwitches = 0,
    tickRate = null,
    back = '',
    filt,
    setFilt,
    open = [],
    ontoggle = () => {},
    focus = null,
    pending = false,
  } = $props();

  let root = $state(null);
  // The focus request (a round a chart's bar asked for): its row scrolls into view, once per request.
  $effect(() => {
    if (!focus || !root) return;
    const el = [...root.querySelectorAll('tr.util-round')].find((n) => n.dataset.round === String(focus.round));
    el?.scrollIntoView?.({ block: 'center' });
  });

  const origin = () => back || matchTab(context.matchId, 'utility');
  const rbn = $derived(roundsByNumber(rounds));
  // The throw tick is the stored throwTick; a missing one is null (a dash), never the detonation tick.
  const effTick = (r) => (r.throwTick > 0 ? r.throwTick : null);

  const kindOptions = $derived([...new Set(rows.map((r) => r.kind).filter(Boolean))].sort());
  // The kinds the kind multi-select leaves out (filt.kindOff; [] = none left out, so every kind is checked
  // and shown). The checked kinds are the match's kinds less those.
  const kindOff = $derived(Array.isArray(filt.kindOff) ? filt.kindOff : []);
  const kinds = $derived(kindOptions.filter((k) => !kindOff.includes(k)));
  const kindSummary = $derived(
    filterSummary(kindOptions.map(utilKindLabel), kinds.map(utilKindLabel), S.utility.allKinds, S.utility.noKinds),
  );
  const toggleKind = (k) => update({ kindOff: toggleIn(kindOff, k) });

  const filtered = $derived(
    rows.filter(
      (r) =>
        !kindOff.includes(r.kind) &&
        (filt.throwerF === '' || r.thrower === filt.throwerF),
    ),
  );

  const groups = $derived.by(() => {
    const m = groupBy(filtered, (r) => r.round);
    return [...m.entries()].sort((a, b) => a[0] - b[0]);
  });

  function update(patch) {
    setFilt({ ...filt, ...patch });
  }

  // A thrower's name is coloured by their team (the final side), as the other match tables do.
  const playerCls = (steam, name) => playerTeamClass(players, steam, name);

  // The throw's chips (throwfacts.js); each one is shown only when the demo recorded it.
  const replayRow = (r) => {
    const tick = effTick(r);
    if (tick == null) return;
    replayAround(spectra, context.matchId, tick, tickRate, { follow: r.thrower, back: origin() });
  };
</script>

<div class="util-throwlog" bind:this={root}>
  <div class="util-filters toolbar">
    <span class="util-field">
      <span class="field-label">{S.utility.colKind}</span>
      <KindFilter
        options={kindOptions}
        checked={kinds}
        summary={kindSummary}
        label={S.utility.colKind}
        ontoggle={toggleKind}
        labelOf={utilKindLabel}
        hostClass="util-kind-host"
        panelClass="util-kind-pop"
      />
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
    <span class="muted">
      {filtered.length}{S.utility.ofSeparator}{rows.length}{S.utility.grenadeWord}{plural(rows.length)}
    </span>
  </div>
  {#if groups.length === 0 && pending}
    <PendingDot box />
  {:else if groups.length === 0}
    <EmptyNote>{S.utility.noMatch}</EmptyNote>
  {:else}
    <DataTable class="util-rounds">
      {#snippet thead()}
        <tr>
          <th scope="col"><span class="sr-only">{S.utility.colPlay}</span></th>
          <th scope="col">{S.utility.colRound}</th>
          <th scope="col" class="num">{S.utility.colGrenades}</th>
          <th scope="col">{S.utility.colKindMix}</th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each groups as [round, list] (round)}
          {const isOpen = $derived(open.includes(round))}
          <tr
            class="clickable util-round"
            tabindex="0"
            aria-expanded={isOpen}
            data-round={round}
            {...openRow(() => ontoggle(round), { ignore: CONTROL_SELECTOR, enterOnly: true })}
          >
            <td>
              <span class="codicon {isOpen ? 'codicon-chevron-down' : 'codicon-chevron-right'}" aria-hidden="true"></span>
            </td>
            <td class="util-round-label">{roundScoreLabel(round, roundScoreAt(roundScores, round))}</td>
            <td class="num util-round-count">
              {list.length}{S.utility.grenadeWord}{plural(list.length)}
            </td>
            <td>
              <span class="util-mix">
                {#each kindMix(list) as [k, n] (k)}
                  <span class="chip util-kind {k}">{utilKindLabel(k)} {n}</span>
                {/each}
              </span>
            </td>
          </tr>
          {#if isOpen}
            <tr class="round-expand">
              <td colspan="4">
                <DataTable class="util-throws">
                  {#snippet thead()}
                    <tr>
                      <th scope="col"><span class="sr-only">{S.utility.colPlay}</span></th>
                      <th scope="col">{S.utility.colKind}</th>
                      <th scope="col">{S.utility.colThrower}</th>
                      <th scope="col">{S.utility.colTime}</th>
                      <th scope="col" class="num">{S.utility.colDamage}</th>
                      <th scope="col" class="num">{S.utility.colBlind}</th>
                      <th scope="col" class="num">{S.utility.colAffected}</th>
                      <th scope="col">{S.utility.colDetPosition}</th>
                      <th scope="col">{S.utility.colPosition}</th>
                    </tr>
                  {/snippet}
                  {#snippet tbody()}
                    {#each list as r, i (r.tick + ':' + i)}
                      <UtilLogRow
                        {r}
                        {tickRate}
                        rounds={rbn}
                        matchId={context.matchId}
                        cls={playerCls(r.thrower, r.throwerName)}
                        navigate={spectra.navigate}
                        report={spectra.report}
                        onReplay={replayRow}
                      />
                    {/each}
                  {/snippet}
                </DataTable>
              </td>
            </tr>
          {/if}
        {/each}
      {/snippet}
    </DataTable>
  {/if}
</div>
