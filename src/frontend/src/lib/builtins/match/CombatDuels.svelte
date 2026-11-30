<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam } from 'spectra/helpers';
  import { readFrameBase, sideClassOf, teamClass, readUnit, readDimUnit, dimPres, matchPres, cellText, STATE_WORD, MetricTd, DASH } from 'spectra/helpers';

  // Combat · Openings and Duels (M6, DESIGN 6.8; CR-052, CR-050). Two sub-tabs, one panel each. The openings
  // table: one row per player, with the stored opening attempt, success, death and traded-death rates, the
  // CT and T attempts and deaths (side colours), the most-killed and most-died-to opponents, and the best weapon
  // in openings. The duels: the kill matrix only (CR-051). Rows are killers, columns victims, with the stored
  // kill and death totals. Every number is a stored match-scope metric; this panel orders, labels and formats.
  // `sub` picks the sub-tab on show (the Combat tab): 'openings' is the openings table, 'duels' the kill matrix.
  let { spectra, context, back = '', sub = 'openings' } = $props();

  // Each rate header: its plain visible label, and its full name (the tooltip).
  const RATES = [
    { metric: 'opening_attempt_rate', label: S.combat.thOpeningAttemptRateShort, full: S.combat.thOpeningAttemptRate },
    { metric: 'opening_success_rate', label: S.combat.thOpeningSuccessRateShort, full: S.combat.thOpeningSuccessRate },
    { metric: 'opening_death_rate', label: S.combat.thOpeningDeathRateShort, full: S.combat.thOpeningDeathRate },
    { metric: 'match_opening_traded_death_rate', label: S.combat.thOpeningTradedDeathRateShort, full: S.combat.thOpeningTradedDeathRate },
  ];
  // The partitioned openings reads: the dim is an opponent (steam id) or a weapon name.
  const PARTS = [
    { metric: 'opening_most_killed', label: S.combat.thMostKilled, dim: 'player' },
    { metric: 'match_most_died_to_opening', label: S.combat.thMostDiedTo, dim: 'player' },
    { metric: 'opening_best_weapon', label: S.combat.thBestWeapon, dim: 'weapon' },
  ];
  // The stored team_opening_kills per team: a footer row under the openings table, one per team (no team colour).
  const TEAM_OPEN = 'team_opening_kills';
  // The openings by side: the dim is the side ('ct' or 't'), one row per player and side.
  const SIDE_METRICS = ['match_opening_attempts_by_side', 'match_opening_deaths_by_side'];
  const SIDES = [
    { key: 'ct', label: S.match.sideCt },
    { key: 't', label: S.match.sideT },
  ];
  // The openings table's columns after the name (the rates, the by-side pairs, the partitioned names):
  // the team footer's value cell spans them.
  const FOOT_SPAN = RATES.length + SIDES.length * 2 + PARTS.length;
  // The duel grid: the kill matrix (subject = killer, dim = victim) with its stored kill and death totals.
  const KILL_GRID = { metric: 'match_kill_matrix', corner: S.combat.matrixCornerKill, format: 'int', rowTotal: 'kills', colTotal: 'deaths', rowLabel: S.combat.totalKills, colLabel: S.combat.totalDeaths };
  const TOTALS = ['kills', 'deaths'];
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);
  // The grid on show: its stored counts and its totals (null until the data loads).
  const grid = $derived.by(() => {
    if (!data) return null;
    const g = KILL_GRID;
    return {
      g,
      u: data.gridUnits.get(g.metric),
      rowTu: g.rowTotal ? data.totalUnits.get(g.rowTotal) : null,
      colTu: g.colTotal ? data.totalUnits.get(g.colTotal) : null,
    };
  });

  // A map of metric name to its read, for a list of names read through one reader.
  async function readAll(names, read) {
    const units = await Promise.all(names.map((n) => read(spectra, n)));
    return new Map(names.map((n, i) => [n, units[i]]));
  }

  async function load(matchId) {
    if (matchId == null) return null;
    const [base, rates, parts, sides, grids, totals, teamOpen] = await Promise.all([
      Promise.all(readFrameBase(spectra)),
      readAll(RATES.map((c) => c.metric), readUnit),
      readAll(PARTS.map((c) => c.metric), readDimUnit),
      readAll(SIDE_METRICS, readDimUnit),
      readAll([KILL_GRID.metric], readDimUnit),
      readAll(TOTALS, readUnit),
      readUnit(spectra, TEAM_OPEN),
    ]);
    const [roster, teamRows, switchRows] = base;
    const players = rosterOf(roster.rows).map((x) => ({ steam: x.steamId, name: x.name, side: x.side }));
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    return {
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      players,
      nameOf: new Map(players.map((x) => [x.steam, x.name])),
      rateUnits: rates,
      partUnits: parts,
      sideUnits: sides,
      gridUnits: grids,
      totalUnits: totals,
      teamOpen,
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

  // The stored entries of one partitioned read for one player: each dim with its count, in the read's order.
  function partEntries(u, steam) {
    return u.rows.filter((r) => r.subject === steam && r.dim);
  }
  // The text of one partitioned cell: each stored dim as its label and count, ties joined. A player
  // with no stored entry shows a dash; a read that is not fresh shows its state word.
  function partText(metric, steam) {
    const u = data.partUnits.get(metric);
    const spec = PARTS.find((c) => c.metric === metric);
    if (u.state !== 'fresh') return STATE_WORD[u.state] || u.state;
    const entries = partEntries(u, steam);
    if (!entries.length) return DASH;
    return entries
      .map((r) => {
        const label = spec.dim === 'player' ? data.nameOf.get(r.dim) || r.dim : r.dim;
        return S.fill(S.combat.nameCount, { name: label, n: fmtMetric(r.value, 'int') });
      })
      .join(S.combat.countJoin);
  }

  // The team name of a side, or a dash for a player with no side.
  const teamOf = (side) => (side === 'ct' ? data.teams.ct : side === 't' ? data.teams.t : DASH);

  // The duel grid's team blocks (CT, T, no side), each named by its team in a header row, as the Trades
  // table. Rows and columns keep the players' order, which is already by side then name.
  const TEAM_SIDES = ['ct', 't'];
  const blocks = $derived(
    data
      ? [...TEAM_SIDES, ''].map((side) => ({
          side,
          rows: data.players.filter((p) => (side === '' ? !TEAM_SIDES.includes(p.side) : p.side === side)),
        })).filter((b) => b.rows.length > 0)
      : [],
  );
</script>

{#if sub === 'openings'}
<div class="comb-sec">
  <h2>{S.combat.openingsHeading}</h2>
  {#if data}
    <div class="table-scroll">
      <table class="data-table freeze-first openings-table">
        <thead>
          <tr>
            <th scope="col" rowspan="2">{S.match.colName}</th>
            {#each RATES as c (c.metric)}
              <th scope="col" rowspan="2" class="num" title={[c.full, data.rateUnits.get(c.metric).doc].filter(Boolean).join('\n')}>{c.label}</th>
            {/each}
            {#each SIDES as s (s.key)}
              <th scope="colgroup" colspan="2" class="num {sideClassOf(s.key)}">{s.label}</th>
            {/each}
            {#each PARTS as c (c.metric)}
              <th scope="col" rowspan="2" title={data.partUnits.get(c.metric).doc || c.metric}>{c.label}</th>
            {/each}
          </tr>
          <tr>
            {#each SIDES as s (s.key)}
              <th scope="col" class="num {sideClassOf(s.key)}" title={data.sideUnits.get(SIDE_METRICS[0]).doc || SIDE_METRICS[0]}>{S.combat.thAttempts}</th>
              <th scope="col" class="num {sideClassOf(s.key)}" title={data.sideUnits.get(SIDE_METRICS[1]).doc || SIDE_METRICS[1]}>{S.combat.thDeaths}</th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each data.players as p (p.steam)}
            <tr>
              <td class="name-cell">
                {#if isSteam(p.steam)}
                  <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" />
                {:else}
                  {p.name}
                {/if}
              </td>
              {#each RATES as c (c.metric)}
                {@const u = data.rateUnits.get(c.metric)}
                <MetricTd pres={matchPres(u, p.steam)} format={(v) => fmtMetric(v, 'percent')} words={STATE_WORD} title={u.error} />
              {/each}
              {#each SIDES as s (s.key)}
                <MetricTd cls={sideClassOf(s.key)} pres={dimPres(data.sideUnits.get(SIDE_METRICS[0]), p.steam, s.key)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={data.sideUnits.get(SIDE_METRICS[0]).error} />
                <MetricTd cls={sideClassOf(s.key)} pres={dimPres(data.sideUnits.get(SIDE_METRICS[1]), p.steam, s.key)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={data.sideUnits.get(SIDE_METRICS[1]).error} />
              {/each}
              {#each PARTS as c (c.metric)}
                <td>{partText(c.metric, p.steam)}</td>
              {/each}
            </tr>
          {/each}
        </tbody>
        <tfoot>
          {#each SIDES as s (s.key)}
            <tr class="team-foot">
              <th scope="row">{teamOf(s.key)}</th>
              <td class="openings-team-kills" colspan={FOOT_SPAN} title={data.teamOpen.error || data.teamOpen.doc || undefined}>
                {S.combat.teamOpeningKills}: {cellText(data.teamOpen, s.key, 'int')}
              </td>
            </tr>
          {/each}
        </tfoot>
      </table>
    </div>
  {/if}
</div>
{:else}
<div class="comb-sec">
  <h2>{S.combat.duelsHeading}</h2>
  {#if data}
    {#if grid}
    {@const g = grid.g}
    {@const u = grid.u}
    {@const rowTu = grid.rowTu}
    {@const colTu = grid.colTu}
    <div class="table-scroll">
      <table class="data-table freeze-first duel-matrix" title={u.doc || g.metric}>
        <thead>
          <tr>
            <th scope="col">{g.corner}</th>
            {#each data.players as c (c.steam)}
              <th scope="col" class={teamClass(c.side)}>
                {#if isSteam(c.steam)}
                  <ProfileLink steam={c.steam} name={c.name} nav={spectra.navigate} variant="name-link" cls={teamClass(c.side)} />
                {:else}
                  {c.name}
                {/if}
              </th>
            {/each}
            {#if rowTu}
              <th scope="col" class="num">{g.rowLabel}</th>
            {/if}
          </tr>
        </thead>
        {#each blocks as b (b.side)}
          <tbody class="team-block">
            <tr class="team-head">
              <th class={teamClass(b.side)} colspan={data.players.length + 1 + (rowTu ? 1 : 0)} scope="colgroup">{b.side === '' ? S.match.rosterOther : teamOf(b.side)}</th>
            </tr>
            {#each b.rows as r (r.steam)}
              <tr>
                <th scope="row" class="name-cell {teamClass(r.side)}">
                  {#if isSteam(r.steam)}
                    <ProfileLink steam={r.steam} name={r.name} nav={spectra.navigate} variant="name-link" cls={teamClass(r.side)} />
                  {:else}
                    {r.name}
                  {/if}
                </th>
                {#each data.players as c (c.steam)}
                  {#if c.steam === r.steam}
                    <td class="num diag"></td>
                  {:else}
                    <MetricTd pres={dimPres(u, r.steam, c.steam)} format={(v) => fmtMetric(v, g.format)} words={STATE_WORD} title={u.error} />
                  {/if}
                {/each}
                {#if rowTu}
                  <MetricTd pres={matchPres(rowTu, r.steam)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={rowTu.error} />
                {/if}
              </tr>
            {/each}
          </tbody>
        {/each}
        {#if colTu}
          <tfoot>
            <tr class="matrix-foot">
              <th scope="row">{g.colLabel}</th>
              {#each data.players as c (c.steam)}
                <MetricTd pres={matchPres(colTu, c.steam)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={colTu.error} />
              {/each}
              <td></td>
            </tr>
          </tfoot>
        {/if}
      </table>
    </div>
    {/if}
  {/if}
</div>
{/if}

<style>
  .openings-table tfoot th,
  .openings-table tfoot td {
    border-top: 1px solid var(--border, currentColor);
  }
  .duel-matrix tfoot th,
  .duel-matrix tfoot td {
    border-top: 1px solid var(--border, currentColor);
  }
  .duel-matrix td.diag {
    background: transparent;
  }
</style>
