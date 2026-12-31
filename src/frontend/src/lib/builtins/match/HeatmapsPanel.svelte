<script>
  import { loadThen, whileCurrent, listedPlayers, teamNames, HeatmapScope } from 'spectra/helpers';
  import { settledValue, readDimUnitAsReady } from 'spectra/helpers';

  // The Heatmaps tab: the match's heatmap card. This host reads the match (map, the whole
  // scoreboard, rounds, players) and hands it to the shared heatmap scope, which holds the
  // controls, the raster, the radar and the drill. `players` stays humans-only for the Player
  // picker; `roster` is the whole scoreboard (bots included) for the team filter's membership.
  let { spectra, context } = $props();
  const id = $derived(context.matchId);

  let players = $state([]);
  let roster = $state([]);
  let rounds = $state([]);
  let roundScores = $state([]);
  let map = $state('');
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
</script>

<HeatmapScope
  {spectra}
  scope={{ kind: 'match', matchId: id, map }}
  {players}
  {roster}
  {rounds}
  {roundScores}
  {teamLabels}
  loaded={matchLoaded}
/>
