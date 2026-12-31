<script>
  import { DataTable } from 'spectra/helpers';
  import { PendingDot, TeamBlock, ProfileLink, teamNameOf, teamBlocks, PENDING_PRES, duelsSource } from 'spectra/helpers';
  import { dimPres, matchPres, teamClass, sideClassOf, MetricTd, DASH, fmtMetric, isSteam, S } from 'spectra/helpers';
  // The Combat tab's Openings subtab (M6, DESIGN 6.8; CR-052): one row per player, with the stored opening attempt,
  // success, death and traded-death rates, and the CT and T attempts and deaths (side colours). A content group:
  // it reads through duelsSource and holds no subtab state. Every number is a stored match-scope metric; this
  // panel orders, labels and formats. The Duels subtab (the kill matrix) is CombatDuelMatrix.
  // The table draws as its reads settle (progressive): a cell whose read has not arrived is the pending marker.
  let { spectra, context } = $props();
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
  const src = duelsSource(() => ({ spectra, context }), { openings: true, grid: false });
  const data = $derived(src.data);
  const players = $derived(data.players || []);
  // A rate cell's presentation, or the pending marker until its read lands.
  const rateP = (metric, steam) => (data.rateUnits.has(metric) ? matchPres(data.rateUnits.get(metric), steam) : PENDING_PRES);
  const sideP = (metric, steam, side) => (data.sideUnits.has(metric) ? dimPres(data.sideUnits.get(metric), steam, side) : PENDING_PRES);
  // The team name of a side, or a dash for a player with no side.
  const teamOf = (side) => teamNameOf(data.teams, side, DASH);
  // The team blocks (CT, T, no side), each named by its team in a header row. Rows keep the players' order.
  const blocks = $derived(teamBlocks(players));
</script>

<div class="comb-sec">
<div class="comb-sec">
    <DataTable class="freeze-first openings-table">
      {#snippet thead()}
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
      {/snippet}
      {#snippet sections()}
      {#each blocks as b (b.side)}
        <TeamBlock side={b.side} colspan={1 + RATES.length + SIDES.length * 2}>
          {#snippet head()}{b.side === '' ? S.match.rosterOther : teamOf(b.side)}{/snippet}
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
                <MetricTd pres={rateP(c.metric, p.steam)} format={(v) => fmtMetric(v, 'percent')} title={data.rateUnits.get(c.metric)?.error} />
              {/each}
              {#each SIDES as s (s.key)}
                <MetricTd cls={sideClassOf(s.key)} pres={sideP(SIDE_METRICS[0], p.steam, s.key)} format={(v) => fmtMetric(v, 'int')} title={data.sideUnits.get(SIDE_METRICS[0])?.error} />
                <MetricTd cls={sideClassOf(s.key)} pres={sideP(SIDE_METRICS[1], p.steam, s.key)} format={(v) => fmtMetric(v, 'int')} title={data.sideUnits.get(SIDE_METRICS[1])?.error} />
              {/each}
            </tr>
          {/each}
        </TeamBlock>
      {/each}
      {#if !data.players}
        <tbody>
          <tr><td colspan={1 + RATES.length + SIDES.length * 2}><PendingDot box /></td></tr>
        </tbody>
      {/if}
      {/snippet}
    </DataTable>
</div>
</div>

<style>
  /* The team blocks are TeamBlock's tbody and head row, so the table reaches them globally. */
  :global(.openings-table tbody.team-block + tbody.team-block td) {
    border-top: 1px solid var(--border, currentColor);
  }
  :global(.openings-table tr.team-head th) {
    padding-top: 0.6rem;
  }
</style>
