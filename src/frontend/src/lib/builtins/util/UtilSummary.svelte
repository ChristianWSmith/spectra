<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam } from 'spectra/helpers';
  import { readFrameBase, teamClass, readUnit, cellValue, cellText, matchPres, STATE_WORD, MetricTd } from 'spectra/helpers';

  // M8 utility summary: one column per player (the match's human roster), one row per metric: the grenades
  // each player threw, what each one achieved, and the utility value each one still held at death. Every
  // number is a stored metric; this panel only orders, groups, formats and labels them. Best marks are an
  // ordering fact: the highest stored value per metric row, or the lowest where the row is lower-is-better
  // (the unused-at-death rows, DESIGN 4.7; the waste columns are match item totals, CR3-050, and the per-death
  // values sit beside them). The team footer shows the stored team values (ADR, utility damage per round, and the team's grenade counts) only.
  let { spectra, context, back = '' } = $props();

  const THROWN = [
    { metric: 'match_flashes_thrown', label: S.utility.sumFlashesThrown, format: 'int' },
    { metric: 'match_smokes_thrown', label: S.utility.sumSmokesThrown, format: 'int' },
    { metric: 'match_he_thrown', label: S.utility.sumHeThrown, format: 'int' },
    { metric: 'match_molotovs_thrown', label: S.utility.sumMolotovsThrown, format: 'int' },
    { metric: 'match_decoys_thrown', label: S.utility.sumDecoysThrown, format: 'int' },
    { metric: 'match_util_nades', label: S.utility.sumGrenadesThrown, format: 'int' },
  ];
  const EFFECT = [
    { metric: 'match_flash_success_rate', label: S.utility.sumFlashSuccess, format: 'percent' },
    { metric: 'match_enemies_blinded_per_flash', label: S.utility.sumBlindedPerFlash, format: 'float2' },
    { metric: 'match_enemy_blind_time_per_flash', label: S.utility.sumBlindTimePerFlash, format: 'float2' },
    { metric: 'match_blind_kills', label: S.utility.sumBlindKills, format: 'int' },
    { metric: 'match_flash_assists', label: S.utility.sumFlashAssists, format: 'int' },
    { metric: 'match_utility_damage_per_round', label: S.utility.sumUtilDmgPerRound, format: 'float1' },
    { metric: 'match_he_damage_per_he', label: S.utility.sumHeDmgPerHe, format: 'float1' },
    { metric: 'match_util_dmg', label: S.utility.sumUtilDmgDealt, format: 'int' },
    { metric: 'match_util_flash_ms', label: S.utility.sumBlindTimeMs, format: 'int' },
    { metric: 'match_flashed_times', label: S.utility.sumTimesFlashed, format: 'int' },
  ];
  const WASTE = [
    { metric: 'match_unused_smoke_total', label: S.utility.sumUnusedSmoke, format: 'currency' },
    { metric: 'match_unused_he_total', label: S.utility.sumUnusedHe, format: 'currency' },
    { metric: 'match_unused_molotov_total', label: S.utility.sumUnusedMolotov, format: 'currency' },
    { metric: 'match_unused_incendiary_total', label: S.utility.sumUnusedIncendiary, format: 'currency' },
    { metric: 'match_unused_decoy_total', label: S.utility.sumUnusedDecoy, format: 'currency' },
    { metric: 'match_unused_utility_total', label: S.utility.sumUnusedUtility, format: 'currency' },
    { metric: 'match_unused_smoke_at_death', label: S.utility.sumUnusedSmokePerDeath, format: 'currency' },
    { metric: 'match_unused_he_at_death', label: S.utility.sumUnusedHePerDeath, format: 'currency' },
    { metric: 'match_unused_molotov_at_death', label: S.utility.sumUnusedMolotovPerDeath, format: 'currency' },
    { metric: 'match_unused_incendiary_at_death', label: S.utility.sumUnusedIncendiaryPerDeath, format: 'currency' },
    { metric: 'match_unused_decoy_at_death', label: S.utility.sumUnusedDecoyPerDeath, format: 'currency' },
    { metric: 'match_unused_utility_at_death', label: S.utility.sumUnusedUtilityPerDeath, format: 'currency' },
  ];
  // The team footer: the stored team values, one per team block (keyed by the team's final side).
  const TEAM_ROWS = [
    { metric: 'team_adr', label: S.utility.sumTeamAdr, format: 'float1' },
    { metric: 'team_utility_damage_per_round', label: S.utility.sumTeamUtilDmgPerRound, format: 'float1' },
    { metric: 'team_flashes', label: S.utility.sumTeamFlashes, format: 'int' },
    { metric: 'team_flash_time', label: S.utility.sumTeamFlashTime, format: 'int' },
    { metric: 'team_flash_assists', label: S.utility.sumTeamFlashAssists, format: 'int' },
    { metric: 'team_he_thrown', label: S.utility.sumTeamHeThrown, format: 'int' },
    { metric: 'team_smokes_thrown', label: S.utility.sumTeamSmokesThrown, format: 'int' },
    { metric: 'team_molotovs_thrown', label: S.utility.sumTeamMolotovsThrown, format: 'int' },
    { metric: 'team_decoys_thrown', label: S.utility.sumTeamDecoysThrown, format: 'int' },
  ];
  const GROUPS = [
    { label: S.utility.sumGroupThrown, cols: THROWN },
    { label: S.utility.sumGroupEffect, cols: EFFECT },
    { label: S.utility.sumGroupWaste, cols: WASTE },
  ];
  const ROWS = GROUPS.flatMap((g) => g.cols);
  // The unused-at-death rows are lower-is-better (DESIGN 4.7: "Unused utility value at death ... Lower"), and so
  // is the count of times a player was flashed.
  const LOWER_IS_BETTER = new Set([...WASTE.map((c) => c.metric), 'match_flashed_times']);
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);

  async function load(matchId) {
    if (matchId == null) return null;
    const names = ROWS.map((c) => c.metric);
    const [roster, teamRows, switchRows, ...units] = await Promise.all([
      ...readFrameBase(spectra),
      ...names.map((n) => readUnit(spectra, n)),
    ]);
    const byMetric = new Map(names.map((n, i) => [n, units[i]]));
    const teamUnits = await Promise.all(TEAM_ROWS.map((t) => readUnit(spectra, t.metric)));
    const players = rosterOf(roster.rows).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
    // The player columns: CT then T, then anyone with no side; within a side, by name.
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    return {
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      players,
      byMetric,
      teamUnits: new Map(TEAM_ROWS.map((t, i) => [t.metric, teamUnits[i]])),
    };
  }

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      spectra.loadThen(isCurrent, load(matchId), (d) => {
        data = d;
      });
    }),
  );

  // The best value per metric row: the highest stored value, or the lowest where the row is
  // lower-is-better. A tie marks every tied player.
  const bestByMetric = $derived.by(() => {
    const out = new Map();
    if (!data) return out;
    for (const c of ROWS) {
      const u = data.byMetric.get(c.metric);
      const vals = data.players.map((p) => cellValue(u, p.steam)).filter((v) => Number.isFinite(v));
      if (vals.length) out.set(c.metric, LOWER_IS_BETTER.has(c.metric) ? Math.min(...vals) : Math.max(...vals));
    }
    return out;
  });
  const isBest = (metric, steam) => {
    const best = bestByMetric.get(metric);
    return best !== undefined && cellValue(data.byMetric.get(metric), steam) === best;
  };

  // A metric row's tooltip: its formula (the catalog's doc, else the metric name), plus the engine's error.
  function headerTitle(metric) {
    const u = data.byMetric.get(metric);
    return (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }

  // The player columns grouped by team (CT, T, no side), each block named by its team in a header row.
  // The players arrive already in that order, so the blocks keep the table's sort.
  const TEAM_SIDES = ['ct', 't'];
  const blocks = $derived(
    data
      ? [...TEAM_SIDES, ''].map((side) => ({
          side,
          rows: data.players.filter((p) => (side === '' ? !TEAM_SIDES.includes(p.side) : p.side === side)),
        })).filter((b) => b.rows.length > 0)
      : [],
  );
  const headOf = (side) => (side === 'ct' ? data.teams.ct : side === 't' ? data.teams.t : S.match.rosterOther);
  const flatPlayers = $derived(blocks.flatMap((b) => b.rows));
</script>

<div class="table-scroll">
  {#if data}
    <table class="data-table freeze-first utility-summary">
      <thead>
        <tr>
          <th rowspan="2">{S.match.colName}</th>
          {#each blocks as b (b.side)}
            <th class={teamClass(b.side)} colspan={b.rows.length} scope="colgroup">{headOf(b.side)}</th>
          {/each}
        </tr>
        <tr>
          {#each flatPlayers as p (p.steam)}
            {@const cls = teamClass(p.side)}
            <th class="name-cell {cls}" scope="col">
              {#if isSteam(p.steam)}
                <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={cls} />
              {:else}
                {p.name}
              {/if}
            </th>
          {/each}
        </tr>
      </thead>
      {#each GROUPS as g (g.label)}
        <tbody>
          <tr class="group-head">
            <th colspan={flatPlayers.length + 1} scope="colgroup">{g.label}</th>
          </tr>
          {#each g.cols as c (c.metric)}
            {@const u = data.byMetric.get(c.metric)}
            <tr>
              <th scope="row" class="metric-label" title={headerTitle(c.metric)}>{c.label}</th>
              {#each flatPlayers as p (p.steam)}
                <MetricTd
                  pres={matchPres(u, p.steam)}
                  format={(v) => fmtMetric(v, c.format)}
                  words={STATE_WORD}
                  title={u.error || (isBest(c.metric, p.steam) ? S.match.scoreBest : '')}
                  cls={isBest(c.metric, p.steam) ? 'best' : ''}
                />
              {/each}
            </tr>
          {/each}
        </tbody>
      {/each}
      <tfoot>
        {#each TEAM_ROWS as t (t.metric)}
          {@const tu = data.teamUnits.get(t.metric)}
          <tr class="team-foot">
            <th scope="row" class="metric-label" title={tu.error || tu.doc || t.metric}>{t.label}</th>
            {#each blocks as b (b.side)}
              <td class="num" colspan={b.rows.length}>{b.side ? cellText(tu, b.side, t.format) : ''}</td>
            {/each}
          </tr>
        {/each}
      </tfoot>
    </table>
  {/if}
</div>

<style>
  .utility-summary .group-head th {
    text-align: left;
    font-weight: 600;
    padding-top: 0.6rem;
  }
  .utility-summary th.metric-label {
    text-align: left;
    font-weight: 400;
  }
  .utility-summary :global(td.best) {
    position: relative;
    padding-right: 1.1rem;
  }
  /* The best-in-row dot: 6 px, at the cell's right edge, not a border (as the Match scoreboard). */
  .utility-summary :global(td.best)::after {
    content: '';
    position: absolute;
    right: 0.35rem;
    top: 50%;
    width: 6px;
    height: 6px;
    margin-top: -3px;
    border-radius: 50%;
    background: var(--accent);
  }
</style>
