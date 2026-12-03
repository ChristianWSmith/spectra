<script>
  import { PendingDot } from 'spectra/helpers';
  import { teamNameOf } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { bestMarks, isBestMark } from 'spectra/helpers';
  import { teamBlocks } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, progressive, errText, unitAsReady, SQL_ROSTER, SQL_TEAMS, S, fmtMetric, isSteam } from 'spectra/helpers';
  import { metricCatalog, metricHeader } from 'spectra/helpers';
  import { teamClass, MetricTd, matchPres } from 'spectra/helpers';
  // Combat · Trades (M7, DESIGN 6.9). One row per player (the match's human roster): the trade
  // opportunities, trade kills, trade success rate, trade attempt rate, traded deaths, traded-death
  // rate and trade involvement per round. Every number is a stored match-scope metric; this panel only orders, groups, formats and labels
  // them. There is no team footer (CR-054). Best marks are an ordering fact, the highest stored value,
  // and only on the columns whose DESIGN 4.4 direction is higher-is-better (trade kills and trade success
  // rate). The other columns have no favourable direction, so they carry no mark.
  // The table draws at once: the roster and the team names, and each column's metric, fill in as they settle
  // (progressive). A cell not yet read is the pending marker.
  let { spectra, context, back = '' } = $props();
  // The metric catalog by name, read once per match: a header with no literal label reads the metric's own (metricHeader).
  let catalog = $state(null);
  const headerOf = (c) => (c.label != null ? c.label : catalog ? metricHeader(catalog.get(c.metric), c.metric) : '');
  const COLUMNS = [
    { metric: 'match_trade_opps', label: S.combat.thTradeOpps, format: 'int' },
    { metric: 'match_trade_kills', label: S.combat.thTradeKills, format: 'int' },
    { metric: 'match_trade_rate', label: null, format: 'percent' },
    { metric: 'match_trade_attempt_rate', label: null, format: 'percent' },
    { metric: 'match_traded_deaths', label: null, format: 'int' },
    { metric: 'match_trade_rate_deaths', label: S.combat.thTradedDeathRate, format: 'percent' },
    { metric: 'match_trade_involvement_per_round', label: S.combat.thTradeInvolvement, format: 'float2' },
  ];
  // The columns whose DESIGN 4.4 direction is Higher: only these carry a best mark.
  const HIGHER_IS_BETTER = new Set(['match_trade_kills', 'match_trade_rate']);
  const SIDE_RANK = { ct: 0, t: 1 };
  const PENDING = { kind: 'pending', label: S.profiles.p1PendingLabel };

  // The roster sorted for the table: CT, then T, then anyone with no side; within a side, by name.
  function sortedPlayers(rows) {
    const players = rosterOf(rows).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    return players;
  }

  // null until each piece lands: players (the roster's rows), teams (the names by side), byMetric (a unit per column).
  let players = $state(null);
  let teams = $state(null);
  let byMetric = $state(new Map());
  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      players = null;
      teams = null;
      byMetric = new Map();
      catalog = null;
      if (matchId == null) return;
      // One failure is one report to the frame (the panel's banner), however many of its reads fail.
      let reported = false;
      const report = (msg, slot) => {
        if (!isCurrent() || reported) return;
        reported = true;
        spectra.report(slot.cause);
      };
      const set = progressive({ isCurrent, errText });
      set.add('catalog', () => metricCatalog(spectra), { apply: (m) => (catalog = m) });
      const rosterP = spectra.queryAsReady(SQL_ROSTER);
      const teamsP = spectra.queryAsReady(SQL_TEAMS);
      const roster = set.add('roster', () => rosterP, { fail: report });
      set.add('teams', () => teamsP, { fail: report });
      set.add('players', (ros) => sortedPlayers(ros.rows), { after: roster, apply: (p) => (players = p), fail: report });
      set.add('names', (ros) => teamsP.then((t) => namesOf(t.rows, rosterOf(ros.rows))), {
        after: roster,
        apply: (n) => (teams = n),
        fail: report,
      });
      set.each(
        COLUMNS,
        (c) => c.metric,
        (c) => unitAsReady(spectra, c.metric),
        { apply: (u, slot) => (byMetric = new Map(byMetric).set(slot.name, u)), fail: report },
      );
    }),
  );
  // The best value per higher-is-better column that has landed: the highest stored value. A tie marks every tied row.
  const bestByMetric = $derived(
    players
      ? bestMarks(
          COLUMNS.map((c) => c.metric).filter((m) => HIGHER_IS_BETTER.has(m) && byMetric.has(m)),
          players,
          (m) => byMetric.get(m),
          new Set(),
        )
      : new Map(),
  );
  const isBest = (metric, steam) => byMetric.has(metric) && isBestMark(bestByMetric, metric, byMetric.get(metric), steam);
  // A metric header's tooltip: its formula (the catalog's doc, else the metric name), plus the engine's error.
  function headerTitle(metric) {
    const u = byMetric.get(metric);
    if (!u) return metric;
    return (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }
  // The cell's presentation: the pending marker until its column has landed.
  const cellPres = (metric, steam) => (byMetric.has(metric) ? matchPres(byMetric.get(metric), steam) : PENDING);
  // The team blocks (CT, T, no side) of the rows, each named by its team in a header row. The rows
  // arrive already in that order, so the blocks keep the table's sort.
  const blocks = $derived(players ? teamBlocks(players) : []);
  const headOf = (side) => teamNameOf(teams || {}, side, S.match.rosterOther);
</script>

<div class="comb-sec">
  <h2>{S.combat.tradesHeading}</h2>
  <div class="table-scroll">
    <table class="data-table freeze-first trades-table">
      <thead>
        <tr>
          <th scope="col">{S.match.colName}</th>
          {#each COLUMNS as c (c.metric)}
            <th scope="col" class="num" title={headerTitle(c.metric)}>{headerOf(c)}</th>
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
                {@const u = byMetric.get(c.metric)}
                {@const best = isBest(c.metric, p.steam)}
                <MetricTd
                  pres={cellPres(c.metric, p.steam)}
                  format={(v) => fmtMetric(v, c.format)}
                  title={u ? u.error || (best ? S.match.scoreBest : '') : ''}
                  cls={best ? 'best' : ''}
                />
              {/each}
            </tr>
          {/each}
        </tbody>
      {/each}
      {#if !players}
        <tbody>
          <tr><td colspan={COLUMNS.length + 1}><PendingDot box /></td></tr>
        </tbody>
      {/if}
    </table>
  </div>
</div>

<style>
  /* The pending marker (a read still in flight): the MetricCell dot, in the CT side colour. */
  .trades-table tr.team-head th {
    text-align: left;
    font-weight: 600;
    padding-top: 0.6rem;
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
    background: var(--success);
  }
</style>
