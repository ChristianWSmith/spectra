<script>
  // The Positioning tab's Zones panel (profile-zones): the player's CAREER zones as the subject,
  // one map's active zone set drawn on a radar, each zone carrying this player's career figure.
  // The composition is the shared zones scope (components/ZonesScope.svelte). The panel owns only
  // its map control, remembered under the player (the pick record): a remount reopens on the map
  // the user left, and the scope's key carries the map, so a map change applies that map's record.
  import { ZonesScope, HeatMapPicker, seed, remember, loadThen, whileCurrent, settledValue } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  const pickKey = $derived(steamId ? `profile-zones-pick-${steamId}` : '');
  const pickInit = () => ({ ...seed(pickKey, { mapPick: 'all' }), key: pickKey });
  const pickSeed = pickInit();
  let mapPick = $state(pickSeed.mapPick);
  // 'all' is the unpicked state: the scope has no map, so the panel waits for one.
  const map = $derived(mapPick === 'all' ? '' : mapPick);
  let pickLastKey = pickSeed.key;
  $effect(() => {
    const k = pickKey;
    const snap = { mapPick };
    if (k !== pickLastKey) {
      pickLastKey = k;
      mapPick = seed(k, { mapPick: 'all' }).mapPick;
      return;
    }
    remember(k, snap);
  });

  // The map names the picker lists (the same source as the career heatmap's).
  let maps = $state([]);
  $effect(() =>
    whileCurrent((isCurrent) => {
      loadThen(
        isCurrent,
        settledValue(spectra.stateful.listMapNames()),
        (names) => (maps = names || []),
        (e) => spectra.report(e),
      );
    }),
  );
</script>

{#snippet mapSelect()}
  <HeatMapPicker id="zone-map" bind:value={mapPick} {maps} />
{/snippet}

<ZonesScope {spectra} scope={{ kind: 'career', steamId, map }} extraControls={mapSelect} />
