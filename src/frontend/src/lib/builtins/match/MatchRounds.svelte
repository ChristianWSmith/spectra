<script>
  import { DataTable } from 'spectra/helpers';
  import { openReplay, matchPath, entryLoopSpan, openRow, CONTROL_SELECTOR, whileCurrent, S, toggleExpanded, seedExpanded, zoneEpoch, warmGap, runWhenInputIdle, flushRender } from 'spectra/helpers';
  import { sideSwitchesOf } from 'spectra/helpers';
  import { roundPlayRange } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import { Slot } from 'spectra/helpers';
  import { teamClass, namesOf, rosterOf } from 'spectra/helpers';
  import {
    SQL_ROSTER,
    SQL_TEAMS,
    SQL_SWITCHES,
    SQL_MATCH_MAX_ROUNDS,
    maxRoundsOf,
    SQL_ROUNDS,
    SQL_MATCH_TICK_RATE,
    SQL_ROUND_KILLS,
    SQL_ROUND_BOMBS,
    fill,
    roundIndexLabel,
    fmtDuration,
    roundOf,
    reportSlot,
    scalarOf,
    settledValue,
    valueRead,
    NODATA_READ,
    replayAround,
    tickRateOf,
    errText,
  } from 'spectra/helpers';
  import { WinnerCell, SideChip } from 'spectra/helpers';
  import { readDimUnitAsReady, PENDING_UNIT, dimPres, fmtMetric, progressive } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { WeaponCell, liveIconManifest } from 'spectra/helpers';
  import {
  DASH,
  separatorFlags,
  roundWinnerName,
  roundWinnerTeam,
  roundClock,

  roundsByNumber,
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
  // Space on it) expands it in place to the round's details: the kill feed and the bomb
  // timeline. The details of
  // every round are read in the background once the rounds are, so an expansion opens without a loading flash.
  // expandRound: the round the URL asks open (?round=N) — this route's own
  // param, the Round events grid's cells (openRoundsTab); the economy curve's
  // buttons take the Economy rounds sub-tab's route, never this one.
  let { spectra, context, back = '', expandRound = null } = $props();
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
  const iconHolder = liveIconManifest();
  const icons = $derived(iconHolder.value);

  // The reads, each its own slot: the rounds, the roster, the team names, the side switches and the running score
  // (one unit). The table draws at once; its rows fill in as the rounds arrive, and each cell as its read does.
  let rounds = $state(null); // null until the rounds arrive
  let roster = $state(null);
  let teams = $state(null);
  let switches = $state(null);
  // The regulation length (mp_maxrounds): the round separators' only input; null until read, and when unknown.
  let maxRounds = $state(null);
  let score = $state(PENDING_UNIT);
  // The Kills column: one round_counted_kills read per round (the metric's own
  // unit — a round of this match), keyed by round number. The credited count
  // (kill_credit.counts_as_kill) is a metric, so the row read carries no count.
  let killReads = $state(new Map());
  let matchId = $state(null);
  // The table's data: always an object, so a cell reads its reads as they arrive (no row until the rounds are in).
  const data = $derived({
    id: matchId,
    rounds: rounds ?? [],
    seps: separatorFlags(rounds ?? [], maxRounds),
    roster: roster ?? [],
    switches: switches ?? [],
    teams: teams && roster ? namesOf(teams, rosterOf(roster)) : null,
    score,
    kills: killReads,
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
  // The zoneEpoch the held details were read at (the epoch effect below): a
  // zone-set write re-runs every held detail, and an in-flight read issued
  // before the write must not write its retired labels back afterwards.
  let detailsEpoch = zoneEpoch();

  // The warm walk's pending step: one timer, owned by ONE walk generation.
  // cancelWarm supersedes the walk in flight (its step resolves false, so the
  // loop stops without another read) and takes the timer — the load effect's
  // cleanup below calls it on unmount and on a match change, and a restart (a
  // zone-set write) supersedes the walk it replaces. A superseded walk never
  // registers a timer again (warmStep's generation check), so two walks in
  // flight cannot share the pending step.
  let warmGen = 0;
  let warmTimer = 0;
  let warmResume = null;
  function cancelWarm() {
    warmGen += 1;
    clearTimeout(warmTimer);
    warmTimer = 0;
    const resume = warmResume;
    warmResume = null;
    if (resume) resume(false);
  }
  // One paced step for the walk of generation `gen`: the adaptive warm gap after the
  // round just applied (costMs, its measured render) before the next round's read,
  // resolving false when the walk was superseded.
  function warmStep(gen, costMs) {
    return new Promise((resolve) => {
      if (gen !== warmGen) {
        resolve(false);
        return;
      }
      warmTimer = setTimeout(() => {
        warmTimer = 0;
        // a click or key waiting defers the step; a walk superseded meanwhile stops
        runWhenInputIdle(() => {
          warmResume = null;
          resolve(gen === warmGen);
        });
      }, warmGap(costMs));
      warmResume = resolve;
    });
  }

  $effect(() => {
    const stop = whileCurrent((isCurrent) => {
      const id = context.matchId;
      matchId = id;
      details = {};
      open = [];
      seededFor = null;
      rounds = null;
      roster = null;
      teams = null;
      switches = null;
      maxRounds = null;
      score = PENDING_UNIT;
      killReads = new Map();
      if (id == null) return;
      const reads = progressive({ isCurrent });
      const failed = reportSlot(spectra);
      // The rounds' rows (SQL_ROUNDS) and their DURATION both land before the
      // table draws: the span is the store's one rule (getRounds → roundRowSelect,
      // start of a round to the start of the next), joined onto the row by round
      // number — this tab never computes a duration itself. A round the span read
      // does not name renders the dash.
      reads.add(
        'rounds',
        () =>
          Promise.all([spectra.queryAsReady(SQL_ROUNDS), settledValue(spectra.stateful.getRounds(id))]).then(
            ([q, spanRows]) => ({
              rows: q.rows,
              spans: new Map((spanRows || []).map((r) => [r.number, r.durationS])),
            }),
          ),
        {
          apply: ({ rows, spans }) => {
            rounds = rows.map(roundOf).map((r) => ({ ...r, durationS: spans.has(r.number) ? spans.get(r.number) : null }));
            loadKills(id, rounds, isCurrent);
            prewarm({ id, rounds }, isCurrent);
          },
          fail: failed,
        },
      );
      reads.add('roster', () => spectra.queryAsReady(SQL_ROSTER), { apply: (r) => (roster = r.rows), fail: failed });
      reads.add('teams', () => spectra.queryAsReady(SQL_TEAMS), { apply: (r) => (teams = r.rows), fail: failed });
      reads.add('switches', () => spectra.queryAsReady(SQL_SWITCHES), { apply: (r) => (switches = sideSwitchesOf(r)), fail: failed });
      reads.add('maxRounds', () => spectra.queryAsReady(SQL_MATCH_MAX_ROUNDS), { apply: (r) => (maxRounds = maxRoundsOf(r)), fail: failed });
      reads.add('score', () => readDimUnitAsReady(spectra, 'match_round_score'), { apply: (u) => (score = u) });
    });
    // The cleanup stops the warm walk with the load: no round's detail read is
    // issued after this panel is gone or its match changed.
    return () => {
      stop();
      cancelWarm();
    };
  });

  // A zone-set write re-runs the held round details: their kill rows carry the
  // ACTIVE set's zone labels (SQL_ROUND_KILLS re-links on the way through the
  // statement read), and this panel keeps `details` across navigation — being
  // shown again re-runs nothing (Utility.svelte's zoneEpoch rule). Only the
  // details reload: the rounds/roster reads above carry no zones, and the
  // expand state stays as the user left it. A read issued before the write is
  // dropped by ensureDetail's own epoch guard, never applied over the fresh one.
  $effect(() => {
    const epoch = zoneEpoch(); // tracked: any zone-set change re-runs this effect
    if (epoch === detailsEpoch) return;
    detailsEpoch = epoch;
    const id = matchId;
    const rs = rounds;
    // Nothing loaded yet (or no match): the reads still to come issue fresh.
    if (id == null || !rs) return;
    details = {};
    void prewarm({ id, rounds: rs }, (cur) => cur && matchId === id && detailsEpoch === epoch);
  });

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
    const [mrows, kills, bombs, killTotal, alive] = await Promise.all([
      spectra.queryAsReady(SQL_MATCH_TICK_RATE, { match_id: matchId }),
      spectra.queryAsReady(SQL_ROUND_KILLS, bind),
      spectra.queryAsReady(SQL_ROUND_BOMBS, bind),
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
    return {
      // The stored tick rate, or null when it is not positive (no stored rate: the time cells read a dash).
      tickRate: tickRateOf(Number((mrows.rows[0] || [0])[0])),
      // The round's metric value: a read that is not fresh shows a dash, never a guessed zero.
      killTotal: scalarOf(killTotal),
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
        // The stored zone of the killer and of the victim (event_zones): '' when
        // the kill carries no linkage — the cell draws the dash.
        killerZone: r[13] || '',
        victimZone: r[14] || '',
      })),
      bombs: bombs.rows.map((r) => ({
        id: r[0],
        tick: Number(r[1]),
        kind: r[2],
        attacker: r[3] || '',
        attackerName: r[4] || '',
        site: r[5] || '',
      })),
    };
  }

  // Read one round's details (once); resolves when it has landed or failed.
  function ensureDetail(n) {
    if (!matchId || details[n]) return Promise.resolve();
    const id = matchId;
    const atEpoch = zoneEpoch(); // a zone-set write landing mid-read drops the result below
    details = { ...details, [n]: 'loading' };
    return loadDetail(id, n).then(
      (d) => {
        if (matchId === id && zoneEpoch() === atEpoch) details = { ...details, [n]: d };
      },
      (e) => {
        if (matchId === id && zoneEpoch() === atEpoch) details = { ...details, [n]: { failed: true } };
        spectra.report(e);
      },
    );
  }

  // Warm every round's details, one read at a time and one adaptive warm gap
  // apart, so an expansion is already there without the walk competing with
  // the reads the table draws from. isCurrent is the load's guard: a view that has
  // gone (or a match that changed) stops the loop, and the load effect's cleanup
  // cancels the pending step. Only the walk is paced: the on-demand read a click
  // starts (toggleRound → ensureDetail) is untouched, so a row opens at once even
  // while the walk is still going.
  async function prewarm(d, isCurrent) {
    cancelWarm(); // one walk at a time: a restart (a zone-set write) supersedes the one in flight
    const gen = warmGen;
    const rs = d.rounds;
    for (let i = 0; i < rs.length; i++) {
      if (gen !== warmGen || !isCurrent() || matchId !== d.id) return;
      await ensureDetail(rs[i].number);
      // the round's render is the mount cost the gap follows (flushRender times it)
      const t0 = performance.now();
      flushRender();
      if (i + 1 < rs.length && !(await warmStep(gen, performance.now() - t0))) return;
    }
  }

  const backTo = () => back || matchPath(matchId ?? context.matchId);

  // The Kills column's reads: one round_counted_kills read per round (the
  // metric's own unit — one round of this match), issued once the rounds are
  // known and applied as each settles, so the column fills in like every other
  // progressive slot. A round no read has reached yet draws the pending marker;
  // a failed read is its own state, never a fabricated number.
  async function loadKills(id, list, isCurrent) {
    await Promise.all(
      list.map((r) =>
        spectra
          .metricAsReady('round_counted_kills', { match_id: id, round: r.number })
          .then(
            (entry) => ({ n: r.number, u: entry }),
            (e) => {
              spectra.report(e);
              return { n: r.number, u: { state: 'failed', error: errText(e), rows: [] } };
            },
          )
          .then(({ n, u }) => {
            if (isCurrent() && matchId === id) killReads = new Map(killReads).set(n, u);
          }),
      ),
    );
  }

  function winnerName(d, r) {
    return roundWinnerName(d.rounds, r.number, d.teams);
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
  const scoreText = (v) => fmtMetric(v, 'int');
  // One round's Kills cell: its own round_counted_kills read (the credited kill
  // count of the round), as the read the Slot draws — pending until the read
  // settles, the stored count when fresh, the dash when the round carries no
  // count (never a fabricated 0), and the read's own state when it is behind or
  // failed.
  function killRead(d, n) {
    const u = d.kills.get(n);
    if (!u) return undefined; // not issued yet: the pending marker
    if (u.state !== 'fresh') return u;
    const row = u.rows[0];
    const v = row && row.value != null ? Number(row.value) : null;
    return v == null ? NODATA_READ : { state: 'value', value: v, error: '' };
  }
  const killsText = (v) => fmtMetric(v, 'int');
  // The winning team's final side (its team colour), '' when the round cannot place it.
  function winnerTeam(d, r) {
    return roundWinnerTeam(d.rounds, r.number);
  }

  // The replay at the round's start, looped over the whole round (to the tick before the next round), back to this tab.
  function watchRound(n) {
    const range = roundPlayRange(data.rounds, n);
    openReplay(spectra, data.id, { tick: range?.from ?? null, loop: entryLoopSpan(range?.from, range?.to), back: backTo() });
  }

  // A player's name is coloured by their team (the final side, CR3-020), not the side of the round.
  // Round-detail helpers: the team colour of a name, the clock of an event, and the replay
  // entry an event links to.
  function playerCls(steam, name) {
    const row = data.roster.find((r) => (steam && r[0] === steam) || (!steam && name && r[1] === name));
    return teamClass(row ? row[2] : '');
  }
  function watchEvent(tickRate, tick, follow) {
    replayAround(spectra, data.id, tick, tickRate, { follow, back });
  }
</script>

{#snippet playerLink(steam, name, cls)}
  <ProfileLink {steam} {name} nav={spectra.navigate} variant="name-link" {cls} />
{/snippet}

{#snippet roundDetail(n)}
  {const d = $derived(details[n])}
  {#if !d || d === 'loading'}
    <EmptyNote>{COPY.roundDetailLoading}</EmptyNote>
  {:else if d.failed}
    <EmptyNote>{COPY.roundDetailFailed}</EmptyNote>
  {:else}
    {const rbn = $derived(roundsByNumber(data.rounds))}
    {const clock = $derived((tick) => roundClock(tick, rbn.get(n), d.tickRate))}
    <div class="round-detail">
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
                    <th scope="col">{S.match.colKillerZone}</th>
                    <th scope="col">{S.match.colVictimZone}</th>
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
                      <td>{k.killerZone || DASH}</td>
                      <td>{k.victimZone || DASH}</td>
                      <td class="mono"><WeaponCell name={k.weapon} manifest={icons} /></td>
                      <td class="num mono" title={S.match.aliveTitle}>
                        <span class="ct"><Slot read={valueRead(d.alive.get(k.tick)?.ct)} /></span>–<span class="t"><Slot read={valueRead(d.alive.get(k.tick)?.t)} /></span>
                      </td>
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
                {/snippet}
              </DataTable>
            {/if}
          </section>
        </div>

        <div class="round-detail-col">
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
        <th scope="col" class="num" title={S.match.scoreCountedTitle}>{COPY.colRoundScore}</th>
      </tr>
    {/snippet}
    {#snippet tbody()}
      {#each data.rounds as r, ri (r.number)}
        {const score = $derived(scoreRead(data, r.number))}
        <tr
          class={["clickable", { "split-before": ri > 0 && data.seps[ri - 1] }]}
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
          <td class="num">{roundIndexLabel(r.number)}</td>
          <td>{#if data.teams}{#if r.winner && winnerName(data, r)}<SideChip side={r.winner} />{' '}{/if}<WinnerCell name={winnerName(data, r)} team={winnerTeam(data, r)} winner={r.winner} />{:else}<Slot read={winnerRead} />{/if}</td>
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
          <td class="num"><Slot read={killRead(data, r.number)} fallback={DASH} format={killsText} /></td>
          <td class="num">
            {#if score.state === 'value'}
              <span class={teamClass('ct')}>{scoreText(score.value.ct)}</span>–<span class={teamClass('t')}>{scoreText(score.value.t)}</span>
            {:else}
              <Slot read={score} />
            {/if}
          </td>
        </tr>
        {#if open.includes(r.number)}
          <tr class="round-expand">
            <td colspan="10">{@render roundDetail(r.number)}</td>
          </tr>
        {/if}
      {/each}
    {/snippet}
  </DataTable>
