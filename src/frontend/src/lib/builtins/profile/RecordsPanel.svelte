<script>
  import { S, DASH, fmtDate, fmtMetric, MetricCell, RateRing, StatCard, CardPile, progressive, whileCurrent, splitTable, readCell, percentCell, openMatch, PendingDot, Slot } from 'spectra/helpers';
  import { untrack } from 'svelte';
  import { awaitedCell } from 'spectra/helpers';
  // A match with no id (or none in the read) is no data: the yellow dot.
  const NO_DATA = { state: 'nodata', value: null, error: '' };

  // settled is the promise of a stateful read's settled value: a failed slot rejects with its cause, as the raw read did.
  const settled = (slot) => slot.done.then((s) => (s.state === 'failed' ? Promise.reject(s.cause ?? new Error(s.error)) : s.value));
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
      slots.each(fresh, (id) => id, (id) => settled(spectra.stateful.getMatch(id)), {
        apply: (row, slot) => (matchRows = new Map(matchRows).set(slot.name, row ?? null)),
        fail: (_, slot) => (matchRows = new Map(matchRows).set(slot.name, null)),
      });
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
          <RateRing pres={awaitedCell(reads, name, def, sweep.progress, percentCell)} prefix={def?.title || name} />
        {:else}
          <MetricCell pres={awaitedCell(reads, name, def, sweep.progress, readCell)} format={(v) => fmtMetric(v, def?.format)} />
        {/if}
      {/snippet}
      {#snippet subSlot()}
        <span class="prof-record-match" title={S.profilePanels.recordMatchTitle}>
          {#if mid != null && !matchRows.has(mid)}<PendingDot />
          {:else if mid != null}
            <button
              type="button"
              class="btn small"
              title={S.fill(S.profilePanels.openRecordMatch, { id: mid })}
              onclick={() => openMatch(spectra, mid)}>{matchRows.get(mid)?.map || DASH}</button
            >
          {:else}
            <Slot read={NO_DATA} />
          {/if}
        </span>
        <span class="prof-record-date" title={S.profilePanels.recordDateTitle}>
          {#if mid == null}<Slot read={NO_DATA} />{:else if matchRows.has(mid)}{fmtDate(matchRows.get(mid)?.extractedAt)}{:else}<PendingDot />{/if}
        </span>
      {/snippet}
    </StatCard>
  {/each}
</CardPile>
