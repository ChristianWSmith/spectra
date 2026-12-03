<script>
  import { Slot } from 'spectra/helpers';
  import { teamNameOf } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { bestMarks, isBestMark } from 'spectra/helpers';
  import { teamBlocks } from 'spectra/helpers';
  import { SortTh } from 'spectra/helpers';
  import { namesOf, rosterOf, openRow, CONTROL_SELECTOR, whileCurrent, progressive, S, fmtMetric, fmtInt } from 'spectra/helpers';
  import { metricCatalog, metricHeader } from 'spectra/helpers';
  import { SQL_ROSTER, SQL_TEAMS, SQL_MATCH_SCORES, teamClass, unitAsReady, readDimUnitAsReady, cellValue, matchPres, sortRows } from 'spectra/helpers';
  import { MetricTd } from 'spectra/helpers';
  import { isSteam } from 'spectra/helpers';
  // The columns, in their order, all shown (no column toggles).
  const SCOREBOARD_COLUMNS = [
    ['match_kills', null, 'int'],
    ['match_deaths', null, 'int'],
    ['match_assists', null, 'int'],
    ['match_total_damage', null, 'int'],
    ['match_utility_weapon_damage', null, 'int'],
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
  // first, and orders the rows inside each block. A row opens the replay
  // following that player.
  // The Side filter (both, T or CT) never re-reads the match: it shows each player's values for that
  // side from the side reads fetched with the table, and hides the players who had no rounds on that side.
  let { spectra, context, back = '' } = $props();

  const COLUMNS = SCOREBOARD_COLUMNS.map(([metric, label, format]) => ({ metric, label, format }));
  // The metric catalog by name, read once per match: a header reads the metric's own label (metricHeader).
  let catalog = $state(null);
  // A column's header: the metric's short name, else its title; a column given a literal keeps that text.
  const headerOf = (c) => (c.label != null ? c.label : catalog ? metricHeader(catalog.get(c.metric), c.metric) : '');
  // The columns whose DESIGN wording says lower is better: their best value is the lowest.
  const LOWER_IS_BETTER = new Set(['match_deaths', 'match_entry_deaths']);
  // The team is the group header of each block, so it has no column.
  // The per-side reads (CR-021): the dim is the player's round side ('ct' or 't'), one row per player and side.
  const SIDE_METRICS = ['match_side_kills', 'match_side_deaths', 'match_side_assists', 'match_side_dmg', 'match_side_kast', 'match_side_rounds', 'match_side_plus_minus'];
  // A column's per-side value, from the stored side inputs g(name) of one player. A ratio is over the
  // player's rounds on that side; K/D and KDA divide by at least one death, as the match metrics do.
  // A column with no entry has no per-side value, so under CT or T its cells are dashes.
  const SIDE_VALUE = {
    match_kills: (g) => g('match_side_kills'),
    match_deaths: (g) => g('match_side_deaths'),
    match_assists: (g) => g('match_side_assists'),
    match_total_damage: (g) => g('match_side_dmg'),
    match_plus_minus: (g) => g('match_side_plus_minus'),
    match_adr: (g) => ratio(g('match_side_dmg'), g('match_side_rounds')),
    match_kast: (g) => ratio(g('match_side_kast'), g('match_side_rounds')),
    match_kd: (g) => perDeath(g('match_side_kills'), g('match_side_deaths')),
    match_kda: (g) => perDeath(sum2(g('match_side_kills'), g('match_side_assists')), g('match_side_deaths')),
  };
  const SIDE_INPUTS = {
    match_adr: ['match_side_dmg', 'match_side_rounds'],
    match_kast: ['match_side_kast', 'match_side_rounds'],
    match_kd: ['match_side_kills', 'match_side_deaths'],
    match_kda: ['match_side_kills', 'match_side_assists', 'match_side_deaths'],
  };
  const ratio = (n, d) => (n == null || !d ? null : n / d);
  const perDeath = (n, d) => (n == null || d == null ? null : n / Math.max(d, 1));
  const sum2 = (a, b) => (a == null || b == null ? null : a + b);

  // The reads, each its own slot: the roster, the team names, the stored team scores, one unit per column and one
  // unit per side metric. The table draws at once; each cell, header and score fills in as its read arrives.
  // A read's state object, the one shape a Slot reads: pending until it settles, then its word.
  const PENDING_READ = { state: 'pending', value: null, error: '' };
  let roster = $state(null);
  let teams = $state(null);
  let scores = $state(null);
  // The roster, team and score reads as state objects (a failure shows in the team's name or score).
  let rosterRead = $state(PENDING_READ);
  let teamsRead = $state(PENDING_READ);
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
      roster = null;
      teams = null;
      scores = null;
      rosterRead = PENDING_READ;
      teamsRead = PENDING_READ;
      scoresRead = PENDING_READ;
      byMetric = new Map();
      sideByMetric = new Map();
      catalog = null;
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      const failed = (_, slot) => spectra.report(slot.cause);
      reads.add('catalog', () => metricCatalog(spectra), { apply: (m) => (catalog = m) });
      reads.add('roster', () => spectra.queryAsReady(SQL_ROSTER), {
        apply: (r) => {
          roster = r.rows;
          rosterRead = { state: 'value', value: r.rows, error: '' };
        },
        fail: (e, slot) => {
          failed(e, slot);
          rosterRead = { state: 'failed', value: null, error: slot.error };
        },
      });
      reads.add('teams', () => spectra.queryAsReady(SQL_TEAMS), {
        apply: (r) => {
          teams = r.rows;
          teamsRead = { state: 'value', value: r.rows, error: '' };
        },
        fail: (e, slot) => {
          failed(e, slot);
          teamsRead = { state: 'failed', value: null, error: slot.error };
        },
      });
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
  const teamNameRead = (side) => {
    const failedRead = [teamsRead, rosterRead].find((r) => r.state === 'failed');
    if (failedRead) return failedRead;
    if (!teams || !roster) return PENDING_READ;
    return { state: 'value', value: teamNameOf(namesOf(teams, rosterOf(roster)), side, S.match.rosterOther), error: '' };
  };
  const teamScoreRead = (side) => {
    if (scoresRead.state !== 'value') return scoresRead;
    if (side !== 'ct' && side !== 't') return { state: 'nodata', value: null, error: '' };
    const v = side === 'ct' ? scores.ct : scores.t;
    return v == null ? { state: 'nodata', value: null, error: '' } : { state: 'value', value: fmtInt(Number(v)), error: '' };
  };

  // A click on the newest key reverses it; a click on any other key pushes it
  // on top of the chain, so the keys already sorted keep ordering its ties.
  function toggleSort(key) {
    const last = sortStack[sortStack.length - 1];
    if (last.key === key) sortStack = [...sortStack.slice(0, -1), { key, desc: !last.desc }];
    else sortStack = [...sortStack, { key, desc: true }];
  }

  // A metric header's tooltip: its formula (the catalog's doc, else the metric
  // name), plus the engine's error when it failed.
  function headerTitle(metric) {
    const u = byMetric.get(metric);
    return u ? (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '') : metric;
  }

  // The best value per column, as an ordering fact: the highest shown value,
  // or the lowest where the column is lower-is-better. A tie marks every tied row. It is taken over
  // every player, so the Side filter's hidden players do not move it; the Side filter swaps the shown values, so it does.
  const bestByMetric = $derived(
    bestMarks(COLUMNS.map((c) => c.metric), rows, (m) => shown.get(m), LOWER_IS_BETTER),
  );
  const isBest = (metric, steam) => isBestMark(bestByMetric, metric, shown.get(metric), steam);

  // A signed column shows a plus sign on a positive value; the rest is fmtMetric's text.
  function fmtCell(format, v) {
    const text = fmtMetric(v, format === 'signed' ? 'int' : format);
    return format === 'signed' && v > 0 ? '+' + text : text;
  }
  // A signed column's cell is coloured by the sign of its stored value: favourable above zero,
  // unfavourable below, neutral at zero or with no value. The class is chosen from the sign alone.
  function signCls(format, v) {
    if (format !== 'signed') return '';
    return v > 0 ? 'cmp-good' : v < 0 ? 'cmp-bad' : '';
  }

  const follow = (steam) => spectra.followPlayer(steam, back);

  function ariaSort(key) {
    if (sortKey !== key) return 'none';
    return sortDesc ? 'descending' : 'ascending';
  }
</script>

<div class="table-scroll">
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
    <table class="data-table freeze-first scoreboard">
      <thead>
        <tr>
          <SortTh label={S.match.colName} cls="num" ariaSort={ariaSort('name')} active={sortKey === 'name'} desc={sortDesc} onclick={() => toggleSort('name')} />
          {#each COLUMNS as c (c.metric)}
            <SortTh label={headerOf(c)} cls="num" title={headerTitle(c.metric)} ariaSort={ariaSort(c.metric)} active={sortKey === c.metric} desc={sortDesc} onclick={() => toggleSort(c.metric)} />
          {/each}
        </tr>
      </thead>
      {#each blocks as b (b.side)}
        <tbody class="team-block">
          <tr class="team-head">
            <th class={teamClass(b.side)} scope="colgroup" colspan={COLUMNS.length + 1}>
              <span class="team-name"><Slot read={teamNameRead(b.side)} /></span>
              <span class="team-score"><Slot read={teamScoreRead(b.side)} /></span>
            </th>
          </tr>
          {#each b.rows as p (p.steam)}
            {@const cls = teamClass(p.side)}
            <tr
              class="clickable"
              tabindex="0"
              {...openRow(() => follow(p.steam), { ignore: CONTROL_SELECTOR, enterOnly: true })}
            >
              <td class="num name-cell {cls}">
                {#if isSteam(p.steam)}
                  <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" stopRow cls={cls} />
                {:else}
                  {p.name}
                {/if}
              </td>
              {#each COLUMNS as c (c.metric)}
                {@const u = shown.get(c.metric)}
                {@const best = isBest(c.metric, p.steam)}
                {@const sign = signCls(c.format, cellValue(u, p.steam))}
                <MetricTd
                  pres={matchPres(u, p.steam)}
                  format={(v) => fmtCell(c.format, v)}
                  title={u?.error || (best ? S.match.scoreBest : '')}
                  cls={[best ? 'best' : '', sign].filter(Boolean).join(' ')}
                />
              {/each}
            </tr>
          {/each}
        </tbody>
      {/each}
    </table>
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
  .scoreboard tbody.team-block + tbody.team-block td {
    border-top: 1px solid var(--border, currentColor);
  }
  .scoreboard tr.team-head th {
    text-align: left;
    font-weight: 600;
    padding-top: 0.6rem;
  }
  .scoreboard .team-score {
    margin-left: 0.6rem;
    font-variant-numeric: tabular-nums;
  }
  .scoreboard td.best {
    position: relative;
    padding-right: 1.1rem;
  }
  /* The sign colours (the favourable and unfavourable pair the other comparisons use). */
  .scoreboard td.cmp-good {
    color: var(--success);
  }
  .scoreboard td.cmp-bad {
    color: var(--danger);
  }
  /* The best-in-column dot: 6 px, at the cell's right edge, not a border. */
  .scoreboard td.best::after {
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
