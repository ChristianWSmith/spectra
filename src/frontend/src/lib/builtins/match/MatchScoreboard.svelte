<script>
  import { ProfileLink } from 'spectra/helpers';
  import { SortTh } from 'spectra/helpers';
  import { namesOf, rosterOf, openRow, CONTROL_SELECTOR, whileCurrent, S, fmtMetric, fmtInt } from 'spectra/helpers';
  import { sideSwitchesOf, SQL_MATCH_SCORES } from 'spectra/helpers';
  import {
  readFrameBase,
  teamClass,
  readUnit,
  cellValue,
  matchPres,
  STATE_WORD,
  sortRows,
} from 'spectra/helpers';
  import { MetricTd } from 'spectra/helpers';
  import { DASH, isSteam } from 'spectra/helpers';
  const SCOREBOARD_COLUMNS = [
    ['kills', S.match.scoreK, 'int'],
    ['deaths', S.match.scoreD, 'int'],
    ['total_damage', S.match.scoreDmg, 'int'],
    ['utility_damage', S.match.scoreUtil, 'int'],
    ['mvps', S.match.scoreMvps, 'int'],
    ['assists', S.match.scoreA, 'int'],
    ['adr', S.match.colAdr, 'float1'],
    ['kast', S.match.scoreKast, 'percent'],
    ['hs_pct', S.match.scoreHs, 'percent'],
    ['kd', S.match.scoreKd, 'float2'],
    ['kda', S.match.scoreKda, 'float2'],
    ['plus_minus', S.match.scorePm, 'signed'],
    ['two_k', S.match.score2k, 'int'],
    ['three_k', S.match.score3k, 'int'],
    ['four_k', S.match.score4k, 'int'],
    ['five_k', S.match.score5k, 'int'],
    ['entry_kills', S.match.scoreOpenK, 'int'],
    ['entry_deaths', S.match.scoreOpenD, 'int'],
    ['trade_kills', S.match.scoreTrade, 'int'],
    ['best_streak', S.match.scoreStreak, 'int'],
  ];

  // Match scoreboard: one block per team, the default layout (DESIGN 6.5). The
  // blocks run CT, then T, then the players with no side (the duels panel's
  // order). Click a header to sort on it: a new header sorts on top of the chain
  // built so far (the newest key is primary, earlier keys break its ties); a
  // click on the newest header reverses it. The chain starts at kills, highest
  // first, and orders the rows inside each block. A row opens the replay
  // following that player.
  // The filters order or hide the fetched rows only: the side (both, T or CT)
  // and one player's row. They never re-read the match.
  let { spectra, context, back = '' } = $props();

  const COLUMNS = SCOREBOARD_COLUMNS.map(([metric, label, format]) => ({ metric, label, format }));
  // The columns whose DESIGN wording says lower is better: their best value is the lowest.
  const LOWER_IS_BETTER = new Set(['deaths', 'entry_deaths']);
  // The default visible metric columns (owner ruling R10: a core set of about eight). The team is the
  // group header of each block, so it has no column. Every other metric stays one click away in the
  // Columns control; sorting and the best marks read all of them either way.
  const CORE_COLUMNS = new Set(['kills', 'deaths', 'total_damage', 'mvps', 'assists', 'adr', 'kast', 'hs_pct', 'plus_minus']);

  let data = $state(null);
  let sortStack = $state([{ key: 'kills', desc: true }]);
  let sideFilter = $state('both');
  let playerFilter = $state('');
  let shown = $state(new Set(CORE_COLUMNS));
  const shownColumns = $derived(COLUMNS.filter((c) => shown.has(c.metric)));
  const sortKey = $derived(sortStack[sortStack.length - 1].key);
  const sortDesc = $derived(sortStack[sortStack.length - 1].desc);

  async function load(matchId) {
    if (matchId == null) return null;
    const names = COLUMNS.map((c) => c.metric);
    const [roster, teamRows, switchRows, scoreRows, ...units] = await Promise.all([
      ...readFrameBase(spectra),
      spectra.query(SQL_MATCH_SCORES),
      ...names.map((n) => readUnit(spectra, n)),
    ]);
    const byMetric = new Map(names.map((n, i) => [n, units[i]]));
    const rows = roster.rows.map((r) => ({ steam: r[0], name: r[1], side: r[2], score: r[3] }));
    const [scoreCt = null, scoreT = null] = scoreRows.rows[0] || [];
    return {
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      teamScores: { ct: scoreCt, t: scoreT },
      rows,
      byMetric,
    };
  }

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      sortStack = [{ key: 'kills', desc: true }];
      sideFilter = 'both';
      playerFilter = '';
      shown = new Set(CORE_COLUMNS);
      // A failed read goes to the frame banner (the default sink of spectra.loadThen).
      spectra.loadThen(isCurrent, load(matchId), (d) => {
        data = d;
      });
    }),
  );

  // The value a row sorts on for one key: the name, the side code, the score,
  // or a stored value.
  function sortValueOf(key, p) {
    if (key === 'name') return p.name;
    if (key === 'score') return p.score;
    return cellValue(data.byMetric.get(key), p.steam);
  }

  const sorted = $derived(data ? sortRows(data.rows, sortStack, sortValueOf) : []);

  // The rows the filters leave: the side, then one player. Best marks are not
  // taken from these (they are the match's best, so a filter does not move them).
  const visible = $derived(
    sorted.filter(
      (p) => (sideFilter === 'both' || p.side === sideFilter) && (playerFilter === '' || p.steam === playerFilter),
    ),
  );
  // One block per team, in CT, T, no-side order. A block with no visible row is not drawn.
  const TEAM_SIDES = ['ct', 't'];
  const blocks = $derived(
    data
      ? [...TEAM_SIDES, ''].map((side) => ({
          side,
          rows: visible.filter((p) => (side === '' ? !TEAM_SIDES.includes(p.side) : p.side === side)),
        })).filter((b) => b.rows.length > 0)
      : [],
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

  // The Columns control: one metric shown or hidden. The sort stack and the best marks do not move.
  function setColumn(metric, on) {
    const next = new Set(shown);
    if (on) next.add(metric);
    else next.delete(metric);
    shown = next;
  }

  // A metric header's tooltip: its formula (the catalog's doc, else the metric
  // name), plus the engine's error when it failed.
  function headerTitle(metric) {
    const u = data.byMetric.get(metric);
    return (u.doc || metric) + (u.error ? S.builtins.couldntCalculate + u.error : '');
  }

  // The best value per column, as an ordering fact: the highest stored value,
  // or the lowest where the column is lower-is-better. A tie marks every tied row.
  const bestByMetric = $derived.by(() => {
    const out = new Map();
    if (!data) return out;
    for (const c of COLUMNS) {
      const u = data.byMetric.get(c.metric);
      const vals = data.rows.map((p) => cellValue(u, p.steam)).filter((v) => Number.isFinite(v));
      if (vals.length) out.set(c.metric, LOWER_IS_BETTER.has(c.metric) ? Math.min(...vals) : Math.max(...vals));
    }
    return out;
  });
  const isBest = (metric, steam) => {
    const best = bestByMetric.get(metric);
    return best !== undefined && cellValue(data.byMetric.get(metric), steam) === best;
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
      <label>
        {S.match.scorePlayerLabel}
        <select bind:value={playerFilter}>
          <option value="">{S.match.scorePlayerAll}</option>
          {#each data.rows as p (p.steam)}
            <option value={p.steam}>{p.name}</option>
          {/each}
        </select>
      </label>
      <details class="scoreboard-columns">
        <summary>{S.match.scoreColumnsLabel}</summary>
        <div class="scoreboard-columns-list" role="group" aria-label={S.match.scoreColumnsLabel}>
          {#each COLUMNS as c (c.metric)}
            <label>
              <input type="checkbox" checked={shown.has(c.metric)} onchange={(e) => setColumn(c.metric, e.currentTarget.checked)} />
              {c.label}
            </label>
          {/each}
        </div>
      </details>
    </div>
    <table class="data-table freeze-first scoreboard">
      <thead>
        <tr>
          <SortTh label={S.match.colName} cls="num" ariaSort={ariaSort('name')} active={sortKey === 'name'} desc={sortDesc} onclick={() => toggleSort('name')} />
          <SortTh label={S.match.colScore} cls="num" ariaSort={ariaSort('score')} active={sortKey === 'score'} desc={sortDesc} onclick={() => toggleSort('score')} />
          {#each shownColumns as c (c.metric)}
            <SortTh label={c.label} cls="num" title={headerTitle(c.metric)} ariaSort={ariaSort(c.metric)} active={sortKey === c.metric} desc={sortDesc} onclick={() => toggleSort(c.metric)} />
          {/each}
        </tr>
      </thead>
      {#each blocks as b (b.side)}
        <tbody class="team-block">
          <tr class="team-head">
            <th class={teamClass(b.side)} scope="colgroup" colspan={shownColumns.length + 2}>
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
              <td class="num">
                {fmtInt(Number(p.score))}
              </td>
              {#each shownColumns as c (c.metric)}
                {@const u = data.byMetric.get(c.metric)}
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
  .scoreboard-columns-list {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem 1rem;
    margin-top: 0.4rem;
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
