<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { openMatch, indexBy, DASH, loadThen, whileCurrent, openRow, liveMetrics, fmt1, fmtDate, fmtInt, fmtMetric, S } from 'spectra/helpers';
  // Match history (builtin profile panel), most recent first. The match rows
  // (import date, map, result, score, starting side) are the player's recorded
  // history. The K/D/A, ADR and KAST cells are stored match-scope metrics read
  // for the context's player in ONE read: metricsByMatch takes the series of
  // every metric (one call) and each match's compute state (one call per row).
  import { MetricTd } from 'spectra/helpers';
  import { EmptyTableRow } from 'spectra/helpers';

  import { loadProfile, readCell } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The per-match metrics the row's stored cells read.
  const HALVES = ['kills', 'deaths', 'assists'];
  const METRICS = [...HALVES, 'adr', 'kast'];

  let history = $state([]);
  let defs = $state(new Map());
  let matchReads = $state(new Map()); // matchId → Map(metric name → MetricRead)
  const sweep = liveMetrics();

  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      const sid = steamId;
      matchReads = new Map();
      if (!sid) return;
      loadThen(
        isCurrent,
        loadProfile(spectra, sid),
        async ([rows, profile]) => {
          if (!isCurrent()) return;
          const catalog = indexBy(rows || [], 'name');
          defs = catalog;
          const rowsOut = profile ? profile.history || [] : [];
          history = rowsOut;
          const names = METRICS.filter((n) => catalog.has(n));
          const byMatch = await spectra.metricsByMatch(sid, names, rowsOut.map((h) => h.matchId));
          if (isCurrent()) matchReads = byMatch;
        },
        (e) => spectra.report(e),
      );
    }),
  );

  // One stored cell of a match: the metric's own presentation.
  function stored(h, name) {
    const read = matchReads.get(h.matchId)?.get(name);
    const def = defs.get(name);
    return readCell(def, read, sweep.progress);
  }

  // The K/D/A cell: each half is its own number; the first half that is not a
  // value sets the cell's title (the honest reason).
  function kda(h) {
    const parts = HALVES.map((n) => stored(h, n));
    const gap = parts.find((p) => p.kind !== 'value');
    return { parts, title: gap ? gap.title : '' };
  }

  const halfText = (p) => (p.kind === 'value' ? fmtInt(p.value) : DASH);

  // R-SCORE (XT-05): the score reads your team first. The row's final side
  // (h.side, the win flag's side) is your team; a row with no known side keeps
  // the recorded CT-first order and carries no side tooltip.
  function scoreCells(h) {
    if (h.side === 'ct') return { first: h.scoreCT, second: h.scoreT, title: S.profiles.scoreFinishedCt };
    if (h.side === 't') return { first: h.scoreT, second: h.scoreCT, title: S.profiles.scoreFinishedT };
    return { first: h.scoreCT, second: h.scoreT, title: '' };
  }

  // DESIGN 5.16: 25 rows per page. The page slices the rows already fetched
  // (no read of its own); the current page is clamped when the history shrinks.
  const PAGE_SIZE = 25;
  let page = $state(0);
  const pageCount = $derived(Math.max(1, Math.ceil(history.length / PAGE_SIZE)));
  const current = $derived(Math.min(page, pageCount - 1));
  const shown = $derived(history.slice(current * PAGE_SIZE, (current + 1) * PAGE_SIZE));
</script>

<div>
  <h2>{S.profiles.matchHistoryPrefix}<span class="muted">{S.profiles.historyWindow}</span></h2>
  <ProfileBasis text={S.profiles.basisHistory} />
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col" title={S.profiles.importedTitle}>{S.profiles.thImported}</th>
          <th scope="col">{S.profiles.thMap}</th>
          <th scope="col">{S.profiles.thResult}</th>
          <th scope="col" class="num">{S.profiles.thScore}</th>
          <th scope="col" class="num">{S.profiles.colKdaHead}</th>
          <th scope="col" class="num" title={defs.get('adr')?.doc}>{S.profiles.thAdr}</th>
          <th scope="col" class="num" title={defs.get('kast')?.doc}>{S.profiles.thKastPct}</th>
        </tr>
      </thead>
      <tbody>
        {#each shown as h, i (i)}
          {@const k = kda(h)}
          {@const sc = scoreCells(h)}
          {@const adr = stored(h, 'adr')}
          {@const kast = stored(h, 'kast')}
          <tr
            class="clickable"
            tabindex="0"
            title={S.fill(S.profiles.openMatchRow, { id: h.matchId })}
            {...openRow(() => openMatch(spectra, h.matchId))}
          >
            <td>{fmtDate(h.extractedAt)}</td>
            <td>{h.map || DASH}</td>
            <td>
              <span class="chip status {h.win ? 'ok' : 'bad'}">
                {h.win ? S.profiles.winLetter : S.profiles.lossLetter}
              </span>
            </td>
            <td class="num" title={sc.title}>
              {sc.first}–{sc.second}
              <!-- h.startSide is the START side: side data, so it takes the
                   side colour (side-ct / side-t), never a team colour. The start
                   side sits in the score cell (PF-13) to keep the table within
                   the default width; no value is dropped. -->
              <span class="chip {h.startSide === 'ct' ? 'side-ct' : h.startSide === 't' ? 'side-t' : ''}" title={S.profiles.startSideTitle}>
                {(h.startSide || DASH).toUpperCase()}
              </span>
            </td>
            <td class="num" title={k.title}>
              {halfText(k.parts[0])}/{halfText(k.parts[1])}/{halfText(k.parts[2])}
            </td>
            <MetricTd pres={adr} format={(v) => fmt1(v)} chip={sweep.chip(defs.get('adr'))} />
            <MetricTd pres={kast} format={(v) => fmtMetric(v, 'percent')} chip={sweep.chip(defs.get('kast'))} />
          </tr>
        {:else}
          <EmptyTableRow colspan={7} text={S.profiles.noHistory} />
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
