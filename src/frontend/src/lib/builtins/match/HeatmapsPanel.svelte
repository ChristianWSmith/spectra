<script>
  import { loadThen, whileCurrent, runWork, listedPlayers, teamNames, matchKey, HeatmapCard } from 'spectra/helpers';
  import { settledValue, readDimUnitAsReady } from 'spectra/helpers';

  // The Heatmaps tab: the match's heatmap card. This wrapper reads the match
  // (map, roster, rounds, players), supplies the fetch
  // (getHeatmap, or the signed kd raster on its own Go entry point getHeatmapKD)
  // and the region drill's event list. The card (components/HeatmapCard.svelte)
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
  let roundScores = $state([]);
  let map = $state('');
  // The map the radar draws: the select's value. The select is hidden (owner decision, a hack):
  // it stays in the DOM, set to the match's map, and still drives the radar if it is ever shown.
  let mapPick = $state('');
  $effect(() => {
    mapPick = map;
  });
  let matchLoaded = $state(false);
  // The team names the selector shows: the roster's own names, else the neutral Team 1 / Team 2.
  const teamLabels = $derived(teamNames({ players }));

  $effect(() =>
    whileCurrent((isCurrent) => {
      loadThen(
        isCurrent,
        Promise.all([
          settledValue(spectra.stateful.getMatch(id)),
          settledValue(spectra.stateful.getScoreboard(id, 'match_kills', true)),
          settledValue(spectra.stateful.getRounds(id)),
          readDimUnitAsReady(spectra, 'match_round_score'),
        ]),
        ([m, sb, rs, scores]) => {
          map = (m && m.map) || '';
          roundScores = (scores && scores.rows) || [];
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
  const generate = (kind, filter, def) =>
    runWork(
      'heatmap',
      settledValue(
        def
          ? spectra.stateful.getUserHeatmap({ kind: 'match', matchId: id }, def, filter)
          : kind === 'kd'
            ? spectra.stateful.getHeatmapKD(id, filter)
            : spectra.stateful.getHeatmap(id, kind, filter),
      ),
    );

  // Region drill: a drag or click lists the region's events in the full-screen popup
  // (listScope: GetMatchHeatmapEvents for this match), the same as Maps and Profile. Rows in the
  // popup open the replay at that tick; the click itself does not navigate.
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
  {roundScores}
  {teamLabels}
  loaded={matchLoaded}
  {generate}
  listScope={{ kind: 'match', matchId: id }}
  showMap={true}
/>
