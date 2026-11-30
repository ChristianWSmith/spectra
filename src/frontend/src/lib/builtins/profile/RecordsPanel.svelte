<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { S, DASH, fmtDate, fmtMetric, MetricCell, StatCard, getMatch, loadProfile, loadThen, whileCurrent, splitTable, readCell, openMatch } from 'spectra/helpers';
  // Records (builtin profile panel, DESIGN 5.17 P13): the five all-time record metrics
  // for the context's player, one card each. The holder is the player the profile
  // shows; the value is the stored record read. Each card also shows the match that sets
  // the record (its stored companion metric, value = the match id) and that match's
  // import date (the match row, read through getMatch). The view orders and formats only.
  // Each record is a stat card (the stat-grid pattern).
  // The observations part is a separate item and is not shown here.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const RECORDS = ['record_most_kills', 'record_highest_kd', 'record_most_clutch_wins', 'record_longest_win_streak', 'record_opening_success'];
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

  // Each named match's row (its import time), keyed by match id.
  let stamps = $state(new Map());
  $effect(() =>
    whileCurrent((isCurrent) => {
      const ids = [...new Set(RECORDS.map(matchOf).filter((id) => id != null))];
      stamps = new Map();
      if (ids.length === 0) return;
      loadThen(
        isCurrent,
        Promise.all(ids.map((id) => getMatch(id))),
        (matches) => {
          stamps = new Map(ids.map((id, i) => [id, matches[i]?.extractedAt]));
        },
        (e) => spectra.report(e),
      );
    }),
  );

  // The holder's name: the profile's own name (the header reads the same profile).
  let holder = $state('');
  $effect(() =>
    whileCurrent((isCurrent) => {
      const sid = steamId;
      holder = '';
      if (!sid) return;
      loadThen(
        isCurrent,
        loadProfile(spectra, sid),
        ([, profile]) => {
          holder = profile?.name || '';
        },
        (e) => spectra.report(e),
      );
    }),
  );
</script>

<div>
  <h2>{S.profilePanels.recordsHeading}</h2>
  <ProfileBasis />
  <p class="muted prof-records-holder">{S.fill(S.profilePanels.heldBy, { name: holder || DASH })}</p>
  <div class="stat-grid prof-records">
    {#each RECORDS as name (name)}
      {@const def = defs.get(name)}
      {@const mid = matchOf(name)}
      <StatCard label={def?.title || name} labelTitle={def?.doc || name} title={def?.doc || undefined}>
        {#snippet valueSlot()}
          <MetricCell
            pres={readCell(def, reads.get(name), sweep.progress)}
            format={(v) => fmtMetric(v, def?.format)}
            chip={sweep.chip(def)}
          />
        {/snippet}
        {#snippet subSlot()}
          <span class="prof-record-match" title={S.profilePanels.recordMatchTitle}>
            {#if mid != null}
              <button
                type="button"
                class="btn small"
                title={S.fill(S.profilePanels.openRecordMatch, { id: mid })}
                onclick={() => openMatch(spectra, mid)}>{mid}</button
              >
            {:else}
              {DASH}
            {/if}
          </span>
          <span class="prof-record-date" title={S.profilePanels.recordDateTitle}>{fmtDate(stamps.get(mid))}</span>
        {/snippet}
      </StatCard>
    {/each}
  </div>
</div>
