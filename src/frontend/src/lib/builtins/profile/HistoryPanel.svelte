<script>
  import { LoadMore, createPager, openMatch, whileCurrent, openRow, liveMetrics, fmt1, fmtMetric, S } from 'spectra/helpers';
  // Match history (builtin profile panel), most recent first. The three
  // leading cells are the match standard (MatchCells): the score line, the map
  // link and the import date; the K/D, ADR and KAST cells are stored
  // match-scope rates read for the context's player in ONE read: metricsByMatch
  // takes the series of every metric (one call) and each match's compute state
  // (one call per row).
  import { MetricTd } from 'spectra/helpers';
  import { EmptyTableRow } from 'spectra/helpers';
  import { MatchCells } from 'spectra/helpers';

  import { historyRead, matchCell } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The per-match rates the row's stored cells read (the raw kill, death and assist counts are not shown).
  const METRICS = ['match_kd', 'match_adr', 'match_kast'];

  let history = $state([]);
  let historyDone = $state(false); // the profile has settled: an empty history is then the empty row, not a pending one
  let defs = $state(new Map());
  let matchReads = $state(new Map()); // matchId → Map(metric name → MetricRead), one slot per match
  const sweep = liveMetrics();

  // The catalog and the profile draw at once; each match's stored rates fill in as its own read settles.
  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      const sid = steamId;
      matchReads = new Map();
      history = [];
      historyDone = false;
      defs = new Map();
      if (!sid) return;
      historyRead(spectra, sid, METRICS, isCurrent, {
        catalog: (catalog) => (defs = catalog),
        history: (list) => {
          history = list;
          historyDone = true;
        },
        match: (matchId, byName) => (matchReads = new Map(matchReads).set(matchId, byName)),
        failed: (e) => spectra.report(e),
      });
    }),
  );

  // One stored cell of a match: the metric's own presentation, or the pending marker until the match's read lands.
  function stored(h, name) {
    return matchCell(matchReads, h.matchId, defs.get(name), name, sweep.progress);
  }

  // The table pages PAGE matches at a time (the load button adds the next PAGE). The
  // rows are already fetched; the page only slices them.
  const pager = createPager();
  const rows = $derived(pager.take(history));
</script>

<div>
  <h2>{S.profiles.matchHistoryHeading}</h2>
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">{S.heatmaps.listColMatch}</th>
          <th scope="col">{S.profiles.thMap}</th>
          <th scope="col" title={S.profiles.importedTitle}>{S.profiles.thImported}</th>
          <th scope="col" class="num" title={defs.get('match_kd')?.doc}>{S.profiles.colKdHead}</th>
          <th scope="col" class="num" title={defs.get('match_adr')?.doc}>{S.profiles.thAdr}</th>
          <th scope="col" class="num" title={defs.get('match_kast')?.doc}>{S.profiles.thKastPct}</th>
        </tr>
      </thead>
      <tbody>
        {#each rows as h, i (i)}
          {@const kd = stored(h, 'match_kd')}
          {@const adr = stored(h, 'match_adr')}
          {@const kast = stored(h, 'match_kast')}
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
            <MetricTd pres={kd} format={(v) => fmtMetric(v, 'float2')} />
            <MetricTd pres={adr} format={(v) => fmt1(v)} />
            <MetricTd pres={kast} format={(v) => fmtMetric(v, 'percent')} />
          </tr>
        {:else}
          {#if historyDone}<EmptyTableRow colspan={6} text={S.profiles.noHistory} />{/if}
        {/each}
      </tbody>
    </table>
  </div>
  <LoadMore {pager} total={history.length} />
</div>
