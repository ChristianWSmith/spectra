<script>
  // The map overview (builtin map-overview, the Overview tab): one official map's own totals,
  // its round win % by side, how rounds ended and the bomb's plant and defuse shares per site.
  // Every value pools over the map's ready matches (no window: the map is the scope), and each
  // card shows its denominator (rounds, or plants) beside it, so a rate reads with its n. Each
  // pile's label is its heading. Every cell goes through THE state ladder
  // (metricstate.js metricPresentation): the stored value, the grey pending dot while a read is
  // in flight or owed, the yellow no-data dot when it settles with no row, and the red dot with
  // the read's error as its card title when it fails. Rings are RateRing on the 0..100 scale
  // (ringPres), coloured by side.
  // The buy-class and favourite/underdog cards live on the Economy tab (map-economy).
  import { S, DASH, fmtMetric, fmtInt, liveMetrics, whileCurrent, StatCard, RateRing, CardPile, ringPres, metricPresentation, metricStateTitle, PENDING_PRES } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');

  // The map's statistics the overview draws (each a builtin map metric, bound to the map).
  const REASON = 'map_round_end_reasons';
  const PLANT = 'map_bomb_plant_sites';
  const DEFUSE = 'map_bomb_defuse_pct';
  const NAMES = ['map_matches', 'map_rounds', 'map_avg_round_seconds', 'map_round_win_pct', REASON, PLANT, DEFUSE];
  const SIDES = ['ct', 't'];
  // The bomb cards, one row: a plant and a defuse per site (the rows' dim is the site).
  const BOMBS = [
    { name: PLANT, site: S.maps.siteA, label: S.maps.bombPlantA },
    { name: PLANT, site: S.maps.siteB, label: S.maps.bombPlantB },
    { name: DEFUSE, site: S.maps.siteA, label: S.maps.bombDefuseA },
    { name: DEFUSE, site: S.maps.siteB, label: S.maps.bombDefuseB },
  ];

  let reads = $state(new Map());
  const sweep = liveMetrics();
  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      const map = mapName;
      reads = new Map();
      if (!map) return;
      // Each read draws its cells as it settles; a cell not yet read is a pending dot.
      spectra.readMetricsAsReady(NAMES, (name, read) => {
        if (isCurrent()) reads = new Map(reads).set(name, read);
      });
    }),
  );

  // The fresh rows of one metric; a metric that is not fresh has none.
  function rowsOf(name) {
    const r = reads.get(name);
    return r && r.state === 'fresh' && Array.isArray(r.rows) ? r.rows : [];
  }
  function rowOf(name, dim = '') {
    return rowsOf(name).find((r) => (r.dim || '') === dim) || null;
  }
  // The presentation of one cell: THE state ladder (metricstate.js metricPresentation — the one
  // mapping the match and profile cells read through) over this dim's row: the stored value, the
  // yellow no-data dot (a settled no-data read, or a fresh read with no row for this dim), the
  // grey pending dot (a read in flight or owed), the red dot when it failed. A percent cell is a
  // ring's, on the 0..100 scale (ringPres).
  function presOf(name, dim = '') {
    const r = reads.get(name);
    if (!r || r.state === undefined) return PENDING_PRES;
    const row = rowOf(name, dim);
    return ringPres(metricPresentation(r.state, row && Number.isFinite(row.value) ? { value: row.value } : null, false));
  }
  // The cell's tooltip when the read failed: the engine's error text — the reason the red dot
  // keeps (metricstate.js metricStateTitle) — and nothing for any other state.
  function titleOf(name) {
    const r = reads.get(name);
    return r && r.state === 'failed' ? metricStateTitle('failed', r.error) : '';
  }
  function valueOf(name, format = 'int') {
    const row = rowOf(name);
    return row && Number.isFinite(row.value) ? fmtMetric(row.value, format) : DASH;
  }
  // The count under a card: the row's extra column (rounds, or n), as "{n} <one|many>".
  function nOf(row, field, one, many) {
    const v = row?.extra?.[field];
    return Number.isFinite(v) ? S.fill(v === 1 ? one : many, { n: fmtInt(v) }) : DASH;
  }
  const sideName = (side) => (side === 'ct' ? S.match.sideCt : S.match.sideT);
  const loaded = $derived(reads.size > 0);
  // Reasons by share (largest first), the same order every read.
  const reasons = $derived(
    rowsOf(REASON)
      .slice()
      .sort((a, b) => (b.value ?? -1) - (a.value ?? -1) || String(a.dim).localeCompare(String(b.dim))),
  );
</script>

{#if mapName}
  <div class="map-overview">
    <CardPile cls="map-totals" label={S.maps.overviewTotals}>
      <StatCard label={S.maps.overviewMatches} value={valueOf('map_matches')} />
      <StatCard label={S.maps.overviewRounds} value={valueOf('map_rounds')} />
      <StatCard label={S.maps.overviewAvgRound} value={valueOf('map_avg_round_seconds', 'float1')} />
    </CardPile>

    <CardPile cls="map-side-cards" label={S.maps.overviewRoundWins}>
      {#each SIDES as side (side)}
        {@const row = rowOf('map_round_win_pct', side)}
        <StatCard label={sideName(side)} labelTitle={S.maps.overviewRoundWins} title={titleOf('map_round_win_pct') || undefined} sub={loaded ? nOf(row, 'rounds', S.maps.sampleRound, S.maps.sampleRounds) : ''}>
          {#snippet valueSlot()}
            <RateRing pres={presOf('map_round_win_pct', side)} prefix={S.maps.colWinPct} {side} />
          {/snippet}
        </StatCard>
      {/each}
    </CardPile>

    <CardPile cls="map-reason-cards" label={S.maps.overviewReasons}>
      {#each reasons as r (r.dim)}
        <StatCard label={r.dim} title={titleOf(REASON) || undefined} sub={nOf(r, 'n', S.maps.sampleRound, S.maps.sampleRounds)}>
          {#snippet valueSlot()}
            <RateRing pres={presOf(REASON, r.dim)} prefix={S.maps.colShare} />
          {/snippet}
        </StatCard>
      {:else}
        <p class="muted">{loaded ? S.maps.noRounds : ''}</p>
      {/each}
    </CardPile>

    <CardPile cls="map-bomb-cards" label={S.maps.overviewBombs}>
      {#each BOMBS as b (b.label)}
        {@const row = rowOf(b.name, b.site)}
        <StatCard label={b.label} title={titleOf(b.name) || undefined} sub={loaded ? (b.name === PLANT ? nOf(row, 'n', S.maps.samplePlant, S.maps.samplePlants) : nOf(row, 'rounds', S.maps.samplePlanted, S.maps.samplePlanted)) : ''}>
          {#snippet valueSlot()}
            <RateRing pres={presOf(b.name, b.site)} prefix={S.maps.colShare} />
          {/snippet}
        </StatCard>
      {/each}
    </CardPile>
  </div>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
