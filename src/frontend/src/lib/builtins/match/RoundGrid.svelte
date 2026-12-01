<script>
  import { teamNameOf } from 'spectra/helpers';
  import { ProfileLink, namesOf, rosterOf, whileCurrent, S, fmtMetric, sideSwitchesOf, isSteam } from 'spectra/helpers';
  import { readFrameBase, readDimUnit, dimPres, teamClass, STATE_WORD, DASH } from 'spectra/helpers';
  import { openReplay, matchPath, entryLoopSpan, openRow, SQL_ROUNDS, roundOf, fill } from 'spectra/helpers';

  // The round-events grid (DESIGN 4.15), on the Rounds tab, transposed (R-GRID): one row per round, one column
  // per player (the match's human roster, grouped by team under a team header row), the round number as the
  // frozen first column. A cell is the stored round_events_grid row for that player and
  // round: its value is the capped damage, shaded from zero to the match maximum (the stored 'max' row).
  // The kills, assists and deaths are the stored round-grain metrics raw_round_kills, raw_round_assists and
  // raw_round_deaths, read per round (the same counting rules as the grid's row_json; a panel cannot read
  // row_json). A missing value is a dash, never a zero. The view orders, groups, formats and labels; it
  // sums nothing. The shade is a presentation scale of the stored value, not a number shown.
  let { spectra, context, back = '' } = $props();
  // A cell opens the replay following that player at that round (CR3-021).

  // The round-grain counts, read per round with the round bound (EconRounds reads the same way). The
  // keys are the order of the three reads in load().
  const COUNT_KEYS = ['kills', 'assists', 'deaths'];
  // A read that rejects is reported and reads as nothing (its cells are dashes).
  const settled = (p) =>
    p.then(
      (m) => m,
      (e) => {
        spectra.report(e);
        return null;
      },
    );
  const SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);

  async function load(matchId) {
    if (matchId == null) return null;
    const [roster, teamRows, switchRows, grid, roundRows] = await Promise.all([
      ...readFrameBase(spectra),
      readDimUnit(spectra, 'match_round_events_grid'),
      spectra.query(SQL_ROUNDS),
    ]);
    // Each round's tick span, for the replay a cell opens.
    const spans = new Map(roundRows.rows.map(roundOf).map((r) => [r.number, { start: r.startTick, end: r.endTick }]));
    const players = rosterOf(roster.rows).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
    // The rows: CT, then T, then anyone with no side; within a side, by name.
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    players.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    // The columns: the rounds the grid stores a row for, in round order (the 'max' row has no subject).
    const rounds = [
      ...new Set(grid.rows.filter((r) => r.subject !== '' && r.dim !== '').map((r) => Number(r.dim))),
    ]
      .filter((n) => Number.isFinite(n))
      .sort((a, b) => a - b);
    const max = grid.rows.find((r) => r.subject === '' && r.dim === 'max');
    // The per-round counts: one map per round and count, keyed by player. A failed or unfresh read is an
    // empty map, so its cells read as a dash. Each metric is named as a literal (the reference is tracked).
    const reads = await Promise.all(
      rounds.map((round) =>
        Promise.all([
          settled(spectra.metric('raw_round_kills', { match_id: matchId, round })),
          settled(spectra.metric('raw_round_assists', { match_id: matchId, round })),
          settled(spectra.metric('raw_round_deaths', { match_id: matchId, round })),
        ]),
      ),
    );
    const counts = new Map();
    rounds.forEach((round, i) => {
      const by = {};
      COUNT_KEYS.forEach((k, j) => {
        const m = reads[i][j];
        const map = new Map();
        if (m && m.state === 'fresh') for (const v of m.rows) map.set(v.subject, v.value);
        by[k] = map;
      });
      counts.set(round, by);
    });
    // The groups: a header per team (CT, T, no side), then the players of that side.
    const groups = [];
    for (const p of players) {
      const last = groups[groups.length - 1];
      if (last && last.side === p.side) last.players.push(p);
      else groups.push({ side: p.side, players: [p] });
    }
    return {
      id: matchId,
      spans,
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      grid,
      max: max && max.value != null ? max.value : null,
      rounds,
      counts,
      players,
      groups,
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

  // A count cell's text: the stored value, or a dash when the round or the player has none.
  function countText(round, kind, steam) {
    const map = data.counts.get(round)?.[kind];
    if (!map || !map.has(steam)) return DASH;
    const v = map.get(steam);
    return v == null ? DASH : fmtMetric(v, 'int');
  }

  // The shade of a damage cell: the square root of the stored value over the stored maximum, 0 to 1.
  function shadeOf(value) {
    if (!(data.max > 0) || !(value > 0)) return 0;
    return Math.min(1, Math.sqrt(value / data.max));
  }

  // The replay at the round, its span looped, following the player; back to this tab.
  function watchPlayerRound(steam, round) {
    const r = data.spans.get(round);
    const start = r && Number.isFinite(r.start) ? r.start : null;
    const end = r && Number.isFinite(r.end) ? r.end : null;
    openReplay(spectra, data.id, {
      tick: start,
      loop: entryLoopSpan(start, end),
      follow: steam,
      back: back || matchPath(data.id),
    });
  }

  const teamName = (side) => teamNameOf(data.teams, side, DASH);
</script>

<div class="round-grid-view">
  <h2>{S.match.roundGridHeading}</h2>
  <div class="table-scroll">
    {#if data}
      <table class="data-table freeze-first round-grid-table">
        <thead>
          <tr class="team-head">
            <th scope="col" rowspan="2" class="num round-col">{S.match.colRd}</th>
            {#each data.groups as g (g.side)}
              <th class={teamClass(g.side)} colspan={g.players.length} scope="colgroup">{teamName(g.side)}</th>
            {/each}
          </tr>
          <tr>
            {#each data.players as p (p.steam)}
              {@const cls = teamClass(p.side)}
              <th scope="col" class="name-cell {cls}" style:width={`${100 / data.players.length}%`}>
                {#if isSteam(p.steam)}
                  <ProfileLink steam={p.steam} name={p.name} nav={spectra.navigate} variant="name-link" cls={cls} />
                {:else}
                  {p.name}
                {/if}
              </th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each data.rounds as round (round)}
            <tr class="round-grid-row">
              <th scope="row" class="num round-col">{round}</th>
              {#each data.players as p (p.steam)}
                {@const pres = dimPres(data.grid, p.steam, String(round))}
                <td
                  class="num round-cell clickable"
                  tabindex="0"
                  title={fill(S.match.watchRoundFollow, { name: p.name })}
                  style:--shade={shadeOf(pres.kind === 'value' ? pres.value : 0)}
                  {...openRow(() => watchPlayerRound(p.steam, round), { enterOnly: true })}
                >
                  <span class="round-dmg" title={S.match.roundGridDamageTitle}>
                    {#if pres.kind === 'value'}{fmtMetric(pres.value, 'int')}{:else if pres.kind === 'nodata'}{DASH}{:else}{STATE_WORD[pres.state] || pres.state}{/if}
                  </span>
                  <span class="round-marks">
                    <span title={S.match.roundGridKillsTitle}>{S.match.roundGridKillsShort} {countText(round, 'kills', p.steam)}</span>
                    <span title={S.match.roundGridDeathsTitle}>{S.match.roundGridDeathsShort} {countText(round, 'deaths', p.steam)}</span>
                    <span title={S.match.roundGridAssistsTitle}>{S.match.roundGridAssistsShort} {countText(round, 'assists', p.steam)}</span>
                  </span>
                </td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </div>
</div>

<style>
  .round-cell {
    background: color-mix(in srgb, var(--accent) calc(var(--shade, 0) * 45%), transparent);
    white-space: nowrap;
  }
  .round-marks {
    display: block;
    font-size: 0.75em;
    opacity: 0.8;
  }
  .round-marks > span {
    margin-left: 0.25rem;
  }
  /* The round column shrinks to its content; the player columns take the rest, equal shares (the
     width on each player header cell). */
  .round-grid-table .round-col {
    width: 1%;
    white-space: nowrap;
  }
  .round-grid-table tr.team-head th {
    text-align: left;
    border-top: 1px solid var(--border, currentColor);
  }
</style>
