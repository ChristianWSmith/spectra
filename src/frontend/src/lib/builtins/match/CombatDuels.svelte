<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam } from 'spectra/helpers';
  import { readFrameBase, teamClass, readUnit, readDimUnit, dimPres, matchPres, cellText, STATE_WORD, MetricTd, DASH } from 'spectra/helpers';

  // Combat · Duels (M6, DESIGN 6.8). Two parts. The openings table: one row per player, with the
  // stored opening attempt, success, death and traded-death rates, the CT and T attempts and deaths
  // (the by-side counts), the most-killed and most-died-to opponents, and the best weapon in openings. The duel grid: ONE
  // matrix with three views (MA-11). The kill view (the default) has rows killers and columns victims;
  // the killed-by view is its transpose, with the stored totals; the share view is the share of each
  // victim's deaths from each killer (match_pair_share), a percent with no totals.
  // Every number is a stored match-scope metric; this panel orders, labels and formats.
  let { spectra, context, back = '' } = $props();

  // Each rate header: its short visible label, and its full name (the tooltip and the screen-reader name).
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
  // The stored team_opening_kills per team: a footer row under the openings table, one per team.
  const TEAM_OPEN = 'team_opening_kills';
  // The openings by side: the dim is the side ('ct' or 't'), one row per player and side.
  const SIDE_METRICS = ['match_opening_attempts_by_side', 'match_opening_deaths_by_side'];
  const SIDES = [
    { key: 'ct', label: S.match.sideCt },
    { key: 't', label: S.match.sideT },
  ];
  // The openings table's columns after the name and team (the rates, the by-side pairs, the partitioned names):
  // the team footer's value cell spans them.
  const FOOT_SPAN = RATES.length + SIDES.length * 2 + PARTS.length;
  // The duel grid's views: each names its stored metric and its totals. The kill view (subject =
  // killer, dim = victim) is the default; the killed-by view is its mirror (subject = victim, dim =
  // killer) with the stored totals; the share view is the stored pair share (a percent, no totals).
  const GRID_VIEWS = [
    { key: 'kill', label: S.combat.killMatrixHeading, corner: S.combat.matrixCornerKill, metric: 'match_kill_matrix', format: 'int', rowTotal: 'kills', colTotal: 'deaths', rowLabel: S.combat.totalKills, colLabel: S.combat.totalDeaths },
    { key: 'killedBy', label: S.combat.killedByHeading, corner: S.combat.matrixCornerKilledBy, metric: 'match_killed_by_matrix', format: 'int', rowTotal: 'deaths', colTotal: 'kills', rowLabel: S.combat.totalDeaths, colLabel: S.combat.totalKills },
    { key: 'share', label: S.combat.pairShareHeading, corner: S.combat.matrixCornerKilledBy, metric: 'match_pair_share', format: 'percent', rowTotal: null, colTotal: null },
  ];
  const TOTALS = ['kills', 'deaths'];
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);
  // The grid view on show. Local state only: it is not in the route.
  let view = $state('kill');
  const activeView = $derived(GRID_VIEWS.find((v) => v.key === view));
  // The grid on show: its view, its stored counts and its totals (null until the data loads).
  const grid = $derived.by(() => {
    if (!data) return null;
    const g = activeView;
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
      readAll(GRID_VIEWS.map((c) => c.metric), readDimUnit),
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
</script>

<div class="comb-sec">
  <h2>{S.combat.openingsHeading}</h2>
  {#if data}
    <div class="table-scroll">
      <table class="data-table freeze-first openings-table">
        <thead>
          <tr>
            <th scope="col" rowspan="2">{S.match.colName}</th>
            <th scope="col" rowspan="2">{S.match.colTeam}</th>
            {#each RATES as c (c.metric)}
              <th scope="col" rowspan="2" class="num" title={[c.full, data.rateUnits.get(c.metric).doc].filter(Boolean).join('\n')}><span aria-hidden="true">{c.label}</span><span class="sr-only">{c.full}</span></th>
            {/each}
            {#each SIDES as s (s.key)}
              <th scope="colgroup" colspan="2" class="num {teamClass(s.key)}">{s.label}</th>
            {/each}
            {#each PARTS as c (c.metric)}
              <th scope="col" rowspan="2" title={data.partUnits.get(c.metric).doc || c.metric}>{c.label}</th>
            {/each}
          </tr>
          <tr>
            {#each SIDES as s (s.key)}
              <th scope="col" class="num" title={data.sideUnits.get(SIDE_METRICS[0]).doc || SIDE_METRICS[0]}>{S.combat.thAttempts}</th>
              <th scope="col" class="num" title={data.sideUnits.get(SIDE_METRICS[1]).doc || SIDE_METRICS[1]}>{S.combat.thDeaths}</th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each data.players as p (p.steam)}
            {@const cls = teamClass(p.side)}
            <tr>
              <td class="name-cell {cls}">
                {#if isSteam(p.steam)}
                  <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={cls} />
                {:else}
                  {p.name}
                {/if}
              </td>
              <td>
                <span class="chip {cls}">{teamOf(p.side)}</span>
              </td>
              {#each RATES as c (c.metric)}
                {@const u = data.rateUnits.get(c.metric)}
                <MetricTd pres={matchPres(u, p.steam)} format={(v) => fmtMetric(v, 'percent')} words={STATE_WORD} title={u.error} />
              {/each}
              {#each SIDES as s (s.key)}
                <MetricTd pres={dimPres(data.sideUnits.get(SIDE_METRICS[0]), p.steam, s.key)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={data.sideUnits.get(SIDE_METRICS[0]).error} />
                <MetricTd pres={dimPres(data.sideUnits.get(SIDE_METRICS[1]), p.steam, s.key)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={data.sideUnits.get(SIDE_METRICS[1]).error} />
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
              <th scope="row" colspan="2" class={teamClass(s.key)}>{teamOf(s.key)}</th>
              <td class="openings-team-kills" colspan={FOOT_SPAN} title={data.teamOpen.error || data.teamOpen.doc || undefined}>
                {S.combat.teamOpeningKills}: {cellText(data.teamOpen, s.key, 'int')}
              </td>
            </tr>
          {/each}
        </tfoot>
      </table>
    </div>

    <h3 class="duel-grid-head">{S.combat.duelsHeading}</h3>
    <div class="comb-kinds" role="group" aria-label={S.combat.duelGridViewAria}>
      {#each GRID_VIEWS as v (v.key)}
        <button
          type="button"
          class="btn small comb-kind"
          class:active={view === v.key}
          aria-pressed={view === v.key}
          onclick={() => (view = v.key)}
        >
          {v.label}
        </button>
      {/each}
    </div>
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
              <th scope="col" class="num">{c.name}</th>
            {/each}
            {#if rowTu}
              <th scope="col" class="num">{g.rowLabel}</th>
            {/if}
          </tr>
        </thead>
        <tbody>
          {#each data.players as r (r.steam)}
            <tr>
              <th scope="row">{r.name}</th>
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

<style>
  .duel-grid-head {
    margin-top: 1rem;
  }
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
