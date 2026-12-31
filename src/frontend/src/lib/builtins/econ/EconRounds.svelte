<script>
  import { Slot } from 'spectra/helpers';
  import { DataTable } from 'spectra/helpers';
  import { bySide, openReplay, matchTab, openRoundsTab, economySource, whileCurrent, errText, S } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import { WinnerCell, SideChip, sideClassOf, teamClass, PENDING_READ, valueRead, zipLongest } from 'spectra/helpers';
  import { openRow, CONTROL_SELECTOR, toggleExpanded, seedExpanded, loadThen, openPlayer, WeaponCell } from 'spectra/helpers';
  import { createWarmQueue, enclosingWarmQueue, knownNumber } from 'spectra/helpers';
  import {
  fmtInt,
  fmtMoney,
  separatorFlags,
  roundPlayRange,
  iconURL,
  liveIconManifest,
  roundWinnerName,
  roundWinnerTeam,
  lossPips,
  entryLoopSpan,
  DASH,
  gearLoadoutLines,
} from 'spectra/helpers';

  // Economy rounds: one row per counted round. Deaths are the stored match-grain
  // metric match_round_side_deaths (one read, subject = side, dim = round); a round
  // with no stored value shows a dash.
  // The table is keyed by TEAM, not by side: the two team columns are named after
  // the teams (lib/teams.js: a team is keyed by the side it finished on, 'ct' or
  // 't') and keep their team colour all match. Sides swap at halftime, so each
  // round maps a team to the side it held that round (the stored round_economy.team of each side,
  // sideOf); a team whose side cannot be placed shows a dash, never a guessed side.
  // A row is expandable: it opens the round's gear breakdown — the loadout both
  // teams held at freeze time end, one column per team (rowexpand.js's one-row-
  // at-a-time rule). `expandRound` is the round the URL asks open (?round=N), the
  // same route state the Rounds tab's expansion is seeded from.
  // Mounted by a composer, the economy comes from it (the props below). Mounted alone (a component preview),
  // the panel loads the match's economy itself, so it shows the real data either way.
  let { spectra, context, back = '', expandRound = null, ...given } = $props();
  const src = economySource(() => ({ spectra, context, given }));
  const rows = $derived(src.rows);
  const rounds = $derived(src.rounds);
  const names = $derived(src.names);

  const PIP_SLOTS = [1, 2, 3, 4, 5];
  // The left (CT) loss column is right-aligned, so its pips come in reverse: pip 1 is the rightmost,
  // next to the centre, and the fill grows outward.
  const PIP_SLOTS_REVERSED = [5, 4, 3, 2, 1];
  const origin = () => back || matchTab(context.matchId, 'economy');

  let whyOpen = $state('');
  let deaths = $state(new Map());
  // The icon manifest (null until it loads). The death cells draw one skull per
  // death from teamcounter_skull; a missing icon (not extracted yet) keeps the number.
  const iconHolder = liveIconManifest();
  const icons = $derived(iconHolder.value);
  const skullSrc = $derived(iconURL('teamcounter_skull', icons));

  // The match's deaths by side and round: ONE stored read (match_round_side_deaths, subject = side, dim = round).
  // Until it settles every round's cell is the pending marker; a failed read is the dash for every round. A side
  // with no stored row in a round (no sampled player) is no data.
  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      const list = rows.map((r) => r.round);
      deaths = new Map();
      if (matchId == null || list.length === 0) return;
      spectra
        .metricAsReady('match_round_side_deaths', { match_id: matchId })
        .then((m) => {
          if (!isCurrent()) return;
          const byRound = new Map();
          if (m && m.state === 'fresh') {
            for (const v of m.rows) {
              const side = v.subject;
              const round = Number(v.dim);
              if (side !== 'ct' && side !== 't') continue;
              if (!byRound.has(round)) byRound.set(round, {});
              byRound.get(round)[side] = v.value == null ? null : Number(v.value);
            }
          }
          deaths = new Map(list.map((round) => [round, byRound.get(round) || {}]));
        })
        .catch((e) => {
          if (!isCurrent()) return;
          spectra.report(e);
          deaths = new Map(list.map((round) => [round, null]));
        });
    }),
  );

  // One side's deaths in a round: n is the count (null when nothing is stored),
  // text is the same number as shown, kept for the title and the screen reader.
  // A real 0 shows nothing (text '', no skulls); a missing count keeps its no-data marker.
  // read is the cell's state object (the Slot's read): pending until the round's read settles, failed when it
  // failed (its map entry is null), no data when no side's count is stored, else the side's value.
  // A side '' (the team's side could not be placed) has no stored count: no data.
  function deathCell(round, side) {
    const by = deaths.get(round);
    const n = !by || by[side] == null ? null : by[side];
    const read = !deaths.has(round) ? PENDING_READ : by === null ? { state: 'failed', value: null, error: '' } : valueRead(n);
    return { n, text: n == null || n === 0 ? '' : fmtInt(n), read };
  }

  // --- The team mapping -----------------------------------------------------

  // The side a TEAM held in one round ('ct' | 't'), read from the STORED round_economy.team of each side
  // (stamped by the TeamSides derivation); '' when the round does not place the team.
  function sideOf(r, team) {
    if (team === 'ct' || team === 't') {
      if (r.teamCT === team) return 'ct';
      if (r.teamT === team) return 't';
    }
    return '';
  }

  // A team's display name: the match's name for that team, the side label when the
  // name is not known yet (the same fallback the rest of the Economy view uses).
  function teamName(team) {
    return (names && names[team]) || (team === 'ct' ? S.match.sideCt : S.match.sideT);
  }

  // --- The gear expansion: one round's loadout per team --------------------

  // SQL_GEAR: one round's freeze-end roster — each participant's equipment value
  // (round_player_freeze_equip) with their items (round_player_freeze_gear, LEFT joined,
  // so a player with no stored loadout keeps their row and the missing items read as the
  // dash, never fabricated). The players join is LEFT and keeps bots (ruling 6B): a bot's
  // row shows, so the side totals (raw_round_econ_series) match the rows on screen. A row
  // with no players row takes its key as its name (the app's fallback). An econ panel
  // reads its own tables — never player_round_stats (econutilpanels.test.js).
  const SQL_GEAR =
    'SELECT f.steam_id, p.name, f.side, f.equip, g.item, g.qty ' +
    'FROM round_player_freeze_equip f ' +
    'LEFT JOIN players p ON p.match_id = f.match_id AND p.steam_id = f.steam_id ' +
    'LEFT JOIN round_player_freeze_gear g ON g.match_id = f.match_id AND g.round = f.round AND g.steam_id = f.steam_id ' +
    'WHERE f.match_id = :match_id AND f.round = :round ' +
    'ORDER BY f.side, f.equip DESC, f.steam_id, g.item';

  // The expanded row: ONE at a time by default (rowexpand.js holds the shared
  // rule and the pattern; this table takes the default, no override).
  let open = $state([]);
  // One round's gear read, keyed by round: a Slot-shaped state (pending, failed,
  // nodata) or { state: 'value', value: { ct, t, totalCT, totalT } }.
  let gear = $state({});
  // The rounds a load has already started — a plain Set, so the load effect below
  // never re-runs (and never restarts a round) when a gear read lands.
  const gearStarted = new Set();
  let seededFor = null; // the URL seed runs once per round it names
  // The loads' currency: false once the panel's inputs changed (a new match) or
  // the panel unmounted, so a late gear read never lands on the wrong match.
  let gearCurrent = () => true;

  // A new match clears every expansion and its reads, and re-arms the currency.
  $effect(() => {
    void context.matchId;
    gear = {};
    gearStarted.clear();
    open = [];
    seededFor = null;
    let live = true;
    gearCurrent = () => live;
    return () => {
      live = false;
    };
  });

  // The gear read runs as rows expand (a URL-seeded expansion loads the same
  // way): one read per round, kept for the panel's life, applied only while the
  // inputs that started it still hold (loadThen's isCurrent gate). warmGear is
  // THE load — an opened row and the background warm below both go through it,
  // and gearStarted keeps a round to one read however many start it.
  function warmGear(round) {
    const matchId = context.matchId;
    if (matchId == null || gearStarted.has(round)) return;
    gearStarted.add(round);
    gear = { ...gear, [round]: { state: 'pending', value: null, error: '' } };
    loadThen(
      gearCurrent,
      Promise.all([
        spectra.queryAsReady(SQL_GEAR, { match_id: matchId, round }),
        spectra.metricAsReady('raw_round_econ_series', { match_id: matchId, round }),
      ]),
      ([res, econ]) => {
        gear = { ...gear, [round]: gearState(res.rows, sideTotals(econ)) };
      },
      (e) => {
        spectra.report(e);
        gear = { ...gear, [round]: { state: 'failed', value: null, error: errText(e) } };
      },
    );
  }

  $effect(() => {
    const rounds = open;
    for (const round of rounds) warmGear(round);
  });

  // The background warm (owner request): every round's gear read is pushed onto the warm queue of the
  // enclosing TabGroup (one walk for the whole view, after its tabs), so the reads come one adaptive
  // warm gap apart, starting when the rows arrive. A row the user opens renders at once — in a hidden
  // pre-mounted sub-tab too, which is the point of the warm. It reads DATA ONLY: which row is expanded
  // stays the user's and the route's (?round=N seeds `open` below), so the warm never opens a row. A
  // round opened mid-warm is not read twice (gearStarted, checked when the step runs), and a step whose
  // match has gone does nothing (gearCurrent). With no TabGroup above, the panel's own queue walks.
  const sharedWarm = enclosingWarmQueue();
  const warm = sharedWarm ?? createWarmQueue();
  $effect(() => () => {
    if (!sharedWarm) warm.drop();
  });
  $effect(() => {
    const list = rows.map((r) => r.round); // tracked: the rows' arrival queues their warms
    if (context.matchId == null) return;
    for (const round of list) {
      if (!gearStarted.has(round)) warm.push(() => gearCurrent() && warmGear(round));
    }
  });

  // The URL asks a round open (?round=N), seeded once its rows are here; a user's
  // own collapse stands (this panel never writes the URL).
  $effect(() => {
    const want = expandRound == null || expandRound === '' ? null : Number(expandRound);
    const list = rows.map((x) => x.round);
    if (want === seededFor || list.length === 0) return;
    seededFor = want;
    const next = seedExpanded(want, (n) => list.includes(n));
    if (next.length) open = next;
  });

  // sideTotals: one round's side totals, read from the stored raw_round_econ_series metric
  // (dim equip = round_economy.equip_value, subject = the side). A side with no stored value,
  // or a read that is not fresh, is null (a dash), never a sum of the rows.
  function sideTotals(m) {
    const by = { ct: null, t: null };
    if (m && m.state === 'fresh') {
      for (const v of m.rows) {
        if (v.dim !== 'equip' || (v.subject !== 'ct' && v.subject !== 't')) continue;
        by[v.subject] = v.value == null ? null : Number(v.value);
      }
    }
    return by;
  }

  // gearState: one round's gear rows → the two per-side rosters and the side totals.
  // Each roster is sorted by equipment value, HIGHEST FIRST (the owner's ruling) so the
  // sides pair positionally; the totals are the stored side totals (sideTotals), so a
  // total is round_economy.equip_value, bots included. A round with no rows at all is
  // nodata: the missing-loadout line, never a fabricated zero.
  function gearState(rs, totals) {
    // A missing gear number is null (a dash), never 0 or a guessed quantity (knownNumber).
    const bySteam = new Map();
    for (const r of rs) {
      const [steam, name, side, equip, item, qty] = r;
      let p = bySteam.get(steam);
      if (!p) {
        p = {
          steamId: steam,
          name: name || steam,
          // A side that is neither CT nor T stays unknown: it is in neither roster, never a guessed side.
          side: side === 'ct' || side === 't' ? side : '',
          equip: knownNumber(equip),
          items: [],
        };
        bySteam.set(steam, p);
      }
      if (item) p.items.push({ name: item, qty: knownNumber(qty) });
    }
    const roster = (s) => [...bySteam.values()].filter((p) => p.side === s).sort((a, b) => b.equip - a.equip);
    const ct = roster('ct');
    const t = roster('t');
    if (ct.length === 0 && t.length === 0) return { state: 'nodata', value: null, error: '' };
    return { state: 'value', value: { ct, t, totalCT: totals.ct, totalT: totals.t }, error: '' };
  }

  // One team's side of a loaded round: its roster (the side's players, highest
  // equipment first) and its total. A side that cannot be placed has no roster.
  function teamGear(v, side) {
    if (side !== 'ct' && side !== 't') return { roster: [], total: null };
    return { roster: v[side], total: side === 'ct' ? v.totalCT : v.totalT };
  }

  // The paired rows of an open round: both teams zip-joined positionally, the
  // shorter side padded with the canonical dash cells.
  const gearPairs = (left, right) => zipLongest(left, right).map(([l, r]) => ({ l: l || null, r: r || null }));

  function toggleGear(round) {
    open = toggleExpanded(open, round);
  }

  const sepFlags = $derived(separatorFlags(rows.map((r) => ({ number: r.round })), src.maxRounds));

  function winnerName(r) {
    return roundWinnerName(rounds, r.round, names);
  }
  // The winning team's final side (its team colour class key), '' when the round cannot place it.
  function winnerTeam(r) {
    return roundWinnerTeam(rounds, r.round);
  }

  // One team's buy class in a round: the side it held picks the stored class.
  // side '' (not placed) reads as no class: never the other side's value.
  function classChip(team, r) {
    const side = sideOf(r, team);
    const cls = side ? bySide(side, r.classCT, r.classT) : '';
    const why = side ? bySide(side, r.classWhyCT, r.classWhyT) : '';
    return { side, cls: cls || 'unknown', why: why || S.economy.noExplanation };
  }

  // One team's loss bonus in a round: its pip count and the exact amount for the title.
  function lossOf(team, r) {
    const side = sideOf(r, team);
    const level = side ? bySide(side, r.lossLevelCT, r.lossLevelT) : null;
    const value = side ? bySide(side, r.lossBonusCT, r.lossBonusT) : null;
    // A stored level only: null (not stored, or no side) is a dash, never a zero stack.
    return { pips: level == null ? null : lossPips(level), title: value == null ? DASH : fmtMoney(value) };
  }

  function toggleWhy(r, team) {
    const key = r.round + ':' + team;
    whyOpen = whyOpen === key ? '' : key;
  }

  const openRound = (round) => openRoundsTab(spectra, context.matchId, round);

  function watchRound(round) {
    if (!round) return;
    const range = roundPlayRange(rounds, round);
    openReplay(spectra, context.matchId, { tick: range?.from ?? null, loop: entryLoopSpan(range?.from, range?.to), back: origin() });
  }

  const whyText = $derived.by(() => {
    if (!whyOpen) return null;
    const [rs, team] = whyOpen.split(':');
    const r = rows.find((x) => String(x.round) === rs);
    if (!r) return null;
    const side = sideOf(r, team);
    return {
      team,
      side,
      cls: side ? bySide(side, r.classCT, r.classT) || 'unknown' : 'unknown',
      why: side ? bySide(side, r.classWhyCT, r.classWhyT) : null,
    };
  });
</script>

<!-- The team header: the team's name in its team colour (ellipsis, the full name in the
     title) over the column's kind. Declared before the table renders it. -->
{#snippet teamHead(team, kind)}
  <span class="econ-col-team {teamClass(team)}" title={teamName(team)}>{teamName(team)}</span>
  <span class="econ-col-kind">{kind}</span>
{/snippet}

<!-- One team's deaths cell: one team-coloured skull per death; a real 0 is empty, a missing count
     the read's own marker. Declared before the table renders it. -->
{#snippet deathsCell(d, team, align)}
  <td class="num econ-team-col {align}" title={d.text}>
    {#if d.n > 0 && skullSrc}
      <span class="econ-skulls" aria-hidden="true">
        {#each Array.from({ length: d.n }, (_, i) => i) as i (i)}
          <span class="icon-tint {teamClass(team)}" style="--icon: url('{skullSrc}')"><img class="econ-skull" src={skullSrc} alt="" /></span>
        {/each}
      </span>
      <span class="sr-only">{d.text}</span>
    {:else if d.n !== 0}
      <Slot read={d.read} format={fmtInt} />
    {/if}
  </td>
{/snippet}

<!-- One loadout cell's content: the guns and armour on the first line, everything else
     (kit, Zeus, grenades) on the second. An empty line is not drawn, so a player with
     nothing on one line leaves no gap. Declared before the gear table renders it. -->
{#snippet loadoutLines(items, side, tint)}
  {const ln = $derived(gearLoadoutLines(items, side))}
  <span class="gear-list">
    {#if ln.top.length}
      <span class="gear-line">
        {#each ln.top as it (it.name)}
          <span class="gear-item"><WeaponCell name={it.name} manifest={icons} tint={tint} />{#if it.qty == null}<span class="gear-qty">×{DASH}</span>{:else if it.qty > 1}<span class="gear-qty">×{it.qty}</span>{/if}</span>
        {/each}
      </span>
    {/if}
    {#if ln.rest.length}
      <span class="gear-line">
        {#each ln.rest as it (it.name)}
          <span class="gear-item"><WeaponCell name={it.name} manifest={icons} tint={tint} />{#if it.qty == null}<span class="gear-qty">×{DASH}</span>{:else if it.qty > 1}<span class="gear-qty">×{it.qty}</span>{/if}</span>
        {/each}
      </span>
    {/if}
    {#if !ln.top.length && !ln.rest.length}{DASH}{/if}
  </span>
{/snippet}

<!-- The expansion's content: the round's two team columns (one per team, each
     roster the side that team held that round, sorted by equipment value and paired
     positionally) with the totals row of the shown rows. Declared before the table renders it. -->
{#snippet gearBlock(r)}
  {const g = $derived(gear[r.round])}
  {const lSide = $derived(sideOf(r, 'ct'))}
  {const rSide = $derived(sideOf(r, 't'))}
  {const L = $derived(g && g.state === 'value' ? teamGear(g.value, lSide) : null)}
  {const R = $derived(g && g.state === 'value' ? teamGear(g.value, rSide) : null)}
  <DataTable class="econ-gear">
    {#snippet lead()}
    <caption class="sr-only">{S.economy.gearCaption}</caption>
    <colgroup>
      <col class="econ-gear-name-col" />
      <col class="econ-gear-val-col" />
      <col />
      <col />
      <col class="econ-gear-val-col" />
      <col class="econ-gear-name-col" />
    </colgroup>
    {/snippet}
    {#snippet thead()}
      <tr>
        <th scope="col" class="econ-gear-ct {teamClass('ct')}" title={teamName('ct')}><span class="econ-col-team">{teamName('ct')}</span></th>
        <th scope="col" class="num econ-gear-ct">{S.economy.gearColValue}</th>
        <th scope="col" class="econ-gear-ct econ-gear-loadout">{S.economy.gearColLoadout}</th>
        <th scope="col" class="econ-gear-t econ-gear-loadout">{S.economy.gearColLoadout}</th>
        <th scope="col" class="econ-gear-t">{S.economy.gearColValue}</th>
        <th scope="col" class="econ-gear-t {teamClass('t')}" title={teamName('t')}><span class="econ-col-team">{teamName('t')}</span></th>
      </tr>
    {/snippet}
    {#snippet tbody()}
      {#if g && g.state === 'value'}
        {#each gearPairs(L.roster, R.roster) as p, i (i)}
          <tr>
            <td class="econ-gear-ct">
              {#if p.l}
                <button class="btn ghost small name-link {teamClass('ct')}" onclick={() => openPlayer(spectra, p.l.steamId)}>{p.l.name}</button>
              {:else}{DASH}{/if}
            </td>
            <td class="num mono econ-gear-ct">{p.l ? fmtMoney(p.l.equip) : DASH}</td>
            <td class="econ-gear-ct econ-gear-loadout">{@render loadoutLines(p.l?.items, 'ct', sideClassOf(lSide))}</td>
            <td class="econ-gear-t econ-gear-loadout">{@render loadoutLines(p.r?.items, 't', sideClassOf(rSide))}</td>
            <td class="mono econ-gear-t">{p.r ? fmtMoney(p.r.equip) : DASH}</td>
            <td class="econ-gear-t">
              {#if p.r}
                <button class="btn ghost small name-link {teamClass('t')}" onclick={() => openPlayer(spectra, p.r.steamId)}>{p.r.name}</button>
              {:else}{DASH}{/if}
            </td>
          </tr>
        {/each}
        <!-- The totals: the STORED side totals of the round (sideTotals, the
             raw_round_econ_series metric — round_economy.equip_value, bots
             included), never a sum of the rows shown above. -->
        <tr class="econ-gear-totals">
          <td class="econ-gear-ct">{DASH}<span class="sr-only">{S.economy.gearTotal}</span></td>
          <td class="num mono econ-gear-ct">{L.total == null ? DASH : fmtMoney(L.total)}</td>
          <td class="econ-gear-ct econ-gear-loadout">{DASH}</td>
          <td class="econ-gear-t econ-gear-loadout">{DASH}</td>
          <td class="mono econ-gear-t">{R.total == null ? DASH : fmtMoney(R.total)}</td>
          <td class="econ-gear-t">{DASH}</td>
        </tr>
      {:else}
        <tr>
          <td colspan="6" class="econ-gear-state"><Slot read={g} fallback={S.economy.gearNone} /></td>
        </tr>
      {/if}
    {/snippet}
  </DataTable>
{/snippet}

<div>
  {#if rows.length === 0}
    <EmptyNote>{S.economy.noRounds}</EmptyNote>
  {:else}
    <DataTable class="econ-table">
      {#snippet thead()}
        <tr>
          <th scope="col"><span class="sr-only">{S.match.colWatch}</span></th>
          <th scope="col" class="num">{S.match.colRd}</th>
          <th scope="col">{S.match.colWinner}</th>
          <th scope="col" class="econ-team-col econ-col-left">{@render teamHead('ct', S.economy.colBuy)}</th>
          <th scope="col" class="econ-team-col econ-col-right">{@render teamHead('t', S.economy.colBuy)}</th>
          <th scope="col" class="num econ-team-col econ-col-left" title={S.economy.titleDeaths}>{@render teamHead('ct', S.economy.colDeaths)}</th>
          <th scope="col" class="num econ-team-col econ-col-right" title={S.economy.titleDeaths}>{@render teamHead('t', S.economy.colDeaths)}</th>
          <th scope="col" class="num econ-team-col econ-col-left">{@render teamHead('ct', S.economy.colLoss)}</th>
          <th scope="col" class="num econ-team-col econ-col-right">{@render teamHead('t', S.economy.colLoss)}</th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each rows as r, ri (r.round)}
          {const ctc = $derived(classChip('ct', r))}
          {const tc = $derived(classChip('t', r))}
          {const dCT = $derived(deathCell(r.round, sideOf(r, 'ct')))}
          {const dT = $derived(deathCell(r.round, sideOf(r, 't')))}
          {const lCT = $derived(lossOf('ct', r))}
          {const lT = $derived(lossOf('t', r))}
          <tr
            class={["clickable", { "split-before": ri > 0 && sepFlags[ri - 1] }]}
            tabindex="0"
            aria-expanded={open.includes(r.round)}
            {...openRow(() => toggleGear(r.round), { ignore: CONTROL_SELECTOR, enterOnly: true })}
          >
            <td>
              <button
                class="btn small ghost"
                title={S.economy.watchRoundPrefix + r.round + S.economy.watchRoundSuffix}
                aria-label={S.economy.watchRoundPrefix + r.round}
                onclick={() => watchRound(r.round)}
              >
                <span class="codicon codicon-play"></span>
              </button>
            </td>
            <td class="num">
              <button
                class="btn small ghost econ-rd"
                title={S.economy.openRoundAria + r.round}
                onclick={() => openRound(r.round)}
              >
                {r.round}
              </button>
            </td>
            <td>
              <WinnerCell name={winnerName(r)} team={winnerTeam(r)} winner={winnerName(r) ? r.winner : ''} />
            </td>
            <td class="econ-team-col econ-col-left">
              {#if ctc.side}
                <button
                  class="chip econ-cls {ctc.cls}"
                  title={ctc.why + S.economy.whyMore}
                  aria-expanded={whyOpen === r.round + ':ct'}
                  onclick={() => toggleWhy(r, 'ct')}
                >
                  {ctc.cls}
                </button>
                <SideChip side={ctc.side} />
              {:else}{DASH}{/if}
            </td>
            <td class="econ-team-col econ-col-right">
              {#if tc.side}
                <SideChip side={tc.side} />
                <button
                  class="chip econ-cls {tc.cls}"
                  title={tc.why + S.economy.whyMore}
                  aria-expanded={whyOpen === r.round + ':t'}
                  onclick={() => toggleWhy(r, 't')}
                >
                  {tc.cls}
                </button>
              {:else}{DASH}{/if}
            </td>
            {@render deathsCell(dCT, 'ct', 'econ-col-left')}
            {@render deathsCell(dT, 't', 'econ-col-right')}
            <td class="num econ-loss econ-team-col econ-col-left" title={lCT.title}>
              {#if lCT.pips == null}{DASH}{:else}{#each PIP_SLOTS_REVERSED as pip (pip)}
                <span class="econ-loss-pip {pip <= lCT.pips ? teamClass('ct') : ''}"></span>
              {/each}{/if}
            </td>
            <td class="num econ-loss econ-team-col econ-col-right" title={lT.title}>
              {#if lT.pips == null}{DASH}{:else}{#each PIP_SLOTS as pip (pip)}
                <span class="econ-loss-pip {pip <= lT.pips ? teamClass('t') : ''}"></span>
              {/each}{/if}
            </td>
          </tr>
          {#if whyOpen.startsWith(r.round + ':')}
            <tr class="econ-why-row">
              <td colspan="9">
                <div class="econ-why">
                  {#if whyText?.side}
                    <SideChip side={whyText.side} />
                  {/if}
                  <span class="chip econ-cls {whyText?.cls ?? 'unknown'}">
                    {whyText?.cls ?? 'unknown'}
                  </span>
                  <span class="econ-why-text">{whyText?.why || S.economy.noExplanation}</span>
                  <span class="spacer"></span>
                  <button
                    class="btn small ghost"
                    aria-label={S.economy.closeExplanation}
                    onclick={() => (whyOpen = '')}
                  >
                    <span class="codicon codicon-close"></span>
                  </button>
                </div>
              </td>
            </tr>
          {/if}
          {#if open.includes(r.round)}
            <tr class="econ-gear-row">
              <td colspan="9">{@render gearBlock(r)}</td>
            </tr>
          {/if}
        {/each}
      {/snippet}
    </DataTable>
  {/if}
</div>

<style>
  /* The team pairs after Winner: the left (CT) column reads from its right edge, the right (T)
     column from its left edge, headers included, so the pair mirrors across its centre. The table
     is DataTable's element, so it is named :global: a scoped .econ-table never matches it. The
     extra class weight beats the shared .data-table .num alignment. */
  :global(.data-table) th.econ-col-left,
  :global(.data-table) td.econ-col-left {
    text-align: right;
  }
  :global(.data-table) th.econ-col-right,
  :global(.data-table) td.econ-col-right {
    text-align: left;
  }
  /* The gear expansion: one table, centred in the expanded row and capped in width so the
     columns stay near the midline. The midline is the table's centre: CT's three columns end there, T's three start there. Fixed layout:
     the name and value columns take a fixed share (names wrap), the two loadout columns
     share the rest equally, so each half is exactly half the table whatever the content.
     Loadouts wrap between items; an item's icon and count never split. */
  :global(.econ-gear) {
    width: 100%;
    max-width: 76em;
    margin-inline: auto;
    table-layout: fixed;
  }
  .econ-gear-name-col {
    width: 14%;
  }
  .econ-gear-val-col {
    width: 11%;
  }
  :global(.econ-gear) th,
  :global(.econ-gear) td {
    overflow-wrap: anywhere;
  }
  :global(.econ-gear) th {
    white-space: normal;
  }
  :global(.econ-gear) td.mono {
    white-space: nowrap;
  }
  /* A long player name wraps inside its column (the shared name-link button is nowrap). */
  :global(.econ-gear) .name-link {
    white-space: normal;
    text-align: inherit;
    max-width: 100%;
  }
  :global(.econ-gear) th.econ-gear-ct,
  :global(.econ-gear) td.econ-gear-ct {
    text-align: right;
  }
  :global(.econ-gear) th.econ-gear-t,
  :global(.econ-gear) td.econ-gear-t {
    text-align: left;
  }
  /* The gap at the midline: each loadout keeps clear of the other half. */
  :global(.econ-gear) .econ-gear-ct.econ-gear-loadout {
    padding-right: 1.25rem;
  }
  :global(.econ-gear) .econ-gear-t.econ-gear-loadout {
    padding-left: 1.25rem;
  }
  /* A loadout cell: two lines at most (guns and armour, then the rest), each drawn only when
     it has items, so an empty line leaves no gap. The layout itself is the shared .gear-*
     block in public/style.css (ONE spelling, also drawn by the Analysis rules' cards); only the
     table's own alignment lives here (the CT column reads away from the midline). */
  .econ-gear-ct .gear-list,
  .econ-gear-ct .gear-line {
    align-items: flex-end;
    justify-content: flex-end;
  }
  .econ-gear-totals td {
    border-top: 1px solid var(--border);
    font-weight: 600;
  }
  /* One item's icon and its repeat count: kept on one line, never split. The layout rules are
     the shared .gear-item / .gear-qty block in public/style.css. */
  /* A team's name in a column header or a gear header: one line, ellipsis at the cell's edge
     (the full name is in the header's title). The kind (Buy, Deaths, Loss) sits under it. */
  .econ-col-team {
    display: inline-block;
    max-width: 11em;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: bottom;
  }
  .econ-col-kind {
    display: block;
    font-weight: normal;
    color: var(--muted);
  }
  /* The left loss column's pips are right-aligned: the gap sits on each pip's right, so the
     column's inner edge matches the right column's. */
  .econ-col-left .econ-loss-pip {
    margin-left: 0;
    margin-right: 3px;
  }
  /* The pending marker (a read still in flight): the MetricCell dot, in the neutral grey (--muted). */
  .econ-skulls {
    white-space: nowrap;
  }
  /* Sized like the icon rule in PlayerCard (.pc-weapon .pc-ico): height in em, width auto,
     so a skull fits the table's text line and the row height does not grow. */
  .econ-skull {
    height: 1em;
    width: auto;
    object-fit: contain;
    vertical-align: middle;
    margin-right: 1px;
  }
</style>
