<script>
  import { reportSlot, settledValue } from 'spectra/helpers';
  import { ProfileScope } from 'spectra/helpers';
  import { EmptyNote, EChart, ErrorBanner, PendingDot, openMatch, whileCurrent, latestOnly, progressive, errText, inSequence, fmtDate, fmtPatch, S, seed, remember } from 'spectra/helpers';
  import { chartToken, colorblindOn, rollingMean, displayScale, escapeHtml, readAsReady, fmtDisplayValue, resultLetter } from 'spectra/helpers';

  // Trend (builtin profile panel, DESIGN 5.6): one match-scope metric across the
  // context's player's matches in the Profile's scope window (CR-112). The chart plots the fetched per-match series,
  // a rolling mean of the last ROLL matches (smoothing of the fetched series),
  // the pooled all-time career metric (`career_twin`) as the reference line, and an outcome
  // strip from the profile's match history. The picker sends the metric NAME to
  // the series read; the picked metric is this panel's own view state.

  // scope / onScope: the Profile's scope controls, shown here. They control only this chart.
  let { spectra, context, scope = null, onScope = null } = $props();
  const steamId = $derived(context.steamId);

  // The scope filters the series (the matches the window selects, after the map and
  // side filters); null is the all-time series. The reference line below is the pooled
  // all-time career value (`career_twin`), never a window mean, so it is drawn only
  // when the series is all time.
  const scopeFiltered = $derived(!!scope && (scope.window !== 'all' || scope.map !== 'all' || scope.side !== 'all'));

  // Rolling mean window (matches), per DESIGN 5.6.
  const ROLL = 10;
  // The stored career metric the reference line reads: the catalog's
  // careerTwin (metrics.career_twin), the pooled all-time value — never a window mean.
  // A trend metric with no career twin has no reference line.
  const windowOf = (metric) => trendDefs.find((d) => d.name === metric)?.careerTwin || null;

  const picked = seed('player-trend', { trend: 'match_adr' });
  // `metric` IS the metric NAME the series read takes.
  let metric = $state(picked.trend || 'match_adr');
  $effect(() => remember('player-trend', { trend: metric }));

  let trend = $state([]);
  let trendError = $state('');
  let trendPending = $state(false); // the trend read of the shown metric is in flight (the chart area is its pending marker)
  let trendDefs = $state([]);
  let history = $state(new Map());
  let historyDone = $state(false); // the match history has settled: until then an outcome is pending, not "not in history"
  let windowRead = $state(null);
  // A plain counter (not state): the read's generation, so a stale result drops.
  const runTrend = latestOnly();

  // Each read is its own slot: the catalog, the match history (the strip and tooltips) and the trend. Nothing waits on another.
  $effect(() =>
    whileCurrent((isCurrent) => {
      progressive({ isCurrent }).add('catalog', () => settledValue(spectra.stateful.listMetrics()), {
        apply: (defs) => (trendDefs = defs || []),
        // A failed catalog read offers nothing (never a guess), and the frame says why.
        fail: (e, slot) => {
          trendDefs = [];
          spectra.report(slot.cause);
        },
      });
    }),
  );

  // The match history carries each match's result, map and score (most recent
  // first, the last 100 matches). The outcome strip and tooltips read it by match id.
  $effect(() =>
    whileCurrent((isCurrent) => {
      const sid = steamId;
      history = new Map();
      historyDone = false;
      if (!sid) return;
      progressive({ isCurrent }).add('history', () => settledValue(spectra.stateful.getProfile(sid)), {
        apply: (p) => {
          history = new Map((p?.history ?? []).map((h) => [h.matchId, h]));
          historyDone = true;
        },
        fail: reportSlot(spectra),
      });
    }),
  );

  // The default sequence over the match scope (no order preference is read).
  const trendItems = $derived(inSequence('match', trendDefs));

  // The metric the panel shows and loads: the pick, or the default when the loaded
  // catalog no longer carries a non-default pick. `metric` keeps the user's pick, so
  // a fallback is never saved over it.
  const activeMetric = $derived(
    trendDefs.length > 0 && metric !== 'match_adr' && !trendItems.some((d) => d.name === metric) ? 'match_adr' : metric,
  );

  const trendLabel = $derived.by(() => {
    const def = trendItems.find((d) => d.name === activeMetric);
    if (def) return def.title || def.name;
    return activeMetric === 'match_adr' ? S.profiles.thAdr : activeMetric;
  });
  // The metric dropdown's options: the catalog's match-scope metrics, plus the shown metric
  // when the catalog does not carry it yet (so the select always has its value).
  const metricOptions = $derived.by(() => {
    const opts = trendItems.map((d) => ({ name: d.name, label: d.title || d.name }));
    return opts.some((o) => o.name === activeMetric) ? opts : [{ name: activeMetric, label: trendLabel }, ...opts];
  });

  // The picked metric's format tag: the trend formatter's input.
  const trendFormat = $derived(trendItems.find((d) => d.name === activeMetric)?.format || '');

  // The trend read: mount, metric switch and Retry. The error clears only
  // when the read lands, so "No trend data" never stands in for a failed read.
  function loadTrend() {
    const sid = steamId;
    const m = activeMetric;
    trendError = '';
    trendPending = !!sid;
    if (!sid) return;
    runTrend(
      settledValue(spectra.stateful.getCareerTrend(sid, m, scope)),
      (rows) => {
        trend = rows || [];
        trendError = '';
        trendPending = false;
      },
      (e) => {
        trendError = errText(e);
        trendPending = false;
      },
    );
  }

  $effect(() => {
    loadTrend();
  });

  // The reference line's read: the career counterpart of the picked metric, read at
  // its pooled all-time value (never a window mean). Only a
  // name the catalog carries is read (a read of an unknown name fails the frame).
  $effect(() =>
    whileCurrent((isCurrent) => {
      const sid = steamId;
      const name = windowOf(activeMetric);
      const known = name != null && trendDefs.some((d) => d.name === name);
      windowRead = null;
      if (!sid || !known) return;
      progressive({ isCurrent }).add('window', () => readAsReady(spectra, name), {
        apply: (r) => (windowRead = r ?? null),
        fail: reportSlot(spectra),
      });
    }),
  );

  // The career reference line on the trend's own scale. The trend serves percent metrics at
  // display scale (0..100) and the stored career value as a fraction, so a percent
  // career value is scaled up. A pair whose scales differ has no reference line.
  const windowValue = $derived.by(() => {
    const name = windowOf(activeMetric);
    const r = windowRead;
    if (!name || !r || r.state !== 'fresh' || r.value == null) return null;
    const wFormat = trendDefs.find((d) => d.name === name)?.format || '';
    const wPct = wFormat === 'percent';
    const tPct = trendFormat === 'percent';
    if (wPct !== tPct) return null;
    return displayScale(r.value, wFormat);
  });

  // Outcome of one match from the history: 'win', 'loss', 'unknown' (the history has the match but no stored
  // result, a dash), or 'none' (not in the history).
  function outcomeOf(matchId) {
    if (!historyDone) return 'pending';
    const h = history.get(matchId);
    if (!h) return 'none';
    if (h.win == null) return 'unknown';
    return h.win ? 'win' : 'loss';
  }
  const letterOf = (outcome) => (outcome === 'win' || outcome === 'loss' ? resultLetter(outcome === 'win') : outcome === 'unknown' ? '—' : '');

  // The map name comes from the match record, so the tooltip (rendered as HTML) is escaped.
  // The tooltip text of one point, on one line: the patch and the honest import
  // date, the value, then the map, score and result when the history has the match.
  function tipOf(p) {
    const h = history.get(p.matchId);
    const head = S.fill(S.profiles.trendImportedTitle, {
      patch: fmtPatch(p.patch),
      date: fmtDate(p.extractedAt),
      value: fmtDisplayValue(p.value, trendFormat),
    });
    if (!h) return head;
    const score = S.fill(S.profiles.trendTip, { map: h.map, ct: h.scoreCT, t: h.scoreT, result: letterOf(outcomeOf(p.matchId)) });
    return `${head} · ${score}`;
  }

  const chart = $derived.by(() => {
    const pts = trend;
    if (pts.length < 2) return null;
    // ECharts cannot read CSS variables: the palette is read from the page tokens (XC-02), so a
    // theme switch re-reads it through this derivation.
    const COLOR = {
      win: chartToken('--success'),
      loss: chartToken('--danger'),
      none: chartToken('--muted'),
      unknown: chartToken('--muted'),
      pending: chartToken('--muted'),
      rolling: chartToken('--accent'),
    };
    // Colourblind mode: each match's point takes a shape too (win circle, loss triangle, no result a square).
    const cbOn = colorblindOn();
    const SHAPE = { win: 'circle', loss: 'triangle', none: 'rect', unknown: 'rect', pending: 'rect' };
    const values = pts.map((p) => p.value);
    const roll = rollingMean(values, ROLL);
    // x is the trend's sequence (patch order), so the labels are the sequence numbers.
    const labels = pts.map((p) => String(p.seq + 1));
    // The summary's extremes are over the present values only: a missing point is no value, never a 0.
    const present = values.filter((v) => v != null);
    const min = present.length ? Math.min(...present) : null;
    const max = present.length ? Math.max(...present) : null;
    const names = {
      match: S.profiles.trendLegendMatch,
      rolling: S.fill(S.profiles.trendLegendRolling, { n: ROLL }),
      window: S.profiles.trendLegendWindow,
    };
    const series = [
      {
        name: names.match,
        type: 'line',
        z: 2,
        data: pts.map((p) => {
          const outcome = outcomeOf(p.matchId);
          const point = { value: p.value, itemStyle: { color: COLOR[outcome] } };
          return cbOn ? { ...point, symbol: SHAPE[outcome] } : point;
        }),
        symbol: 'circle',
        symbolSize: 6,
        lineStyle: { width: 1, color: COLOR.none, opacity: 0.5 },
      },
    ];
    if (roll.some((v) => v != null)) {
      series.push({ name: names.rolling, type: 'line', z: 3, data: roll, symbol: 'none', lineStyle: { width: 2, color: COLOR.rolling } });
    }
    if (windowValue != null && !scopeFiltered) {
      series.push({
        name: names.window,
        type: 'line',
        z: 1,
        data: pts.map(() => windowValue),
        symbol: 'none',
        lineStyle: { type: 'dashed', width: 1, color: COLOR.none },
      });
    }
    return {
      summary: S.fill(S.profiles.trendSummary, { label: trendLabel, min: fmtDisplayValue(min, trendFormat), max: fmtDisplayValue(max, trendFormat), win: ROLL }),
      option: {
        tooltip: { trigger: 'axis', formatter: (params) => escapeHtml(tipOf(pts[params[0].dataIndex])) },
        // Full-bleed plot (owner, 2026-12-11): the chart must run to the panel's
        // edges. ECharts' own grid defaults (left 15%, top 65, right 10%, bottom 80)
        // hold the plot off them, so the grid is set HERE, local to this option —
        // echartstyle.js's house style is shared by every chart. left/right 0 put the
        // plot's edges on the panel's; containLabel pulls the y tick labels back
        // inside the canvas; the top clears the top-right legend (echartstyle.js).
        grid: { left: 0, right: 0, top: 28, bottom: 0, containLabel: true },
        legend: { data: series.map((s) => s.name) },
        xAxis: { type: 'category', data: labels, boundaryGap: false, axisLabel: { hideOverlap: true } },
        yAxis: { type: 'value', scale: true },
        series,
      },
    };
  });
</script>

<div>
  <h2>{S.profiles.trendHeading}</h2>
  {#if scope}
    <ProfileScope
      {scope}
      onchange={onScope ?? (() => {})}
      metrics={metricOptions}
      metric={activeMetric}
      onmetric={(name) => (metric = name)}
    />
  {/if}
  {#if trendError}
    <ErrorBanner onretry={loadTrend} retryLabel={S.profiles.retry}>{trendError}</ErrorBanner>
  {:else if chart}
    {#if trend.length < ROLL}
      <p class="muted prof-trend-note">{S.profiles.trendNotEnough}</p>
    {/if}
    <EChart option={chart.option} summary={chart.summary} height={280} />
    <div class="prof-strip" aria-label={S.profiles.trendStripAria}>
      {#each trend as p (p.seq)}
        {const outcome = $derived(outcomeOf(p.matchId))}
        <button
          type="button"
          class="prof-strip-cell {outcome}"
          title={outcome === 'none' ? S.profiles.trendStripNoResult : tipOf(p)}
          aria-label={S.fill(S.profiles.openMatchDot, { title: tipOf(p) })}
          onclick={() => p.matchId && openMatch(spectra, p.matchId)}
        >{letterOf(outcome)}</button>
      {/each}
    </div>
  {:else if trendPending}
    <div class="prof-trend-pending" style="height: 280px"><PendingDot /></div>
  {:else if trend.length === 1}
    <EmptyNote>{S.profiles.onlyOneMatch}</EmptyNote>
  {:else}
    <EmptyNote>{S.profiles.noTrendData}</EmptyNote>
  {/if}
</div>

<style>
  .prof-trend-note {
    margin: 4px 0;
    font-size: 12px;
  }
  .prof-strip {
    display: flex;
    gap: 1px;
    height: 40px;
    margin-top: 4px;
  }
  .prof-strip-cell {
    flex: 1 1 0;
    min-width: 3px;
    padding: 0;
    border: 0;
    font-size: 11px;
    color: var(--bg); /* dark text on the win/loss fills: white on the lighter danger was 2.96:1 */
    background: transparent;
    cursor: pointer;
  }
  .prof-strip-cell.win {
    background: var(--success, #4caf7d);
  }
  .prof-strip-cell.loss {
    background: var(--danger, #e05b5b);
  }
  .prof-strip-cell.none {
    border: 1px dashed var(--muted, #969696);
    cursor: default;
  }
</style>
