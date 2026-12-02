<script>
  import { teamNameOf } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { bestMarks, isBestMark } from 'spectra/helpers';
  import { teamBlocks } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, progressive, S, fmtMetric, isSteam } from 'spectra/helpers';
  import { SQL_ROSTER, SQL_TEAMS, teamClass, unitAsReady, cellValue, matchPres, STATE_WORD, MetricTd } from 'spectra/helpers';

  // M8 utility summary: one column per player (the match's human roster), one row per metric: the grenades
  // each player threw, what each one achieved, and the utility value each one still held at death. Every
  // number is a stored metric; this panel only orders, groups, formats and labels them. Best marks are an
  // ordering fact: the highest stored value per metric row, or the lowest where the row is lower-is-better
  // (the unused-at-death totals, DESIGN 4.7; the waste rows are match item totals, CR3-050). Every row is a
  // per-player metric, so there are no team footer rows.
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
    { metric: 'match_he_damage_per_he', label: S.utility.sumHeDmgPerHe, format: 'float1' },
    { metric: 'match_util_dmg', label: S.utility.sumUtilDmgDealt, format: 'int' },
    { metric: 'match_util_flash_ms', label: S.utility.sumBlindTimeMs, format: 'int' },
    { metric: 'match_flashed_times', label: S.utility.sumTimesFlashed, format: 'int' },
    { metric: 'team_flashes', label: S.utility.sumTeammatesBlinded, format: 'int' },
    { metric: 'team_flash_time', label: S.utility.sumTeammateBlindTimeMs, format: 'int' },
  ];
  const WASTE = [
    { metric: 'match_unused_smoke_total', label: S.utility.sumUnusedSmoke, format: 'currency' },
    { metric: 'match_unused_he_total', label: S.utility.sumUnusedHe, format: 'currency' },
    { metric: 'match_unused_molotov_total', label: S.utility.sumUnusedMolotov, format: 'currency' },
    { metric: 'match_unused_incendiary_total', label: S.utility.sumUnusedIncendiary, format: 'currency' },
    { metric: 'match_unused_decoy_total', label: S.utility.sumUnusedDecoy, format: 'currency' },
    { metric: 'match_unused_utility_total', label: S.utility.sumUnusedUtility, format: 'currency' },
  ];
  const GROUPS = [
    { label: S.utility.sumGroupThrown, cols: THROWN },
    { label: S.utility.sumGroupEffect, cols: EFFECT },
    { label: S.utility.sumGroupWaste, cols: WASTE },
  ];
  const ROWS = GROUPS.flatMap((g) => g.cols);
  // The unused-at-death rows are lower-is-better (DESIGN 4.7: "Unused utility value at death ... Lower"), and so
  // are the count of times a player was flashed and the teammate blinds and blind time a player's flashes caused.
  const LOWER_IS_BETTER = new Set([...WASTE.map((c) => c.metric), 'match_flashed_times', 'team_flashes', 'team_flash_time']);
  const SIDE_RANK = { ct: 0, t: 1 };

  // The reads, each its own slot: the roster and the team names, and one unit per metric row. The table draws at
  // once: a player column and a metric cell fill in as their reads arrive, and a row's label is there from the start.
  let roster = $state(null);
  let teams = $state(null);
  let byMetric = $state(new Map());

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      roster = null;
      teams = null;
      byMetric = new Map();
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      const failed = (_, slot) => spectra.report(slot.cause);
      reads.add('teams', () => spectra.queryAsReady(SQL_TEAMS), { apply: (r) => (teams = r.rows), fail: failed });
      reads.add('roster', () => spectra.queryAsReady(SQL_ROSTER), { apply: (r) => (roster = r.rows), fail: failed });
      for (const n of ROWS.map((c) => c.metric)) {
        reads.add(n, () => unitAsReady(spectra, n), { apply: (u) => (byMetric = new Map(byMetric).set(n, u)) });
      }
    }),
  );

  // The player columns: CT then T, then anyone with no side; within a side, by name. Empty until the roster arrives.
  const players = $derived.by(() => {
    if (!roster) return [];
    const list = rosterOf(roster).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
    // The player columns: CT then T, then anyone with no side; within a side, by name.
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    list.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    return list;
  });
  const teamNames = $derived(teams && roster ? namesOf(teams, rosterOf(roster)) : null);
  // The best value per metric row: the highest stored value, or the lowest where the row is
  // lower-is-better. A tie marks every tied player.
  const bestByMetric = $derived(bestMarks(ROWS.map((c) => c.metric), players, (m) => byMetric.get(m), LOWER_IS_BETTER));
  const isBest = (metric, steam) => isBestMark(bestByMetric, metric, byMetric.get(metric), steam);

  // A metric row's tooltip: its formula (the catalog's doc, else the metric name), plus the engine's error.
  function headerTitle(metric) {
    const u = byMetric.get(metric);
    return u ? (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '') : metric;
  }

  // The player columns grouped by team (CT, T, no side), each block named by its team in a header row.
  // The players arrive already in that order, so the blocks keep the table's sort.
  const blocks = $derived(teamBlocks(players));
  const headOf = (side) => (teamNames ? teamNameOf(teamNames, side, S.match.rosterOther) : '');
  const flatPlayers = $derived(blocks.flatMap((b) => b.rows));
</script>

<div class="table-scroll">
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
            {@const u = byMetric.get(c.metric)}
            <tr>
              <th scope="row" class="metric-label" title={headerTitle(c.metric)}>{c.label}</th>
              {#each flatPlayers as p (p.steam)}
                <MetricTd
                  pres={matchPres(u, p.steam)}
                  format={(v) => fmtMetric(v, c.format)}
                  words={STATE_WORD}
                  title={u?.error || (isBest(c.metric, p.steam) ? S.match.scoreBest : '')}
                  cls={isBest(c.metric, p.steam) ? 'best' : ''}
                />
              {/each}
            </tr>
          {/each}
        </tbody>
      {/each}
    </table>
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
    background: var(--success);
  }
</style>
