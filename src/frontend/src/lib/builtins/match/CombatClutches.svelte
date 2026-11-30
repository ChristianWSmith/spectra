<script>
  import { EmptyNote } from 'spectra/helpers';
  import { DASH, S, getClutches, entryLoopSpanAround, matchRecord, cellText } from 'spectra/helpers';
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
  import { readFrameBase, readUnit, readDimUnit, teamClass, cellValue, STATE_WORD, namesOf, rosterOf, whileCurrent } from 'spectra/helpers';

  let { spectra, context } = $props();
  const id = $derived(context.matchId);

  let clutches = $state([]);
  // The match's clutches and its side data, with the error line and the loop length.
  const combat = combatPanel(
    () => spectra,
    () => id,
    {
      read: (matchId) => getClutches(matchId),
      apply: (list) => {
        clutches = list;
      },
    },
  );
  const error = $derived(combat.error);
  const players = $derived(combat.players);
  const sideSwitches = $derived(combat.sideSwitches);
  const rounds = $derived(combat.rounds);
  const tickRate = $derived(combat.tickRate);
  const loopSecs = $derived(combat.loopSecs);
  // CR-056: a player's name takes its team's colour (the final side's team class), not the side of the round.
  const teamCls = $derived(new Map(players.map((p) => [p.steamId, teamClass(p.side)])));
  const clutchTeamCls = (steam) => teamCls.get(steam) || '';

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
  // The per-size clutch metrics (the 1vN counts by size, dim = 1 to 5): each player's stored clutch
  // situations and clutches won, read once each.
  const SIZE_METRICS = { situations: 'match_clutch_situations_by_size', won: 'match_clutch_wins_by_size' };
  const SIZES = [1, 2, 3, 4, 5];
  let teamData = $state(null);
  async function loadTeamClutches(matchId) {
    const [roster, teamRows, , ...units] = await Promise.all([
      ...readFrameBase(spectra),
      ...TEAM_CLUTCH.map((c) => readUnit(spectra, c.metric)),
      readDimUnit(spectra, SIZE_METRICS.situations),
      readDimUnit(spectra, SIZE_METRICS.won),
      readUnit(spectra, TEAM_CLUTCH_RATE),
    ]);
    return {
      teams: namesOf(teamRows.rows, rosterOf(roster.rows)),
      units: new Map(TEAM_CLUTCH.map((c, i) => [c.metric, units[i]])),
      roster: rosterOf(roster.rows),
      situations: units[TEAM_CLUTCH.length],
      won: units[TEAM_CLUTCH.length + 1],
      rate: units[TEAM_CLUTCH.length + 2],
    };
  }
  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      if (matchId == null) return;
      loadTeamClutches(matchId).then(
        (d) => {
          if (isCurrent()) teamData = d;
        },
        (e) => spectra.report(e),
      );
    }),
  );

  // CR-055: two pies, one for clutch wins and one for clutch situations, each split between the two
  // teams by the stored team value (ct and t). A pie is drawn only when both stored values are present.
  // A pie is a circle stroked wide enough to fill its disk (radius 25, stroke 50); each slice is one
  // dash of that ring, so the arc lengths are the stored shares of the circumference.
  const PIE_RING = 25;
  const PIE_C = 2 * Math.PI * PIE_RING;
  const PIE_SIDES = ['ct', 't'];
  // One pie's data: its slices (team, stored count, dash length and offset), or the state word when not fresh.
  function pieOf(metric) {
    const u = teamData.units.get(metric);
    if (u.state !== 'fresh') return { word: STATE_WORD[u.state] || u.state, title: u.error || '' };
    const vals = PIE_SIDES.map((k) => ({ key: k, n: cellValue(u, k) }));
    if (!vals.every((v) => Number.isFinite(v.n)) || vals[0].n + vals[1].n <= 0) return { word: DASH, title: '' };
    const total = vals[0].n + vals[1].n;
    let acc = 0;
    const slices = vals.map((v) => {
      const frac = v.n / total;
      const s = { key: v.key, n: v.n, cls: teamClass(v.key), name: teamData.teams[v.key] || DASH, len: frac * PIE_C, off: -acc * PIE_C };
      acc += frac;
      return s;
    });
    const aria = vals.map((v) => `${teamData.teams[v.key] || DASH}: ${v.n}`).join(', ');
    return { slices, aria, title: u.doc || metric };
  }

  // The per-size table: one row per rostered player with a clutch situation at any size, one column per size,
  // each cell the stored clutches won over the stored situations (a dash when the player had none at that size).
  const sizeVal = (u, steam, size) => {
    const v = u.map.get(steam + '\u0001' + size);
    return Number.isFinite(v) ? v : null;
  };
  const sizeCell = (steam, size) => {
    const n = sizeVal(teamData.situations, steam, size);
    return n === null ? DASH : `${sizeVal(teamData.won, steam, size) ?? 0} / ${n}`;
  };
  const sizeRows = $derived(
    teamData && teamData.situations.state === 'fresh'
      ? teamData.roster.filter((p) => SIZES.some((s) => sizeVal(teamData.situations, p.steamId, s) !== null))
      : [],
  );
</script>


<div class="comb-sec">
  <h2>{S.combat.clutchesHeading}</h2>
  {#if teamData}
    <div class="clutch-pies">
      {#each TEAM_CLUTCH as c (c.metric)}
        {@const pie = pieOf(c.metric)}
        <figure class="clutch-pie" title={pie.title}>
          <figcaption>{c.label}</figcaption>
          {#if pie.slices}
            <svg class="clutch-pie-svg" viewBox="0 0 100 100" role="img" aria-label={`${c.label}: ${pie.aria}`}>
              <g transform="rotate(-90 50 50)">
                {#each pie.slices as s (s.key)}
                  <circle class="pie-slice {s.cls}" cx="50" cy="50" r={PIE_RING} fill="none" stroke-width="50" stroke-dasharray="{s.len} {PIE_C}" stroke-dashoffset={s.off} />
                {/each}
              </g>
            </svg>
            <ul class="clutch-pie-legend">
              {#each pie.slices as s (s.key)}
                <li><span class="pie-swatch {s.cls}" aria-hidden="true"></span>{s.name}: {s.n}</li>
              {/each}
            </ul>
          {:else}
            <p class="muted">{pie.word}</p>
          {/if}
        </figure>
      {/each}
      <figure class="clutch-rate">
        <figcaption>{S.combat.thTeamClutchRate}</figcaption>
        <ul class="clutch-rate-list">
          {#each ['ct', 't'] as side (side)}
            <li><span class="pie-swatch {teamClass(side)}" aria-hidden="true"></span>{teamData.teams[side] || DASH}: {cellText(teamData.rate, side, 'percent')}</li>
          {/each}
        </ul>
      </figure>
    </div>
  {/if}
  {#if sizeRows.length > 0}
    <div class="table-scroll">
      <table class="data-table clutch-size-table">
        <caption title={S.combat.clutchBySizeTitle}>{S.combat.clutchBySizeHeading}</caption>
        <thead>
          <tr>
            <th scope="col">{S.combat.thPlayer}</th>
            {#each SIZES as s (s)}
              <th scope="col" class="num">{S.combat.clutchSize}{s}</th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each sizeRows as p (p.steamId)}
            <tr>
              <td class="name-cell {clutchTeamCls(p.steamId)}">{p.name || DASH}</td>
              {#each SIZES as s (s)}
                <td class="num">{sizeCell(p.steamId, s)}</td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
  <!-- Outcome TOGGLES: each flips its own boolean. Local state only, never
         route-query state. -->
  <div class="comb-kinds" role="group" aria-label={S.combat.filterClutchesLabel}>
    <button
      class="btn small comb-kind"
      class:active={clutchWon}
      aria-pressed={clutchWon}
      onclick={() => (clutchWon = !clutchWon)}
    >
      {S.combat.wonToggle}
    </button>
    <button
      class="btn small comb-kind"
      class:active={clutchLost}
      aria-pressed={clutchLost}
      onclick={() => (clutchLost = !clutchLost)}
    >
      {S.combat.lostToggle}
    </button>
  </div>
  {#if clutches.length === 0 && error}
    <EmptyNote>{S.combat.clutchesUnavailable}</EmptyNote>
  {:else if clutches.length === 0}
    <EmptyNote>{S.combat.noClutches}</EmptyNote>
  {:else if shownClutches.length === 0}
    <EmptyNote>{clutchEmptyText}</EmptyNote>
  {:else}
    <div class="table-scroll">
      <table class="data-table">
        <thead>
          <tr>
            <th scope="col"><span class="sr-only">{S.combat.thReplay}</span></th>
            <th scope="col" class="num">{S.combat.thRound}</th>
            <th scope="col">{S.combat.thSize}</th>
            <th scope="col">{S.combat.thPlayer}</th>
            <th scope="col">{S.combat.thOutcome}</th>
            {#if showBomb}<th scope="col">{S.combat.thBomb}</th>{/if}
            <th scope="col" class="num def" title={S.combat.hpTitle}>{S.combat.thHpLeft}</th>
          </tr>
        </thead>
        <tbody>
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
                  cls={clutchTeamCls(c.steamId)}
                  title={S.combat.openPlayerProfile}
                />
              </td>
              <td>
                <span class="chip status {c.won ? 'ok' : 'bad'}">
                  {c.won ? S.combat.clutchWon : S.combat.clutchLost}
                </span>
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
        </tbody>
      </table>
    </div>
  {/if}
</div>

<style>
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
  .clutch-rate-list {
    margin: 0;
    padding: 0;
    list-style: none;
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
