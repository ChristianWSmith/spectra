<script>
  import { PendingDot, TeamBlock, ProfileLink, MetricTd, MetricCell, teamNameOf, teamBlocks, PENDING_PRES, duelsSource } from 'spectra/helpers';
  import { dimPres, matchPres, teamClass, DASH, fmtMetric, isSteam, S } from 'spectra/helpers';
  // The Combat tab's Duels subtab (M6, CR-050, CR-051): the kill matrix only. Rows are killers, columns victims,
  // with the stored kill and death totals and the killed-by share beneath each cell. A content group: it reads
  // through duelsSource and holds no subtab state. Every number is a stored match-scope metric.
  let { spectra, context } = $props();
  // The kill matrix: the grid (subject = killer, dim = victim) with its stored kill and death totals.
  const KILL_GRID = { metric: 'match_kill_matrix', corner: S.combat.matrixCornerKill, format: 'int', rowTotal: 'match_kills', colTotal: 'match_deaths', rowLabel: S.combat.totalKills, colLabel: S.combat.totalDeaths };
  const src = duelsSource(() => ({ spectra, context }), { openings: false, grid: true });
  const data = $derived(src.data);
  const players = $derived(data.players || []);
  // The grid on show: its stored counts and its totals (undefined until each lands: a pending cell).
  const grid = $derived({
    g: KILL_GRID,
    u: data.gridUnits.get(KILL_GRID.metric),
    shareU: data.gridUnits.get('match_pair_share'),
    rowTu: data.totalUnits.get(KILL_GRID.rowTotal),
    colTu: data.totalUnits.get(KILL_GRID.colTotal),
  });
  const totalP = (u, steam) => (u ? matchPres(u, steam) : PENDING_PRES);
  // The team name of a side, or a dash for a player with no side.
  const teamOf = (side) => teamNameOf(data.teams, side, DASH);
  // The duel grid's team blocks (CT, T, no side), each named by its team in a header row. Rows and columns keep
  // the players' order, which is already by side then name.
  const blocks = $derived(teamBlocks(players));
</script>

<div class="comb-sec">
<div class="comb-sec">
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
        <TeamBlock side={b.side} colspan={players.length + 2}>
          {#snippet head()}{b.side === '' ? S.match.rosterOther : teamOf(b.side)}{/snippet}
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
                  {const sh = $derived(grid.shareU ? dimPres(grid.shareU, c.steam, r.steam) : PENDING_PRES)}
                  <td class="num" title={grid.u?.error || undefined}>
                    <MetricCell pres={grid.u ? dimPres(grid.u, r.steam, c.steam) : PENDING_PRES} format={(v) => fmtMetric(v, grid.g.format)} />{#if sh.kind === 'value'}<span class="duel-share" title={grid.shareU.doc || PAIR_SHARE}>{' '}{fmtMetric(sh.value, 'percent')}</span>{/if}
                  </td>
                {/if}
              {/each}
              <MetricTd pres={totalP(grid.rowTu, r.steam)} format={(v) => fmtMetric(v, 'int')} title={grid.rowTu?.error} />
            </tr>
          {/each}
        </TeamBlock>
      {/each}
      {#if !data.players}
        <tbody>
          <tr><td colspan={3}><PendingDot box /></td></tr>
        </tbody>
      {/if}
      <tfoot>
        <tr class="matrix-foot">
          <th scope="row">{grid.g.colLabel}</th>
          {#each players as c (c.steam)}
            <MetricTd pres={totalP(grid.colTu, c.steam)} format={(v) => fmtMetric(v, 'int')} title={grid.colTu?.error} />
          {/each}
          <td></td>
        </tr>
      </tfoot>
    </table>
  </div>
</div>
</div>

<style>
  .duel-matrix tfoot th,
  .duel-matrix tfoot td {
    border-top: 1px solid var(--border, currentColor);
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
