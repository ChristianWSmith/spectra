<script>
  import { teamNameOf } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { teamBlocks } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, progressive, errText, unitAsReady, dimUnitAsReady, SQL_ROSTER, SQL_TEAMS, SQL_SWITCHES, S, fmtMetric, sideSwitchesOf, isSteam } from 'spectra/helpers';
  import { sideClassOf, teamClass, dimPres, matchPres, STATE_WORD, MetricTd, MetricCell, DASH } from 'spectra/helpers';
  // Combat · Openings and Duels (M6, DESIGN 6.8; CR-052, CR-050). Two sub-tabs, one panel each. The openings
  // table: one row per player, with the stored opening attempt, success, death and traded-death rates, and the
  // CT and T attempts and deaths (side colours). The duels: the kill matrix only (CR-051). Rows are killers, columns victims, with the stored
  // kill and death totals. Every number is a stored match-scope metric; this panel orders, labels and formats.
  // `sub` picks the sub-tab on show (the Combat tab): 'openings' is the openings table, 'duels' the kill matrix.
  // Each piece draws as its read settles (progressive): the table and the matrix draw at once, and a cell whose
  // read has not arrived is the pending marker.
  let { spectra, context, back = '', sub = 'openings' } = $props();
  // Each rate header: its plain visible label, and its full name (the tooltip).
  const RATES = [
    { metric: 'match_opening_attempt_pct', label: S.combat.thOpeningAttemptRateShort, full: S.combat.thOpeningAttemptRate },
    { metric: 'match_opening_success_rate', label: S.combat.thOpeningSuccessRateShort, full: S.combat.thOpeningSuccessRate },
    { metric: 'match_opening_death_rate', label: S.combat.thOpeningDeathRateShort, full: S.combat.thOpeningDeathRate },
    { metric: 'match_opening_traded_death_rate', label: S.combat.thOpeningTradedDeathRateShort, full: S.combat.thOpeningTradedDeathRate },
  ];
  // The openings by side: the dim is the side ('ct' or 't'), one row per player and side.
  const SIDE_METRICS = ['match_opening_attempts_by_side', 'match_opening_deaths_by_side'];
  const SIDES = [
    { key: 'ct', label: S.match.sideCt },
    { key: 't', label: S.match.sideT },
  ];
  // The duel grid: the kill matrix (subject = killer, dim = victim) with its stored kill and death totals.
  const KILL_GRID = { metric: 'match_kill_matrix', corner: S.combat.matrixCornerKill, format: 'int', rowTotal: 'match_kills', colTotal: 'match_deaths', rowLabel: S.combat.totalKills, colLabel: S.combat.totalDeaths };
  const TOTALS = ['match_kills', 'match_deaths'];
  // The killed-by share in each duel cell: the share of the victim's deaths the killer made (subject = victim,
  // dim = killer), shown beneath the kill count.
  const PAIR_SHARE = 'match_pair_share';
  const SIDE_RANK = { ct: 0, t: 1 };
  const PENDING = { kind: 'pending', label: S.profiles.p1PendingLabel };

  // The roster sorted for the table: CT, then T, then anyone with no side; within a side, by name.
  function sortedPlayers(rows) {
    const players = rosterOf(rows).map((x) => ({ steam: x.steamId, name: x.name, side: x.side }));
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    return players;
  }

  // The panel's data, each piece filled in as it lands (null players: the roster has not arrived yet).
  let data = $state(emptyData());
  function emptyData() {
    return { teams: {}, players: null, switches: 0, rateUnits: new Map(), sideUnits: new Map(), gridUnits: new Map(), totalUnits: new Map() };
  }
  const patch = (fields) => {
    data = { ...data, ...fields };
  };
  const patchMap = (field, key, value) => {
    data = { ...data, [field]: new Map(data[field]).set(key, value) };
  };
  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      data = emptyData();
      if (matchId == null) return;
      // One failure is one report to the frame (the panel's banner), however many of its reads fail.
      let reported = false;
      const report = (msg, slot) => {
        if (!isCurrent() || reported) return;
        reported = true;
        spectra.report(slot.cause);
      };
      const set = progressive({ isCurrent, errText });
      const rosterP = spectra.queryAsReady(SQL_ROSTER);
      const teamsP = spectra.queryAsReady(SQL_TEAMS);
      const roster = set.add('roster', () => rosterP, { fail: report });
      set.add('teams', () => teamsP, { fail: report });
      set.add('switches', () => spectra.queryAsReady(SQL_SWITCHES), {
        apply: (r) => patch({ switches: sideSwitchesOf(r) }),
        fail: report,
      });
      set.add('players', (ros) => sortedPlayers(ros.rows), { after: roster, apply: (p) => patch({ players: p }), fail: report });
      set.add('names', (ros) => teamsP.then((t) => namesOf(t.rows, rosterOf(ros.rows))), {
        after: roster,
        apply: (n) => patch({ teams: n }),
        fail: report,
      });
      set.each(RATES.map((c) => c.metric), (m) => m, (m) => unitAsReady(spectra, m), {
        apply: (u, slot) => patchMap('rateUnits', slot.name, u),
        fail: report,
      });
      set.each(SIDE_METRICS, (m) => m, (m) => dimUnitAsReady(spectra, m), {
        apply: (u, slot) => patchMap('sideUnits', slot.name, u),
        fail: report,
      });
      set.each([KILL_GRID.metric, PAIR_SHARE], (m) => m, (m) => dimUnitAsReady(spectra, m), {
        apply: (u, slot) => patchMap('gridUnits', slot.name, u),
        fail: report,
      });
      set.each(TOTALS, (m) => m, (m) => unitAsReady(spectra, m), {
        apply: (u, slot) => patchMap('totalUnits', slot.name, u),
        fail: report,
      });
    }),
  );
  // The players on show (none until the roster lands).
  const players = $derived(data.players || []);
  // The grid on show: its stored counts and its totals (undefined until each lands: a pending cell).
  const grid = $derived({
    g: KILL_GRID,
    u: data.gridUnits.get(KILL_GRID.metric),
    shareU: data.gridUnits.get(PAIR_SHARE),
    rowTu: data.totalUnits.get(KILL_GRID.rowTotal),
    colTu: data.totalUnits.get(KILL_GRID.colTotal),
  });
  // A rate cell's presentation, or the pending marker until its read lands.
  const rateP = (metric, steam) => (data.rateUnits.has(metric) ? matchPres(data.rateUnits.get(metric), steam) : PENDING);
  const sideP = (metric, steam, side) => (data.sideUnits.has(metric) ? dimPres(data.sideUnits.get(metric), steam, side) : PENDING);
  const totalP = (u, steam) => (u ? matchPres(u, steam) : PENDING);
  // The team name of a side, or a dash for a player with no side.
  const teamOf = (side) => teamNameOf(data.teams, side, DASH);

  // The duel grid's team blocks (CT, T, no side), each named by its team in a header row, as the Trades
  // table. Rows and columns keep the players' order, which is already by side then name.
  const blocks = $derived(teamBlocks(players));
</script>

{#if sub === 'openings'}
<div class="comb-sec">
  <h2>{S.combat.openingsHeading}</h2>
  <div class="table-scroll">
    <table class="data-table freeze-first openings-table">
      <thead>
        <tr>
          <th scope="col" rowspan="2">{S.match.colName}</th>
          {#each RATES as c (c.metric)}
            <th scope="col" rowspan="2" class="num" title={[c.full, data.rateUnits.get(c.metric)?.doc].filter(Boolean).join('\n')}>{c.label}</th>
          {/each}
          {#each SIDES as s (s.key)}
            <th scope="colgroup" colspan="2" class="num {sideClassOf(s.key)}">{s.label}</th>
          {/each}
        </tr>
        <tr>
          {#each SIDES as s (s.key)}
            <th scope="col" class="num {sideClassOf(s.key)}" title={data.sideUnits.get(SIDE_METRICS[0])?.doc || SIDE_METRICS[0]}>{S.combat.thAttempts}</th>
            <th scope="col" class="num {sideClassOf(s.key)}" title={data.sideUnits.get(SIDE_METRICS[1])?.doc || SIDE_METRICS[1]}>{S.combat.thDeaths}</th>
          {/each}
        </tr>
      </thead>
      {#each blocks as b (b.side)}
        <tbody class="team-block">
          <tr class="team-head">
            <th class={teamClass(b.side)} colspan={1 + RATES.length + SIDES.length * 2} scope="colgroup">{b.side === '' ? S.match.rosterOther : teamOf(b.side)}</th>
          </tr>
          {#each b.rows as p (p.steam)}
            <tr>
              <td class="name-cell {teamClass(p.side)}">
                {#if isSteam(p.steam)}
                  <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={teamClass(p.side)} />
                {:else}
                  {p.name}
                {/if}
              </td>
              {#each RATES as c (c.metric)}
                <MetricTd pres={rateP(c.metric, p.steam)} format={(v) => fmtMetric(v, 'percent')} words={STATE_WORD} title={data.rateUnits.get(c.metric)?.error} />
              {/each}
              {#each SIDES as s (s.key)}
                <MetricTd cls={sideClassOf(s.key)} pres={sideP(SIDE_METRICS[0], p.steam, s.key)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={data.sideUnits.get(SIDE_METRICS[0])?.error} />
                <MetricTd cls={sideClassOf(s.key)} pres={sideP(SIDE_METRICS[1], p.steam, s.key)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={data.sideUnits.get(SIDE_METRICS[1])?.error} />
              {/each}
            </tr>
          {/each}
        </tbody>
      {/each}
      {#if !data.players}
        <tbody>
          <tr><td colspan={1 + RATES.length + SIDES.length * 2}><span class="pending-dot" role="img" aria-label={S.profiles.p1PendingLabel}></span></td></tr>
        </tbody>
      {/if}
    </table>
  </div>
</div>
{:else}
<div class="comb-sec">
  <h2>{S.combat.duelsHeading}</h2>
  <div class="table-scroll">
    <table class="data-table freeze-first duel-matrix" title={grid.u?.doc || grid.g.metric}>
      <thead>
        <tr>
          <th scope="col">{grid.g.corner}</th>
          {#each players as c (c.steam)}
            <th scope="col" class={teamClass(c.side)}>
              {#if isSteam(c.steam)}
                <ProfileLink steam={c.steam} name={c.name} nav={spectra.navigate} variant="name-link" cls={teamClass(c.side)} />
              {:else}
                {c.name}
              {/if}
            </th>
          {/each}
          <th scope="col" class="num">{grid.g.rowLabel}</th>
        </tr>
      </thead>
      {#each blocks as b (b.side)}
        <tbody class="team-block">
          <tr class="team-head">
            <th class={teamClass(b.side)} colspan={players.length + 2} scope="colgroup">{b.side === '' ? S.match.rosterOther : teamOf(b.side)}</th>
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
              {#each players as c (c.steam)}
                {#if c.steam === r.steam}
                  <td class="num diag"></td>
                {:else}
                  {@const sh = grid.shareU ? dimPres(grid.shareU, c.steam, r.steam) : PENDING}
                  <td class="num" title={grid.u?.error || undefined}>
                    <MetricCell pres={grid.u ? dimPres(grid.u, r.steam, c.steam) : PENDING} format={(v) => fmtMetric(v, grid.g.format)} words={STATE_WORD} />{#if sh.kind === 'value'}<span class="duel-share" title={grid.shareU.doc || PAIR_SHARE}>{' '}{fmtMetric(sh.value, 'percent')}</span>{/if}
                  </td>
                {/if}
              {/each}
              <MetricTd pres={totalP(grid.rowTu, r.steam)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={grid.rowTu?.error} />
            </tr>
          {/each}
        </tbody>
      {/each}
      {#if !data.players}
        <tbody>
          <tr><td colspan={3}><span class="pending-dot" role="img" aria-label={S.profiles.p1PendingLabel}></span></td></tr>
        </tbody>
      {/if}
      <tfoot>
        <tr class="matrix-foot">
          <th scope="row">{grid.g.colLabel}</th>
          {#each players as c (c.steam)}
            <MetricTd pres={totalP(grid.colTu, c.steam)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={grid.colTu?.error} />
          {/each}
          <td></td>
        </tr>
      </tfoot>
    </table>
  </div>
</div>
{/if}

<style>
  /* The pending marker (a read still in flight): the MetricCell dot, in the CT side colour. */
  .pending-dot {
    display: inline-block;
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--ct);
    vertical-align: middle;
  }
  .duel-matrix tfoot th,
  .duel-matrix tfoot td {
    border-top: 1px solid var(--border, currentColor);
  }
  .openings-table tbody.team-block + tbody.team-block td {
    border-top: 1px solid var(--border, currentColor);
  }
  .openings-table tr.team-head th {
    text-align: left;
    font-weight: 600;
    padding-top: 0.6rem;
  }
  .duel-matrix td.diag {
    background: transparent;
  }
  .duel-share {
    display: block;
    font-size: 0.8em;
    opacity: 0.75;
  }
</style>
