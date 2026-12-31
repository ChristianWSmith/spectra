<script>
  import { S, fmtInt, liveMetrics, whileCurrent, CardPile, MetricStatCard, ProfileBasis, mapCells, metricCatalog, awaitedCell, percentCell } from 'spectra/helpers';
  // Communication (builtin map panel, the Map view's Communication tab): the voice talk on this map, pooled
  // over its ready matches with readable voice, humans only. Every number is a stored map communication
  // metric (the map_comm_* builtins, schema.sql); the view orders, labels and formats them and computes
  // nothing. The basis line counts the ready matches on the map with readable voice out of all of them.
  // The map has no single player or team to take a share of, so it has no share-of-team-talk card: the
  // measure is left out here on purpose. Neutral measures: no card is marked best or worst.

  let { spectra, context } = $props();
  const mapName = $derived(context?.mapName || '');

  const CARDS = [
    'map_comm_talk_per_round',
    'map_comm_talk_per_round_ct',
    'map_comm_talk_per_round_t',
    'map_comm_freeze_talk_per_round',
    'map_comm_after_death_talk_per_round',
    'map_comm_callouts_per_round',
    'map_comm_callout_seconds',
    'map_comm_talk_over_teammates',
  ];
  const BASIS = ['map_comm_readable_matches', 'map_matches'];
  const NAMES = [...CARDS, ...BASIS];

  let reads = $state(new Map());
  let defs = $state(new Map());
  const sweep = liveMetrics();
  $effect(() =>
    whileCurrent((isCurrent) => {
      sweep.reload;
      const map = mapName;
      reads = new Map();
      if (!map) return;
      metricCatalog(spectra).then((m) => {
        if (isCurrent()) defs = m;
      });
      // Each read draws its cells as it settles; a cell not yet read is a pending dot.
      spectra.readMetricsAsReady(NAMES, (name, read) => {
        if (isCurrent()) reads = new Map(reads).set(name, read);
      });
    }),
  );

  const { rowOf } = mapCells(() => reads);
  // A card's presentation: the read's cell (a percent card on the ring scale, as percentCell draws it).
  const presOf = (name) => awaitedCell(reads, name, defs.get(name), sweep.progress, percentCell);
  // The basis: the two counts of the map, once both have landed.
  const basis = $derived.by(() => {
    const n = rowOf('map_comm_readable_matches')?.value;
    const m = rowOf('map_matches')?.value;
    if (!Number.isFinite(n) || !Number.isFinite(m)) return '';
    if (n === 0) return S.fill(S.maps.commBasisNone, { m: fmtInt(m) });
    return S.fill(m === 1 ? S.maps.commBasisOne : S.maps.commBasis, { n: fmtInt(n), m: fmtInt(m) });
  });
</script>

{#if mapName}
  <div class="map-comms">
    <ProfileBasis text={basis} />
    <CardPile cls="map-comms-cards">
      {#each CARDS as name (name)}
        <MetricStatCard {name} {defs} pres={presOf(name)} />
      {/each}
    </CardPile>
  </div>
{:else}
  <p class="muted">{S.maps.panelNoMap}</p>
{/if}
