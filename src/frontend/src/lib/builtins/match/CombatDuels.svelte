<script>
  import { ProfileLink } from 'spectra/helpers';
  import { namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam } from 'spectra/helpers';
  import { readFrameBase, startClass, readUnit, readDimUnit, dimPres, matchPres, STATE_WORD, MetricTd, DASH } from 'spectra/helpers';

  // Combat · Duels (M6, DESIGN 6.8). Two parts. The openings table: one row per player, with the
  // stored opening attempt, success and death rates, the most-killed opponent and the best weapon in
  // openings. The kill matrices: rows are killers and columns victims (match_kill_matrix), and the
  // killed-by matrix is its mirror, rows victims and columns killers (match_killed_by_matrix). Each
  // cell is the stored count; the row and column totals are the stored kills and deaths, never a sum
  // of the cells. Every number is a stored match-scope metric; this panel orders, labels and formats.
  let { spectra, context, back = '' } = $props();

  const RATES = [
    { metric: 'opening_attempt_rate', label: S.combat.thOpeningAttemptRate },
    { metric: 'opening_success_rate', label: S.combat.thOpeningSuccessRate },
    { metric: 'opening_death_rate', label: S.combat.thOpeningDeathRate },
  ];
  // The partitioned openings reads: the dim is an opponent (steam id) or a weapon name.
  const PARTS = [
    { metric: 'opening_most_killed', label: S.combat.thMostKilled, dim: 'player' },
    { metric: 'opening_best_weapon', label: S.combat.thBestWeapon, dim: 'weapon' },
  ];
  // The two matrices: the kill matrix (subject = killer, dim = victim) and its mirror.
  const GRIDS = [
    { heading: S.combat.killMatrixHeading, corner: S.combat.matrixCornerKill, metric: 'match_kill_matrix', rowTotal: 'kills', colTotal: 'deaths', rowLabel: S.combat.totalKills, colLabel: S.combat.totalDeaths },
    { heading: S.combat.killedByHeading, corner: S.combat.matrixCornerKilledBy, metric: 'match_killed_by_matrix', rowTotal: 'deaths', colTotal: 'kills', rowLabel: S.combat.totalDeaths, colLabel: S.combat.totalKills },
  ];
  const TOTALS = ['kills', 'deaths'];
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);

  async function load(matchId) {
    if (matchId == null) return null;
    const rates = RATES.map((c) => c.metric);
    const [roster, teamRows, switchRows, ...rest] = await Promise.all([
      ...readFrameBase(spectra),
      ...rates.map((n) => readUnit(spectra, n)),
      ...PARTS.map((c) => readDimUnit(spectra, c.metric)),
      ...GRIDS.map((g) => readDimUnit(spectra, g.metric)),
      ...TOTALS.map((n) => readUnit(spectra, n)),
    ]);
    const k = rates.length;
    const p = PARTS.length;
    const g = GRIDS.length;
    const rateUnits = new Map(rates.map((n, i) => [n, rest[i]]));
    const partUnits = new Map(PARTS.map((c, i) => [c.metric, rest[k + i]]));
    const gridUnits = new Map(GRIDS.map((c, i) => [c.metric, rest[k + p + i]]));
    const totalUnits = new Map(TOTALS.map((n, i) => [n, rest[k + p + g + i]]));
    const players = rosterOf(roster.rows).map((x) => ({ steam: x.steamId, name: x.name, side: x.side }));
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    return {
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      players,
      nameOf: new Map(players.map((x) => [x.steam, x.name])),
      rateUnits,
      partUnits,
      gridUnits,
      totalUnits,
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
  <div class="table-scroll">
    {#if data}
      <table class="data-table openings-table">
        <thead>
          <tr>
            <th scope="col">{S.match.colName}</th>
            <th scope="col">{S.match.colTeam}</th>
            {#each RATES as c (c.metric)}
              <th scope="col" class="num" title={data.rateUnits.get(c.metric).doc || c.metric}>{c.label}</th>
            {/each}
            {#each PARTS as c (c.metric)}
              <th scope="col" title={data.partUnits.get(c.metric).doc || c.metric}>{c.label}</th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each data.players as p (p.steam)}
            {@const cls = startClass(p.side, data.switches)}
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
              {#each PARTS as c (c.metric)}
                <td>{partText(c.metric, p.steam)}</td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>

      {#each GRIDS as g (g.metric)}
        {@const u = data.gridUnits.get(g.metric)}
        {@const rowTu = data.totalUnits.get(g.rowTotal)}
        {@const colTu = data.totalUnits.get(g.colTotal)}
        <h3 class="duel-grid-head">{g.heading}</h3>
        <table class="data-table duel-matrix" title={u.doc || g.metric}>
          <thead>
            <tr>
              <th scope="col">{g.corner}</th>
              {#each data.players as c (c.steam)}
                <th scope="col" class="num">{c.name}</th>
              {/each}
              <th scope="col" class="num">{g.rowLabel}</th>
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
                    <MetricTd pres={dimPres(u, r.steam, c.steam)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={u.error} />
                  {/if}
                {/each}
                <MetricTd pres={matchPres(rowTu, r.steam)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={rowTu.error} />
              </tr>
            {/each}
          </tbody>
          <tfoot>
            <tr class="matrix-foot">
              <th scope="row">{g.colLabel}</th>
              {#each data.players as c (c.steam)}
                <MetricTd pres={matchPres(colTu, c.steam)} format={(v) => fmtMetric(v, 'int')} words={STATE_WORD} title={colTu.error} />
              {/each}
              <td></td>
            </tr>
          </tfoot>
        </table>
      {/each}
    {/if}
  </div>
</div>

<style>
  .duel-grid-head {
    margin-top: 1rem;
  }
  .duel-matrix tfoot th,
  .duel-matrix tfoot td {
    border-top: 1px solid var(--border, currentColor);
  }
  .duel-matrix td.diag {
    background: transparent;
  }
</style>
