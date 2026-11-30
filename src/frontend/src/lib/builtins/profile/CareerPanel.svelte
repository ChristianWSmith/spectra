<script>
  import { ProfileBasis } from 'spectra/helpers';
  import { loadThen, whileCurrent, liveMetrics, fmtMetric, fmtInt, DASH, S, StatCard, MetricCell, loadProfile, readCell, getCareerTrend, getProfileScope, activeProfileScope, baselineBasis, formatCellDelta, deltaTone, displayScale } from 'spectra/helpers';
  // Summary cells (builtin profile panel, DESIGN 5.5): the seven headline rates,
  // each a stored career metric for the context's player. A cell shows its
  // value(s), a 32 px sparkline of the player's last SPARK_N matches (one point
  // per fetched match, the match's own stored value), a sample line from a
  // stored count metric, and the baseline line. The window mean (the stored
  // profile_window_mean_20 row for the metric) is a dashed line across the sparkline.
  // The view orders, labels and formats the fetched values and draws the fetched
  // series and means; it computes nothing.
  // The baseline line is the cell's window-minus-baseline metric, fetched live with
  // the Profile's scope (getProfileScope's cellDeltas). The view colours it by the
  // sign and the cell's declared direction (catalog p1Better). A cell with no live
  // baseline (its delta is NULL or absent from cellDeltas) reads "no baseline yet".

  // onTab (ProfileView, via PlayerProfile's setTab): switches the surface's tab. The
  // Opening and Clutch cells use it to open Key moments; without it they draw no link.
  let { spectra, context, onTab = null } = $props();
  const steamId = $derived(context.steamId);

  // The sparkline window: the last matches of the fetched series (the series is oldest first).
  const SPARK_N = 20;
  // The stored window mean: one read, one row per sparkline metric (dim = the metric name).
  const MEAN_METRIC = 'profile_window_mean_20';

  // The cells in DESIGN order. `label` is the spec label (strings/profiles.js).
  // `parts` are value metrics (KPR and DPR share a cell). `sample` is the count
  // metric behind the value; `line` picks its sample wording. `spark` lists the
  // per-match metric behind each part's sparkline, in part order. `trend` marks a
  // cell whose section (P2 trend) exists: a click opens it. `tab` marks a cell whose
  // section sits on another tab (Opening and Clutch on Key moments): a click switches
  // to it. The section for P9 (K/D, ADR) does not exist yet, so that cell is not a link.
  // A cell is left out when the catalog lacks any of its metrics.
  // The favourable direction of each cell metric: a 'higher' cell is favourable
  // when its baseline delta rises, a 'lower' cell (DPR) when it falls. Declared in the catalog.
  const BETTER = {
    career_kpr: S.profiles.p1DirectionHigher,
    career_dpr: S.profiles.p1DirectionLower,
    career_kd: S.profiles.p1DirectionHigher,
    career_adr: S.profiles.p1DirectionHigher,
    win_pct: S.profiles.p1DirectionHigher,
    career_kast: S.profiles.p1DirectionHigher,
    career_opening_rate: S.profiles.p1DirectionHigher,
    career_clutch_win_rate: S.profiles.p1DirectionHigher,
  };
  const CELLS = [
    { key: 'rates', label: 'p1LabelRates', parts: ['career_kpr', 'career_dpr'], sample: 'career_matches', line: 'matches', trend: true, spark: ['match_kpr', 'match_dpr'] },
    { key: 'kd-adr', label: 'p1LabelKdAdr', parts: ['career_kd', 'career_adr'], sample: 'career_matches', line: 'matches', trend: false, spark: ['kd', 'adr'] },
    { key: 'win', label: 'p1LabelWin', parts: ['win_pct'], sample: 'career_matches', line: 'win', trend: true, spark: ['match_won'] },
    { key: 'kast', label: 'p1LabelKast', parts: ['career_kast'], sample: 'career_matches', line: 'matches', trend: true, spark: ['kast'] },
    { key: 'opening', label: 'p1LabelOpening', parts: ['career_opening_rate'], sample: 'career_openings', line: 'openings', trend: false, tab: 'moments', spark: ['opening_success_rate'] },
    { key: 'clutch', label: 'p1LabelClutch', parts: ['career_clutch_win_rate'], sample: 'career_clutches', line: 'clutches', trend: false, tab: 'moments', spark: ['match_clutch_win_rate'] },
    // The ADR spread (DESIGN 4.13): the per-match standard deviation and its share of the mean, both fetched.
    { key: 'adr-spread', label: 'p1LabelAdrSpread', parts: ['career_adr_sigma', 'career_adr_spread_share'], sample: 'career_matches', line: 'matches', trend: false, spark: [] },
  ];

  // The sparkline's drawing: the fetched values scaled into a 100 x 32 box
  // (x spreads the points across the width, y is the value's place in the
  // range). Only the drawing geometry is computed here, never a statistic.
  function sparkRange(vals) {
    const lo = Math.min(...vals);
    return { lo, span: Math.max(...vals) - lo };
  }
  function sparkY(v, { lo, span }) {
    return span > 0 ? 30 - ((v - lo) / span) * 28 : 16;
  }
  function sparkPoints(vals) {
    const range = sparkRange(vals);
    const step = vals.length > 1 ? 100 / (vals.length - 1) : 0;
    return vals.map((v, i) => `${(i * step).toFixed(2)},${sparkY(v, range).toFixed(2)}`).join(' ');
  }

  // Opens the P2 trend section (the picker's card). The trend's metric is not
  // set from the cell yet: the picker keeps its own pick.
  function openTrend() {
    document.getElementById('prof-trend')?.scrollIntoView({ block: 'center' });
  }
  // Switches the surface to the tab that holds a cell's section.
  function openTab(key) {
    onTab?.(key);
  }

  let defs = $state([]);
  let wins = $state(null);
  let reads = $state(new Map());
  // The per-match series behind the sparklines, by metric name (oldest first).
  let sparks = $state(new Map());
  // The live window-minus-baseline value per cell metric (cellDeltas of the Profile's scope read).
  let deltas = $state({});
  const sweep = liveMetrics();

  // The player the shown values belong to (plain: it only gates the reset).
  let loadedFor = null;
  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      const sc = activeProfileScope.value;
      const sid = steamId;
      const newPlayer = sid !== loadedFor;
      loadedFor = sid;
      if (newPlayer) {
        reads = new Map();
        sparks = new Map();
      }
      if (!sid) return;
      loadThen(
        isCurrent,
        loadProfile(spectra, sid),
        async ([rows, profile]) => {
          if (!isCurrent()) return;
          defs = rows || [];
          wins = profile ? profile.wins : null;
          const have = new Set(defs.map((d) => d.name));
          const names = [...new Set([...CELLS.flatMap((c) => [...c.parts, c.sample]), MEAN_METRIC])].filter((n) => have.has(n));
          const next = await spectra.readMetrics(names);
          if (isCurrent()) reads = next;
          // Each sparkline's series is the match-scope series read; a failed read draws nothing.
          const sparkNames = [...new Set(CELLS.flatMap((c) => c.spark))].filter((n) => have.has(n));
          const series = await Promise.all(
            sparkNames.map((n) =>
              getCareerTrend(sid, n).catch((e) => {
                spectra.report(e);
                return [];
              }),
            ),
          );
          if (isCurrent()) sparks = new Map(sparkNames.map((n, i) => [n, series[i] || []]));
          // The baseline values, from the Profile's scope; a failed read leaves every cell at "no baseline yet".
          const scopeRead = await getProfileScope(sid, sc).catch((e) => {
            spectra.report(e);
            return null;
          });
          if (isCurrent()) deltas = scopeRead?.cellDeltas ?? {};
        },
        (e) => spectra.report(e),
      );
    }),
  );

  // The window's match count, once for the grid (PF-07): the sample of the match-count cells.
  const gridSample = $derived.by(() => {
    const def = defs.find((d) => d.name === 'career_matches');
    if (!def) return '';
    const n = readCell(def, reads.get('career_matches'), sweep.progress).value ?? null;
    if (n == null) return '';
    return S.fill(n === 1 ? S.profiles.p1SampleMatchOne : S.profiles.p1SampleMatches, { n: fmtInt(n) });
  });

  // The cells to draw: each part's presentation (value, dash or state chip)
  // and the sample line, all from the fetched reads.
  const cells = $derived.by(() => {
    const byName = new Map(defs.map((d) => [d.name, d]));
    const scope = activeProfileScope.value;
    const out = [];
    for (const c of CELLS) {
      const all = [...c.parts, c.sample];
      if (!all.every((n) => byName.has(n))) continue;
      const parts = c.parts.map((name) => {
        const def = byName.get(name);
        const delta = deltas[name];
        return {
          name,
          doc: def.doc || name,
          label: def.title || def.name,
          pres: readCell(def, reads.get(name), sweep.progress),
          format: (v) => fmtMetric(v, def.format),
          chip: sweep.chip(def),
          delta: Number.isFinite(delta) ? delta : null,
          deltaText: formatCellDelta(delta, def.format, S.profiles.compareUnitPts, (v) => fmtMetric(v, def.format)),
          // A part with no declared direction (DESIGN 4.13: the spread has none) keeps a neutral tone.
          tone: BETTER[name] ? deltaTone(delta, BETTER[name], displayScale(def.format)) : '',
        };
      });
      // The baseline line shows only when every part has its delta; otherwise the cell reads "no baseline yet".
      // The win tile's baseline is the comparison's win row (ProfileComparison), not repeated here (PF-07).
      const baseline = c.key === 'win' ? null : parts.every((p) => p.delta !== null)
        ? { deltas: parts.map((p) => ({ name: p.name, text: p.deltaText, tone: p.tone })), basis: baselineBasis(scope.baseline, scope.window, S.profiles) }
        : null;
      const sampleDef = byName.get(c.sample);
      const n = readCell(sampleDef, reads.get(c.sample), sweep.progress).value ?? null;
      let sampleText = DASH;
      if (n != null) {
        const P = S.profiles;
        // Each wording picks its singular for one (1 match, 1 opening, 1 clutch, 1 win).
        // The match count is shown once, in the grid header (gridSample), not on each tile (PF-07).
        if (c.line === 'matches') {
          sampleText = null;
        } else if (c.line === 'openings') {
          sampleText = S.fill(n === 1 ? P.p1SampleOpeningOne : P.p1SampleOpenings, { n: fmtInt(n) });
        } else if (c.line === 'clutches') {
          sampleText = S.fill(n === 1 ? P.p1SampleClutchOne : P.p1SampleClutches, { n: fmtInt(n) });
        } else if (c.line === 'win') {
          sampleText =
            wins == null
              ? S.fill(n === 1 ? P.p1SampleMatchOne : P.p1SampleMatches, { n: fmtInt(n) })
              : S.fill(P.p1WinSample, {
                  wins: fmtInt(wins),
                  winWord: wins === 1 ? P.p1WinWordOne : P.p1WinWordMany,
                  n: fmtInt(n),
                  matchWord: n === 1 ? P.p1MatchWordOne : P.p1MatchWordMany,
                });
        }
      }
      // One sparkline per spark metric the catalog carries: the last SPARK_N fetched matches,
      // and the stored window mean as a dashed line where the fresh mean read has a row for it.
      const meanRead = reads.get(MEAN_METRIC);
      const sparkLines = c.spark
        .filter((name) => byName.has(name))
        .map((name) => {
          const points = (sparks.get(name) ?? []).slice(-SPARK_N).map((p) => p.value);
          const mean = meanRead && meanRead.state === 'fresh' ? ((meanRead.rows ?? []).find((r) => r.dim === name)?.value ?? null) : null;
          return { name, points, meanY: mean == null || points.length === 0 ? null : sparkY(mean, sparkRange(points)).toFixed(2) };
        })
        .filter((s) => s.points.length > 0);
      out.push({
        key: c.key,
        label: S.profiles[c.label],
        doc: parts.map((p) => p.doc).join(S.profiles.p1PairSep),
        title: parts[0].pres.title,
        parts,
        sampleText,
        sparkLines,
        baseline,
        baselineLine: c.key !== 'win',
        trend: c.trend,
        tab: c.tab ?? null,
      });
    }
    return out;
  });
</script>

<div class="prof-career">
  <h2>{S.profiles.careerHeading}</h2>
  <div class="stat-grid prof-stats">
    {#each cells as cell (cell.key)}
      <!-- One tile per cell. The cell's title carries the first value's state;
           the label's title carries the metric docs. -->
      <StatCard
        label={cell.label}
        labelTitle={cell.doc}
        title={cell.title}
        onclick={cell.tab ? () => openTab(cell.tab) : cell.trend ? openTrend : null}
      >
        {#snippet valueSlot()}
          {#each cell.parts as part, i (part.name)}
            {#if i > 0}<span class="prof-pair-sep">{S.profiles.p1PairSep}</span>{/if}
            <MetricCell pres={part.pres} format={part.format} chip={part.chip} />
          {/each}
        {/snippet}
        {#snippet subSlot()}
          {#each cell.sparkLines as spark (spark.name)}
            <svg
              class="prof-spark"
              viewBox="0 0 100 32"
              preserveAspectRatio="none"
              role="img"
              aria-label={spark.points.length === 1
                ? S.fill(S.profiles.p1SparkLabelOne, { n: fmtInt(1) })
                : S.fill(S.profiles.p1SparkLabel, { n: fmtInt(spark.points.length) })}
              data-points={spark.points.length}
            >
              {#if spark.points.length === 1}
                <circle cx="50" cy="16" r="2" />
              {:else}
                <polyline points={sparkPoints(spark.points)} />
              {/if}
              {#if spark.meanY != null}
                <line class="prof-mean" x1="0" x2="100" y1={spark.meanY} y2={spark.meanY} />
              {/if}
            </svg>
          {/each}
          {#if cell.sampleText}<span class="prof-sample">{cell.sampleText}</span>{/if}
          {#if cell.baseline || cell.baselineLine}
          <span class="prof-baseline">
            {#if cell.baseline}
              {#each cell.baseline.deltas as d, i (d.name)}
                {#if i > 0}<span class="prof-pair-sep">{S.profiles.p1PairSep}</span>{/if}
                <span class={d.tone ? `cmp-${d.tone}` : ''}>{d.text}</span>
              {/each}
              <span class="muted">{cell.baseline.basis}</span>
            {:else}
              <span class="muted">{S.profiles.p1NoBaseline}</span>
            {/if}
          </span>
          {/if}
        {/snippet}
      </StatCard>
    {/each}
  </div>
  <ProfileBasis scoped />
  {#if gridSample}<p class="muted prof-grid-sample">{gridSample}</p>{/if}
</div>

<style>
  .prof-pair-sep {
    margin: 0 4px;
  }
  /* The billboard cards: wide enough for the title and the trend line to read. */
  .prof-stats {
    grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
    gap: 12px;
  }
  .prof-stats :global(.stat-cell) {
    padding: 14px 16px;
  }
  .prof-sample,
  .prof-baseline {
    display: block;
    font-size: 12px;
  }
  .cmp-good {
    color: var(--success);
  }
  .cmp-bad {
    color: var(--danger);
  }
  .prof-spark {
    display: block;
    width: 100%;
    height: 56px;
    margin: 6px 0;
    overflow: visible;
  }
  .prof-spark polyline,
  .prof-spark circle {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.5;
    vector-effect: non-scaling-stroke;
  }
  .prof-spark circle {
    fill: var(--accent);
    stroke: none;
  }
  .prof-spark .prof-mean {
    fill: none;
    stroke: currentColor;
    stroke-width: 1;
    stroke-dasharray: 3 2;
    opacity: 0.6;
    vector-effect: non-scaling-stroke;
  }
</style>
