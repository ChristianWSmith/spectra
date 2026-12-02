<script>
  import { LoadMore, createPager, S, DASH, fmtDate, fmtMetric, whileCurrent, liveMetrics, splitTable, MetricTd, MetricStatCard, CardPile, EmptyTableRow, openMatch, openRow } from 'spectra/helpers';
  import { historyRead, matchCell } from 'spectra/helpers';
  // Openings (builtin profile panel, DESIGN 5.8 P4). The headline table reads the
  // career opening rates (profile scope) for the context's player. The per-match
  // table reads the stored match-scope opening rates, one row per match of the
  // player's history. The view orders, labels and formats the fetched values; it
  // computes nothing. Counts (opener wins, attempts and deaths by side) are not shown: rates
  // only. The M-level side toggle and the trade rates are not shown yet:
  // the trade success and trade attempt rates of DESIGN 5.8's Trades panel.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The headline rows, in DESIGN order (profile scope, one value each).
  const HEADLINE = [
    'career_opening_attempt_pct',
    'career_opening_death_rate',
    'career_traded_opening_death_rate',
  ];
  // The per-match rates (match scope), read for each match of the history.
  const MATCH_RATES = ['match_opening_attempt_pct', 'match_opening_success_rate', 'match_opening_death_rate'];

  const table = splitTable(() => ({ spectra, steamId, seeds: HEADLINE }));
  const sweep = table.sweep;
  const defs = $derived(table.defs);
  const { cellFor } = table;


  let history = $state([]);
  let historyDone = $state(false); // the profile has settled: an empty history is then the empty row, not a pending one
  let matchDefs = $state(new Map());
  let matchReads = $state(new Map()); // matchId → Map(metric name → MetricRead), one slot per match
  const liveSweep = liveMetrics();

  // The catalog and the profile draw at once; each match's rates fill in as its own read settles.
  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      liveSweep.reload;
      const sid = steamId;
      matchReads = new Map();
      history = [];
      historyDone = false;
      matchDefs = new Map();
      if (!sid) return;
      historyRead(spectra, sid, MATCH_RATES, isCurrent, {
        catalog: (defs) => (matchDefs = defs),
        history: (list) => {
          history = list;
          historyDone = true;
        },
        match: (matchId, byName) => (matchReads = new Map(matchReads).set(matchId, byName)),
        failed: (e) => spectra.report(e),
      });
    }),
  );

  // One stored rate of a match: the metric's own presentation, or the pending marker until the match's read lands.
  function stored(h, name) {
    return matchCell(matchReads, h.matchId, matchDefs.get(name), name, liveSweep.progress);
  }

  // The per-match table pages PAGE matches at a time (the load button adds the next
  // PAGE). The rows are already fetched; the page only slices them.
  const pager = createPager();
  const rows = $derived(pager.take(history));
</script>

<div class="prof-openings">
  <CardPile cls="prof-cards" label={S.profilePanels.openingsHeading}>
    {#each HEADLINE as name (name)}
      <MetricStatCard name={name} {defs} pres={cellFor(name, '')} chip={sweep.chip(defs.get(name))} />
    {/each}
  </CardPile>

  <h2>{S.profilePanels.openingsByMatchHeading}</h2>
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.profilePanels.thOpeningMatch}</th>
          <th scope="col" class="num" title={matchDefs.get('match_opening_attempt_pct')?.doc}>{S.profilePanels.thAttemptRate}</th>
          <th scope="col" class="num" title={matchDefs.get('match_opening_success_rate')?.doc}>{S.profilePanels.thSuccessRate}</th>
          <th scope="col" class="num" title={matchDefs.get('match_opening_death_rate')?.doc}>{S.profilePanels.thDeathRate}</th>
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
          {#if historyDone}<EmptyTableRow colspan={4} text={S.profilePanels.noOpenings} />{/if}
        {/each}
      </tbody>
    </table>
  </div>
  <LoadMore {pager} total={history.length} />
</div>

