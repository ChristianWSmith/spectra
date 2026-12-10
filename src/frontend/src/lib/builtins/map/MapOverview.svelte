<script>
  // The map overview (builtin map-overview, the Overview tab): one official map's own totals
  // and its round win % by side, pooled over every ready match on it (no window: the map is
  // the scope). Each value shows its denominator (rounds) beside it, so a rate reads with its
  // n. A value with no fresh row is a dash (a pending or failed read is the matching dot).
  import { S, DASH, fmtMetric, fmtInt, liveMetrics, readMetricsAsReady, whileCurrent, StatCard, RateRing, CardPile } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');

  // The map's statistics the overview draws (each a builtin map metric, bound to the map).
  const NAMES = ['map_matches', 'map_rounds', 'map_avg_round_seconds', 'map_round_win_pct'];
  const SIDES = ['ct', 't'];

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
  // The presentation of one cell: a value, the no-data dot (fresh, no row), the pending dot
  // (not read yet) or the failed dot. RateRing and MetricCell draw it.
  function presOf(name, dim = '') {
    const r = reads.get(name);
    if (!r || r.state === undefined) return { kind: 'pending' };
    if (r.state === 'failed') return { kind: 'failed' };
    if (r.state !== 'fresh') return { kind: 'pending' };
    const row = rowOf(name, dim);
    return row && Number.isFinite(row.value) ? { kind: 'value', value: row.value } : { kind: 'nodata' };
  }
  function valueOf(name, format = 'int') {
    const row = rowOf(name);
    return row && Number.isFinite(row.value) ? fmtMetric(row.value, format) : DASH;
  }
  // The rounds under a card (the row's rounds extra; the side and the role rows carry it).
  function nOf(row) {
    const v = row?.extra?.rounds;
    return Number.isFinite(v) ? S.fill(v === 1 ? S.maps.sampleRound : S.maps.sampleRounds, { n: fmtInt(v) }) : DASH;
  }
  const sideName = (side) => (side === 'ct' ? S.match.sideCt : S.match.sideT);
  const loaded = $derived(reads.size > 0);
</script>

{#if mapName}
  <div class="map-overview">
    <CardPile cls="map-totals" label={S.maps.overviewTotals}>
      <StatCard label={S.maps.overviewMatches} value={valueOf('map_matches')} />
      <StatCard label={S.maps.overviewRounds} value={valueOf('map_rounds')} />
      <StatCard label={S.maps.overviewAvgRound} value={valueOf('map_avg_round_seconds', 'float1')} />
    </CardPile>

    <h3>{S.maps.overviewRoundWins}</h3>
    <CardPile cls="map-side-cards" label={S.maps.overviewRoundWins}>
      {#each SIDES as side (side)}
        {@const row = rowOf('map_round_win_pct', side)}
        <StatCard label={sideName(side)} labelTitle={S.maps.overviewRoundWins} sub={loaded ? nOf(row) : ''}>
          {#snippet valueSlot()}
            <RateRing pres={presOf('map_round_win_pct', side)} prefix={S.maps.colWinPct} />
          {/snippet}
        </StatCard>
      {/each}
    </CardPile>
  </div>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
