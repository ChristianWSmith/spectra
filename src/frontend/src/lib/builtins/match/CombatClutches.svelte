<script>
  import { PendingDot, Slot } from 'spectra/helpers';
  import { DataTable } from 'spectra/helpers';
  import { ClutchToggles, OutcomeChip } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import { DASH, S, entryLoopSpanAround, matchRecord, cellText, fmtMetric } from 'spectra/helpers';
  import { EmptyTableRow } from 'spectra/helpers';
  // Combat · Clutches. The detected 1vN
  // situations of the match (size, player, outcome, bomb state, HP left).
  // The won / lost toggles select which outcomes are listed: won ON and lost
  // OFF by default. It reads the match from `context`; the loop-length pref
  // stays a plain pref (ruling 33).
  import { EventPlay } from 'spectra/helpers';
  import { ProfileLink } from 'spectra/helpers';
  import { combatPanel } from 'spectra/helpers';
  import { clutchKillTicks } from 'spectra/helpers';
  import { playerTeamClass, teamClass, cellValue, namesOf, rosterOf, whileCurrent, progressive, errText, unitAsReady, SQL_ROSTER, SQL_TEAMS } from 'spectra/helpers';
  import { isCounted, winnerTeamKey } from 'spectra/helpers';

  let { spectra, context } = $props();
  const id = $derived(context.matchId);

  let clutches = $state([]);
  // The match's clutches and its side data, with the error line and the loop length.
  const combat = combatPanel(
    () => spectra,
    () => id,
    {
      read: (matchId) => spectra.getClutches(matchId),
      apply: (list) => {
        clutches = list;
      },
    },
  );
  const error = $derived(combat.error);
  const listPending = $derived(combat.listPending);
  const players = $derived(combat.players);
  const sideSwitches = $derived(combat.sideSwitches);
  const rounds = $derived(combat.rounds);
  const tickRate = $derived(combat.tickRate);
  // The match winner: the team (ct or t) with more counted round wins. Each round's
  // winning side is mapped to its team by winnerTeamKey (the side-switch rule the other
  // panels use). '' on a tie or when no round is decided yet (the rounds not loaded).
  const matchWinner = $derived(matchWinnerTeam(rounds, sideSwitches));
  const loopSecs = $derived(combat.loopSecs);
  // CR-056: a player's name takes its team's colour (the final side's team class), not the side of the round.
  const nameCls = (steam, name) => playerTeamClass(players, steam, name);

  // The outcome toggles restore per match through the same registry record
  // as the Kill tags panel (remember merges, so each writes its own fields).
  const combDefaults = () => ({
    clutchWon: true,
    clutchLost: false,
  });
  const combSeed = matchRecord('combat', () => id, {
    defaults: combDefaults,
    read: () => ({ clutchWon, clutchLost }),
    write: (s) => {
      clutchWon = s.clutchWon;
      clutchLost = s.clutchLost;
    },
  });
  // Independent booleans (not one enum): both ON lists every clutch, both OFF
  // is the empty state.
  let clutchWon = $state(combSeed.clutchWon);
  let clutchLost = $state(combSeed.clutchLost);

  // The listed clutches: the outcome toggles select them. A lost 1vN is listed
  // with its outcome chip rather than dropped.
  const shownClutches = $derived(clutches.filter((c) => (c.won ? clutchWon : clutchLost)));
  // The Bomb column shows only when a shown row carries a bomb state.
  const showBomb = $derived(shownClutches.some((c) => c.bombState && c.bombState !== 'none'));

  // Filter-aware empty state: names what the toggles asked for.
  const clutchEmptyText = $derived(
    !clutchWon && !clutchLost
      ? S.combat.clutchNoneSelected
      : clutchWon && !clutchLost
        ? S.combat.clutchNoneWon
        : !clutchWon && clutchLost
          ? S.combat.clutchNoneLost
          : S.combat.clutchNoneAny,
  );

  // The clutch row's ?loop=: the loop length before the FIRST kill of the
  // clutch to the same length after the LAST kill. A won clutch with no kill in
  // the span falls back to the raw clutch span, padded the same length.
  function clutchLoop(c) {
    const kills = clutchKillTicks(c.killTicks);
    if (kills.length > 0) {
      const first = Math.min(...kills);
      const last = Math.max(...kills);
      return entryLoopSpanAround(first, last, tickRate, loopSecs);
    }
    return entryLoopSpanAround(c.startTick, c.endTick, tickRate, loopSecs);
  }

  // Deep link into the replay at a tick. `follow` is the clutch's solo: never a
  // filter.
  const replay = combat.replay;

  // The team pair above the clutch table: the stored team clutch counts, one row per team (the team
  // name in its colour). Each value is the stored team metric, shown as stored.
  const TEAM_CLUTCH = [
    { metric: 'team_clutch_wins', label: S.combat.thTeamClutchWon },
    { metric: 'team_clutch_situations', label: S.combat.thTeamClutchSituations },
  ];
  // The stored team clutch win rate (subject = ct or t), shown beside the clutch counts as a rate per team.
  const TEAM_CLUTCH_RATE = 'team_clutch_win_rate';
  // The team pies' reads, each a slot that draws as it settles (progressive): the team names after the roster
  // and the teams list, each stored unit as its own read. A piece not yet here is the pending marker.
  let teamNames = $state(null);
  let teamUnits = $state(new Map());
  let teamRate = $state(null);
  const teamsOf = $derived(teamNames || {});
  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      teamNames = null;
      teamUnits = new Map();
      teamRate = null;
      if (matchId == null) return;
      // One failure is one report to the frame (the panel's banner), however many of its reads fail.
      let reported = false;
      const report = (msg, slot) => {
        if (!isCurrent() || reported) return;
        reported = true;
        spectra.report(slot.cause);
      };
      const set = progressive({ isCurrent, errText });
      const rosterP = spectra.queryAsReady(SQL_ROSTER);
      const teamsP = spectra.queryAsReady(SQL_TEAMS);
      const roster = set.add('roster', () => rosterP, { fail: report });
      set.add('teams', () => teamsP, { fail: report });
      set.add('names', (ros) => teamsP.then((t) => namesOf(t.rows, rosterOf(ros.rows))), {
        after: roster,
        apply: (n) => (teamNames = n),
        fail: report,
      });
      set.each(
        TEAM_CLUTCH,
        (c) => c.metric,
        (c) => unitAsReady(spectra, c.metric),
        { apply: (u, slot) => (teamUnits = new Map(teamUnits).set(slot.name, u)) },
      );
      set.add(TEAM_CLUTCH_RATE, () => unitAsReady(spectra, TEAM_CLUTCH_RATE), { apply: (u) => (teamRate = u) });
    }),
  );

  // CR-055: two pies, one for clutch wins and one for clutch situations, each split between the two
  // teams by the stored team value (ct and t). A pie is drawn only when both stored values are present.
  // A pie is a circle stroked wide enough to fill its disk (radius 25, stroke 50); each slice is one
  // dash of that ring, so the arc lengths are the stored shares of the circumference.
  const PIE_RING = 25;
  const PIE_C = 2 * Math.PI * PIE_RING;
  const PIE_SIDES = ['ct', 't'];
  // One pie's data: its slices (team, stored count, dash length and offset), or the read its Slot draws when not fresh.
  // A side with no stored value is no data: the yellow dot (NODATA_READ).
  const NODATA_READ = { state: 'nodata', value: null, error: '' };
  function pieOf(metric) {
    const u = teamUnits.get(metric);
    if (!u) return { pending: true, title: '' };
    if (u.state !== 'fresh') return { read: u, title: u.error || '' };
    const vals = PIE_SIDES.map((k) => ({ key: k, n: cellValue(u, k) }));
    if (!vals.every((v) => Number.isFinite(v.n)) || vals[0].n + vals[1].n <= 0) return { read: NODATA_READ, title: '' };
    const total = vals[0].n + vals[1].n;
    let acc = 0;
    const slices = vals.map((v) => {
      const frac = v.n / total;
      const s = { key: v.key, n: v.n, cls: teamClass(v.key), name: teamsOf[v.key] || DASH, len: frac * PIE_C, off: -acc * PIE_C };
      acc += frac;
      return s;
    });
    const aria = vals.map((v) => `${teamsOf[v.key] || DASH}: ${v.n}`).join(', ');
    return { slices, aria, title: u.doc || metric };
  }

  // T13: the clutch win rate as concentric team-coloured rings. The team that WON THE MATCH (matchWinner)
  // takes the outer ring. With no match winner (a tie, or the rounds not loaded) it falls back to the
  // higher stored rate (ct on a tie). Each ring is a stroked circle whose dash is its
  // stored rate of its own circumference, so a ring reads as a percentage of a full turn.
  const RING_RADII = [42, 26];
  const RING_WIDTH = 8;
  // The match winner's team key from the counted rounds, or '' on a tie or with no decided round.
  function matchWinnerTeam(list, switches) {
    let ct = 0;
    let t = 0;
    for (const r of list) {
      if (!isCounted(r)) continue;
      const key = winnerTeamKey(list, switches, r.number, r.winner);
      if (key === 'ct') ct++;
      else if (key === 't') t++;
    }
    return ct === t ? '' : ct > t ? 'ct' : 't';
  }
  function rateRingsOf() {
    const u = teamRate;
    if (!u) return { pending: true, title: '' };
    if (u.state !== 'fresh') return { read: u, title: u.error || '' };
    const vals = PIE_SIDES.map((k) => ({ key: k, r: cellValue(u, k) }));
    if (!vals.every((v) => Number.isFinite(v.r) && v.r >= 0 && v.r <= 1)) return { read: NODATA_READ, title: '' };
    const ranked = [...vals].sort((a, b) => b.r - a.r);
    const ordered = matchWinner ? [vals.find((v) => v.key === matchWinner), vals.find((v) => v.key !== matchWinner)] : ranked;
    const rings = ordered.map((v, i) => {
      const r = RING_RADII[i];
      const c = 2 * Math.PI * r;
      return { key: v.key, cls: teamClass(v.key), r, c, len: v.r * c };
    });
    const aria = PIE_SIDES.map((k) => `${teamsOf[k] || DASH}: ${cellText(u, k, 'percent')}`).join(', ');
    return { rings, aria, title: u.doc || TEAM_CLUTCH_RATE };
  }
  const rateRings = $derived(rateRingsOf());
  // One side's stored clutch rate as the read its Slot draws: pending until the team rate has arrived, the unit's own state
  // while it is not fresh, and no data where the side has no stored value.
  function sideRateRead(u, side) {
    if (!u) return undefined;
    if (u.state !== 'fresh') return u;
    const v = cellValue(u, side);
    return v == null ? NODATA_READ : { state: 'value', value: v, error: '' };
  }
  const pctOf = (v) => fmtMetric(v, 'percent');
</script>


<div class="comb-sec">
  <h2>{S.combat.clutchesHeading}</h2>
  <div class="clutch-pies">
    {#each TEAM_CLUTCH as c (c.metric)}
      {@const pie = pieOf(c.metric)}
      <figure class="clutch-pie" title={pie.title}>
        <figcaption>{c.label}</figcaption>
        {#if pie.pending}
          <p class="muted"><PendingDot box /></p>
        {:else if pie.slices}
          <svg class="clutch-pie-svg" viewBox="0 0 100 100" role="img" aria-label={`${c.label}: ${pie.aria}`}>
            <g transform="rotate(-90 50 50)">
              {#each pie.slices as s (s.key)}
                <circle class="pie-slice {s.cls}" cx="50" cy="50" r={PIE_RING} fill="none" stroke-width="50" stroke-dasharray="{s.len} {PIE_C}" stroke-dashoffset={s.off} />
              {/each}
            </g>
          </svg>
          <ul class="clutch-pie-legend">
            {#each pie.slices as s (s.key)}
              <li><span class="pie-swatch {s.cls}" aria-hidden="true"></span><span class={s.cls}>{s.name}</span>: {s.n}</li>
            {/each}
          </ul>
        {:else}
          <p class="muted"><Slot read={pie.read} /></p>
        {/if}
      </figure>
    {/each}
    <figure class="clutch-rate" title={rateRings.title}>
      <figcaption>{S.combat.thTeamClutchRate}</figcaption>
      {#if rateRings.pending}
        <p class="muted"><PendingDot box /></p>
      {:else if rateRings.rings}
        <svg class="clutch-pie-svg" viewBox="0 0 100 100" role="img" aria-label={`${S.combat.thTeamClutchRate}: ${rateRings.aria}`}>
          <g transform="rotate(-90 50 50)">
            {#each rateRings.rings as g, i (g.key)}
              <circle class="ring-track {g.cls}" cx="50" cy="50" r={g.r} fill="none" stroke-width={RING_WIDTH} />
              <circle class="ring-fill {g.cls}" cx="50" cy="50" r={g.r} fill="none" stroke-width={RING_WIDTH} stroke-dasharray="{g.len} {g.c}" data-ring={i === 0 ? 'outer' : 'inner'} />
            {/each}
          </g>
        </svg>
      {:else}
        <p class="muted"><Slot read={rateRings.read} /></p>
      {/if}
      <ul class="clutch-rate-list">
        {#each PIE_SIDES as side (side)}
          <li><span class="pie-swatch {teamClass(side)}" aria-hidden="true"></span><span class={teamClass(side)}>{teamsOf[side] || DASH}</span>: <Slot read={sideRateRead(teamRate, side)} format={pctOf} /></li>
        {/each}
      </ul>
    </figure>
  </div>
  <!-- Outcome TOGGLES: each flips its own boolean. Local state only, never
         route-query state. -->
  <ClutchToggles
    bind:won={clutchWon}
    bind:lost={clutchLost}
    label={S.combat.filterClutchesLabel}
    wonText={S.combat.wonToggle}
    lostText={S.combat.lostToggle}
  />
  {#if listPending}
    <p class="muted"><PendingDot box /></p>
  {:else if clutches.length === 0 && error}
    <EmptyNote>{S.combat.clutchesUnavailable}</EmptyNote>
  {:else if clutches.length === 0}
    <EmptyNote>{S.combat.noClutches}</EmptyNote>
  {:else if shownClutches.length === 0}
    <EmptyNote>{clutchEmptyText}</EmptyNote>
  {:else}
    <DataTable>
      {#snippet thead()}
        <tr>
          <th scope="col"><span class="sr-only">{S.combat.thReplay}</span></th>
          <th scope="col" class="num">{S.combat.thRound}</th>
          <th scope="col">{S.combat.thSize}</th>
          <th scope="col">{S.combat.thPlayer}</th>
          <th scope="col">{S.combat.thOutcome}</th>
          {#if showBomb}<th scope="col">{S.combat.thBomb}</th>{/if}
          <th scope="col" class="num def" title={S.combat.hpTitle}>{S.combat.thHpLeft}</th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each shownClutches as c (c.id)}
          <tr>
            <td>
              {#if c.replayAnchorTick > 0}
                <!-- Row ▶ follows the CLUTCH's solo; the loop is the kill span. -->
                <EventPlay
                  tick={c.replayAnchorTick}
                  title={c.steamId
                    ? S.fill(S.combat.watchClutchFollow, { name: c.name || c.steamId })
                    : S.combat.watchClutch}
                  label={c.steamId
                    ? S.fill(S.combat.watchClutchRoundFollow, { round: c.round, name: c.name || c.steamId })
                    : S.fill(S.combat.watchClutchRoundReplay, { round: c.round })}
                  onclick={() => replay(c.replayAnchorTick, clutchLoop(c), c.steamId)}
                />
              {/if}
            </td>
            <td class="num">{c.round}</td>
            <td><strong>{S.combat.clutchSize}{c.size}</strong></td>
            <td>
              <ProfileLink
                steam={c.steamId}
                name={c.name || DASH}
                nav={spectra.navigate}
                variant="name-link"
                cls={nameCls(c.steamId, c.name)}
                title={S.combat.openPlayerProfile}
              />
            </td>
            <td>
              <OutcomeChip won={c.won} text={c.won ? S.combat.clutchWon : S.combat.clutchLost} />
            </td>
            {#if showBomb}
              <td>
                {#if c.bombState && c.bombState !== 'none'}
                  <span class="chip">{S.combat.bombPrefix}{c.bombState}</span>
                {:else}
                  <span class="muted">{DASH}</span>
                {/if}
              </td>
            {/if}
            <td class="num">{c.hpLeft}</td>
          </tr>
        {:else}
          <EmptyTableRow colspan={showBomb ? 7 : 6} text={clutchEmptyText} />
        {/each}
      {/snippet}
    </DataTable>
  {/if}
</div>

<style>
  /* The pending marker (a read still in flight): the MetricCell dot, in the CT side colour. */
  .clutch-pies {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 1.5rem;
    margin-bottom: 0.75rem;
  }
  .clutch-pie {
    margin: 0;
    min-width: 9rem;
    text-align: center;
  }
  .clutch-pie figcaption {
    font-weight: 600;
    margin-bottom: 0.25rem;
  }
  .clutch-pie-svg {
    width: 8rem;
    height: 8rem;
    display: block;
    margin: 0 auto;
  }
  .clutch-rate {
    margin: 0;
    min-width: 9rem;
    text-align: center;
  }
  .clutch-rate figcaption {
    font-weight: 600;
    margin-bottom: 0.25rem;
  }
  .clutch-rate-list {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .ring-track {
    opacity: 0.2;
  }
  .ring-track.team-a,
  .ring-fill.team-a {
    stroke: var(--team-a);
  }
  .ring-track.team-b,
  .ring-fill.team-b {
    stroke: var(--team-b);
  }
  .pie-slice.team-a {
    stroke: var(--team-a);
  }
  .pie-slice.team-b {
    stroke: var(--team-b);
  }
  .clutch-pie-legend {
    list-style: none;
    margin: 0.25rem 0 0;
    padding: 0;
    font-size: 0.9em;
  }
  .pie-swatch {
    display: inline-block;
    width: 0.7rem;
    height: 0.7rem;
    margin-right: 0.35rem;
    border-radius: 2px;
  }
  .pie-swatch.team-a {
    background: var(--team-a);
  }
  .pie-swatch.team-b {
    background: var(--team-b);
  }
</style>
