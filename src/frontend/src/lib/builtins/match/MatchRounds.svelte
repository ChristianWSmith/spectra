<script>
  import { openReplay, matchPath, entryLoopSpan, openRow, CONTROL_SELECTOR, whileCurrent, S } from 'spectra/helpers';
  import { sideSwitchesOf } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import { roundSideClassOf, namesOf, rosterOf } from 'spectra/helpers';
  import {
    SQL_ROSTER,
    SQL_TEAMS,
    SQL_SWITCHES,
    SQL_ROUNDS,
    SQL_MATCH_TICK_RATE,
    SQL_ROUND_MVP_REASON,
    SQL_ROUND_KILLS,
    SQL_ROUND_BOMBS,
    SQL_ROUND_ECONOMY,
    SQL_ROUND_SIDE_CLASSES,
    SQL_ROUND_CHAT,
    fill,
    roundLabel,
    fmtDuration,
    roundOf,
  } from 'spectra/helpers';
  import { WinnerCell, EChart, readDimUnit, dimPres, sortRows, fmtMetric, STATE_WORD, winnerTeamKey } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { chartToken } from 'spectra/helpers';
  import { EmptyTableRow } from 'spectra/helpers';
  import {
  DASH,
  separatorFlags,
  roundWinnerName,
  roundClock,
  entryLoopAround,
  roundsByNumber,
  sideAtRound,
  chatClock,
  chatTag,
  fmtInt,
} from 'spectra/helpers';

  const COPY = Object.freeze({
    colWatch: S.match.colWatch,
    colWinner: S.match.colWinner,
    colReason: S.match.colReason,
    colDuration: S.match.colDuration,
    colSite: S.match.colSite,
    colMvp: S.match.colMvp,
    firstBloodLabel: S.match.firstBloodLabel,
    colKills: S.match.colKills,
    watchRoundTitle: S.match.watchRoundTitle,
    watchRoundAria: S.match.watchRoundAria,
    killedVerb: S.match.killedVerb,
    roundDetailLoading: S.match.roundDetailLoading,
    roundDetailFailed: S.match.roundDetailFailed,
  });

  // Match rounds: one row per round, in round order. The ▶ watches the round in the replay
  // from its own start, its span looped, back to this tab. A click on the row (or Enter or
  // Space on it) expands it in place to the round's details: the kill feed, the bomb
  // timeline, the economy by side and the round's chat. The details of every round are read
  // in the background once the rounds are, so an expansion opens without a loading flash.
  // expandRound: the round the URL asks open (?round=N), from the economy links.
  // loopSecs: the loop length a replay entry stamps (Settings → Replay, read by the tabs).
  let { spectra, context, back = '', expandRound = null, loopSecs = 5 } = $props();
  // Kill-event flags: the event column, its chip code and its tooltip.
  const FLAGS = [
    ['headshot', S.match.flagHS, S.match.flagHSTitle],
    ['wallbang', S.match.flagWB, S.match.flagWBTitle],
    ['noscope', S.match.flagNS, S.match.flagNSTitle],
    ['through_smoke', S.match.flagSMK, S.match.flagSMKTitle],
    ['attacker_blind', S.match.flagBLD, S.match.flagBLDTitle],
    ['assisted_flash', S.match.flagAFL, S.match.flagAFLTitle],
  ];
  const BOMB_LABEL = Object.freeze({
    bomb_plant: S.match.bombPlanted,
    bomb_defuse: S.match.bombDefused,
    bomb_explode: S.match.bombExploded,
    bomb_drop: S.match.bombDropped,
    bomb_pickup: S.match.bombPickedUp,
  });

  // A team is keyed by its FINAL side (the teams table and the roster), so 'ct' and 't' name the
  // two teams. Their chart colours are the team tokens (--team-a yellow, --team-b magenta; owner
  // ruling R5). CT and T colours stay on side data only.
  const TEAM_KEYS = ['ct', 't'];
  const FLOW_SIDE_RANK = { ct: 0, t: 1 };

  let data = $state(null);
  // Per-round details, keyed by round number: 'loading', {failed: true}, or the loaded detail.
  let details = $state({});
  // The expanded rounds, in the order they were opened.
  let open = $state([]);
  let seededFor = null;

  async function load(matchId) {
    if (matchId == null) return null;
    // The round flow's two stored reads: one read per match, the rows keyed by subject and round.
    const [rounds, roster, teamRows, switchRows, score, killDiff] = await Promise.all([
      spectra.query(SQL_ROUNDS),
      spectra.query(SQL_ROSTER),
      spectra.query(SQL_TEAMS),
      spectra.query(SQL_SWITCHES),
      readDimUnit(spectra, 'match_round_score'),
      readDimUnit(spectra, 'match_round_kill_diff'),
    ]);
    const list = rounds.rows.map(roundOf);
    return {
      id: matchId,
      rounds: list,
      seps: separatorFlags(list),
      roster: roster.rows,
      switches: sideSwitchesOf(switchRows),
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      score,
      killDiff,
    };
  }

  // The round flow (DESIGN 6.6). The charts draw the fetched rows only: x is each counted round,
  // and a point is drawn where a row was fetched for that subject and round (no point where none
  // was). Nothing is summed or differenced here.
  function flowRounds(d) {
    return d.rounds
      .map((r) => r.number)
      .filter((n) => n >= 1)
      .sort((a, b) => a - b);
  }
  // The fetched value of one (subject, round) cell, or null where the read holds none.
  function flowValue(u, subject, n) {
    const p = dimPres(u, subject, String(n));
    return p.kind === 'value' ? Number(p.value) : null;
  }
  // The text of one value in a table cell: the stored value, a dash, or the read's state word.
  function flowText(u, subject, n) {
    const p = dimPres(u, subject, String(n));
    if (p.kind === 'value') return fmtMetric(p.value, 'int');
    if (p.kind === 'nodata') return DASH;
    return STATE_WORD[p.state] || p.state;
  }
  // The players of the two teams in team order: the CT players, then the T players, each by name.
  function flowPlayers(d) {
    const players = d.roster
      .map((r) => ({ steam: r[0], name: r[1] || r[0], side: r[2] }))
      .filter((p) => p.side in FLOW_SIDE_RANK);
    return sortRows(players, [{ key: 'name' }, { key: 'side' }], (key, p) =>
      key === 'side' ? FLOW_SIDE_RANK[p.side] : p.name,
    );
  }
  // The side a team played in round n (null where the rounds do not place it).
  const sideOfTeam = (key, n) => sideAtRound(data.rounds, data.switches, n, key);
  // The stored score of a TEAM in round n: the score row of the side it played that round.
  const teamScoreValue = (key, n) => {
    const side = sideOfTeam(key, n);
    return side ? flowValue(data.score, side, n) : null;
  };
  const teamScoreText = (key, n) => {
    const side = sideOfTeam(key, n);
    return side ? flowText(data.score, side, n) : DASH;
  };

  const roundFlow = $derived.by(() => {
    if (!data) return null;
    const rounds = flowRounds(data);
    const labels = rounds.map(String);
    const teamColor = (key) => chartToken(key === 'ct' ? '--team-a' : '--team-b');
    const scoreRows = rounds.map((n) => {
      const row = { round: String(n) };
      for (const key of TEAM_KEYS) row[key] = teamScoreText(key, n);
      return row;
    });
    const scoreSeries = TEAM_KEYS.map((key) => ({
      name: data.teams[key],
      type: 'line',
      symbol: 'circle',
      symbolSize: 4,
      connectNulls: false,
      itemStyle: { color: teamColor(key) },
      lineStyle: { color: teamColor(key), width: 2 },
      data: rounds.map((n) => teamScoreValue(key, n)),
    }));
    const players = flowPlayers(data);
    // Each player's line takes its team's colour; the legend names the team in brackets.
    const diffSeries = players.map((p) => ({
      name: `${p.name} (${data.teams[p.side]})`,
      type: 'line',
      symbol: 'circle',
      symbolSize: 4,
      connectNulls: false,
      itemStyle: { color: teamColor(p.side) },
      lineStyle: { color: teamColor(p.side), width: 1.5 },
      data: rounds.map((n) => flowValue(data.killDiff, p.steam, n)),
    }));
    const diffRows = rounds.map((n) => {
      const row = { round: String(n) };
      for (const p of players) row[p.steam] = flowText(data.killDiff, p.steam, n);
      return row;
    });
    return {
      scoreState: data.score.state,
      diffState: data.killDiff.state,
      players,
      score: {
        summary: S.match.roundFlowScoreSummary,
        rows: scoreRows,
        columns: [{ key: 'round', label: S.match.roundFlowRound }, ...TEAM_KEYS.map((key) => ({ key, label: data.teams[key] }))],
        option: {
          tooltip: { trigger: 'axis' },
          legend: { data: scoreSeries.map((x) => x.name) },
          xAxis: { type: 'category', data: labels, name: S.match.roundFlowRound },
          yAxis: { type: 'value', minInterval: 1 },
          series: scoreSeries,
        },
      },
      diff: {
        summary: S.match.roundFlowKillDiffSummary,
        rows: diffRows,
        columns: [{ key: 'round', label: S.match.roundFlowRound }, ...players.map((p) => ({ key: p.steam, label: p.name }))],
        option: {
          tooltip: { trigger: 'axis' },
          legend: { data: diffSeries.map((x) => x.name), type: 'scroll' },
          xAxis: { type: 'category', data: labels, name: S.match.roundFlowRound },
          yAxis: { type: 'value' },
          series: diffSeries,
        },
      },
    };
  });

  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      details = {};
      open = [];
      seededFor = null;
      load(matchId).then(
        (d) => {
          if (!isCurrent()) return;
          data = d;
          prewarm(d);
        },
        // A failed read is reported into this frame (guard routes the error to it).
        (e) => spectra.report(e),
      );
    }),
  );

  // Open the round the URL asks for, once per request (a user's own collapse stands).
  $effect(() => {
    const want = expandRound == null || expandRound === '' ? null : Number(expandRound);
    if (want === seededFor || !data) return;
    seededFor = want;
    if (want != null && data.rounds.some((x) => x.number === want)) {
      open = [want];
    }
  });

  function toggleRound(n) {
    if (open.includes(n)) {
      open = open.filter((x) => x !== n);
      return;
    }
    open = [...open, n];
    ensureDetail(n);
  }

  // The round's detail reads: the same SQL the other match tabs use, scoped to this round.
  async function loadDetail(matchId, n) {
    const bind = { match_id: matchId, round: n };
    const [mrows, mvp, kills, bombs, econ, sides, chat, score, killTotal, money] = await Promise.all([
      spectra.query(SQL_MATCH_TICK_RATE, { match_id: matchId }),
      spectra.query(SQL_ROUND_MVP_REASON, bind),
      spectra.query(SQL_ROUND_KILLS, bind),
      spectra.query(SQL_ROUND_BOMBS, bind),
      spectra.query(SQL_ROUND_ECONOMY, bind),
      spectra.query(SQL_ROUND_SIDE_CLASSES, bind),
      spectra.query(SQL_ROUND_CHAT, bind),
      spectra.metric('raw_round_score_through', bind),
      spectra.metric('raw_round_kills_total', bind),
      spectra.metric('raw_round_side_money_mean', bind),
    ]);
    const classOf = new Map(sides.rows.map((r) => [r[0], { cls: r[1] || '', why: r[2] || '' }]));
    // The round's metric values: a read that is not fresh shows a dash, never a guessed zero.
    // A match-wide metric (no subject) passes no subject and reads its one row.
    const valueOf = (m, subject) => {
      const row = m && m.state === 'fresh' ? m.rows.find((x) => subject === undefined || x.subject === subject) : null;
      return row && row.value != null ? Number(row.value) : null;
    };
    return {
      // Fallback to 64 (CS2's fixed simulation rate), kept by owner ruling R11 and documented here.
      // It applies only when the demo has no stored tickrate: the stored value is 0 (the parser found
      // no ServerInfo and no playback time), or the match row is missing. It is not a guess for 128-tick
      // demos. A stored -1 is truthy and passes through unchanged. Display code normalises <= 0 to 64 too.
      tickRate: Number((mrows.rows[0] || [0])[0]) || 64,
      mvpReason: (mvp.rows[0] || [''])[0] || '',
      score: { ct: valueOf(score, 'ct'), t: valueOf(score, 't') },
      killTotal: valueOf(killTotal),
      kills: kills.rows.map((r) => ({
        id: r[0],
        tick: Number(r[1]),
        attacker: r[2] || '',
        attackerName: r[3] || '',
        victim: r[4] || '',
        victimName: r[5] || '',
        weapon: r[6] || '',
        flags: Object.fromEntries(FLAGS.map(([col], i) => [col, Boolean(r[7 + i])])),
      })),
      bombs: bombs.rows.map((r) => ({
        id: r[0],
        tick: Number(r[1]),
        kind: r[2],
        attacker: r[3] || '',
        attackerName: r[4] || '',
        site: r[5] || '',
      })),
      economy: econ.rows.map((r) => ({
        side: r[0],
        equip: r[1],
        moneyAvg: valueOf(money, r[0]),
        cls: (classOf.get(r[0]) || {}).cls || '',
        why: (classOf.get(r[0]) || {}).why || '',
      })),
      chat: chat.rows.map((r) => ({
        id: r[0],
        tick: Number(r[1]),
        round: Number(r[2]),
        steamId: r[3] || '',
        name: r[4] || '',
        text: r[5] || '',
        channel: r[6] || '',
      })),
    };
  }

  // Read one round's details (once); resolves when it has landed or failed.
  function ensureDetail(n) {
    if (!data || details[n]) return Promise.resolve();
    const matchId = data.id;
    details = { ...details, [n]: 'loading' };
    return loadDetail(matchId, n).then(
      (d) => {
        if (data && data.id === matchId) details = { ...details, [n]: d };
      },
      (e) => {
        if (data && data.id === matchId) details = { ...details, [n]: { failed: true } };
        spectra.report(e);
      },
    );
  }

  // Warm every round's details, one read at a time, so an expansion is already there.
  async function prewarm(d) {
    for (const r of d.rounds) {
      if (!data || data.id !== d.id) return;
      await ensureDetail(r.number);
    }
  }

  const backTo = () => back || matchPath(data ? data.id : context.matchId);

  // A player's colour in a round, from this match's roster, rounds and switches.
  const playerRoundCls = roundSideClassOf(() => ({
    players: data.roster.map((r) => ({ steamId: r[0], name: r[1], side: r[2] })),
    sideSwitches: data.switches,
    rounds: data.rounds,
  }));
  function winnerName(d, r) {
    return roundWinnerName(d.rounds, d.switches, r.number, r.winner, d.teams);
  }
  // The winning team's final side (its team colour), '' when the round cannot place it.
  function winnerTeam(d, r) {
    return winnerTeamKey(d.rounds, d.switches, r.number, r.winner) || '';
  }

  // The replay at the round's start, its span looped, back to this tab.
  function watchRound(n) {
    const r = data.rounds.find((x) => x.number === n);
    const start = r && Number.isFinite(r.startTick) ? r.startTick : null;
    const end = r && Number.isFinite(r.endTick) ? r.endTick : null;
    openReplay(spectra, data.id, { tick: start, loop: entryLoopSpan(start, end), back: backTo() });
  }

  // Round-detail helpers: a name's side colour in this round, the team behind a side of this
  // round, the clock of an event, and the replay entry an event links to.
  function playerCls(n, steam, name) {
    return playerRoundCls(n, steam, name);
  }
  function watchEvent(tickRate, tick, follow) {
    openReplay(spectra, data.id, {
      tick,
      loop: entryLoopAround(tick, tickRate, loopSecs),
      follow: follow || undefined,
      back,
    });
  }
  // The side a chat speaker held this round (team chat tags it); '' when unknown.
  function sideOfSpeaker(n, c) {
    const k = playerCls(n, c.steamId, c.name);
    return k === 'side-ct' ? 'ct' : k === 'side-t' ? 't' : '';
  }
</script>

{#snippet playerLink(steam, name, cls)}
  <ProfileLink {steam} {name} nav={spectra.navigate} variant="name-link" {cls} />
{/snippet}

{#snippet roundDetail(n)}
  {@const d = details[n]}
  {#if !d || d === 'loading'}
    <EmptyNote>{COPY.roundDetailLoading}</EmptyNote>
  {:else if d.failed}
    <EmptyNote>{COPY.roundDetailFailed}</EmptyNote>
  {:else}
    {@const info = data.rounds.find((x) => x.number === n)}
    {@const rbn = roundsByNumber(data.rounds)}
    {@const clock = (tick) => roundClock(tick, rbn.get(n), d.tickRate)}
    <div class="round-detail">
      <p class="muted round-detail-meta">
        {fmtDuration(info.durationS)}
        {S.match.siteMeta}
        {info.bombSite || DASH}
        {S.match.mvpMeta}
        {#if info.mvpName}
          {@render playerLink(info.mvp, info.mvpName, playerCls(n, info.mvp, info.mvpName))}
        {:else}
          {DASH}
        {/if}
        {#if d.mvpReason}({d.mvpReason}){/if}
        <span class="round-detail-score" title={S.match.scoreCountedTitle}>
          {S.match.scoreLabel}
          {#if n >= 1}<span class="ct">{d.score.ct ?? DASH}</span>–<span class="t">{d.score.t ?? DASH}</span>{:else}{DASH}{/if}
        </span>
      </p>
      <div class="round-detail-grid">
        <div class="round-detail-col">
          <section>
            <h3>{S.match.colKills} <span class="muted">({d.killTotal ?? DASH})</span></h3>
            {#if d.kills.length === 0}
              <EmptyNote>{S.match.noKills}</EmptyNote>
            {:else}
              <div class="table-scroll">
                <table class="data-table">
                  <thead>
                    <tr>
                      <th scope="col"><span class="sr-only">{S.match.colWatch}</span></th>
                      <th scope="col">{S.match.colTime}</th>
                      <th scope="col">{S.match.colKiller}</th>
                      <th scope="col">{S.match.colVictim}</th>
                      <th scope="col">{S.match.colWeapon}</th>
                      <th scope="col">{S.match.colFlags}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {#each d.kills as k (k.id)}
                      <tr>
                        <td>
                          <button
                            class="btn small ghost"
                            title={k.attacker
                              ? fill(S.match.watchKillFollow, { name: k.attackerName || k.attacker })
                              : S.match.watchKillIdle}
                            aria-label={k.attacker
                              ? fill(S.match.watchKillFollow, { name: k.attackerName || k.attacker })
                              : S.match.watchKillIdle}
                            onclick={() => watchEvent(d.tickRate, k.tick, k.attacker)}
                          >
                            <span class="codicon codicon-play" aria-hidden="true"></span>
                          </button>
                        </td>
                        <td class="mono" title={fill(S.match.tickTitle, { n: k.tick })}>{clock(k.tick)}</td>
                        <td>
                          {@render playerLink(
                            k.attacker,
                            k.attackerName || k.attacker,
                            playerCls(n, k.attacker, k.attackerName),
                          )}
                        </td>
                        <td>
                          {@render playerLink(
                            k.victim,
                            k.victimName || k.victim,
                            playerCls(n, k.victim, k.victimName),
                          )}
                        </td>
                        <td class="mono">{k.weapon || DASH}</td>
                        <td>
                          {#each FLAGS as [col, code, title] (code)}{#if k.flags[col]}<span
                                class="chip flag"
                                {title}
                              >
                                {code}
                              </span>{/if}{/each}
                        </td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </div>
            {/if}
          </section>

          <section>
            <h3>{S.match.bombHeading}</h3>
            {#if d.bombs.length === 0}
              <EmptyNote>{S.match.noBombEvents}</EmptyNote>
            {:else}
              <div class="table-scroll">
                <table class="data-table">
                  <thead>
                    <tr>
                      <th scope="col"><span class="sr-only">{S.match.colWatch}</span></th>
                      <th scope="col">{S.match.colTime}</th>
                      <th scope="col">{S.match.colEvent}</th>
                      <th scope="col">{S.match.colPlayer}</th>
                      <th scope="col">{S.match.colSite}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {#each d.bombs as b (b.id)}
                      <tr>
                        <td>
                          <button
                            class="btn small ghost"
                            title={b.attacker
                              ? fill(S.match.watchBombFollow, { name: b.attackerName || b.attacker })
                              : S.match.watchKillIdle}
                            aria-label={b.attacker
                              ? fill(S.match.watchBombFollow, { name: b.attackerName || b.attacker })
                              : S.match.watchKillIdle}
                            onclick={() => watchEvent(d.tickRate, b.tick, b.attacker)}
                          >
                            <span class="codicon codicon-play" aria-hidden="true"></span>
                          </button>
                        </td>
                        <td class="mono" title={fill(S.match.tickTitle, { n: b.tick })}>{clock(b.tick)}</td>
                        <td>{BOMB_LABEL[b.kind] || b.kind}</td>
                        <td>
                          {@render playerLink(
                            b.attacker,
                            b.attackerName || b.attacker,
                            playerCls(n, b.attacker, b.attackerName),
                          )}
                        </td>
                        <td>{b.site || DASH}</td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </div>
            {/if}
          </section>
        </div>

        <div class="round-detail-col">
          <section>
            <h3>{S.match.economyHeading}</h3>
            <table class="data-table">
              <thead>
                <tr>
                  <th scope="col">{S.match.colSide}</th>
                  <th scope="col" title={S.match.buyClassTitle}>{S.match.colClass}</th>
                  <th scope="col" class="num">{S.match.colEquip}</th>
                  <th scope="col" class="num">{S.match.colMoney}</th>
                </tr>
              </thead>
              <tbody>
                {#each d.economy as e (e.side)}
                  <tr>
                    <td><span class="chip side {e.side}">{e.side.toUpperCase()}</span></td>
                    <td>
                      <span
                        class="chip cmp-class {e.cls || 'unknown'}"
                        title={e.why || S.economy.noExplanation}
                      >
                        {e.cls || 'unknown'}
                      </span>
                    </td>
                    <td class="num">{fmtInt(e.equip)}</td>
                    <td class="num">{fmtInt(e.moneyAvg)}</td>
                  </tr>
                {:else}
                  <EmptyTableRow colspan={4} text={S.match.noEconomySamples} />
                {/each}
              </tbody>
            </table>
          </section>

          <section>
            <h3>{S.match.roundChatHeading}</h3>
            {#if d.chat.length === 0}
              <EmptyNote>{S.match.noChat}</EmptyNote>
            {:else}
              <ul class="chat-list">
                {#each d.chat as c (c.id)}
                  {@const side = sideOfSpeaker(n, c)}
                  <li>
                    <span class="mono muted" title={fill(S.match.tickTitle, { n: c.tick })}>
                      {chatClock(c, rbn, d.tickRate)}
                    </span>
                    <strong>
                      {@render playerLink(
                        c.steamId,
                        c.name,
                        playerCls(n, c.steamId, c.name),
                      )}{#if chatTag(c.channel, side)}{' '}{chatTag(c.channel, side)}{/if}
                    </strong>
                    <span>: {c.text}</span>
                  </li>
                {/each}
              </ul>
            {/if}
          </section>
        </div>
      </div>
    </div>
  {/if}
{/snippet}

{#snippet flowChart(u, chart, height)}
  {#if u.state !== 'fresh'}
    <p class="muted">{STATE_WORD[u.state] || u.state}</p>
  {:else if chart.rows.length === 0}
    <EmptyNote>{S.match.roundFlowNoData}</EmptyNote>
  {:else}
    <EChart option={chart.option} summary={chart.summary} columns={chart.columns} rows={chart.rows} {height} />
  {/if}
{/snippet}

{#if data && roundFlow}
  <section class="round-flow">
    <h2>{S.match.roundFlowScoreHeading}</h2>
    {@render flowChart(data.score, roundFlow.score, 200)}
    <h2>{S.match.roundFlowKillDiffHeading}</h2>
    {@render flowChart(data.killDiff, roundFlow.diff, 220)}
  </section>
{/if}

{#if data}
  <div class="table-scroll">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col"><span class="sr-only">{COPY.colWatch}</span></th>
          <th scope="col" class="num">{S.match.colRd}</th>
          <th scope="col">{COPY.colWinner}</th>
          <th scope="col">{COPY.colReason}</th>
          <th scope="col" class="num">{COPY.colDuration}</th>
          <th scope="col">{COPY.colSite}</th>
          <th scope="col">{COPY.colMvp}</th>
          <th scope="col">{COPY.firstBloodLabel}</th>
          <th scope="col" class="num">{COPY.colKills}</th>
        </tr>
      </thead>
      <tbody>
        {#each data.rounds as r, ri (r.number)}
          <tr
            class="clickable"
            class:split-before={ri > 0 && data.seps[ri - 1]}
            tabindex="0"
            aria-expanded={open.includes(r.number)}
            {...openRow(() => toggleRound(r.number), { ignore: CONTROL_SELECTOR, enterOnly: true })}
          >
            <td>
              <button
                class="btn small ghost"
                title={fill(COPY.watchRoundTitle, { round: r.number })}
                aria-label={fill(COPY.watchRoundAria, { round: r.number })}
                onclick={() => watchRound(r.number)}
              >
                <span class="codicon codicon-play"></span>
              </button>
            </td>
            <td class="num">{roundLabel(r.number)}</td>
            <td><WinnerCell name={winnerName(data, r)} team={winnerTeam(data, r)} winner={r.winner} /></td>
            <td>{r.reason || DASH}</td>
            <td class="num">{fmtDuration(r.durationS)}</td>
            <td>{r.bombSite || DASH}</td>
            <td>
              {#if r.mvpName}
                {@render playerLink(r.mvp, r.mvpName, playerCls(r.number, r.mvp, r.mvpName))}
              {:else}
                {DASH}
              {/if}
            </td>
            <td>
              {#if r.firstKillName && r.firstDeathName}
                {@render playerLink(
                  r.firstKillSteam,
                  r.firstKillName,
                  playerRoundCls(r.number, r.firstKillSteam, r.firstKillName),
                )}
                {COPY.killedVerb}
                {@render playerLink(
                  r.firstDeathSteam,
                  r.firstDeathName,
                  playerRoundCls(r.number, r.firstDeathSteam, r.firstDeathName),
                )}
              {:else}
                {DASH}
              {/if}
            </td>
            <td class="num">{r.kills}</td>
          </tr>
          {#if open.includes(r.number)}
            <tr class="round-expand">
              <td colspan="9">{@render roundDetail(r.number)}</td>
            </tr>
          {/if}
        {/each}
      </tbody>
    </table>
  </div>
{/if}
