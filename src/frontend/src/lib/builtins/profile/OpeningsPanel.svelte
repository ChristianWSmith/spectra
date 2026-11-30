<script>
  import { S, DASH, fill, fmtDate, fmtMetric, fmtPercent, indexBy, loadThen, whileCurrent, liveMetrics, splitTable, loadProfile, readCell, MetricCell, MetricTd, StatCard, EmptyTableRow, openMatch, openRow } from 'spectra/helpers';
  // Openings (builtin profile panel, DESIGN 5.8 P4). The headline table reads the
  // career opening rates (profile scope) for the context's player. The per-match
  // table reads the stored match-scope opening rates, one row per match of the
  // player's history. The view orders, labels and formats the fetched values; it
  // computes nothing. The headline also shows the career opening attempts on each side
  // (CT and T rows). The M-level side toggle and the trade rates are not shown yet:
  // the trade success and trade attempt rates of DESIGN 5.8's Trades panel.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The headline rows, in DESIGN order (profile scope, one value each).
  const HEADLINE = [
    'career_opener_wins',
    'career_opening_attempt_rate',
    'career_opening_death_rate',
    'career_traded_opening_death_rate',
  ];
  // The per-match rates (match scope), read for each match of the history.
  const MATCH_RATES = ['opening_attempt_rate', 'opening_success_rate', 'opening_death_rate'];
  // The career opening attempts by side (profile scope, dim = 'ct' or 't'), two rows under the headline.
  const SIDE_METRIC = 'career_opening_attempts_by_side';
  // The career opening deaths on each side (profile scope, dim = 'ct' or 't'): one card beside each side's attempts.
  const SIDE_DEATHS = 'career_opening_deaths_by_side';
  const SIDES = [
    { key: 'ct', label: S.match.sideCt },
    { key: 't', label: S.match.sideT },
  ];

  const table = splitTable(() => ({ spectra, steamId, seeds: [...HEADLINE, SIDE_METRIC, SIDE_DEATHS] }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor } = table;

  // A percent cell is already scaled (splitTable's dimValue); other formats go through fmtMetric.
  const cellFormat = (name) => {
    const f = defs.get(name)?.format;
    return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
  };

  let history = $state([]);
  let matchDefs = $state(new Map());
  let matchReads = $state(new Map()); // matchId → Map(metric name → MetricRead)
  const liveSweep = liveMetrics();

  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      liveSweep.reload;
      const sid = steamId;
      matchReads = new Map();
      if (!sid) return;
      loadThen(
        isCurrent,
        loadProfile(spectra, sid),
        async ([rows, profile]) => {
          if (!isCurrent()) return;
          const catalog = indexBy(rows || [], 'name');
          matchDefs = catalog;
          const list = profile ? profile.history || [] : [];
          history = list;
          const names = MATCH_RATES.filter((n) => catalog.has(n));
          const byMatch = await spectra.metricsByMatch(sid, names, list.map((h) => h.matchId));
          if (isCurrent()) matchReads = byMatch;
        },
        (e) => spectra.report(e),
      );
    }),
  );

  // One stored rate of a match: the metric's own presentation.
  function stored(h, name) {
    return readCell(matchDefs.get(name), matchReads.get(h.matchId)?.get(name), liveSweep.progress);
  }

  // The per-match table pages PAGE matches at a time (the load button adds the next
  // PAGE). The rows are already fetched; the page only slices them.
  const PAGE = 10;
  let shown = $state(PAGE);
  const rows = $derived(history.slice(0, shown));
</script>

<div class="prof-openings">
  <h2>{S.profilePanels.openingsHeading}</h2>
  <div class="prof-cards">
    {#each HEADLINE as name (name)}
      <StatCard label={defs.get(name)?.title || name} labelTitle={defs.get(name)?.doc} title={defs.get(name)?.doc}>
        {#snippet valueSlot()}
          <MetricCell pres={cellFor(name, '')} format={cellFormat(name)} chip={sweep.chip(defs.get(name))} />
        {/snippet}
      </StatCard>
    {/each}
    {#each SIDES as side (side.key)}
      <StatCard label={fill(S.profilePanels.openingAttemptsSide, { side: side.label })} labelTitle={defs.get(SIDE_METRIC)?.doc} title={defs.get(SIDE_METRIC)?.doc}>
        {#snippet valueSlot()}
          <MetricCell pres={cellFor(SIDE_METRIC, side.key)} format={cellFormat(SIDE_METRIC)} chip={sweep.chip(defs.get(SIDE_METRIC))} />
        {/snippet}
      </StatCard>
      <StatCard label={fill(S.profilePanels.openingDeathsSide, { side: side.label })} labelTitle={defs.get(SIDE_DEATHS)?.doc} title={defs.get(SIDE_DEATHS)?.doc}>
        {#snippet valueSlot()}
          <MetricCell pres={cellFor(SIDE_DEATHS, side.key)} format={cellFormat(SIDE_DEATHS)} chip={sweep.chip(defs.get(SIDE_DEATHS))} />
        {/snippet}
      </StatCard>
    {/each}
  </div>

  <h2>{S.profilePanels.openingsByMatchHeading}</h2>
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.profilePanels.thOpeningMatch}</th>
          <th scope="col" class="num" title={matchDefs.get('opening_attempt_rate')?.doc}>{S.profilePanels.thAttemptRate}</th>
          <th scope="col" class="num" title={matchDefs.get('opening_success_rate')?.doc}>{S.profilePanels.thSuccessRate}</th>
          <th scope="col" class="num" title={matchDefs.get('opening_death_rate')?.doc}>{S.profilePanels.thDeathRate}</th>
        </tr>
      </thead>
      <tbody>
        {#each rows as h, i (i)}
          <tr
            class="clickable"
            tabindex="0"
            title={S.fill(S.profiles.openMatchRow, { id: h.matchId })}
            {...openRow(() => openMatch(spectra, h.matchId))}
          >
            <td>{fmtDate(h.extractedAt)} {h.map || DASH}</td>
            {#each MATCH_RATES as name (name)}
              <MetricTd
                pres={stored(h, name)}
                format={(v) => fmtMetric(v, 'percent')}
                chip={liveSweep.chip(matchDefs.get(name))}
              />
            {/each}
          </tr>
        {:else}
          <EmptyTableRow colspan={4} text={S.profilePanels.noOpenings} />
        {/each}
      </tbody>
    </table>
  </div>
  {#if history.length > shown}
    <div class="prof-more">
      <button type="button" class="btn small" onclick={() => (shown += PAGE)}>{fill(S.profilePanels.loadMoreRows, { n: PAGE })}</button>
    </div>
  {/if}
</div>

<style>
  .prof-cards {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 10px;
  }
  .prof-cards :global(.stat-cell) {
    flex: 0 1 auto;
    min-width: 150px;
  }
  .prof-more {
    display: flex;
    justify-content: center;
    margin-top: 8px;
  }
</style>
