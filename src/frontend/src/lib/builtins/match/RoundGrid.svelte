<script>
  import { Slot } from 'spectra/helpers';
  import { dimKey } from 'spectra/helpers';
  import { ProfileLink, whileCurrent, progressive, S, fmtMetric, isSteam } from 'spectra/helpers';
  import { matchReads, readDimUnitAsReady, PENDING_UNIT, dimPres, teamClass, DASH } from 'spectra/helpers';
  import { openRoundsTab, openRow, fill } from 'spectra/helpers';
  import { sortedRoster, reportSlot, unitRead, valueRead, PENDING_READ, sqrtShade, runsBy } from 'spectra/helpers';

  // The round-events grid (DESIGN 4.15), on the Rounds tab, transposed (R-GRID): one row per round, one column
  // per player (the match's human roster, grouped by team under a team header row), the round number as the
  // frozen first column. A cell is the stored round_events_grid row for that player and
  // round: its value is the capped damage, shaded in the player's team colour from zero to the match maximum (the stored 'max' row).
  // The kills, assists and deaths are the stored match-grain metrics match_round_player_kills,
  // match_round_player_assists and match_round_player_deaths, read once per match (the same counting rules as
  // the grid's row_json; a panel cannot read row_json). A missing value is a dash, never a zero. The view orders, groups, formats and labels; it
  // sums nothing. The shade is a presentation scale of the stored value, not a number shown.
  let { spectra, context } = $props();
  // A cell opens the Match rounds table expanded at that round — the same
  // ?round=N route the economy curve's round buttons take (openRoundsTab),
  // never the replay.

  // The reads, each its own slot: the roster and the team names, the round-events grid, and then
  // the match-grain counts (one slot per count kind, started once the grid names the rounds). A unit still in
  // flight is PENDING_UNIT, and a count not yet arrived is pending; the grid draws its frame at once.
  const teamReads = matchReads(() => spectra);
  const roster = $derived(teamReads.roster);
  let grid = $state(PENDING_UNIT);
  let counts = $state(new Map()); // round -> { kills, assists, deaths }: each a Map of subject -> value

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      teamReads.reset();
      grid = PENDING_UNIT;
      counts = new Map();
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      const failed = reportSlot(spectra);
      teamReads.add(reads);
      reads.add('grid', () => readDimUnitAsReady(spectra, 'match_round_events_grid'), {
        apply: (u) => {
          grid = u;
          // The columns: the rounds the grid stores a row for, in round order (the 'max' row has no subject).
          const rounds = [...new Set(u.rows.filter((r) => r.subject !== '' && r.dim !== '').map((r) => Number(r.dim)))].filter(Number.isFinite);
          // The match-grain counts: one read per kind for every round (dim = round, subject = player). A failed
          // or unfresh read is an empty map per round (its cells dashes); a round or player with no row is a dash too.
          for (const kind of COUNT_KEYS) {
            const metric = COUNT_METRIC[kind];
            reads.add(metric, () => spectra.metricAsReady(metric, { match_id: matchId }), {
              apply: (m) => setCounts(kind, rounds, m && m.state === 'fresh' ? m.rows : []),
              fail: (_, slot) => {
                spectra.report(slot.cause);
                setCounts(kind, rounds, []);
              },
            });
          }
        },
        fail: failed,
      });
    }),
  );

  // The per-round counts: the kinds, and the metric each reads.
  const COUNT_KEYS = ['kills', 'assists', 'deaths'];
  const COUNT_METRIC = { kills: 'match_round_player_kills', assists: 'match_round_player_assists', deaths: 'match_round_player_deaths' };
  // Sets one kind's count map for every grid round from the read's rows (dim = round, subject = player).
  function setCounts(kind, rounds, rows) {
    const byRound = new Map(rounds.map((round) => [round, new Map()]));
    for (const v of rows) {
      const map = byRound.get(Number(v.dim));
      if (map) map.set(v.subject, v.value);
    }
    const next = new Map(counts);
    for (const [round, map] of byRound) next.set(round, { ...(counts.get(round) ?? {}), [kind]: map });
    counts = next;
  }

  // The rows: CT, then T, then anyone with no side; within a side, by name.
  const players = $derived(roster ? sortedRoster(roster) : []);
  const rounds = $derived([...new Set(grid.rows.filter((r) => r.subject !== '' && r.dim !== '').map((r) => Number(r.dim)))].filter(Number.isFinite).sort((a, b) => a - b));
  const max = $derived(grid.rows.find((r) => r.subject === '' && r.dim === 'max'));
  // The groups: a header per team (CT, T, no side), then the players of that side.
  const groups = $derived(runsBy(players, (p) => p.side));
  const teamNames = $derived(teamReads.names);
  const data = $derived({
    id: context.matchId,
    teams: teamNames,
    grid,
    max: max && max.value != null ? max.value : null,
    rounds,
    counts,
    players,
    groups,
  });

  // A count cell's read: pending until the round's count arrived, then the stored value, or no data when the round or the player has none.
  function countRead(round, kind, steam) {
    const map = counts.get(round)?.[kind];
    if (!map) return PENDING_READ;
    return valueRead(map.get(steam));
  }

  // The Match rounds table expanded at this round — the same ?round=N route
  // the economy curve's round buttons take (openRoundsTab), never the replay.
  const openRound = (round) => openRoundsTab(spectra, data.id, round);

  const intOf = (v) => fmtMetric(v, 'int');
  // A team's header name, as the state its Slot reads: pending while the team names are in flight, failed when a name read failed.
  const teamNameRead = (side) => teamReads.nameRead(side, DASH);
</script>

<div class="round-grid-view">
  <div class="table-scroll">
        <table class="data-table freeze-first round-grid-table">
        <thead>
          <tr class="team-head">
            <th scope="col" rowspan="2" class="num round-col">{S.match.colRd}</th>
            {#each data.groups as g (g.key)}
              <th class={teamClass(g.key)} colspan={g.items.length} scope="colgroup"><Slot read={teamNameRead(g.key)} /></th>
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
                  class:tint-a={teamClass(p.side) === 'team-a'}
                  class:tint-b={teamClass(p.side) === 'team-b'}
                  tabindex="0"
                  title={fill(S.match.roundGridOpenRound, { round })}
                  style:--shade={sqrtShade(pres.kind === 'value' ? pres.value : 0, data.max)}
                  {...openRow(() => openRound(round), { enterOnly: true })}
                >
                  <span class="round-dmg" title={S.match.roundGridDamageTitle}>
                    <Slot read={unitRead(data.grid, dimKey(p.steam, String(round)))} format={intOf} />
                  </span>
                  <span class="round-marks">
                    <span title={S.match.roundGridKillsTitle}>{S.match.roundGridKillsShort} <Slot read={countRead(round, 'kills', p.steam)} format={intOf} /></span>
                    <span title={S.match.roundGridDeathsTitle}>{S.match.roundGridDeathsShort} <Slot read={countRead(round, 'deaths', p.steam)} format={intOf} /></span>
                    <span title={S.match.roundGridAssistsTitle}>{S.match.roundGridAssistsShort} <Slot read={countRead(round, 'assists', p.steam)} format={intOf} /></span>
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
  /* The team's colour, up to a wash the normal text stays readable on. */
  .round-cell {
    background: color-mix(in srgb, var(--cell-team, transparent) calc(var(--shade, 0) * 30%), transparent);
    color: var(--text);
    white-space: nowrap;
  }
  .tint-a {
    --cell-team: var(--team-a);
  }
  .tint-b {
    --cell-team: var(--team-b);
  }
  .round-marks {
    display: block;
    font-size: 0.75em;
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
