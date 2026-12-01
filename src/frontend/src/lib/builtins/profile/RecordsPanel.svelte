<script>
  import { S, DASH, fmtDate, fmtMetric, MetricCell, RateRing, StatCard, CardPile, getMatch, loadThen, whileCurrent, splitTable, readCell, percentCell, openMatch } from 'spectra/helpers';
  // Records (builtin profile panel, DESIGN 5.17 P13): the five all-time record metrics
  // for the context's player, one card each. The holder is the player the profile
  // shows; the value is the stored record read. Each card also shows the match that sets
  // the record (its stored companion metric, value = the match id) and that match's
  // import date (the match row, read through getMatch). The view orders and formats only.
  // Each record is a stat card (the stat-grid pattern).
  // The observations part is a separate item and is not shown here.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const RECORDS = ['career_record_most_kills', 'career_record_highest_kd', 'career_record_most_clutch_wins', 'career_record_longest_win_streak', 'career_record_opening_success'];
  // The match companion of each record: the same name with the _match suffix.
  const MATCHES = RECORDS.map((name) => `${name}_match`);

  const table = splitTable(() => ({ spectra, steamId, seeds: [...RECORDS, ...MATCHES] }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const reads = $derived(table.reads);

  // The match id a card names: the companion's fresh value, or null.
  function matchOf(name) {
    const read = reads.get(`${name}_match`);
    return read && read.state === 'fresh' && read.value != null ? read.value : null;
  }

  // Each named match's row (its map, the title, and its import time), keyed by match id.
  let matchRows = $state(new Map());
  $effect(() =>
    whileCurrent((isCurrent) => {
      const ids = [...new Set(RECORDS.map(matchOf).filter((id) => id != null))];
      matchRows = new Map();
      if (ids.length === 0) return;
      loadThen(
        isCurrent,
        Promise.all(ids.map((id) => getMatch(id))),
        (found) => {
          matchRows = new Map(ids.map((id, i) => [id, found[i]]));
        },
        (e) => spectra.report(e),
      );
    }),
  );
</script>

<CardPile cls="prof-records" label={S.profilePanels.recordsHeading}>
  {#each RECORDS as name (name)}
    {@const def = defs.get(name)}
    {@const mid = matchOf(name)}
    <StatCard label={def?.title || name} labelTitle={def?.doc || name} title={def?.doc || undefined}>
      {#snippet valueSlot()}
        {#if def?.format === 'percent'}
          <RateRing pres={percentCell(def, reads.get(name), sweep.progress)} chip={sweep.chip(def)} prefix={def?.title || name} />
        {:else}
          <MetricCell pres={readCell(def, reads.get(name), sweep.progress)} format={(v) => fmtMetric(v, def?.format)} chip={sweep.chip(def)} />
        {/if}
      {/snippet}
      {#snippet subSlot()}
        <span class="prof-record-match" title={S.profilePanels.recordMatchTitle}>
          {#if mid != null}
            <button
              type="button"
              class="btn small"
              title={S.fill(S.profilePanels.openRecordMatch, { id: mid })}
              onclick={() => openMatch(spectra, mid)}>{matchRows.get(mid)?.map || DASH}</button
            >
          {:else}
            {DASH}
          {/if}
        </span>
        <span class="prof-record-date" title={S.profilePanels.recordDateTitle}>{mid != null ? fmtDate(matchRows.get(mid)?.extractedAt) : DASH}</span>
      {/snippet}
    </StatCard>
  {/each}
</CardPile>
