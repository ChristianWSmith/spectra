<script>
  import { DataTable, PendingDot, ProfileLink, KindFilter, EmptyNote, openRow, CONTROL_SELECTOR } from 'spectra/helpers';
  import { groupBy, openReplay, playerTeamClass, plural, S } from 'spectra/helpers';
  import { matchTab } from 'spectra/helpers';
  import {
    DASH,
    fmtMs,
    fmtZeroDash,
    roundClock,
    roundIndexLabel,
    roundScoreLabel,
    roundsByNumber,
    entryLoopAround,
  } from 'spectra/helpers';

  // Utility throw log: the kind and thrower filters, the count, and one row per round
  // (the throw count and the kind mix). A round row is expandable (the shared rowexpand.js
  // mechanism, as the Rounds and Economy tables): its throws show in a table inside it.
  // The filters, the open rounds and the focus request live in the Utility panel (filt /
  // setFilt, open / ontoggle, focus), so a chart's bar can set them from the route.
  let {
    spectra,
    context,
    rows = [],
    rounds = [],
    players = [],
    sideSwitches = 0,
    tickRate = 64,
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
  const effTick = (r) => (r.throwTick > 0 ? r.throwTick : r.tick);

  const kindOptions = $derived([...new Set(rows.map((r) => r.kind).filter(Boolean))].sort());
  // The kinds the kind multi-select leaves out (filt.kindOff; [] = none left out, so every kind is checked
  // and shown). The checked kinds are the match's kinds less those.
  const kindOff = $derived(Array.isArray(filt.kindOff) ? filt.kindOff : []);
  const kinds = $derived(kindOptions.filter((k) => !kindOff.includes(k)));
  const kindSummary = $derived(
    kindOff.length === 0 ? S.utility.allKinds : kinds.length === 0 ? S.utility.noKinds : kinds.join(', '),
  );
  function toggleKind(k) {
    update({ kindOff: kindOff.includes(k) ? kindOff.filter((x) => x !== k) : [...kindOff, k] });
  }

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

  function update(patch) {
    setFilt({ ...filt, ...patch });
  }

  // A thrower's name is coloured by their team (the final side), as the other match tables do.
  const playerCls = (steam, name) => playerTeamClass(players, steam, name);

  // The inferred throw form's label (extract throwform.go → the throw
  // row's detail_json `form`, joined in Utility.svelte). An unknown
  // value renders NOTHING: a label the catalog does not know is never
  // guessed into English, and the chip's tooltip always says the value
  // is inferred.
  const FORM_LABELS = {
    jump: S.utility.formJump,
    run: S.utility.formRun,
    full: S.utility.formFull,
    medium: S.utility.formMedium,
    lob: S.utility.formLob,
  };
  const formLabel = (f) => FORM_LABELS[f] || '';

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
      loop: entryLoopAround(t, tickRate),
      follow: r.thrower || undefined,
      back: origin(),
    });
  }
</script>

<div class="util-throwlog" bind:this={root}>
  <h2>{S.utility.throwLogHead}</h2>
  <div class="util-filters toolbar">
    <span class="util-field">
      <span class="field-label">{S.utility.colKind}</span>
      <KindFilter
        options={kindOptions}
        checked={kinds}
        summary={kindSummary}
        label={S.utility.colKind}
        ontoggle={toggleKind}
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
          {@const isOpen = open.includes(round)}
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
            <td class="util-round-label">{roundScoreLabel(rounds, round, sideSwitches)}</td>
            <td class="num util-round-count">
              {list.length}{S.utility.grenadeWord}{plural(list.length)}
            </td>
            <td>
              <span class="util-mix">
                {#each kindMix(list) as [k, n] (k)}
                  <span class="chip util-kind {k}">{k} {n}</span>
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
                      <th scope="col">{S.utility.colPosition}</th>
                    </tr>
                  {/snippet}
                  {#snippet tbody()}
                    {#each list as r, i (r.tick + ':' + i)}
                      {@const name = r.throwerName || r.thrower}
                      <tr class="util-nade">
                        <td class="util-actions">
                          <button
                            class="btn small ghost"
                            title={r.thrower ? S.utility.watchThrowFollow + name : S.utility.watchThrowTitle}
                            aria-label={r.thrower ? S.utility.watchThrowFollow + name : S.utility.watchThrowTitle}
                            onclick={() => replayRow(r)}
                          >
                            <span class="codicon codicon-play"></span>
                          </button>
                        </td>
                        <td><span class="chip util-kind {r.kind}">{r.kind}</span></td>
                        <td>
                          <ProfileLink
                            steam={r.thrower}
                            name={name || DASH}
                            nav={spectra.navigate}
                            variant="name-link"
                            cls="util-thrower {playerCls(r.thrower, r.throwerName)}"
                            title={S.utility.openPrefix + name + S.utility.profileSuffix}
                          />
                          {#if formLabel(r.form)}
                            <span class="chip badge-inferred" title={S.utility.formTitle}>{formLabel(r.form)}</span>
                          {/if}
                        </td>
                        <td
                          class="mono muted util-tick"
                          title={S.utility.tickPrefix +
                            effTick(r) +
                            S.utility.timeIntoRound +
                            roundIndexLabel(rbn.get(r.round) ?? r.round)}
                        >
                          {roundClock(effTick(r), rbn.get(r.round), tickRate)}
                        </td>
                        <td class="num util-num" title={S.utility.titleDamageDealt}>
                          {fmtZeroDash(r.damage, S.utility.unitDamage)}
                        </td>
                        <td class="num util-num muted" title={S.utility.titleTotalBlind}>
                          {r.flashMsTotal > 0 ? fmtMs(r.flashMsTotal) : DASH}
                        </td>
                        <td class="num util-num muted" title={S.utility.titleAffected}>
                          {fmtZeroDash(affectedCount(r.affected), S.utility.unitAffected)}
                        </td>
                        <td class="util-coord muted mono" title={S.utility.titleCoords}>{coordCell(r)}</td>
                      </tr>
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
