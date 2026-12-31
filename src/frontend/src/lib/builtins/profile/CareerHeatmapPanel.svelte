<script>
  // Positioning (builtin profile-positioning): the context's player's career heatmap on ONE map.
  // The composition is the shared heatmap scope; the panel owns only its map control (the profile
  // scope does not reach it). The map is required, so Generate waits until one is picked, and the
  // card's region drill lists the picked map's events.
  import { reportSlot, settledValue, HeatmapScope, HeatMapPicker, progressive, whileCurrent } from 'spectra/helpers';

  let { spectra, context } = $props();
  const steamId = $derived(context.steamId);

  // The map names the profile's own map control lists (the same source as the scope's map).
  let maps = $state([]);
  // 'all' is the unpicked state: the scope has no map and the card's Generate waits.
  let mapPick = $state('all');
  const map = $derived(mapPick === 'all' ? '' : mapPick);
  $effect(() =>
    whileCurrent((isCurrent) => {
      progressive({ isCurrent }).add('maps', () => settledValue(spectra.stateful.listMapNames()), {
        apply: (names) => (maps = names || []),
        fail: reportSlot(spectra),
      });
    }),
  );
</script>

{#snippet mapSelect()}
  <HeatMapPicker id="prof-pos-map" bind:value={mapPick} {maps} />
{/snippet}

<div class="prof-positioning">
  <HeatmapScope {spectra} scope={{ kind: 'career', steamId, map }} extraControls={mapSelect} />
</div>
