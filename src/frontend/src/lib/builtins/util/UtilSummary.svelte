<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam } from 'spectra/helpers';
  import { readFrameBase, teamClass, readUnit, cellValue, matchPres, STATE_WORD, MetricTd } from 'spectra/helpers';

  // M8 utility summary: one row per player (the match's human roster), the grenades each player threw,
  // what each one achieved, and the utility value each one still held at death. Every number is a stored
  // metric; this panel only orders, groups, formats and labels them. The team footer shows the stored
  // team_* values and sums nothing. Best marks are an ordering fact: the highest stored value per column,
  // or the lowest where the column is lower-is-better (the unused-at-death columns, DESIGN 4.7).
  let { spectra, context, back = '' } = $props();

  const THROWN = [
    { metric: 'flashes_thrown', label: S.utility.sumFlashesThrown, format: 'int' },
    { metric: 'smokes_thrown', label: S.utility.sumSmokesThrown, format: 'int' },
    { metric: 'he_thrown', label: S.utility.sumHeThrown, format: 'int' },
    { metric: 'molotovs_thrown', label: S.utility.sumMolotovsThrown, format: 'int' },
    { metric: 'decoys_thrown', label: S.utility.sumDecoysThrown, format: 'int' },
  ];
  const EFFECT = [
    { metric: 'flash_success_rate', label: S.utility.sumFlashSuccess, format: 'percent' },
    { metric: 'enemies_blinded_per_flash', label: S.utility.sumBlindedPerFlash, format: 'float2' },
    { metric: 'enemy_blind_time_per_flash', label: S.utility.sumBlindTimePerFlash, format: 'float2' },
    { metric: 'blind_kills', label: S.utility.sumBlindKills, format: 'int' },
    { metric: 'flash_assists', label: S.utility.sumFlashAssists, format: 'int' },
    { metric: 'utility_damage_per_round', label: S.utility.sumUtilDmgPerRound, format: 'float1' },
    { metric: 'he_damage_per_he', label: S.utility.sumHeDmgPerHe, format: 'float1' },
  ];
  const WASTE = [
    { metric: 'unused_smoke_at_death', label: S.utility.sumUnusedSmoke, format: 'currency' },
    { metric: 'unused_he_at_death', label: S.utility.sumUnusedHe, format: 'currency' },
    { metric: 'unused_molotov_at_death', label: S.utility.sumUnusedMolotov, format: 'currency' },
    { metric: 'unused_incendiary_at_death', label: S.utility.sumUnusedIncendiary, format: 'currency' },
    { metric: 'unused_decoy_at_death', label: S.utility.sumUnusedDecoy, format: 'currency' },
    { metric: 'unused_utility_at_death', label: S.utility.sumUnusedUtility, format: 'currency' },
  ];
  const GROUPS = [
    { label: S.utility.sumGroupThrown, cols: THROWN },
    { label: S.utility.sumGroupEffect, cols: EFFECT },
    { label: S.utility.sumGroupWaste, cols: WASTE },
  ];
  const COLUMNS = GROUPS.flatMap((g) => g.cols);
  // The team_* metric behind each column's footer, keyed by the column's metric. Columns with no team
  // metric leave their footer cell empty.
  const TEAM_FOOT = {
    smokes_thrown: 'team_smokes_thrown',
    he_thrown: 'team_he_thrown',
    molotovs_thrown: 'team_molotovs_thrown',
    decoys_thrown: 'team_decoys_thrown',
    flash_assists: 'team_flash_assists',
    utility_damage_per_round: 'team_utility_damage_per_round',
  };
  // The unused-at-death columns are lower-is-better (DESIGN 4.7: "Unused utility value at death ... Lower").
  const LOWER_IS_BETTER = new Set(WASTE.map((c) => c.metric));
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);

  async function load(matchId) {
    if (matchId == null) return null;
    const names = [...COLUMNS.map((c) => c.metric), ...Object.values(TEAM_FOOT)];
    const [roster, teamRows, switchRows, ...units] = await Promise.all([
      ...readFrameBase(spectra),
      ...names.map((n) => readUnit(spectra, n)),
    ]);
    const byMetric = new Map(names.map((n, i) => [n, units[i]]));
    const players = rosterOf(roster.rows).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
    // The team rows: CT then T, then anyone with no side; within a side, by name.
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    return {
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      players,
      byMetric,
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

  // The best value per column: the highest stored value, or the lowest where the column is
  // lower-is-better. A tie marks every tied row.
  const bestByMetric = $derived.by(() => {
    const out = new Map();
    if (!data) return out;
    for (const c of COLUMNS) {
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

  // A metric header's tooltip: its formula (the catalog's doc, else the metric name), plus the engine's error.
  function headerTitle(metric) {
    const u = data.byMetric.get(metric);
    return (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }

  // The footer for one team key ('ct' or 't', the team that finished on that side): the stored team
  // value per column, or a dash where none is stored. Nothing is summed here.
  const teamKeys = [
    { key: 'ct', label: () => data.teams.ct },
    { key: 't', label: () => data.teams.t },
  ];

  // The team blocks (CT, T, no side) of the rows, each named by its team in a header row. The rows
  // arrive already in that order, so the blocks keep the table's sort.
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
</script>

<div class="table-scroll">
  {#if data}
    <table class="data-table freeze-first utility-summary">
      <thead>
        <tr>
          <th rowspan="2">{S.match.colName}</th>
          {#each GROUPS as g (g.label)}
            <th class="group-head" colspan={g.cols.length}>{g.label}</th>
          {/each}
        </tr>
        <tr>
          {#each COLUMNS as c (c.metric)}
            <th class="num" title={headerTitle(c.metric)}>{c.label}</th>
          {/each}
        </tr>
      </thead>
      {#each blocks as b (b.side)}
        <tbody class="team-block">
          <tr class="team-head">
            <th class={teamClass(b.side)} colspan={COLUMNS.length + 1} scope="colgroup">{headOf(b.side)}</th>
          </tr>
          {#each b.rows as p (p.steam)}
            {@const cls = teamClass(p.side)}
            <tr>
              <td class="name-cell {cls}">
                {#if isSteam(p.steam)}
                  <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={cls} />
                {:else}
                  {p.name}
                {/if}
              </td>
              {#each COLUMNS as c (c.metric)}
                {@const u = data.byMetric.get(c.metric)}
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
        {#each teamKeys as t (t.key)}
          <tr class="team-foot">
            <th colspan="1" scope="row">{t.label()}</th>
            {#each COLUMNS as c (c.metric)}
              {#if TEAM_FOOT[c.metric]}
                {@const tu = data.byMetric.get(TEAM_FOOT[c.metric])}
                <MetricTd
                  pres={matchPres(tu, t.key)}
                  format={(v) => fmtMetric(v, c.format)}
                  words={STATE_WORD}
                  title={tu.error}
                />
              {:else}
                <td></td>
              {/if}
            {/each}
          </tr>
        {/each}
      </tfoot>
    </table>
  {/if}
</div>

<style>
  .utility-summary tr.team-head th {
    text-align: left;
    font-weight: 600;
    padding-top: 0.6rem;
  }
  .utility-summary .group-head {
    text-align: center;
  }
  .utility-summary tfoot th,
  .utility-summary tfoot td {
    border-top: 1px solid var(--border, currentColor);
  }
  .utility-summary td.best {
    position: relative;
    padding-right: 1.1rem;
  }
  /* The best-in-column dot: 6 px, at the cell's right edge, not a border (as the Match scoreboard). */
  .utility-summary td.best::after {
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
