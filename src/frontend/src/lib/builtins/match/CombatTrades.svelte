<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam } from 'spectra/helpers';
  import { readFrameBase, teamClass, readUnit, cellValue, matchPres, STATE_WORD, MetricTd } from 'spectra/helpers';

  // Combat · Trades (M7, DESIGN 6.9). One row per player (the match's human roster): the trade
  // opportunities, trade kills, trade success rate, trade attempt rate, traded deaths and traded-death
  // rate. Every number is a stored match-scope metric; this panel only orders, groups, formats and labels
  // them. The team footer shows the stored team_trade_rate and sums nothing; the other columns have no
  // stored team value, so their footer cells stay empty. Best marks are an ordering fact, the highest
  // stored value, and only on the columns whose DESIGN 4.4 direction is higher-is-better (trade kills and
  // trade success rate). The other columns have no favourable direction, so they carry no mark.
  let { spectra, context, back = '' } = $props();

  const COLUMNS = [
    { metric: 'match_trade_opps', label: S.combat.thTradeOpps, format: 'int' },
    { metric: 'trade_kills', label: S.combat.thTradeKills, format: 'int' },
    { metric: 'trade_rate', label: S.combat.thTradeRate, format: 'percent' },
    { metric: 'trade_attempt_rate', label: S.combat.thTradeAttemptRate, format: 'percent' },
    { metric: 'traded_deaths', label: S.combat.thTradedDeaths, format: 'int' },
    { metric: 'trade_rate_deaths', label: S.combat.thTradedDeathRate, format: 'percent' },
  ];
  // The columns whose DESIGN 4.4 direction is Higher: only these carry a best mark.
  const HIGHER_IS_BETTER = new Set(['trade_kills', 'trade_rate']);
  // The team_* metric behind each column's footer. Columns with no team metric leave their footer cell empty.
  const TEAM_FOOT = { trade_rate: 'team_trade_rate' };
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
    // The rows: CT, then T, then anyone with no side; within a side, by name.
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

  // The best value per higher-is-better column: the highest stored value. A tie marks every tied row.
  const bestByMetric = $derived.by(() => {
    const out = new Map();
    if (!data) return out;
    for (const c of COLUMNS) {
      if (!HIGHER_IS_BETTER.has(c.metric)) continue;
      const u = data.byMetric.get(c.metric);
      const vals = data.players.map((p) => cellValue(u, p.steam)).filter((v) => Number.isFinite(v));
      if (vals.length) out.set(c.metric, Math.max(...vals));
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

  // The footer for one team key ('ct' or 't'): the stored team value per column, or an empty cell.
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

<div class="comb-sec">
  <h2>{S.combat.tradesHeading}</h2>
  <div class="table-scroll">
    {#if data}
      <table class="data-table freeze-first trades-table">
        <thead>
          <tr>
            <th scope="col">{S.match.colName}</th>
            {#each COLUMNS as c (c.metric)}
              <th scope="col" class="num" title={headerTitle(c.metric)}>{c.label}</th>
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
                  {@const best = isBest(c.metric, p.steam)}
                  <MetricTd
                    pres={matchPres(u, p.steam)}
                    format={(v) => fmtMetric(v, c.format)}
                    words={STATE_WORD}
                    title={u.error || (best ? S.match.scoreBest : '')}
                    cls={best ? 'best' : ''}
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
</div>

<style>
  .trades-table tr.team-head th {
    text-align: left;
    font-weight: 600;
    padding-top: 0.6rem;
  }
  .trades-table tfoot th,
  .trades-table tfoot td {
    border-top: 1px solid var(--border, currentColor);
  }
  .trades-table td.best {
    position: relative;
    padding-right: 1.1rem;
  }
  /* The best-in-column dot: 6 px, at the cell's right edge, not a border (as the Match scoreboard). */
  .trades-table td.best::after {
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
