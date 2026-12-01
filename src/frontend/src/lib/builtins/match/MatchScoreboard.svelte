<script>
  import { ProfileLink } from 'spectra/helpers';
  import { SortTh } from 'spectra/helpers';
  import { namesOf, rosterOf, openRow, CONTROL_SELECTOR, whileCurrent, S, fmtMetric, fmtInt } from 'spectra/helpers';
  import { sideSwitchesOf, SQL_MATCH_SCORES } from 'spectra/helpers';
  import {
  readFrameBase,
  teamClass,
  readUnit,
  readDimUnit,
  cellValue,
  matchPres,
  STATE_WORD,
  sortRows,
} from 'spectra/helpers';
  import { MetricTd } from 'spectra/helpers';
  import { DASH, isSteam } from 'spectra/helpers';
  // The columns, in their order, all shown (no column toggles).
  const SCOREBOARD_COLUMNS = [
    ['match_kills', S.match.scoreK, 'int'],
    ['match_deaths', S.match.scoreD, 'int'],
    ['match_assists', S.match.scoreA, 'int'],
    ['match_total_damage', S.match.scoreDmg, 'int'],
    ['match_utility_weapon_damage', S.match.scoreUtil, 'int'],
    ['match_adr', S.match.colAdr, 'float1'],
    ['match_kast', S.match.scoreKast, 'percent'],
    ['match_hs_pct', S.match.scoreHs, 'percent'],
    ['match_kd', S.match.scoreKd, 'float2'],
    ['match_kda', S.match.scoreKda, 'float2'],
    ['match_plus_minus', S.match.scorePm, 'signed'],
    ['side_won_pct', S.match.scoreSideWon, 'percent'],
    ['match_two_k', S.match.score2k, 'int'],
    ['match_three_k', S.match.score3k, 'int'],
    ['match_four_k', S.match.score4k, 'int'],
    ['match_five_k', S.match.score5k, 'int'],
    ['match_entry_rate', S.match.scoreEntry, 'percent'],
    ['match_entry_kills', S.match.scoreOpenK, 'int'],
    ['match_entry_deaths', S.match.scoreOpenD, 'int'],
    ['match_entry_plus_minus', S.match.scoreOpenPm, 'int'],
    ['match_trade_kills', S.match.scoreTrade, 'int'],
    ['match_best_streak', S.match.scoreStreak, 'int'],
    ['match_dmg_no_kill', S.match.scoreDmgNoKill, 'int'],
    ['match_suicides', S.match.scoreSuicides, 'int'],
    ['match_teamkills', S.match.scoreTeamKills, 'int'],
    ['match_rounds_with_assist', S.match.scoreAssistRounds, 'int'],
    ['match_untraded_deaths', S.match.scoreUntradedDeaths, 'int'],
    ['match_damage_taken', S.match.scoreDamageTaken, 'int'],
    ['match_money_spent_total', S.match.scoreMoneySpent, 'int'],
    ['match_bomb_plants', S.match.scoreBombPlants, 'int'],
    ['match_bomb_defuses', S.match.scoreBombDefuses, 'int'],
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
  // The columns whose DESIGN wording says lower is better: their best value is the lowest.
  const LOWER_IS_BETTER = new Set(['match_deaths', 'match_entry_deaths', 'match_suicides', 'match_teamkills', 'match_untraded_deaths', 'match_damage_taken']);
  // A side-only column has no whole-match value: under Both sides it shows a dash, and under CT or T its
  // value is the side's own (SIDE_VALUE). It has no metric read of its own.
  const SIDE_ONLY = new Set(['side_won_pct']);
  const NO_VALUE = { state: 'fresh', error: '', doc: '', map: new Map() };
  // The team is the group header of each block, so it has no column.
  // The per-side reads (CR-021): the dim is the player's round side ('ct' or 't'), one row per player and side.
  const SIDE_METRICS = ['match_side_kills', 'match_side_deaths', 'match_side_assists', 'match_side_dmg', 'match_side_kast', 'match_side_rounds', 'match_side_plus_minus', 'match_side_won'];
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
    side_won_pct: (g) => ratio(g('match_side_won'), g('match_side_rounds')),
  };
  const SIDE_INPUTS = {
    match_adr: ['match_side_dmg', 'match_side_rounds'],
    match_kast: ['match_side_kast', 'match_side_rounds'],
    match_kd: ['match_side_kills', 'match_side_deaths'],
    match_kda: ['match_side_kills', 'match_side_assists', 'match_side_deaths'],
    side_won_pct: ['match_side_won', 'match_side_rounds'],
  };
  const ratio = (n, d) => (n == null || !d ? null : n / d);
  const perDeath = (n, d) => (n == null || d == null ? null : n / Math.max(d, 1));
  const sum2 = (a, b) => (a == null || b == null ? null : a + b);

  let data = $state(null);
  let sortStack = $state([{ key: 'match_kills', desc: true }]);
  let sideFilter = $state('both');
  const sortKey = $derived(sortStack[sortStack.length - 1].key);
  const sortDesc = $derived(sortStack[sortStack.length - 1].desc);
  // The unit each column shows: the match total, or under CT or T the side's own value.
  const shown = $derived.by(() => {
    const out = new Map();
    if (!data) return out;
    for (const c of COLUMNS) {
      if (sideFilter !== 'both') out.set(c.metric, sideUnit(c.metric, sideFilter));
      else out.set(c.metric, SIDE_ONLY.has(c.metric) ? NO_VALUE : data.byMetric.get(c.metric));
    }
    return out;
  });
  // The players with rounds on the filtered side (none under Both).
  const sideSteams = $derived(
    data && sideFilter !== 'both'
      ? new Set(data.sideByMetric.get('match_side_rounds').rows.filter((r) => r.dim === sideFilter).map((r) => r.subject))
      : null,
  );

  async function load(matchId) {
    if (matchId == null) return null;
    const names = COLUMNS.filter((c) => !SIDE_ONLY.has(c.metric)).map((c) => c.metric);
    const [roster, teamRows, switchRows, scoreRows, ...units] = await Promise.all([
      ...readFrameBase(spectra),
      spectra.query(SQL_MATCH_SCORES),
      ...names.map((n) => readUnit(spectra, n)),
      ...SIDE_METRICS.map((n) => readDimUnit(spectra, n)),
    ]);
    const byMetric = new Map(names.map((n, i) => [n, units[i]]));
    const sideByMetric = new Map(SIDE_METRICS.map((n, i) => [n, units[names.length + i]]));
    const rows = roster.rows.map((r) => ({ steam: r[0], name: r[1], side: r[2] }));
    const [scoreCt = null, scoreT = null] = scoreRows.rows[0] || [];
    return {
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      teamScores: { ct: scoreCt, t: scoreT },
      rows,
      byMetric,
      sideByMetric,
    };
  }

  // One column's unit for one side: each player's value from the side inputs read for that side. The
  // unit takes the first input that is not fresh as its state, so a calculating or failed input shows its word.
  function sideUnit(metric, side) {
    const inputs = (SIDE_INPUTS[metric] ?? []).map((n) => data.sideByMetric.get(n));
    const bad = inputs.find((u) => u.state !== 'fresh');
    const cols = new Map(
      SIDE_METRICS.map((n) => [n, new Map(data.sideByMetric.get(n).rows.filter((r) => r.dim === side).map((r) => [r.subject, r.value]))]),
    );
    const map = new Map();
    for (const p of data.rows) {
      const v = SIDE_VALUE[metric]?.((n) => cols.get(n).get(p.steam) ?? null);
      if (v != null) map.set(p.steam, v);
    }
    return { state: bad ? bad.state : 'fresh', error: bad ? bad.error : '', doc: data.byMetric.get(metric)?.doc ?? '', map };
  }

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      sortStack = [{ key: 'match_kills', desc: true }];
      sideFilter = 'both';
      // A failed read goes to the frame banner (the default sink of spectra.loadThen).
      spectra.loadThen(isCurrent, load(matchId), (d) => {
        data = d;
      });
    }),
  );

  // The value a row sorts on for one key: the name, or a stored value.
  function sortValueOf(key, p) {
    if (key === 'name') return p.name;
    return cellValue(shown.get(key), p.steam);
  }

  const sorted = $derived(data ? sortRows(data.rows, sortStack, sortValueOf) : []);

  // The rows the Side filter leaves: the players with rounds on that side (all under Both).
  const visible = $derived(sorted.filter((p) => sideSteams === null || sideSteams.has(p.steam)));
  // One block per team (the roster side), in CT, T, no-side order, under every side filter. A player's
  // team is not their round side, so a side never regroups them. A block with no visible row is not drawn.
  const TEAM_SIDES = ['ct', 't'];
  const blocks = $derived(
    !data
      ? []
      : [...TEAM_SIDES, ''].map((side) => ({
          side,
          rows: visible.filter((p) => (side === '' ? !TEAM_SIDES.includes(p.side) : p.side === side)),
        })).filter((b) => b.rows.length > 0),
  );
  // A team block's name, and its stored score (a dash for the no-side block).
  const teamName = (side) => (side === 'ct' ? data.teams.ct : side === 't' ? data.teams.t : S.match.rosterOther);
  const teamScore = (side) => {
    const v = side === 'ct' ? data.teamScores.ct : side === 't' ? data.teamScores.t : null;
    return v == null ? DASH : fmtInt(Number(v));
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
    if (SIDE_ONLY.has(metric)) return S.match.scoreSideWonTitle;
    const u = data.byMetric.get(metric);
    return (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }

  // The best value per column, as an ordering fact: the highest shown value,
  // or the lowest where the column is lower-is-better. A tie marks every tied row. It is taken over
  // every player, so the Side filter's hidden players do not move it; the Side filter swaps the shown values, so it does.
  const bestByMetric = $derived.by(() => {
    const out = new Map();
    if (!data) return out;
    for (const c of COLUMNS) {
      const u = shown.get(c.metric);
      const vals = data.rows.map((p) => cellValue(u, p.steam)).filter((v) => Number.isFinite(v));
      if (vals.length) out.set(c.metric, LOWER_IS_BETTER.has(c.metric) ? Math.min(...vals) : Math.max(...vals));
    }
    return out;
  });
  const isBest = (metric, steam) => {
    const best = bestByMetric.get(metric);
    return best !== undefined && cellValue(shown.get(metric), steam) === best;
  };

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
  {#if data}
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
            <SortTh label={c.label} cls="num" title={headerTitle(c.metric)} ariaSort={ariaSort(c.metric)} active={sortKey === c.metric} desc={sortDesc} onclick={() => toggleSort(c.metric)} />
          {/each}
        </tr>
      </thead>
      {#each blocks as b (b.side)}
        <tbody class="team-block">
          <tr class="team-head">
            <th class={teamClass(b.side)} scope="colgroup" colspan={COLUMNS.length + 1}>
              <span class="team-name">{teamName(b.side)}</span>
              <span class="team-score">{teamScore(b.side)}</span>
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
                  words={STATE_WORD}
                  title={u.error || (best ? S.match.scoreBest : '')}
                  cls={[best ? 'best' : '', sign].filter(Boolean).join(' ')}
                />
              {/each}
            </tr>
          {/each}
        </tbody>
      {/each}
    </table>
  {/if}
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
    background: var(--accent);
  }
</style>
