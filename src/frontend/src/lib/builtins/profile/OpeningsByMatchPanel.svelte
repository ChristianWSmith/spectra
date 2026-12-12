<script>
  import { LoadMore, createPager, S, fmtMetric, whileCurrent, liveMetrics, MetricTd, EmptyTableRow, openMatch, openRow, MatchCells } from 'spectra/helpers';
  import { historyRead, matchCell } from 'spectra/helpers';
  // Openings by match (builtin profile panel, DESIGN 5.8 P4): the per-match opening
  // rates (match scope), one row per match of the player's history — the panel under the
  // Openings cards (profile-openings). The three leading cells are the match standard
  // (MatchCells): the score line, the map link and the import date; the view orders,
  // labels and formats the fetched values and computes nothing. A row opens the match
  // it names.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The per-match rates (match scope), read for each match of the history.
  const MATCH_RATES = ['match_opening_attempt_pct', 'match_opening_success_rate', 'match_opening_death_rate'];

  let history = $state([]);
  let historyDone = $state(false); // the profile has settled: an empty history is then the empty row, not a pending one
  let matchDefs = $state(new Map());
  let matchReads = $state(new Map()); // matchId → Map(metric name → MetricRead), one slot per match
  const liveSweep = liveMetrics();

  // The catalog and the profile draw at once; each match's rates fill in as its own read settles.
  $effect(() =>
    whileCurrent((isCurrent) => {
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

<div class="prof-openings-bymatch">
  <h2>{S.profilePanels.openingsByMatchHeading}</h2>
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.heatmaps.listColMatch}</th>
          <th scope="col">{S.profiles.thMap}</th>
          <th scope="col" title={S.profiles.importedTitle}>{S.profiles.thImported}</th>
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
            <MatchCells
              ctName={h.ctName}
              tName={h.tName}
              scoreCt={h.scoreCT}
              scoreT={h.scoreT}
              map={h.map}
              extractedAt={h.extractedAt}
              navigate={spectra.navigate}
            />
            {#each MATCH_RATES as name (name)}
              <MetricTd
                pres={stored(h, name)}
                format={(v) => fmtMetric(v, 'percent')}
              />
            {/each}
          </tr>
        {:else}
          {#if historyDone}<EmptyTableRow colspan={6} text={S.profilePanels.noOpenings} />{/if}
        {/each}
      </tbody>
    </table>
  </div>
  <LoadMore {pager} total={history.length} />
</div>
