<script>
  import { DataTable } from 'spectra/helpers';
  import { Slot } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { markBestFn, teamBlocks, TeamBlock, reportSlot, directionTone, toggleSortStack, metricTitle, PENDING_READ, directionNames } from 'spectra/helpers';
  import { SortTh } from 'spectra/helpers';
  import { whileCurrent, progressive, S, fmtMetric, fmtInt } from 'spectra/helpers';
  import { metricCatalog, columnHeader } from 'spectra/helpers';
  import { matchReads, SQL_MATCH_SCORES, teamClass, unitAsReady, readDimUnitAsReady, cellValue, matchPres, sortRows } from 'spectra/helpers';
  import { MetricTd } from 'spectra/helpers';
  import { isSteam } from 'spectra/helpers';
  // The columns, in their order, all shown (no column toggles).
  const SCOREBOARD_COLUMNS = [
    ['match_kills', null, 'int'],
    ['match_deaths', null, 'int'],
    ['match_assists', null, 'int'],
    ['match_total_damage', null, 'int'],
    ['match_util_dmg', null, 'int'],
    ['match_adr', null, 'float1'],
    ['match_kast', S.match.scoreKast, 'percent'],
    ['match_hs_pct', S.match.scoreHs, 'percent'],
    ['match_kd', null, 'float2'],
    ['match_kda', null, 'float2'],
    ['match_plus_minus', S.match.scorePm, 'signed'],
    ['match_two_k', null, 'int'],
    ['match_three_k', null, 'int'],
    ['match_four_k', null, 'int'],
    ['match_five_k', null, 'int'],
    ['match_entry_rate', null, 'percent'],
    ['match_entry_kills', null, 'int'],
    ['match_entry_deaths', null, 'int'],
    ['match_entry_plus_minus', null, 'int'],
    ['match_trade_kills', S.match.scoreTrade, 'int'],
    ['match_best_streak', null, 'int'],
  ];

  // Match scoreboard: one block per team, the default layout (DESIGN 6.5). The
  // blocks run CT, then T, then the players with no side (the duels panel's
  // order). Click a header to sort on it: a new header sorts on top of the chain
  // built so far (the newest key is primary, earlier keys break its ties); a
  // click on the newest header reverses it. The chain starts at kills, highest
  // first, and orders the rows inside each block.
  // The Side filter (both, T or CT) never re-reads the match: it shows each player's values for that
  // side from the side reads fetched with the table, and hides the players who had no rounds on that side.
  let { spectra, context } = $props();

  const COLUMNS = SCOREBOARD_COLUMNS.map(([metric, label, format]) => ({ metric, label, format }));
  // The metric catalog by name, read once per match: a header reads the metric's own label (metricHeader).
  let catalog = $state(null);
  // A column's header: the metric's short name, else its title; a column given a literal keeps that text.
  const headerOf = (c) => columnHeader(catalog, c);
  // The columns whose catalog direction is lower (metrics.direction): their best value is the lowest.
  const LOWER_IS_BETTER = $derived(directionNames(catalog, 'lower'));
  // The team is the group header of each block, so it has no column.
  // The per-side reads (CR-021): the dim is the player's round side ('ct' or 't'), one row per player and side.
  // The ratio columns (ADR, KAST%, K/D, KDA) are stored side metrics (match_side_adr, match_side_kast_pct,
  // match_side_kd, match_side_kda): the view reads them and computes nothing.
  // The counted columns (util, HS, 2K..5K, the opening and trade counts, the streak) read their own side metrics.
  const SIDE_METRICS = ['match_side_kills', 'match_side_deaths', 'match_side_assists', 'match_side_dmg', 'match_side_rounds', 'match_side_plus_minus', 'match_side_adr', 'match_side_kast_pct', 'match_side_kd', 'match_side_kda', 'match_side_util_dmg', 'match_side_headshots', 'match_side_hs_pct', 'match_side_two_k', 'match_side_three_k', 'match_side_four_k', 'match_side_five_k', 'match_side_entry_kills', 'match_side_entry_deaths', 'match_side_entry_plus_minus', 'match_side_entry_rate', 'match_side_trade_kills', 'match_side_best_streak'];
  // A column's per-side value, from the stored side reads g(name) of one player. A column with no entry
  // has no per-side value, so under CT or T its cells are dashes.
  const SIDE_VALUE = {
    match_kills: (g) => g('match_side_kills'),
    match_deaths: (g) => g('match_side_deaths'),
    match_assists: (g) => g('match_side_assists'),
    match_total_damage: (g) => g('match_side_dmg'),
    match_plus_minus: (g) => g('match_side_plus_minus'),
    match_adr: (g) => g('match_side_adr'),
    match_kast: (g) => g('match_side_kast_pct'),
    match_kd: (g) => g('match_side_kd'),
    match_kda: (g) => g('match_side_kda'),
    match_util_dmg: (g) => g('match_side_util_dmg'),
    match_hs_pct: (g) => g('match_side_hs_pct'),
    match_two_k: (g) => g('match_side_two_k'),
    match_three_k: (g) => g('match_side_three_k'),
    match_four_k: (g) => g('match_side_four_k'),
    match_five_k: (g) => g('match_side_five_k'),
    match_entry_rate: (g) => g('match_side_entry_rate'),
    match_entry_kills: (g) => g('match_side_entry_kills'),
    match_entry_deaths: (g) => g('match_side_entry_deaths'),
    match_entry_plus_minus: (g) => g('match_side_entry_plus_minus'),
    match_trade_kills: (g) => g('match_side_trade_kills'),
    match_best_streak: (g) => g('match_side_best_streak'),
  };
  // The stored read each ratio column's state comes from.
  const SIDE_INPUTS = {
    match_adr: ['match_side_adr'],
    match_kast: ['match_side_kast_pct'],
    match_kd: ['match_side_kd'],
    match_kda: ['match_side_kda'],
    match_hs_pct: ['match_side_hs_pct'],
    match_entry_rate: ['match_side_entry_rate'],
  };

  // The reads, each its own slot: the roster, the team names, the stored team scores, one unit per column and one
  // unit per side metric. The table draws at once; each cell, header and score fills in as its read arrives.
  // A read's state object, the one shape a Slot reads: pending until it settles, then its word.
  const teamReads = matchReads(() => spectra);
  const roster = $derived(teamReads.roster);
  let scores = $state(null);
  // The score read as a state object (a failure shows in the team's score).
  let scoresRead = $state(PENDING_READ);
  let byMetric = $state(new Map());
  let sideByMetric = $state(new Map());
  let sortStack = $state([{ key: 'match_kills', desc: true }]);
  let sideFilter = $state('both');
  const sortKey = $derived(sortStack[sortStack.length - 1].key);
  const sortDesc = $derived(sortStack[sortStack.length - 1].desc);
  const rows = $derived(roster ? roster.map((r) => ({ steam: r[0], name: r[1], side: r[2] })) : []);
  // The unit each column shows: the match total, or under CT or T the side's own value (pending until its inputs are in).
  const shown = $derived.by(() => {
    const out = new Map();
    for (const c of COLUMNS) {
      if (sideFilter !== 'both') out.set(c.metric, sideUnit(c.metric, sideFilter));
      else out.set(c.metric, byMetric.get(c.metric));
    }
    return out;
  });
  // The players with rounds on the filtered side (none under Both; every player while the side reads are in flight).
  const sideSteams = $derived.by(() => {
    if (sideFilter === 'both' || !sideByMetric.get('match_side_rounds')) return null;
    return new Set(sideByMetric.get('match_side_rounds').rows.filter((r) => r.dim === sideFilter).map((r) => r.subject));
  });

  // One column's unit for one side: each player's value from the side inputs read for that side. The
  // unit takes the first input that is not fresh as its state, so a calculating or failed input shows its word.
  // Undefined until every side input it needs has arrived.
  function sideUnit(metric, side) {
    const inputs = (SIDE_INPUTS[metric] ?? []).map((n) => sideByMetric.get(n));
    if (inputs.some((u) => !u) || SIDE_METRICS.some((n) => !sideByMetric.get(n))) return undefined;
    const bad = inputs.find((u) => u.state !== 'fresh');
    const cols = new Map(
      SIDE_METRICS.map((n) => [n, new Map(sideByMetric.get(n).rows.filter((r) => r.dim === side).map((r) => [r.subject, r.value]))]),
    );
    const map = new Map();
    for (const p of rows) {
      const v = SIDE_VALUE[metric]?.((n) => cols.get(n).get(p.steam) ?? null);
      if (v != null) map.set(p.steam, v);
    }
    return { state: bad ? bad.state : 'fresh', error: bad ? bad.error : '', doc: byMetric.get(metric)?.doc ?? '', map };
  }

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      sortStack = [{ key: 'match_kills', desc: true }];
      sideFilter = 'both';
      teamReads.reset();
      scores = null;
      scoresRead = PENDING_READ;
      byMetric = new Map();
      sideByMetric = new Map();
      catalog = null;
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      const failed = reportSlot(spectra);
      reads.add('catalog', () => metricCatalog(spectra), { apply: (m) => (catalog = m) });
      teamReads.add(reads);
      reads.add('scores', () => spectra.queryAsReady(SQL_MATCH_SCORES), {
        apply: (r) => {
          const [ct = null, t = null] = r.rows[0] || [];
          scores = { ct, t };
          scoresRead = { state: 'value', value: scores, error: '' };
        },
        fail: (e, slot) => {
          failed(e, slot);
          scoresRead = { state: 'failed', value: null, error: slot.error };
        },
      });
      for (const c of COLUMNS) {
        reads.add(c.metric, () => unitAsReady(spectra, c.metric), { apply: (u) => (byMetric = new Map(byMetric).set(c.metric, u)) });
      }
      for (const n of SIDE_METRICS) {
        reads.add('side:' + n, () => readDimUnitAsReady(spectra, n), { apply: (u) => (sideByMetric = new Map(sideByMetric).set(n, u)) });
      }
    }),
  );

  // The value a row sorts on for one key: the name, or a stored value.
  function sortValueOf(key, p) {
    if (key === 'name') return p.name;
    return cellValue(shown.get(key), p.steam);
  }

  const sorted = $derived(sortRows(rows, sortStack, sortValueOf));

  // The rows the Side filter leaves: the players with rounds on that side (all under Both).
  const visible = $derived(sorted.filter((p) => sideSteams === null || sideSteams.has(p.steam)));
  // One block per team (the roster side), in CT, T, no-side order, under every side filter. A player's
  // team is not their round side, so a side never regroups them. A block with no visible row is not drawn.
  const blocks = $derived(teamBlocks(visible));
  // A team block's name, and its stored score, each as the state object its Slot reads. The score of the
  // no-side block has no score: no data; a team's score with no stored value has no data.
  const teamNameRead = (side) => teamReads.nameRead(side, S.match.rosterOther);
  const teamScoreRead = (side) => {
    if (scoresRead.state !== 'value') return scoresRead;
    if (side !== 'ct' && side !== 't') return { state: 'nodata', value: null, error: '' };
    const v = side === 'ct' ? scores.ct : scores.t;
    return v == null ? { state: 'nodata', value: null, error: '' } : { state: 'value', value: fmtInt(Number(v)), error: '' };
  };

  // A click on the newest key reverses it; a click on any other key pushes it
  // on top of the chain, so the keys already sorted keep ordering its ties.
  function toggleSort(key) {
    sortStack = toggleSortStack(sortStack, key);
  }

  // A metric header's tooltip: its formula (the catalog's doc, else the metric
  // name), plus the engine's error when it failed.

  // The best value per column, as an ordering fact: the highest shown value,
  // or the lowest where the column is lower-is-better. A tie marks every tied row. It is taken over
  // every player, so the Side filter's hidden players do not move it; the Side filter swaps the shown values, so it does.
  const isBest = $derived(markBestFn(COLUMNS.map((c) => c.metric), rows, (m) => shown.get(m), LOWER_IS_BETTER));

  // A signed column shows a plus sign on a positive value; the rest is fmtMetric's text.
  function fmtCell(format, v) {
    const text = fmtMetric(v, format === 'signed' ? 'int' : format);
    return format === 'signed' && v > 0 ? '+' + text : text;
  }
  // A signed column's cell is coloured by the sign of its stored value: favourable above zero,
  // unfavourable below, neutral at zero or with no value. The class is chosen from the sign alone.
  // The tone reads the catalog direction: a lower-is-better signed value flips its sign first.
  function signCls(metric, format, v) {
    if (format !== 'signed') return '';
    return directionTone(catalog?.get(metric)?.direction, v);
  }

  function ariaSort(key) {
    if (sortKey !== key) return 'none';
    return sortDesc ? 'descending' : 'ascending';
  }
</script>

<div>
    <div class="scoreboard-filters" role="group" aria-label={S.match.scoreFiltersAria}>
      <label>
        {S.match.scoreSideLabel}
        <select bind:value={sideFilter}>
          <option value="both">{S.match.scoreSideBoth}</option>
          <option value="t">{S.match.scoreSideT}</option>
          <option value="ct">{S.match.scoreSideCt}</option>
        </select>
      </label>
    </div>
    <DataTable class="freeze-first scoreboard">
      {#snippet thead()}
        <tr>
          <SortTh label={S.match.colName} cls="num" ariaSort={ariaSort('name')} active={sortKey === 'name'} desc={sortDesc} onclick={() => toggleSort('name')} />
          {#each COLUMNS as c (c.metric)}
            <SortTh label={headerOf(c)} cls="num" title={metricTitle(byMetric.get(c.metric), c.metric)} ariaSort={ariaSort(c.metric)} active={sortKey === c.metric} desc={sortDesc} onclick={() => toggleSort(c.metric)} />
          {/each}
        </tr>
      {/snippet}
      {#snippet sections()}
      {#each blocks as b (b.side)}
        <TeamBlock side={b.side} colspan={COLUMNS.length + 1}>
          {#snippet head()}
            <span class="team-name"><Slot read={teamNameRead(b.side)} /></span>
            <span class="team-score"><Slot read={teamScoreRead(b.side)} /></span>
          {/snippet}
          {#each b.rows as p (p.steam)}
            {const cls = $derived(teamClass(p.side))}
            <tr>
              <td class="num name-cell {cls}">
                {#if isSteam(p.steam)}
                  <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" stopRow cls={cls} />
                {:else}
                  {p.name}
                {/if}
              </td>
              {#each COLUMNS as c (c.metric)}
                {const u = $derived(shown.get(c.metric))}
                {const best = $derived(isBest(c.metric, p.steam))}
                {const sign = $derived(signCls(c.metric, c.format, cellValue(u, p.steam)))}
                <MetricTd
                  pres={matchPres(u, p.steam)}
                  format={(v) => fmtCell(c.format, v)}
                  title={u?.error || (best ? S.match.scoreBest : '')}
                  cls={[best ? 'best' : '', sign].filter(Boolean).join(' ')}
                />
              {/each}
            </tr>
          {/each}
        </TeamBlock>
      {/each}
      {/snippet}
    </DataTable>
</div>

<style>
  .scoreboard-filters {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem 1.25rem;
    margin-bottom: 0.5rem;
  }
  .scoreboard-filters label {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
  }
  /* The team blocks are TeamBlock's tbody and head row, so the table reaches them globally. */
  :global(.scoreboard tbody.team-block + tbody.team-block td) {
    border-top: 1px solid var(--border, currentColor);
  }
  :global(.scoreboard tr.team-head th) {
    padding-top: 0.6rem;
  }
  :global(.scoreboard) .team-score {
    margin-left: 0.6rem;
    font-variant-numeric: tabular-nums;
  }
</style>
