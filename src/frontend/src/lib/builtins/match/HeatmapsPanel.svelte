<script>
  import { matchTab, openReplay, loadThen, whileCurrent, progressive, readDimUnitAsReady, runWork, listedPlayers, teamNames, matchKey, HeatmapCard } from 'spectra/helpers';
  // settled is the promise of a stateful read's settled value: a failed slot rejects with its cause, as the raw read did.
  const settled = (slot) => slot.done.then((s) => (s.state === 'failed' ? Promise.reject(s.cause ?? new Error(s.error)) : s.value));

  // The Heatmaps tab: the match's heatmap card. This wrapper reads the match
  // (map, roster, rounds, players) and the stored zone values, supplies the fetch
  // (getHeatmap, or the signed kd raster on its own Go entry point getHeatmapKD)
  // and the region drill's navigation. The card (components/HeatmapCard.svelte)
  // holds the controls, the raster, the radar and the drill. It reads its match
  // from the read-only `context` the Heatmaps builtin passes down (`matchId`), and
  // navigates through the read API, so the panel mounts nothing else.
  let { spectra, context } = $props();
  const id = $derived(context.matchId);
  // The viewstate key the card's controls and raster restore under: the match id
  // is in it, so match A's heatmap never seeds into match B.
  const heatKey = $derived(matchKey('heatmaps', id));

  let players = $state([]);
  // The whole scoreboard (bots included): the team filter's membership.
  // `players` stays humans-only for the Player picker.
  let roster = $state([]);
  let rounds = $state([]);
  let map = $state('');
  // The map the radar draws: the select's value. The select is hidden (owner decision, a hack):
  // it stays in the DOM, set to the match's map, and still drives the radar if it is ever shown.
  let mapPick = $state('');
  $effect(() => {
    mapPick = map;
  });
  let matchLoaded = $state(false);
  // The zone table's stored values (per player, dim = zone): the K/D and the share of the zone's events.
  let zoneReads = $state(null);
  // The team names the selector shows: the roster's own names, else the neutral Team 1 / Team 2.
  const teamLabels = $derived(teamNames({ players }));

  // The zone reads are progressive slots (untracked, so the tab is not held): the card's zone overlay is
  // drawn once both have arrived; until then the card draws without it.
  $effect(() =>
    whileCurrent((isCurrent) => {
      if (id == null) return;
      zoneReads = null;
      const reads = progressive({ isCurrent });
      const units = {};
      const settle = () => {
        if (units.kd && units.share) zoneReads = { kd: units.kd, share: units.share };
      };
      reads.add('zone-kd', () => readDimUnitAsReady(spectra, 'match_zone_kd'), { apply: (u) => ((units.kd = u), settle()) });
      reads.add('zone-share', () => readDimUnitAsReady(spectra, 'match_zone_share'), { apply: (u) => ((units.share = u), settle()) });
    }),
  );

  $effect(() =>
    whileCurrent((isCurrent) => {
      loadThen(
        isCurrent,
        Promise.all([settled(spectra.stateful.getMatch(id)), settled(spectra.stateful.getScoreboard(id, 'match_kills', true)), settled(spectra.stateful.getRounds(id))]),
        ([m, sb, rs]) => {
          map = (m && m.map) || '';
          players = listedPlayers(sb) || [];
          roster = Array.isArray(sb) ? sb : [];
          rounds = rs || [];
          matchLoaded = true;
        },
        (e) => spectra.report(e),
      );
    }),
  );

  // The generate run's fetch. The signed kd raster has its own Go entry point
  // (heatmap.go GetHeatmapKD), called on the binding directly; every other kind
  // shares getHeatmap. One runWork around the whole fetch marks the heatmap source
  // busy on EITHER path (lib/workstate.svelte.js).
  const generate = (kind, filter) =>
    runWork('heatmap', settled(kind === 'kd' ? spectra.stateful.getHeatmapKD(id, filter) : spectra.stateful.getHeatmap(id, kind, filter)));

  // Region drill: the card hands over the applied bbox and the arrival filter (the raster's
  // generating settings mirrored, plus the kd endpoint); this opens the canonical event browser
  // (Replay's landmark feed) scoped to that region, back to this tab. The ACCEPTED EXCEPTION to
  // "outside-replay buttons seek, never filter" is documented in lib/replay/landmarks.js.
  function onRegion(bbox, value, source, filter) {
    openReplay(spectra, id, { filter: { ...filter, bbox }, back: matchTab(id, 'heatmaps') });
  }
</script>

<!-- The map select, hidden: the DOM keeps it, its value is the match's map (mapPick), and the card's radar reads it. -->
{#snippet mapSelect()}
  <div class="heat-field" hidden>
    <select class="input" id="heat-match-map" bind:value={mapPick} tabindex="-1" aria-hidden="true">
      <option value={mapPick}>{mapPick}</option>
    </select>
  </div>
{/snippet}

<HeatmapCard
  {spectra}
  map={mapPick}
  registryKey={heatKey}
  extraControls={mapSelect}
  {players}
  {roster}
  {rounds}
  {teamLabels}
  {zoneReads}
  loaded={matchLoaded}
  {generate}
  {onRegion}
  showMap={true}
  zoneOverlay={true}
/>
