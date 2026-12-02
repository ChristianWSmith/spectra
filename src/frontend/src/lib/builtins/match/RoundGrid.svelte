<script>
  import { PendingDot, Slot } from 'spectra/helpers';
  import { teamNameOf, dimKey } from 'spectra/helpers';
  import { ProfileLink, namesOf, rosterOf, whileCurrent, progressive, S, fmtMetric, isSteam } from 'spectra/helpers';
  import { SQL_ROSTER, SQL_TEAMS, readDimUnitAsReady, PENDING_UNIT, dimPres, teamClass, DASH } from 'spectra/helpers';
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

  const SIDE_RANK = { ct: 0, t: 1 };

  // The reads, each its own slot: the roster and the team names, the round spans, the round-events grid, and then
  // the per-round counts (one slot per round and count, started once the grid names the rounds). A unit still in
  // flight is PENDING_UNIT, and a count not yet arrived is pending; the grid draws its frame at once.
  // A read's state object, the one shape a Slot reads: pending until it settles, then its word.
  const PENDING_READ = { state: 'pending', value: null, error: '' };
  let roster = $state(null);
  let teams = $state(null);
  // The roster and team reads as state objects: a failed one shows in the team's header.
  let rosterRead = $state(PENDING_READ);
  let teamsRead = $state(PENDING_READ);
  let roundRows = $state(null);
  let grid = $state(PENDING_UNIT);
  let counts = $state(new Map()); // round -> { kills, assists, deaths }: each a Map of subject -> value

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      roster = null;
      teams = null;
      rosterRead = PENDING_READ;
      teamsRead = PENDING_READ;
      roundRows = null;
      grid = PENDING_UNIT;
      counts = new Map();
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      const failed = (_, slot) => spectra.report(slot.cause);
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
      reads.add('rounds', () => spectra.queryAsReady(SQL_ROUNDS), { apply: (r) => (roundRows = r.rows), fail: failed });
      reads.add('grid', () => readDimUnitAsReady(spectra, 'match_round_events_grid'), {
        apply: (u) => {
          grid = u;
          // The columns: the rounds the grid stores a row for, in round order (the 'max' row has no subject).
          const rounds = [...new Set(u.rows.filter((r) => r.subject !== '' && r.dim !== '').map((r) => Number(r.dim)))].filter(Number.isFinite);
          for (const round of rounds) {
            for (const kind of COUNT_KEYS) {
              // The round-grain counts, read per round with the round bound. A failed read is an empty map (its cells dashes).
              const metric = COUNT_METRIC[kind];
              reads.add(`${metric}:${round}`, () => spectra.metricAsReady(metric, { match_id: matchId, round }), {
                apply: (m) => setCount(round, kind, m && m.state === 'fresh' ? new Map(m.rows.map((v) => [v.subject, v.value])) : new Map()),
                fail: (_, slot) => {
                  spectra.report(slot.cause);
                  setCount(round, kind, new Map());
                },
              });
            }
          }
        },
        fail: failed,
      });
    }),
  );

  // The per-round counts: the kinds, and the metric each reads.
  const COUNT_KEYS = ['kills', 'assists', 'deaths'];
  const COUNT_METRIC = { kills: 'raw_round_kills', assists: 'raw_round_assists', deaths: 'raw_round_deaths' };
  function setCount(round, kind, map) {
    const next = new Map(counts);
    next.set(round, { ...(counts.get(round) ?? {}), [kind]: map });
    counts = next;
  }

  // Each round's tick span, for the replay a cell opens.
  const spans = $derived(new Map((roundRows ?? []).map(roundOf).map((r) => [r.number, { start: r.startTick, end: r.endTick }])));
  const players = $derived.by(() => {
    if (!roster) return [];
    const list = rosterOf(roster).map((p) => ({ steam: p.steamId, name: p.name, side: p.side }));
    // The rows: CT, then T, then anyone with no side; within a side, by name.
    const rank = (s) => (s in SIDE_RANK ? SIDE_RANK[s] : 2);
    list.sort((a, b) => rank(a.side) - rank(b.side) || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    return list;
  });
  const rounds = $derived([...new Set(grid.rows.filter((r) => r.subject !== '' && r.dim !== '').map((r) => Number(r.dim)))].filter(Number.isFinite).sort((a, b) => a - b));
  const max = $derived(grid.rows.find((r) => r.subject === '' && r.dim === 'max'));
  // The groups: a header per team (CT, T, no side), then the players of that side.
  const groups = $derived.by(() => {
    const out = [];
    for (const p of players) {
      const last = out[out.length - 1];
      if (last && last.side === p.side) last.players.push(p);
      else out.push({ side: p.side, players: [p] });
    }
    return out;
  });
  const teamNames = $derived(teams && roster ? namesOf(teams, rosterOf(roster)) : null);
  const data = $derived({
    id: context.matchId,
    spans,
    teams: teamNames,
    grid,
    max: max && max.value != null ? max.value : null,
    rounds,
    counts,
    players,
    groups,
  });

  // A count cell's text: the stored value, or a dash when the round or the player has none. Pending until the round's count arrived.
  const countPending = (round, kind) => !counts.get(round)?.[kind];
  function countText(round, kind, steam) {
    const map = counts.get(round)?.[kind];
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

  // One cell of the grid as the state its Slot reads (the metric presentation's precedence: pending while the
  // unit is in flight, failed with its error, else the subject's stored value or no data).
  function cellRead(u, key) {
    if (!u || u.pending || u.state === 'processing') return PENDING_READ;
    if (u.state === 'failed') return { state: 'failed', value: null, error: u.error };
    return u.map.has(key) ? { state: 'value', value: u.map.get(key), error: '' } : { state: 'nodata', value: null, error: '' };
  }
  const intOf = (v) => fmtMetric(v, 'int');
  // A team's header name, as the state its Slot reads: pending while the team names are in flight, failed when a name read failed.
  const teamNameRead = (side) => {
    const failedRead = [teamsRead, rosterRead].find((r) => r.state === 'failed');
    if (failedRead) return failedRead;
    return teamNames ? { state: 'value', value: teamNameOf(teamNames, side, DASH), error: '' } : PENDING_READ;
  };
</script>

<div class="round-grid-view">
  <h2>{S.match.roundGridHeading}</h2>
  <div class="table-scroll">
        <table class="data-table freeze-first round-grid-table">
        <thead>
          <tr class="team-head">
            <th scope="col" rowspan="2" class="num round-col">{S.match.colRd}</th>
            {#each data.groups as g (g.side)}
              <th class={teamClass(g.side)} colspan={g.players.length} scope="colgroup"><Slot read={teamNameRead(g.side)} /></th>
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
                    <Slot read={cellRead(data.grid, dimKey(p.steam, String(round)))} format={intOf} />
                  </span>
                  <span class="round-marks">
                    <span title={S.match.roundGridKillsTitle}>{S.match.roundGridKillsShort} {#if countPending(round, 'kills')}<PendingDot />{:else}{countText(round, 'kills', p.steam)}{/if}</span>
                    <span title={S.match.roundGridDeathsTitle}>{S.match.roundGridDeathsShort} {#if countPending(round, 'deaths')}<PendingDot />{:else}{countText(round, 'deaths', p.steam)}{/if}</span>
                    <span title={S.match.roundGridAssistsTitle}>{S.match.roundGridAssistsShort} {#if countPending(round, 'assists')}<PendingDot />{:else}{countText(round, 'assists', p.steam)}{/if}</span>
                  </span>
                </td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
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
