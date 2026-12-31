<script>
  // The heatmap scope: the one composition every heatmap built-in declares. A built-in
  // names its SCOPE and nothing else; the scope decides the viewstate key, the read
  // (the sideloaded statement for a kind that has one, else the scope's own raster
  // read for presence and comms), the region drill's list scope, the busy marker and
  // the filter set the card shows:
  //
  //   { kind: 'match', matchId, map }      the match card: team, player and round controls
  //   { kind: 'map', map }                 one map, pooled over every ready match
  //   { kind: 'career', steamId, map }     one player's career on one map (map '' = none picked)
  //
  // A pooled scope (map, career) shows no team, player or round controls, and reserves the
  // radar frame while no map is picked. This component is content only: it holds no tabs
  // and no sub-tabs. The match's roster, rounds and players are loaded by the host panel
  // and passed in (the match scope's membership, bots included, is the host's).
  import HeatmapCard from './HeatmapCard.svelte';
  import { matchKey, mapKey, playerKey } from '../viewstate.svelte.js';
  import { runWork } from '../workstate.svelte.js';
  import { settledValue } from '../helperdefs.js';

  let {
    spectra,
    scope,
    players = [],
    roster = [],
    rounds = [],
    roundScores = [],
    teamLabels = undefined,
    loaded = true,
    extraControls = null,
  } = $props();

  const isMatch = $derived(scope.kind === 'match');
  const map = $derived(scope.map || '');

  // The viewstate key: the scope's own builder, so one scope's record never restores under another.
  const registryKey = $derived(
    scope.kind === 'match'
      ? matchKey('heatmaps', scope.matchId)
      : scope.kind === 'map'
        ? mapKey('heatmaps', scope.map)
        : `${playerKey('positioning', scope.steamId)}:${map}`,
  );

  // The read scope: the user-kind statement reads it, and the drill lists the same population.
  const readScope = $derived(
    scope.kind === 'match'
      ? { kind: 'match', matchId: scope.matchId }
      : scope.kind === 'map'
        ? { kind: 'map', map: scope.map }
        : { kind: 'career', steamId: scope.steamId, window: 'all', map, side: 'all' },
  );
  // A career drill needs its map: with none picked the card lists nothing.
  const listScope = $derived(scope.kind === 'career' && !map ? null : readScope);

  // The presence and comms rasters (kinds with no statement) come from the scope's own read.
  function legacyRaster(kind, filter) {
    if (scope.kind === 'match') return spectra.stateful.getHeatmap(scope.matchId, kind, filter);
    if (scope.kind === 'map') return spectra.stateful.getMapHeatmap(scope.map, filter?.team || 'all', kind, filter || {});
    return spectra.stateful.getCareerHeatmap(scope.steamId, 'all', map, 'all', kind, filter);
  }

  // One generate for every heatmap built-in: a kind with a definition is read by its
  // statement, the rest by the scope's raster. Every run marks the heatmap source busy.
  const generate = (kind, filter, def) =>
    runWork(
      'heatmap',
      settledValue(def ? spectra.stateful.getUserHeatmap(readScope, def, filter || {}) : legacyRaster(kind, filter)),
    );
</script>

<HeatmapCard
  {spectra}
  {map}
  {registryKey}
  {players}
  {roster}
  {rounds}
  {roundScores}
  {teamLabels}
  {loaded}
  {generate}
  {listScope}
  showMap={isMatch || !!map}
  showTeam={isMatch}
  showPlayer={isMatch}
  showRoundRange={isMatch}
  defaultKind="kd"
  {extraControls}
  reserveRadar={!isMatch}
/>
