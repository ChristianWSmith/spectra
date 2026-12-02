<script>
  import { whileCurrent, liveMetrics, fmtMetric, fmtInt, S, StatCard, MetricCell, RateRing, CardPile, progressive, readCell, percentCell, awaitedCell, sigmaOf, Slot } from 'spectra/helpers';
  // A count with no value: no data, the yellow dot.
  const NO_DATA = { state: 'nodata', value: null, error: '' };

  // settled is the promise of a stateful read's settled value: a failed slot rejects with its cause, as the raw read did.
  const settled = (slot) => slot.done.then((s) => (s.state === 'failed' ? Promise.reject(s.cause ?? new Error(s.error)) : s.value));
  // Summary cells (builtin profile panel, DESIGN 5.5): the headline rates,
  // each a stored career metric for the context's player, all time (the Profile's
  // scope does not reach this panel). A cell shows its value (with its sigma, when
  // it has one), and a sample line from a stored count metric. The view orders,
  // labels and formats the fetched values; it computes nothing.

  // onTab (ProfileView, via PlayerProfile's setTab): switches the surface's tab. The
  // Opening and Clutch cells use it to open Key moments; without it they draw no link.
  let { spectra, context, onTab = null } = $props();
  const steamId = $derived(context.steamId);

  // The cells in DESIGN order. `label` is the spec label (strings/profiles.js).
  // `parts` are the cell's value metrics, one per card; a metric's sigma is paired
  // by metricorder.js (SIGMA_OF). `sample` is the count metric behind the value;
  // `line` picks its sample wording. `trend` marks a cell whose section (P2 trend)
  // exists: a click opens it. `tab` marks a cell whose section sits on another tab
  // (Opening and Clutch on Key moments): a click switches to it. A cell is left out
  // when the catalog lacks any of its metrics.
  const CELLS = [
    { key: 'kpr', label: 'p1LabelKpr', parts: ['career_kpr'], sample: 'career_matches', line: 'matches', trend: true },
    { key: 'dpr', label: 'p1LabelDpr', parts: ['career_dpr'], sample: 'career_matches', line: 'matches', trend: true },
    { key: 'kd', label: 'p1LabelKd', parts: ['career_kd'], sample: 'career_matches', line: 'matches', trend: false },
    // The ADR card: the mean (its sigma pairs through sigmaOf) and the ADR spread share (DESIGN 4.13).
    { key: 'adr', label: 'p1LabelAdr', parts: ['career_adr', 'career_adr_spread_share'], sample: 'career_matches', line: 'matches', trend: false },
    { key: 'win', label: 'p1LabelWin', parts: ['career_win_pct'], sample: 'career_matches', line: 'matches', trend: true },
    { key: 'match_kast', label: 'p1LabelKast', parts: ['career_kast'], sample: 'career_matches', line: 'matches', trend: true },
    { key: 'opening', label: 'p1LabelOpening', parts: ['career_opening_rate'], sample: 'career_openings', line: 'openings', trend: false, tab: 'combat' },
    { key: 'clutch', label: 'p1LabelClutch', parts: ['career_clutch_win_rate'], sample: 'career_clutches', line: 'clutches', trend: false, tab: 'combat' },
  ];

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
  let reads = $state(new Map());
  const sweep = liveMetrics();

  // The player the shown values belong to (plain: it only gates the reset).
  let loadedFor = null;
  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      const sid = steamId;
      const newPlayer = sid !== loadedFor;
      loadedFor = sid;
      if (newPlayer) {
        reads = new Map();
      }
      if (!sid) return;
      progressive({ isCurrent }).add('catalog', () => settled(spectra.stateful.listMetrics()), {
        apply: (rows) => {
          defs = rows || [];
          const have = new Set(defs.map((d) => d.name));
          const names = [...new Set([...CELLS.flatMap((c) => [...c.parts, c.sample]), ...CELLS.flatMap((c) => c.parts.map(sigmaOf).filter(Boolean))])].filter((n) => have.has(n));
          // Each read draws its own cells as it settles: the page shows at once, the slow metric fills in last.
          // A cell with no read yet is the pending marker; the values already drawn stay until they are replaced.
          spectra.readMetricsAsReady(names, (name, read) => {
            if (isCurrent()) reads = new Map(reads).set(name, read);
          });
        },
        fail: (e, slot) => spectra.report(slot.cause),
      });
    }),
  );

  // The cells to draw: each part's presentation (value, or the state dot)
  // and the sample line, all from the fetched reads.
  const cells = $derived.by(() => {
    const byName = new Map(defs.map((d) => [d.name, d]));
    const out = [];
    for (const c of CELLS) {
      // A part the catalog lacks is left off its card (the ADR card stays without the spread
      // share); a cell with no part, or no sample, is left out.
      const shown = c.parts.filter((n) => byName.has(n));
      if (!shown.length || !byName.has(c.sample)) continue;
      const parts = shown.map((name) => {
        const def = byName.get(name);
        // The sigma, when the metric has one and the catalog and the read carry its value.
        // Without a value the card shows the metric alone (no sigma symbol, no empty sigma).
        const sigmaName = sigmaOf(name);
        const sigmaDef = sigmaName ? byName.get(sigmaName) : null;
        const sigmaPres = sigmaDef ? awaitedCell(reads, sigmaName, sigmaDef, sweep.progress, readCell) : null;
        const sigma = sigmaPres && (sigmaPres.kind === 'pending' || sigmaPres.value != null) ? { pres: sigmaPres, format: (v) => fmtMetric(v, sigmaDef.format) } : null;
        // A single percent with no sigma is a ring (RateRing, the shared Donut), on the 0..100 scale.
        const ring = def.format === 'percent' && shown.length === 1 && !sigma;
        return {
          name,
          doc: def.doc || name,
          label: def.title || def.name,
          ring,
          pres: awaitedCell(reads, name, def, sweep.progress, ring ? percentCell : readCell),
          format: (v) => fmtMetric(v, def.format),
          sigma,
        };
      });
      const sampleDef = byName.get(c.sample);
      const sample = awaitedCell(reads, c.sample, sampleDef, sweep.progress, readCell);
      // The sample line waits with its value: no dash until the count has arrived.
      let sampleText = null;
      const n = sample.value ?? null;
      // The sample line is no data (the yellow dot) once its count has settled without a value; pending until then.
      const sampleNoData = n == null && sample.kind !== 'pending';
      if (n != null) {
        const P = S.profiles;
        // Each wording picks its singular for one (1 match, 1 opening, 1 clutch, 1 win).
        if (c.line === 'matches') {
          sampleText = null;
        } else if (c.line === 'openings') {
          sampleText = S.fill(n === 1 ? P.p1SampleOpeningOne : P.p1SampleOpenings, { n: fmtInt(n) });
        } else if (c.line === 'clutches') {
          sampleText = S.fill(n === 1 ? P.p1SampleClutchOne : P.p1SampleClutches, { n: fmtInt(n) });
        }
      }
      out.push({
        key: c.key,
        label: S.profiles[c.label],
        doc: parts.map((p) => p.doc).join(S.profiles.p1PairSep),
        title: parts[0].pres.title,
        parts,
        sampleText,
        sampleNoData,
        trend: c.trend,
        tab: c.tab ?? null,
      });
    }
    return out;
  });
</script>

<div class="prof-career">
  <CardPile cls="prof-stats">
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
            {#if part.ring}
              <RateRing pres={part.pres} prefix={part.label} />
            {:else}
              {#if i > 0}<span class="prof-pair-sep">{S.profiles.p1PairSep}</span>{/if}
              <MetricCell pres={part.pres} format={part.format} />
              {#if part.sigma}
                <span class="prof-sigma-sep">{S.profiles.p1SigmaSymbol}</span>
                <MetricCell pres={part.sigma.pres} format={part.sigma.format} />
              {/if}
            {/if}
          {/each}
        {/snippet}
        {#snippet subSlot()}
          {#if cell.sampleText}<span class="prof-sample">{cell.sampleText}</span>{:else if cell.sampleNoData}<span class="prof-sample"><Slot read={NO_DATA} /></span>{/if}
        {/snippet}
      </StatCard>
    {/each}
  </CardPile>
</div>

<style>
  .prof-pair-sep,
  .prof-sigma-sep {
    margin: 0 4px;
  }
  .prof-sample {
    display: block;
    font-size: 12px;
  }
</style>
