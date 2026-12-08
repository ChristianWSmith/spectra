<script>
  import { DataTable } from 'spectra/helpers';
  import { openReplay, matchPath, entryLoopSpan, openRow, CONTROL_SELECTOR, whileCurrent, S, toggleExpanded, seedExpanded } from 'spectra/helpers';
  import { sideSwitchesOf } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import { Slot } from 'spectra/helpers';
  import { roundSideClassOf, teamClass, sideClassOf, namesOf, rosterOf } from 'spectra/helpers';
  import {
    SQL_ROSTER,
    SQL_TEAMS,
    SQL_SWITCHES,
    SQL_ROUNDS,
    SQL_MATCH_TICK_RATE,
    SQL_ROUND_MVP_REASON,
    SQL_ROUND_KILLS,
    SQL_ROUND_BOMBS,
    SQL_ROUND_CHAT,
    fill,
    roundLabel,
    fmtDuration,
    roundOf,
  } from 'spectra/helpers';
  import { WinnerCell } from 'spectra/helpers';
  import { readDimUnitAsReady, PENDING_UNIT, dimPres, fmtMetric, progressive } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { WeaponCell, loadIconManifest } from 'spectra/helpers';
  import {
  DASH,
  separatorFlags,
  roundWinnerName,
  roundWinnerTeam,
  roundClock,
  entryLoopAround,
  roundsByNumber,
  chatClock,
  chatTag,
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
    colRoundScore: S.match.colRoundScore,
    watchRoundTitle: S.match.watchRoundTitle,
    watchRoundAria: S.match.watchRoundAria,
    killedVerb: S.match.killedVerb,
    roundDetailLoading: S.match.roundDetailLoading,
    roundDetailFailed: S.match.roundDetailFailed,
  });

  // Match rounds: one row per round, in round order. The ▶ watches the round in the replay
  // from its own start, its span looped, back to this tab. A click on the row (or Enter or
  // Space on it) expands it in place to the round's details: the kill feed, the bomb
  // timeline and the round's chat. The details of
  // every round are read in the background once the rounds are, so an expansion opens without a loading flash.
  // expandRound: the round the URL asks open (?round=N) — this route's own
  // param, the Round events grid's cells (openRoundsTab); the economy curve's
  // buttons take the Economy rounds sub-tab's route, never this one.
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

  // The icon manifest, loaded once for the view: the kill feed's weapon cells draw the gun icon,
  // or the name when there is none (null until it loads).
  let icons = $state(null);
  $effect(() =>
    whileCurrent((isCurrent) => {
      loadIconManifest().then((m) => {
        if (isCurrent()) icons = m;
      });
    }),
  );

  // The reads, each its own slot: the rounds, the roster, the team names, the side switches and the running score
  // (one unit). The table draws at once; its rows fill in as the rounds arrive, and each cell as its read does.
  let rounds = $state(null); // null until the rounds arrive
  let roster = $state(null);
  let teams = $state(null);
  let switches = $state(null);
  let score = $state(PENDING_UNIT);
  let matchId = $state(null);
  // The table's data: always an object, so a cell reads its reads as they arrive (no row until the rounds are in).
  const data = $derived({
    id: matchId,
    rounds: rounds ?? [],
    seps: separatorFlags(rounds ?? []),
    roster: roster ?? [],
    switches: switches ?? [],
    teams: teams && roster ? namesOf(teams, rosterOf(roster)) : null,
    score,
  });
  // The winner cell's read: pending until the team names (teams and roster both) have arrived.
  const winnerRead = $derived(data.teams ? { state: 'fresh', value: true } : { state: 'pending' });
  // Per-round details, keyed by round number: 'loading', {failed: true}, or the loaded detail.
  let details = $state({});
  // The expanded rounds (rowexpand.js — THE shared expandable-row mechanism):
  // one open row by default, so opening a row collapses any other. The route
  // seed and the toggle are the shared functions over this array.
  let open = $state([]);
  let seededFor = null;

  $effect(() =>
    whileCurrent((isCurrent) => {
      const id = context.matchId;
      matchId = id;
      details = {};
      open = [];
      seededFor = null;
      rounds = null;
      roster = null;
      teams = null;
      switches = null;
      score = PENDING_UNIT;
      if (id == null) return;
      const reads = progressive({ isCurrent });
      const failed = (_, slot) => spectra.report(slot.cause);
      reads.add('rounds', () => spectra.queryAsReady(SQL_ROUNDS), {
        apply: (r) => {
          rounds = r.rows.map(roundOf);
          prewarm({ id, rounds }, isCurrent);
        },
        fail: failed,
      });
      reads.add('roster', () => spectra.queryAsReady(SQL_ROSTER), { apply: (r) => (roster = r.rows), fail: failed });
      reads.add('teams', () => spectra.queryAsReady(SQL_TEAMS), { apply: (r) => (teams = r.rows), fail: failed });
      reads.add('switches', () => spectra.queryAsReady(SQL_SWITCHES), { apply: (r) => (switches = sideSwitchesOf(r)), fail: failed });
      reads.add('score', () => readDimUnitAsReady(spectra, 'match_round_score'), { apply: (u) => (score = u) });
    }),
  );

  // Open the round the URL asks for, once per request (a user's own collapse
  // stands): seedExpanded is THE route seed, has() decides the row exists.
  $effect(() => {
    const want = expandRound == null || expandRound === '' ? null : Number(expandRound);
    if (want === seededFor || !rounds) return;
    seededFor = want;
    const next = seedExpanded(want, (n) => rounds.some((x) => x.number === n));
    if (next.length) open = next;
  });

  function toggleRound(n) {
    const opening = !open.includes(n);
    open = toggleExpanded(open, n);
    if (opening) ensureDetail(n);
  }

  // The round's detail reads: the same SQL the other match tabs use, scoped to this round.
  async function loadDetail(matchId, n) {
    const bind = { match_id: matchId, round: n };
    const [mrows, mvp, kills, bombs, chat, score, killTotal, alive] = await Promise.all([
      spectra.queryAsReady(SQL_MATCH_TICK_RATE, { match_id: matchId }),
      spectra.queryAsReady(SQL_ROUND_MVP_REASON, bind),
      spectra.queryAsReady(SQL_ROUND_KILLS, bind),
      spectra.queryAsReady(SQL_ROUND_BOMBS, bind),
      spectra.queryAsReady(SQL_ROUND_CHAT, bind),
      spectra.metricAsReady('raw_round_score_through', bind),
      spectra.metricAsReady('raw_round_kills_total', bind),
      // The XvY count: one row per side per kill tick. A failed read reads as dashes in the kill feed.
      spectra.metricAsReady('raw_round_xvy', bind).catch((e) => {
        spectra.report(e);
        return null;
      }),
    ]);
    // Alive per side at each kill tick: aliveAt.get(tick) = { ct, t }.
    const aliveAt = new Map();
    if (alive && alive.state === 'fresh') {
      for (const x of alive.rows) {
        if (x.value == null) continue;
        const tick = Number(x.dim);
        if (!aliveAt.has(tick)) aliveAt.set(tick, {});
        aliveAt.get(tick)[x.subject] = Number(x.value);
      }
    }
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
      alive: aliveAt,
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
    if (!matchId || details[n]) return Promise.resolve();
    const id = matchId;
    details = { ...details, [n]: 'loading' };
    return loadDetail(id, n).then(
      (d) => {
        if (matchId === id) details = { ...details, [n]: d };
      },
      (e) => {
        if (matchId === id) details = { ...details, [n]: { failed: true } };
        spectra.report(e);
      },
    );
  }

  // Warm every round's details, one read at a time, so an expansion is already there.
  // isCurrent is the load's guard: a view that has gone (or a match that changed) stops the loop.
  async function prewarm(d, isCurrent) {
    for (const r of d.rounds) {
      if (!isCurrent() || matchId !== d.id) return;
      await ensureDetail(r.number);
    }
  }

  const backTo = () => back || matchPath(matchId ?? context.matchId);

  // A player's colour in a round, from this match's roster, rounds and switches.
  const playerRoundCls = roundSideClassOf(() => ({
    players: data.roster.map((r) => ({ steamId: r[0], name: r[1], side: r[2] })),
    sideSwitches: data.switches,
    rounds: data.rounds,
  }));
  function winnerName(d, r) {
    return roundWinnerName(d.rounds, d.switches, r.number, r.winner, d.teams);
  }
  // The running round score of a round (the stored match_round_score per side and round), as the read its
  // Slot draws: a not-fresh metric is its own state, and a side with no stored value is no data.
  function scoreRead(d, n) {
    if (d.score.pending || d.score.state !== 'fresh') return d.score;
    const ct = dimPres(d.score, 'ct', String(n));
    const t = dimPres(d.score, 't', String(n));
    if (ct.kind !== 'value' || t.kind !== 'value') return NODATA_READ;
    return { state: 'value', value: { ct: ct.value, t: t.value }, error: '' };
  }
  const scoreFmt = (v) => `${fmtMetric(v.ct, 'int')}–${fmtMetric(v.t, 'int')}`;
  // A round-detail value as the read its Slot draws: the stored number, or no data where the read had none.
  const NODATA_READ = { state: 'nodata', value: null, error: '' };
  const valueRead = (v) => (v == null ? NODATA_READ : { state: 'value', value: v, error: '' });
  // The winning team's final side (its team colour), '' when the round cannot place it.
  function winnerTeam(d, r) {
    return roundWinnerTeam(d.rounds, d.switches, r.number, r.winner);
  }

  // The replay at the round's start, its span looped, back to this tab.
  function watchRound(n) {
    const r = data.rounds.find((x) => x.number === n);
    const start = r && Number.isFinite(r.startTick) ? r.startTick : null;
    const end = r && Number.isFinite(r.endTick) ? r.endTick : null;
    openReplay(spectra, data.id, { tick: start, loop: entryLoopSpan(start, end), back: backTo() });
  }

  // A player's name is coloured by their team (the final side, CR3-020), not the side of the round.
  // Round-detail helpers: the team colour of a name, the team behind a side of this
  // round, the clock of an event, and the replay entry an event links to.
  function playerCls(steam, name) {
    const row = data.roster.find((r) => (steam && r[0] === steam) || (!steam && name && r[1] === name));
    return teamClass(row ? row[2] : '');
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
    const k = playerRoundCls(n, c.steamId, c.name);
    return k === sideClassOf('ct') ? 'ct' : k === sideClassOf('t') ? 't' : '';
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
          {@render playerLink(info.mvp, info.mvpName, playerCls(info.mvp, info.mvpName))}
        {:else}
          {DASH}
        {/if}
        {#if d.mvpReason}({d.mvpReason}){/if}
        <span class="round-detail-score" title={S.match.scoreCountedTitle}>
          {S.match.scoreLabel}
          {#if n >= 1}<span class="ct"><Slot read={valueRead(d.score.ct)} /></span>–<span class="t"><Slot read={valueRead(d.score.t)} /></span>{:else}<Slot read={NODATA_READ} />{/if}
        </span>
      </p>
      <div class="round-detail-grid">
        <div class="round-detail-col">
          <section>
            <h3>{S.match.colKills} <span class="muted">({d.killTotal ?? DASH})</span></h3>
            {#if d.kills.length === 0}
              <EmptyNote>{S.match.noKills}</EmptyNote>
            {:else}
              <DataTable>
                {#snippet thead()}
                  <tr>
                    <th scope="col"><span class="sr-only">{S.match.colWatch}</span></th>
                    <th scope="col">{S.match.colTime}</th>
                    <th scope="col">{S.match.colKiller}</th>
                    <th scope="col">{S.match.colVictim}</th>
                    <th scope="col">{S.match.colWeapon}</th>
                    <th scope="col" class="num" title={S.match.aliveTitle}>{S.match.colAlive}</th>
                    <th scope="col">{S.match.colFlags}</th>
                  </tr>
                {/snippet}
                {#snippet tbody()}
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
                          playerCls(k.attacker, k.attackerName),
                        )}
                      </td>
                      <td>
                        {@render playerLink(
                          k.victim,
                          k.victimName || k.victim,
                          playerCls(k.victim, k.victimName),
                        )}
                      </td>
                      <td class="mono"><WeaponCell name={k.weapon} manifest={icons} /></td>
                      <td class="num mono" title={S.match.aliveTitle}>
                        <span class="ct"><Slot read={valueRead(d.alive.get(k.tick)?.ct)} /></span>–<span class="t"><Slot read={valueRead(d.alive.get(k.tick)?.t)} /></span>
                      </td>
                      <td>
                        {#each FLAGS as [col, code, title] (code)}{#if k.flags[col]}<span
                              class="chip keep-case flag"
                              {title}
                            >
                              {code}
                            </span>{/if}{/each}
                      </td>
                    </tr>
                  {/each}
                {/snippet}
              </DataTable>
            {/if}
          </section>

          <section>
            <h3>{S.match.bombHeading}</h3>
            {#if d.bombs.length === 0}
              <EmptyNote>{S.match.noBombEvents}</EmptyNote>
            {:else}
              <DataTable>
                {#snippet thead()}
                  <tr>
                    <th scope="col"><span class="sr-only">{S.match.colWatch}</span></th>
                    <th scope="col">{S.match.colTime}</th>
                    <th scope="col">{S.match.colEvent}</th>
                    <th scope="col">{S.match.colPlayer}</th>
                    <th scope="col">{S.match.colSite}</th>
                  </tr>
                {/snippet}
                {#snippet tbody()}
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
                          playerCls(b.attacker, b.attackerName),
                        )}
                      </td>
                      <td>{b.site || DASH}</td>
                    </tr>
                  {/each}
                {/snippet}
              </DataTable>
            {/if}
          </section>
        </div>

        <div class="round-detail-col">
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
                        playerCls(c.steamId, c.name),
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

<DataTable>
    {#snippet thead()}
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
        <th scope="col" class="num">{COPY.colRoundScore}</th>
      </tr>
    {/snippet}
    {#snippet tbody()}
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
          <td>{#if data.teams}<WinnerCell name={winnerName(data, r)} team={winnerTeam(data, r)} winner={r.winner} />{:else}<Slot read={winnerRead} />{/if}</td>
          <td>{r.reason || DASH}</td>
          <td class="num">{fmtDuration(r.durationS)}</td>
          <td>{r.bombSite || DASH}</td>
          <td>
            {#if r.mvpName}
              {@render playerLink(r.mvp, r.mvpName, playerCls(r.mvp, r.mvpName))}
            {:else}
              {DASH}
            {/if}
          </td>
          <td>
            {#if r.firstKillName && r.firstDeathName}
              {@render playerLink(
                r.firstKillSteam,
                r.firstKillName,
                playerCls(r.firstKillSteam, r.firstKillName),
              )}
              {COPY.killedVerb}
              {@render playerLink(
                r.firstDeathSteam,
                r.firstDeathName,
                playerCls(r.firstDeathSteam, r.firstDeathName),
              )}
            {:else}
              {DASH}
            {/if}
          </td>
          <td class="num">{r.kills}</td>
          <td class="num"><Slot read={scoreRead(data, r.number)} format={scoreFmt} /></td>
        </tr>
        {#if open.includes(r.number)}
          <tr class="round-expand">
            <td colspan="10">{@render roundDetail(r.number)}</td>
          </tr>
        {/if}
      {/each}
    {/snippet}
  </DataTable>
