<script>
  // The Positioning tab's Zones panel (match-zones): the match's ZONES as the subject. The host
  // reads the match (map, the whole scoreboard, rounds, players) and hands it to the shared zones
  // scope (components/ZonesScope.svelte), which holds the controls, the figures and the radar. The
  // figures are read server-side (GetZoneValues) and only on Generate; a set write marks them stale.
  // `players` stays humans-only for the Player picker; `roster` is the whole scoreboard (bots
  // included) for the team filter's membership. Labels and figures move together (the zone set).
  import { loadThen, whileCurrent, listedPlayers, teamNames, settledValue, readDimUnitAsReady, ZonesScope } from 'spectra/helpers';

  let { spectra, context } = $props();
  const matchId = $derived(context.matchId);

  let map = $state('');
  let players = $state([]);
  let roster = $state([]);
  let rounds = $state([]);
  let roundScores = $state([]);
  const teamLabels = $derived(teamNames({ players }));
  $effect(() =>
    whileCurrent((isCurrent) => {
      const id = context.matchId;
      map = '';
      players = [];
      roster = [];
      rounds = [];
      roundScores = [];
      if (id == null) return;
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
        },
        (e) => spectra.report(e),
      );
    }),
  );
</script>

{#if matchId != null}
  <ZonesScope {spectra} scope={{ kind: 'match', matchId, map }} {players} {roster} {rounds} {roundScores} {teamLabels} />
{/if}
