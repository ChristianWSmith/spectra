<script>
  import { loadThen, whileCurrent, liveMetrics, fmtMetric, fmtInt, DASH, S, StatCard, MetricCell, loadProfile, readCell } from 'spectra/helpers';
  // Summary cells (builtin profile panel, DESIGN 5.5): the six headline rates,
  // each a stored career metric for the context's player. A cell shows its
  // value(s), a sample line from a stored count metric, and the baseline line.
  // The view orders, labels and formats the fetched values; it computes nothing.
  // No baseline metric is stored yet, so the baseline line reads "no baseline
  // yet" (the window-minus-baseline metric is not built).

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The cells in DESIGN order. `parts` are value metrics (KPR and DPR share a
  // cell). `sample` is the count metric behind the value; `line` picks its
  // sample wording. A cell is left out when the catalog lacks any of its metrics.
  const CELLS = [
    { key: 'rates', parts: ['career_kpr', 'career_dpr'], sample: 'career_matches', line: 'matches' },
    { key: 'kd-adr', parts: ['career_kd', 'career_adr'], sample: 'career_matches', line: 'matches' },
    { key: 'win', parts: ['win_pct'], sample: 'career_matches', line: 'win' },
    { key: 'kast', parts: ['career_kast'], sample: 'career_matches', line: 'matches' },
    { key: 'opening', parts: ['career_opening_rate'], sample: 'career_openings', line: 'openings' },
    { key: 'clutch', parts: ['career_clutch_win_rate'], sample: 'career_clutches', line: 'clutches' },
  ];

  let defs = $state([]);
  let wins = $state(null);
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
      if (newPlayer) reads = new Map();
      if (!sid) return;
      loadThen(
        isCurrent,
        loadProfile(spectra, sid),
        async ([rows, profile]) => {
          if (!isCurrent()) return;
          defs = rows || [];
          wins = profile ? profile.wins : null;
          const have = new Set(defs.map((d) => d.name));
          const names = [...new Set(CELLS.flatMap((c) => [...c.parts, c.sample]))].filter((n) => have.has(n));
          const next = await spectra.readMetrics(names);
          if (isCurrent()) reads = next;
        },
        (e) => spectra.report(e),
      );
    }),
  );

  // The cells to draw: each part's presentation (value, dash or state chip)
  // and the sample line, all from the fetched reads.
  const cells = $derived.by(() => {
    const byName = new Map(defs.map((d) => [d.name, d]));
    const out = [];
    for (const c of CELLS) {
      const all = [...c.parts, c.sample];
      if (!all.every((n) => byName.has(n))) continue;
      const parts = c.parts.map((name) => {
        const def = byName.get(name);
        return {
          name,
          doc: def.doc || name,
          label: def.title || def.name,
          pres: readCell(def, reads.get(name), sweep.progress),
          format: (v) => fmtMetric(v, def.format),
          chip: sweep.chip(def),
        };
      });
      const sampleDef = byName.get(c.sample);
      const n = readCell(sampleDef, reads.get(c.sample), sweep.progress).value ?? null;
      let sampleText = DASH;
      if (n != null) {
        if (c.line === 'matches') {
          sampleText = S.fill(n === 1 ? S.profiles.p1SampleMatchOne : S.profiles.p1SampleMatches, { n: fmtInt(n) });
        } else if (c.line === 'openings') {
          sampleText = S.fill(S.profiles.p1SampleOpenings, { n: fmtInt(n) });
        } else if (c.line === 'clutches') {
          sampleText = S.fill(S.profiles.p1SampleClutches, { n: fmtInt(n) });
        } else if (c.line === 'win') {
          const one = n === 1;
          sampleText = S.fill(
            wins == null ? (one ? S.profiles.p1SampleMatchOne : S.profiles.p1SampleMatches) : one ? S.profiles.p1WinSampleOne : S.profiles.p1WinSample,
            { wins: wins == null ? '' : fmtInt(wins), n: fmtInt(n) },
          );
        }
      }
      out.push({
        key: c.key,
        label: parts.map((p) => p.label).join(S.profiles.p1PairSep),
        doc: parts.map((p) => p.doc).join(S.profiles.p1PairSep),
        title: parts[0].pres.title,
        parts,
        sampleText,
      });
    }
    return out;
  });
</script>

<div class="prof-career">
  <div class="stat-grid prof-stats">
    {#each cells as cell (cell.key)}
      <!-- One tile per cell. The cell's title carries the first value's state;
           the label's title carries the metric docs. -->
      <StatCard label={cell.label} labelTitle={cell.doc} title={cell.title}>
        {#snippet valueSlot()}
          {#each cell.parts as part, i (part.name)}
            {#if i > 0}<span class="prof-pair-sep">{S.profiles.p1PairSep}</span>{/if}
            <MetricCell pres={part.pres} format={part.format} chip={part.chip} />
          {/each}
        {/snippet}
        {#snippet subSlot()}
          <span class="prof-sample">{cell.sampleText}</span>
          <span class="prof-baseline muted">{S.profiles.p1NoBaseline}</span>
        {/snippet}
      </StatCard>
    {/each}
  </div>
</div>

<style>
  .prof-pair-sep {
    margin: 0 4px;
  }
  .prof-sample,
  .prof-baseline {
    display: block;
    font-size: 12px;
  }
</style>
