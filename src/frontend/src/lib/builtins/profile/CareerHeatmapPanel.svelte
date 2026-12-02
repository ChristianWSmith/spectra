<script>
  import { S, HeatmapCard, readDimUnitAsReady, zoneForMap, progressive, whileCurrent, HEAT_GRENADE_THROW_KINDS, HEAT_GRENADE_DET_KINDS } from 'spectra/helpers';
  // Positioning (builtin profile panel): the context's player's career heatmap on ONE map,
  // drawn by the shared heatmap card (components/HeatmapCard.svelte) that the Match Heatmaps
  // tab also uses. The panel owns its map control: the profile scope (Matches, Map, Side)
  // does not reach it, and its window and side are fixed to 'all' on the read. The map is
  // required, so Generate stays disabled until one is picked. No region drill in v1.

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);
  // settled is the promise of a stateful read's settled value: a failed slot rejects with its cause, as the raw read did.
  const settled = (slot) => slot.done.then((s) => (s.state === 'failed' ? Promise.reject(s.cause ?? new Error(s.error)) : s.value));

  // The kinds the career raster's Go entry point takes: presence (the pooled sidecar positions, the
  // match side's presence kind), the three event kinds, and kd (the signed kills-minus-deaths raster
  // the career path combines), then the grenade throw and detonation kinds from the shared registry
  // (lib/heatkinds.js, pinned to Go's grenadeHeatmapKinds).
  const KIND_GROUPS = [
    { label: S.heatmaps.kindOverview, kinds: ['presence', 'kills', 'deaths', 'damage', 'kd'] },
    { label: S.heatmaps.kindGrenadeThrown, kinds: HEAT_GRENADE_THROW_KINDS },
    { label: S.heatmaps.kindGrenadeDetonation, kinds: HEAT_GRENADE_DET_KINDS },
  ];

  // The map names the profile's own map control lists (the same source as the scope's map).
  let maps = $state([]);
  let mapPick = $state('all');
  $effect(() =>
    whileCurrent((isCurrent) => {
      progressive({ isCurrent }).add('maps', () => settled(spectra.stateful.listMapNames()), {
        apply: (names) => (maps = names || []),
        fail: (e, slot) => spectra.report(slot.cause),
      });
    }),
  );

  // 'all' is the unpicked state: the card gets no map and Generate is blocked.
  const map = $derived(mapPick === 'all' ? '' : mapPick);
  const blockedHint = $derived(map ? '' : S.profiles.careerHeatmapNeedsMap);
  // The viewstate key carries the map, so a raster drawn on one map never restores under another.
  const key = $derived(`profile:${steamId}:positioning:${map}`);
  const generate = (kind, filter) => settled(spectra.stateful.getCareerHeatmap(steamId, 'all', map, 'all', kind, filter));

  // The zone overlay's stored values for this player: the career zone K/D and share, pooled over
  // the player's matches, one row per map and zone (dim = 'map|zone'). The radar shows the
  // selected map's zones only, so the card gets the rows of that map, keyed by zone name.
  // The pair is two slots: the overlay draws once both have landed (the card has no zones until then).
  let zoneRaw = $state({ kd: null, share: null });
  const zoneReads = $derived(zoneRaw.kd && zoneRaw.share && map ? { kd: zoneForMap(zoneRaw.kd, map), share: zoneForMap(zoneRaw.share, map) } : null);
  $effect(() =>
    whileCurrent((isCurrent) => {
      zoneRaw = { kd: null, share: null };
      if (steamId == null) return;
      const slots = progressive({ isCurrent });
      slots.add('zone-kd', () => readDimUnitAsReady(spectra, 'career_zone_kd'), {
        apply: (kd) => (zoneRaw = { ...zoneRaw, kd }),
        fail: (e, slot) => spectra.report(slot.cause),
      });
      slots.add('zone-share', () => readDimUnitAsReady(spectra, 'career_zone_share'), {
        apply: (share) => (zoneRaw = { ...zoneRaw, share }),
        fail: (e, slot) => spectra.report(slot.cause),
      });
    }),
  );
</script>

<!-- T53: the map select is the first field of the card's control group (Profile only). -->
{#snippet mapSelect()}
  <div class="heat-field">
    <label class="field-label" for="prof-pos-map">{S.profiles.careerHeatmapMapLabel}</label>
    <select class="input" id="prof-pos-map" bind:value={mapPick}>
      <option value="all">{S.profiles.careerHeatmapMapPick}</option>
      {#each maps as name (name)}
        <option value={name}>{name}</option>
      {/each}
    </select>
  </div>
{/snippet}

<div class="prof-positioning">
  <h2>{S.profiles.positioningHeading}</h2>
  <HeatmapCard
    {spectra}
    {map}
    registryKey={key}
    {zoneReads}
    zoneSubject={steamId}
    zoneOverlay={true}
    {generate}
    showMap={!!map}
    showTeam={false}
    showPlayer={false}
    kindGroups={KIND_GROUPS}
    defaultKind="kills"
    {blockedHint}
    extraControls={mapSelect}
    reserveRadar={true}
  />
</div>
