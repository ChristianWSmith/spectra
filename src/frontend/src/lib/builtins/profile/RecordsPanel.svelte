<script>
  import { NODATA_READ, settledValue } from 'spectra/helpers';
  import { S, DASH, fmtDate, fmtMetric, MetricCell, RateRing, StatCard, CardPile, progressive, whileCurrent, splitTable, readCell, percentCell, openMatch, PendingDot, Slot, scoreline, mapPath } from 'spectra/helpers';
  import { untrack } from 'svelte';
  import { awaitedCell } from 'spectra/helpers';
  // A match whose header batch failed is a failed read, not a missing row: its card shows the red dot.
  const MATCH_FAILED = Object.freeze({ failed: true });
  const FAILED_READ = Object.freeze({ state: 'failed', value: null, error: '' });
  // A match with no id (or none in the read) is no data: the yellow dot.

  // Records (builtin profile panel, DESIGN 5.17 P13): the five all-time record metrics
  // for the context's player, one card each. The holder is the player the profile
  // shows; the value is the stored record read. Each card also shows the match that sets
  // the record (its stored companion metric, value = the match id) as three identifying
  // lines — the score line (which opens the match), the map's own page link and the
  // import date (the match row, read through getMatches, one batched read). The view orders and formats only.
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

  // Each named match's row (its map, the title, and its import time), keyed by match id. A match is one
  // slot: it fills its card's title and date when its read lands, and the cards wait on it as pending markers.
  // A new match id is read once per player; the rows already read stay until the player changes.
  let matchRows = $state(new Map());
  let rowsFor = null;
  const matchIds = $derived([...new Set(RECORDS.map(matchOf).filter((id) => id != null))]);
  $effect(() =>
    whileCurrent((isCurrent) => {
      const sid = steamId;
      if (sid !== rowsFor) {
        rowsFor = sid;
        matchRows = new Map();
      }
      const ids = matchIds;
      if (!sid || ids.length === 0) return;
      // untrack: the rows that land must not re-run this effect (that would drop the reads in flight).
      const fresh = untrack(() => ids.filter((id) => !matchRows.has(id)));
      if (fresh.length === 0) return;
      const slots = progressive({ isCurrent });
      // One batched header read for the fresh matches: a match the read names no row for is null.
      slots.add('matches', () => settledValue(spectra.stateful.getMatches(fresh)), {
        apply: (rows) => {
          const byId = new Map((rows || []).map((r) => [r.id, r]));
          const next = new Map(matchRows);
          for (const id of fresh) next.set(id, byId.get(id) ?? null);
          matchRows = next;
        },
        fail: () => {
          const next = new Map(matchRows);
          for (const id of fresh) next.set(id, MATCH_FAILED);
          matchRows = next;
        },
      });
    }),
  );
</script>

<CardPile cls="prof-records">
  {#each RECORDS as name (name)}
    {const def = $derived(defs.get(name))}
    {const mid = $derived(matchOf(name))}
    {const failed = $derived(mid != null && matchRows.get(mid) === MATCH_FAILED)}
    <StatCard label={def?.title || name} labelTitle={def?.doc || name} title={def?.doc || undefined}>
      {#snippet valueSlot()}
        {#if def?.format === 'percent'}
          <RateRing pres={awaitedCell(reads, name, def, sweep.progress, percentCell)} prefix={def?.title || name} />
        {:else}
          <MetricCell pres={awaitedCell(reads, name, def, sweep.progress, readCell)} format={(v) => fmtMetric(v, def?.format)} />
        {/if}
      {/snippet}
      {#snippet subSlot()}
        {#if mid != null && !matchRows.has(mid)}
          <PendingDot />
        {:else if mid != null}
          {const m = $derived(failed ? null : matchRows.get(mid))}
          <!-- The three identifying lines of the match standard: the score line
               (which opens the match), the map's own page link, the import date. -->
          <span class="prof-record-lines">
            <span class="prof-record-match" title={S.profilePanels.recordMatchTitle}>
              {#if m}
                <button
                  type="button"
                  class="btn small"
                  title={S.fill(S.profilePanels.openRecordMatch, { id: mid })}
                  onclick={() => openMatch(spectra, mid)}>{scoreline({ ctName: m.ctName, tName: m.tName, scoreCt: m.scoreCT, scoreT: m.scoreT })}</button
                >
              {:else if failed}
                <Slot read={FAILED_READ} />
              {:else}
                <Slot read={NODATA_READ} />
              {/if}
            </span>
            <span class="prof-record-map">
              {#if m && mapPath(m.map)}
                <button
                  type="button"
                  class="btn small ghost"
                  title={S.fill(S.maps.openMapTitle, { map: m.map })}
                  onclick={() => spectra.navigate(mapPath(m.map))}>{m.map}</button
                >
              {:else}
                {m?.map || DASH}
              {/if}
            </span>
            <span class="prof-record-date" title={S.profilePanels.recordDateTitle}>
              {#if m}{fmtDate(m.extractedAt)}{:else}{DASH}{/if}
            </span>
          </span>
        {:else}
          <Slot read={NODATA_READ} />
        {/if}
      {/snippet}
    </StatCard>
  {/each}
</CardPile>

<style>
  /* The record cards: a three-column grid (the pile's flex wrap would size them by width), two columns
     under 1000px and one under 640px, the breakpoints the other views' layouts use. Each card fills its column. */
  :global(.prof-records.card-pile) {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 10px;
  }
  :global(.prof-records.card-pile > *) {
    max-width: none;
  }
  @media (max-width: 1000px) {
    :global(.prof-records.card-pile) {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @media (max-width: 640px) {
    :global(.prof-records.card-pile) {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
