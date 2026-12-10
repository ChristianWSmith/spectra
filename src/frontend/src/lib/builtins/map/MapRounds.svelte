<script>
  // The map rounds (builtin map-rounds, the Rounds tab): one official map's round end reasons
  // and bomb plant sites, each as a card: the share (a RateRing) with its count (n) underneath.
  // The shares pool over every ready match on the map. No minimum sample.
  import { S, DASH, fmtInt, liveMetrics, whileCurrent, StatCard, RateRing, CardPile } from 'spectra/helpers';

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');

  const REASON = 'map_round_end_reasons';
  const SITE = 'map_bomb_plant_sites';
  const NAMES = [REASON, SITE];

  let reads = $state(new Map());
  const sweep = liveMetrics();
  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      const map = mapName;
      reads = new Map();
      if (!map) return;
      // Each read draws its cards as it settles; a card not yet read is a pending dot.
      spectra.readMetricsAsReady(NAMES, (name, read) => {
        if (isCurrent()) reads = new Map(reads).set(name, read);
      });
    }),
  );

  function rowsOf(name) {
    const r = reads.get(name);
    return r && r.state === 'fresh' && Array.isArray(r.rows) ? r.rows : [];
  }
  // The presentation of one card: a value, the no-data dot (fresh, no row), the pending dot
  // (not read yet) or the failed dot.
  function presOf(name, row) {
    const r = reads.get(name);
    if (!r || r.state === undefined) return { kind: 'pending' };
    if (r.state === 'failed') return { kind: 'failed' };
    if (r.state !== 'fresh') return { kind: 'pending' };
    return row && Number.isFinite(row.value) ? { kind: 'value', value: row.value } : { kind: 'nodata' };
  }
  // The count under a card: rounds for a reason (n = the rounds that ended so), plants for a site.
  function nOf(row, one, many) {
    const v = row?.extra?.n;
    return Number.isFinite(v) ? S.fill(v === 1 ? one : many, { n: fmtInt(v) }) : DASH;
  }
  const loaded = $derived(reads.size > 0);
  // Reasons by share (largest first), sites by name: the same order every read.
  const reasons = $derived(
    rowsOf(REASON)
      .slice()
      .sort((a, b) => (b.value ?? -1) - (a.value ?? -1) || String(a.dim).localeCompare(String(b.dim))),
  );
  const sites = $derived(rowsOf(SITE).slice().sort((a, b) => String(a.dim).localeCompare(String(b.dim))));
</script>

{#if mapName}
  <div class="map-rounds">
    <h3>{S.maps.overviewReasons}</h3>
    <CardPile cls="map-reason-cards" label={S.maps.overviewReasons}>
      {#each reasons as r (r.dim)}
        <StatCard label={r.dim} sub={nOf(r, S.maps.sampleRound, S.maps.sampleRounds)}>
          {#snippet valueSlot()}
            <RateRing pres={presOf(REASON, r)} prefix={S.maps.colShare} />
          {/snippet}
        </StatCard>
      {:else}
        <p class="muted">{loaded ? S.maps.noRounds : ''}</p>
      {/each}
    </CardPile>

    <h3>{S.maps.overviewSites}</h3>
    <CardPile cls="map-site-cards" label={S.maps.overviewSites}>
      {#each sites as s (s.dim)}
        <StatCard label={s.dim} sub={nOf(s, S.maps.samplePlant, S.maps.samplePlants)}>
          {#snippet valueSlot()}
            <RateRing pres={presOf(SITE, s)} prefix={S.maps.colShare} />
          {/snippet}
        </StatCard>
      {:else}
        <p class="muted">{loaded ? S.maps.noPlants : ''}</p>
      {/each}
    </CardPile>
  </div>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
