<script>
  import { ProfileScope } from 'spectra/helpers';
  import { EmptyNote, EChart, ErrorBanner, openMatch, whileCurrent, latestOnly, listMetrics, getCareerTrend, getProfile, errText, inSequence, fmtMetric, fmtPercent, fmtDate, fmtPatch, S, seed, remember } from 'spectra/helpers';
  import { SuggestInput } from 'spectra/helpers';
  import { chartToken } from 'spectra/helpers';
  // Trend (builtin profile panel, DESIGN 5.6): one match-scope metric across the
  // context's player's matches in the Profile's scope window (CR-112). The chart plots the fetched per-match series,
  // a rolling mean of the last ROLL matches (smoothing of the fetched series),
  // the window mean (the stored career metric of the same stat), and an outcome
  // strip from the profile's match history. The picker sends the metric NAME to
  // the series read; the picked metric is this panel's own view state.

  // scope / onScope: the Profile's scope controls, shown here. They control only this chart.
  let { spectra, context, scope = null, onScope = null } = $props();
  const steamId = $derived(context.steamId);

  // The scope filters the series (the matches the window selects, after the map and
  // side filters); null is the all-time series. The window line below is the stored
  // all-time career value, so it is drawn only when the series is all time.
  const scopeFiltered = $derived(!!scope && (scope.window !== 'all' || scope.map !== 'all' || scope.side !== 'all'));

  // Rolling mean window (matches), per DESIGN 5.6.
  const ROLL = 10;
  // The stored career metric whose value is the window mean of a trend metric.
  // A trend metric with no career counterpart has no window line.
  const WINDOW_OF = new Map([
    ['adr', 'career_adr'],
    ['kd', 'career_kd'],
    ['kast', 'career_kast'],
    ['hs_pct', 'career_hs_pct'],
    ['trade_rate', 'career_trade_rate'],
    ['clutch_win_rate', 'career_clutch_win_rate'],
  ]);

  const picked = seed('player-trend', { trend: 'adr' });
  // `metric` IS the metric NAME the series read takes.
  let metric = $state(picked.trend || 'adr');
  $effect(() => remember('player-trend', { trend: metric }));

  let trend = $state([]);
  let trendError = $state('');
  let trendDefs = $state([]);
  let history = $state(new Map());
  let windowRead = $state(null);
  // A plain counter (not state): the read's generation, so a stale result drops.
  const runTrend = latestOnly();

  $effect(() =>
    whileCurrent((isCurrent) => {
      spectra
        .track(listMetrics())
        .then((defs) => {
          if (isCurrent()) trendDefs = defs || [];
        })
        .catch((e) => {
          // A failed catalog read offers nothing (never a guess), and the frame says why.
          if (isCurrent()) {
            trendDefs = [];
            spectra.report(e);
          }
        });
    }),
  );

  // The match history carries each match's result, map and score (most recent
  // first, the last 100 matches). The outcome strip and tooltips read it by match id.
  $effect(() =>
    whileCurrent((isCurrent) => {
      const sid = steamId;
      history = new Map();
      if (!sid) return;
      getProfile(sid)
        .then((p) => {
          if (isCurrent()) history = new Map((p?.history ?? []).map((h) => [h.matchId, h]));
        })
        .catch((e) => spectra.report(e));
    }),
  );

  // The default sequence over the match scope (no order preference is read).
  const trendItems = $derived(inSequence('match', trendDefs));

  // The metric the panel shows and loads: the pick, or the default when the loaded
  // catalog no longer carries a non-default pick. `metric` keeps the user's pick, so
  // a fallback is never saved over it.
  const activeMetric = $derived(
    trendDefs.length > 0 && metric !== 'adr' && !trendItems.some((d) => d.name === metric) ? 'adr' : metric,
  );

  const trendLabel = $derived.by(() => {
    const def = trendItems.find((d) => d.name === activeMetric);
    if (def) return def.title || def.name;
    return activeMetric === 'adr' ? S.profiles.thAdr : activeMetric;
  });
  // The picker's text: the label of the picked metric, until the user types (a writable derived).
  let trendText = $derived(trendLabel);

  // The picked metric's format tag: the trend formatter's input.
  const trendFormat = $derived(trendItems.find((d) => d.name === activeMetric)?.format || '');

  // The trend read: mount, metric switch and Retry. The error clears only
  // when the read lands, so "No trend data" never stands in for a failed read.
  function loadTrend() {
    const sid = steamId;
    const m = activeMetric;
    trendError = '';
    if (!sid) return;
    runTrend(
      getCareerTrend(sid, m, scope),
      (rows) => {
        trend = rows || [];
        trendError = '';
      },
      (e) => (trendError = errText(e)),
    );
  }

  $effect(() => {
    loadTrend();
  });

  // The window mean's read: the career counterpart of the picked metric. Only a
  // name the catalog carries is read (a read of an unknown name fails the frame).
  $effect(() =>
    whileCurrent((isCurrent) => {
      const sid = steamId;
      const name = WINDOW_OF.get(activeMetric);
      const known = name != null && trendDefs.some((d) => d.name === name);
      windowRead = null;
      if (!sid || !known) return;
      spectra
        .readMetrics([name])
        .then((m) => {
          if (isCurrent()) windowRead = m.get(name) ?? null;
        })
        .catch((e) => spectra.report(e));
    }),
  );

  // The window mean on the trend's own scale. The trend serves percent metrics at
  // display scale (0..100) and the stored career value as a fraction, so a percent
  // career value is scaled up. A pair whose scales differ has no window line.
  const windowValue = $derived.by(() => {
    const name = WINDOW_OF.get(activeMetric);
    const r = windowRead;
    if (!name || !r || r.state !== 'fresh' || r.value == null) return null;
    const wFormat = trendDefs.find((d) => d.name === name)?.format || '';
    const wPct = wFormat === 'percent';
    const tPct = trendFormat === 'percent';
    if (wPct !== tPct) return null;
    return wPct ? r.value * 100 : r.value;
  });

  // The trend serves values at display scale already (percent 0..100), so
  // percent is the one divergence from the shared fmtMetric.
  function fmtTrendValue(v, format) {
    if (format === 'percent') return fmtPercent(v);
    return fmtMetric(v, format);
  }

  // The rolling mean of the fetched series: null until ROLL matches exist.
  function rollingMean(values, w) {
    return values.map((_, i) => (i + 1 < w ? null : values.slice(i + 1 - w, i + 1).reduce((a, b) => a + b, 0) / w));
  }

  // Outcome of one match from the history: 'win', 'loss', or 'none' (not in the history).
  function outcomeOf(matchId) {
    const h = history.get(matchId);
    if (!h) return 'none';
    return h.win ? 'win' : 'loss';
  }
  const letterOf = (outcome) => (outcome === 'win' ? S.profiles.winLetter : outcome === 'loss' ? S.profiles.lossLetter : '');

  // The map name comes from the match record, so the tooltip (rendered as HTML)
  // escapes it. Numeric entities keep the escape table plain text.
  const ESCAPES = { '&': '&#38;', '<': '&#60;', '>': '&#62;', '"': '&#34;', "'": '&#39;' };
  function escapeHtml(s) {
    return String(s).replace(/[&<>"']/g, (c) => ESCAPES[c]);
  }

  // The tooltip text of one point, on one line: the patch and the honest import
  // date, the value, then the map, score and result when the history has the match.
  function tipOf(p) {
    const h = history.get(p.matchId);
    const head = S.fill(S.profiles.trendImportedTitle, {
      patch: fmtPatch(p.patch),
      date: fmtDate(p.extractedAt),
      value: fmtTrendValue(p.value, trendFormat),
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
      rolling: chartToken('--accent'),
    };
    const values = pts.map((p) => p.value);
    const roll = rollingMean(values, ROLL);
    // x is the trend's sequence (patch order), so the labels are the sequence numbers.
    const labels = pts.map((p) => String(p.seq + 1));
    const min = Math.min(...values);
    const max = Math.max(...values);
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
        data: pts.map((p) => ({ value: p.value, itemStyle: { color: COLOR[outcomeOf(p.matchId)] } })),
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
      summary: S.fill(S.profiles.trendSummary, { label: trendLabel, n: pts.length, min: fmtTrendValue(min, trendFormat), max: fmtTrendValue(max, trendFormat), win: ROLL }),
      option: {
        tooltip: { trigger: 'axis', formatter: (params) => escapeHtml(tipOf(pts[params[0].dataIndex])) },
        legend: { data: series.map((s) => s.name) },
        xAxis: { type: 'category', data: labels, boundaryGap: false, axisLabel: { hideOverlap: true } },
        yAxis: { type: 'value', scale: true },
        series,
      },
      columns: [
        { key: 'match', label: S.profiles.trendThMatch },
        { key: 'date', label: S.profiles.trendThDate },
        { key: 'value', label: trendLabel },
        { key: 'rolling', label: S.profiles.trendThRolling },
        { key: 'result', label: S.profiles.trendThResult },
      ],
      rows: pts.map((p, i) => ({
        match: p.matchId,
        date: fmtDate(p.extractedAt),
        value: fmtTrendValue(p.value, trendFormat),
        rolling: roll[i] == null ? '' : fmtTrendValue(roll[i], trendFormat),
        result: letterOf(outcomeOf(p.matchId)),
      })),
    };
  });
</script>

<div>
  <div class="row-between">
    <h2>{S.profiles.trendHeading}</h2>
    <!-- The trend's metric picker: ANY match-scope metric the catalog carries,
         offered through the one suggestion dropdown. -->
    <SuggestInput
      id="prof-trend"
      onerror={(e) => spectra.report(e)}
      wrapClass="prof-trend-pick"
      kind="text"
      items={trendItems}
      text={(d) => d.title || d.name}
      placeholder={S.profiles.trendMetricSearch}
      ariaLabel={S.profiles.trendMetricAria}
      align="end"
      bind:value={trendText}
      onselect={(d) => {
        metric = d.name;
        trendText = d.title || d.name;
      }}
    />
  </div>
  {#if scope}
    <ProfileScope {scope} onchange={onScope ?? (() => {})} />
  {/if}
  {#if trendError}
    <ErrorBanner onretry={loadTrend} retryLabel={S.profiles.retry}>{trendError}</ErrorBanner>
  {:else if chart}
    {#if trend.length < ROLL}
      <p class="muted prof-trend-note">{S.fill(S.profiles.trendNotEnough, { n: trend.length, min: ROLL })}</p>
    {/if}
    <EChart option={chart.option} summary={chart.summary} columns={chart.columns} rows={chart.rows} height={280} />
    <p class="muted prof-trend-axis">{S.profiles.trendAxisNote}</p>
    <div class="prof-strip" aria-label={S.profiles.trendStripAria}>
      {#each trend as p (p.seq)}
        {@const outcome = outcomeOf(p.matchId)}
        <button
          type="button"
          class="prof-strip-cell {outcome}"
          title={outcome === 'none' ? S.profiles.trendStripNoResult : tipOf(p)}
          aria-label={S.fill(S.profiles.openMatchDot, { title: tipOf(p) })}
          onclick={() => p.matchId && openMatch(spectra, p.matchId)}
        >{letterOf(outcome)}</button>
      {/each}
    </div>
  {:else if trend.length === 1}
    <EmptyNote>{S.profiles.onlyOneMatch}</EmptyNote>
  {:else}
    <EmptyNote>{S.profiles.noTrendData}</EmptyNote>
  {/if}
</div>

<style>
  .prof-trend-note,
  .prof-trend-axis {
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
    color: #fff;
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
