<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { S, DASH, fmtDate, fmtMetric, fmtPercent, indexBy, loadThen, whileCurrent, liveMetrics, splitTable, loadProfile, readCell, MetricTd, EmptyTableRow, openMatch, openRow } from 'spectra/helpers';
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
  const SIDES = [
    { key: 'ct', label: S.match.sideCt },
    { key: 't', label: S.match.sideT },
  ];

  const table = splitTable(() => ({ spectra, steamId, seeds: [...HEADLINE, SIDE_METRIC] }));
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

  // DESIGN 5.16: 25 rows per page, the same pager as History. The page slices the
  // rows already fetched (no read of its own); the current page is clamped when the
  // list shrinks.
  const PAGE_SIZE = 25;
  let page = $state(0);
  const pageCount = $derived(Math.max(1, Math.ceil(history.length / PAGE_SIZE)));
  const current = $derived(Math.min(page, pageCount - 1));
  const shown = $derived(history.slice(current * PAGE_SIZE, (current + 1) * PAGE_SIZE));
</script>

<div class="prof-openings">
  <h2>{S.profilePanels.openingsHeading}</h2>
  <ProfileBasis />
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.profilePanels.thOpeningMetric}</th>
          <th scope="col" class="num">{S.profilePanels.thOpeningValue}</th>
        </tr>
      </thead>
      <tbody>
        {#each HEADLINE as name (name)}
          <tr>
            <td title={defs.get(name)?.doc}>{defs.get(name)?.title || name}</td>
            <MetricTd
              pres={cellFor(name, '')}
              format={cellFormat(name)}
              chip={sweep.chip(defs.get(name))}
            />
          </tr>
        {/each}
        {#each SIDES as side (side.key)}
          <tr>
            <td title={defs.get(SIDE_METRIC)?.doc}>{S.fill(S.profilePanels.openingAttemptsSide, { side: side.label })}</td>
            <MetricTd
              pres={cellFor(SIDE_METRIC, side.key)}
              format={cellFormat(SIDE_METRIC)}
              chip={sweep.chip(defs.get(SIDE_METRIC))}
            />
          </tr>
        {/each}
      </tbody>
    </table>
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
        {#each shown as h, i (i)}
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
  {#if pageCount > 1}
    <nav class="pager" aria-label={S.profiles.historyPagerAria}>
      <button type="button" disabled={current === 0} onclick={() => (page = current - 1)}>{S.profiles.historyPrev}</button>
      <span class="muted">{S.fill(S.profiles.historyPageOf, { n: current + 1, total: pageCount })}</span>
      <button type="button" disabled={current >= pageCount - 1} onclick={() => (page = current + 1)}>{S.profiles.historyNext}</button>
    </nav>
  {/if}
</div>
