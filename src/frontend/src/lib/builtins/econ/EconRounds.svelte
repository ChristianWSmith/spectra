<script>
  import { Slot } from 'spectra/helpers';
  import { DataTable } from 'spectra/helpers';
  import { bySide, openReplay, matchTab, openRoundsTab, economySource, whileCurrent, progressive, errText, S } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import { WinnerCell, sideAtRound } from 'spectra/helpers';
  import { openRow, CONTROL_SELECTOR, toggleExpanded, seedExpanded, loadThen, openPlayer, WeaponCell } from 'spectra/helpers';
  import {
  fmtInt,
  fmtMoney,
  separatorFlags,
  roundStartTick,
  roundEndTick,
  iconURL,
  loadIconManifest,
  roundWinnerName,
  roundWinnerTeam,
  lossPips,
  entryLoopSpan,
  DASH,
  teamKeyAt,
  gearLoadout,
} from 'spectra/helpers';

  // Economy rounds: one row per counted round. Deaths are the stored round-grain
  // metric raw_player_round_deaths, read per round and summed per side; a round
  // with no stored value shows a dash.
  // A row is expandable: it opens the round's gear breakdown — the loadout both
  // sides held at freeze time end, one column per side (rowexpand.js's one-row-
  // at-a-time rule). `expandRound` is the round the URL asks open (?round=N), the
  // same route state the Rounds tab's expansion is seeded from.
  // Mounted by a composer, the economy comes from it (the props below). Mounted alone (a component preview),
  // the panel loads the match's economy itself, so it shows the real data either way.
  let { spectra, context, back = '', expandRound = null, ...given } = $props();
  const src = economySource(() => ({ spectra, context, given }));
  const rows = $derived(src.rows);
  const rounds = $derived(src.rounds);
  const names = $derived(src.names);
  const sideSwitches = $derived(src.sideSwitches);

  const PIP_SLOTS = [1, 2, 3, 4, 5];
  const origin = () => back || matchTab(context.matchId, 'economy');

  let whyOpen = $state('');
  let deaths = $state(new Map());
  // The icon manifest (null until it loads). The death cells draw one skull per
  // death from teamcounter_skull; a missing icon (not extracted yet) keeps the number.
  let icons = $state(null);
  $effect(() =>
    whileCurrent((isCurrent) => {
      loadIconManifest().then((m) => {
        if (isCurrent()) icons = m;
      });
    }),
  );
  const skullSrc = $derived(iconURL('teamcounter_skull', icons));

  // Each round's deaths, read as its own slot (progressive): a round's cell is the pending marker until its
  // read settles, and a failed round is the dash (its read is reported to the frame).
  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      const list = rows.map((r) => r.round);
      deaths = new Map();
      if (matchId == null || list.length === 0) return;
      const set = progressive({ isCurrent, errText });
      set.each(
        list,
        (round) => round,
        (round) =>
          spectra
            .metricAsReady('raw_round_player_round_deaths', { match_id: matchId, round })
            .then((m) => {
              // One stored row per player per round, its dim the side sampled: the
              // side's deaths are the sum over its players (ruling 41).
              const by = {};
              if (m && m.state === 'fresh') {
                for (const v of m.rows) {
                  const side = v.dim;
                  if (side !== 'ct' && side !== 't') continue;
                  if (by[side] === undefined) by[side] = 0;
                  by[side] = v.value == null || by[side] === null ? null : by[side] + v.value;
                }
              }
              return by;
            })
            .catch((e) => {
              spectra.report(e);
              throw e;
            }),
        {
          apply: (by, slot) => {
            deaths = new Map(deaths).set(slot.name, by);
          },
          fail: (msg, slot) => {
            deaths = new Map(deaths).set(slot.name, null);
          },
        },
      );
    }),
  );

  // One side's deaths in a round: n is the count (null when nothing is stored),
  // text is the same number as shown, kept for the title and the screen reader.
  // read is the cell's state object (the Slot's read): pending until the round's read settles, failed when it
  // failed (its map entry is null), no data when no side's count is stored, else the side's value.
  function deathCell(round, side) {
    const by = deaths.get(round);
    const n = !by || by[side] == null ? null : by[side];
    const read = !deaths.has(round)
      ? { state: 'pending', value: null, error: '' }
      : by === null
        ? { state: 'failed', value: null, error: '' }
        : n == null
          ? { state: 'nodata', value: null, error: '' }
          : { state: 'value', value: n, error: '' };
    return { n, text: n == null ? '' : fmtInt(n), read };
  }

  // --- The gear expansion: one round's loadout per side --------------------

  // SQL_GEAR: one round's freeze-end roster — each playing human's equipment
  // value (round_player_freeze_equip) with their items (round_player_freeze_gear,
  // LEFT joined, so a player with no stored loadout keeps their row and the
  // missing items read as the dash, never fabricated). The players join filters
  // bots: this is a roster snapshot, not an event record. An econ panel reads
  // its own tables — never player_round_stats (econutilpanels.test.js).
  const SQL_GEAR =
    'SELECT f.steam_id, p.name, f.side, f.equip, g.item, g.qty ' +
    'FROM round_player_freeze_equip f ' +
    'JOIN players p ON p.match_id = f.match_id AND p.steam_id = f.steam_id AND p.is_bot = 0 ' +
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
  // inputs that started it still hold (loadThen's isCurrent gate).
  $effect(() => {
    const rounds = open;
    const matchId = context.matchId;
    for (const round of rounds) {
      if (matchId == null || gearStarted.has(round)) continue;
      gearStarted.add(round);
      gear = { ...gear, [round]: { state: 'pending', value: null, error: '' } };
      loadThen(
        gearCurrent,
        spectra.queryAsReady(SQL_GEAR, { match_id: matchId, round }),
        (res) => {
          gear = { ...gear, [round]: gearState(res.rows) };
        },
        (e) => {
          spectra.report(e);
          gear = { ...gear, [round]: { state: 'failed', value: null, error: errText(e) } };
        },
      );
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

  // gearState: one round's gear rows → the two per-side rosters and the team
  // totals. Each roster is sorted by equipment value, HIGHEST FIRST (the owner's
  // ruling) so the sides pair positionally; the totals are the sum of the SHOWN
  // rows — never round_economy.equip_value — so a bot-laden match can never
  // disagree with what is on screen. A round with no rows at all is nodata: the
  // missing-loadout line, never a fabricated zero.
  function gearState(rs) {
    const bySteam = new Map();
    for (const r of rs) {
      const [steam, name, side, equip, item, qty] = r;
      let p = bySteam.get(steam);
      if (!p) {
        p = {
          steamId: steam,
          name: name || steam,
          side: side === 't' ? 't' : 'ct',
          equip: Number(equip) || 0,
          items: [],
        };
        bySteam.set(steam, p);
      }
      if (item) p.items.push({ name: item, qty: Number(qty) || 1 });
    }
    const roster = (s) => [...bySteam.values()].filter((p) => p.side === s).sort((a, b) => b.equip - a.equip);
    const ct = roster('ct');
    const t = roster('t');
    if (ct.length === 0 && t.length === 0) return { state: 'nodata', value: null, error: '' };
    const total = (ps) => (ps.length ? ps.reduce((sum, p) => sum + p.equip, 0) : null);
    return { state: 'value', value: { ct, t, totalCT: total(ct), totalT: total(t) }, error: '' };
  }

  // The paired rows of an open round: both sides zip-joined positionally, the
  // shorter side padded with the canonical dash cells.
  function gearPairs(v) {
    const n = Math.max(v.ct.length, v.t.length);
    return Array.from({ length: n }, (_, i) => ({ l: v.ct[i] || null, r: v.t[i] || null }));
  }

  // The team each side's column belongs to AT this round (its final-side name
  // through side parity); the side itself when the team cannot be placed.
  function gearTeamName(side, index) {
    const key = teamKeyAt(side, index, rows.length, sideSwitches);
    return (key && names[key]) || side.toUpperCase();
  }

  function toggleGear(round) {
    open = toggleExpanded(open, round);
  }

  const sepFlags = $derived(separatorFlags(rows.map((r) => ({ number: r.round }))));

  function winnerName(r) {
    return roundWinnerName(rounds, sideSwitches, r.round, r.winner, names);
  }
  // The winning team's final side (its team colour), '' when the round cannot place it.
  function winnerTeam(r) {
    return roundWinnerTeam(rounds, sideSwitches, r.round, r.winner);
  }

  // The side the winning team held that round (CR3-031), 'ct' | 't' | '' when the round cannot place it.
  function winnerSide(r) {
    const team = winnerTeam(r);
    return team ? sideAtRound(rounds, sideSwitches, r.round, team) || '' : '';
  }

  function classChip(side, r) {
    const cls = bySide(side, r.classCT, r.classT);
    const why = bySide(side, r.classWhyCT, r.classWhyT);
    return { cls: cls || 'unknown', why: why || S.economy.noExplanation, rule: r.ruleVersion };
  }

  function toggleWhy(r, side) {
    const key = r.round + ':' + side;
    whyOpen = whyOpen === key ? '' : key;
  }

  const openRound = (round) => openRoundsTab(spectra, context.matchId, round);

  function watchRound(round) {
    if (!round) return;
    const start = roundStartTick(rounds, round);
    const end = roundEndTick(rounds, round);
    openReplay(spectra, context.matchId, { tick: start, loop: entryLoopSpan(start, end), back: origin() });
  }

  const whyText = $derived.by(() => {
    if (!whyOpen) return null;
    const [rs, side] = whyOpen.split(':');
    const r = rows.find((x) => String(x.round) === rs);
    if (!r) return null;
    return { side, why: bySide(side, r.classWhyCT, r.classWhyT), rule: r.ruleVersion };
  });
</script>

<!-- The expansion's content: the round's two team columns (one per side, each
     roster sorted by equipment value and paired positionally) with the totals
     row of the shown rows. Declared before the table renders it. -->
{#snippet gearBlock(r, ri)}
  {@const g = gear[r.round]}
  <table class="data-table econ-gear">
    <caption class="sr-only">{S.economy.gearCaption}</caption>
    <colgroup>
      <col class="econ-gear-name-col" />
      <col class="econ-gear-val-col" />
      <col />
      <col />
      <col class="econ-gear-val-col" />
      <col class="econ-gear-name-col" />
    </colgroup>
    <thead>
      <tr>
        <th scope="col" class="econ-gear-ct">{gearTeamName('ct', ri)}</th>
        <th scope="col" class="num econ-gear-ct">{S.economy.gearColValue}</th>
        <th scope="col" class="econ-gear-ct econ-gear-loadout">{S.economy.gearColLoadout}</th>
        <th scope="col" class="econ-gear-t econ-gear-loadout">{S.economy.gearColLoadout}</th>
        <th scope="col" class="econ-gear-t">{S.economy.gearColValue}</th>
        <th scope="col" class="econ-gear-t">{gearTeamName('t', ri)}</th>
      </tr>
    </thead>
    <tbody>
      {#if g && g.state === 'value'}
        {#each gearPairs(g.value) as p, i (i)}
          <tr>
            <td class="econ-gear-ct">
              {#if p.l}
                <button class="btn ghost small name-link" onclick={() => openPlayer(spectra, p.l.steamId)}>{p.l.name}</button>
              {:else}{DASH}{/if}
            </td>
            <td class="num mono econ-gear-ct">{p.l ? fmtMoney(p.l.equip) : DASH}</td>
            <td class="econ-gear-ct econ-gear-loadout">
              <span class="econ-gear-list">
                {#each gearLoadout(p.l?.items, 'ct') as it (it.name)}
                  <span class="econ-gear-item"><WeaponCell name={it.name} manifest={icons} />{#if it.qty > 1}<span class="econ-gear-qty">×{it.qty}</span>{/if}</span>
                {:else}{DASH}{/each}
              </span>
            </td>
            <td class="econ-gear-t econ-gear-loadout">
              <span class="econ-gear-list">
                {#each gearLoadout(p.r?.items, 't') as it (it.name)}
                  <span class="econ-gear-item"><WeaponCell name={it.name} manifest={icons} />{#if it.qty > 1}<span class="econ-gear-qty">×{it.qty}</span>{/if}</span>
                {:else}{DASH}{/each}
              </span>
            </td>
            <td class="mono econ-gear-t">{p.r ? fmtMoney(p.r.equip) : DASH}</td>
            <td class="econ-gear-t">
              {#if p.r}
                <button class="btn ghost small name-link" onclick={() => openPlayer(spectra, p.r.steamId)}>{p.r.name}</button>
              {:else}{DASH}{/if}
            </td>
          </tr>
        {/each}
        <!-- The totals: the sum of the rows SHOWN above (never the stored side
             total), so a bot-laden match cannot disagree with the table. -->
        <tr class="econ-gear-totals">
          <td class="econ-gear-ct">{DASH}<span class="sr-only">{S.economy.gearTotal}</span></td>
          <td class="num mono econ-gear-ct">{g.value.totalCT == null ? DASH : fmtMoney(g.value.totalCT)}</td>
          <td class="econ-gear-ct econ-gear-loadout">{DASH}</td>
          <td class="econ-gear-t econ-gear-loadout">{DASH}</td>
          <td class="mono econ-gear-t">{g.value.totalT == null ? DASH : fmtMoney(g.value.totalT)}</td>
          <td class="econ-gear-t">{DASH}</td>
        </tr>
      {:else}
        <tr>
          <td colspan="6" class="econ-gear-state"><Slot read={g} fallback={S.economy.gearNone} /></td>
        </tr>
      {/if}
    </tbody>
  </table>
{/snippet}

<div>
  <h2>{S.economy.colRounds}</h2>
  {#if rows.length === 0}
    <EmptyNote>{S.economy.noRounds}</EmptyNote>
  {:else}
    <DataTable class="econ-table">
      {#snippet thead()}
        <tr>
          <th scope="col"><span class="sr-only">{S.match.colWatch}</span></th>
          <th scope="col" class="num">{S.match.colRd}</th>
          <th scope="col">{S.match.colWinner}</th>
          <th scope="col">{S.economy.colCtBuy}</th>
          <th scope="col">{S.economy.colTBuy}</th>
          <th scope="col" class="num" title={S.economy.titleDeaths}>{S.economy.colCtDeaths}</th>
          <th scope="col" class="num" title={S.economy.titleDeaths}>{S.economy.colTDeaths}</th>
          <th scope="col" class="num">{S.economy.colCtLoss}</th>
          <th scope="col" class="num">{S.economy.colTLoss}</th>
        </tr>
      {/snippet}
      {#snippet tbody()}
        {#each rows as r, ri (r.round)}
          {@const ctc = classChip('ct', r)}
          {@const tc = classChip('t', r)}
          {@const dCT = deathCell(r.round, 'ct')}
          {@const dT = deathCell(r.round, 't')}
          <tr
            class="clickable"
            class:split-before={ri > 0 && sepFlags[ri - 1]}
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
              {#if winnerSide(r)}
                <span class="chip keep-case side {winnerSide(r)}">{winnerSide(r).toUpperCase()}</span>
              {/if}
              <WinnerCell name={winnerName(r)} team={winnerTeam(r)} winner={r.winner} />
            </td>
            <td>
              <button
                class="chip econ-cls {ctc.cls}"
                title={ctc.why + S.economy.ruleOpen + ctc.rule + S.economy.ruleClose}
                aria-expanded={whyOpen === r.round + ':ct'}
                onclick={() => toggleWhy(r, 'ct')}
              >
                {ctc.cls}
              </button>
            </td>
            <td>
              <button
                class="chip econ-cls {tc.cls}"
                title={tc.why + S.economy.ruleOpen + tc.rule + S.economy.ruleClose}
                aria-expanded={whyOpen === r.round + ':t'}
                onclick={() => toggleWhy(r, 't')}
              >
                {tc.cls}
              </button>
            </td>
            <td class="num" title={dCT.text}>
              {#if dCT.n > 0 && skullSrc}
                <span class="econ-skulls" aria-hidden="true">
                  {#each Array.from({ length: dCT.n }, (_, i) => i) as i (i)}
                    <img class="econ-skull" src={skullSrc} alt="" />
                  {/each}
                </span>
                <span class="sr-only">{dCT.text}</span>
              {:else}
                <Slot read={dCT.read} format={fmtInt} />
              {/if}
            </td>
            <td class="num" title={dT.text}>
              {#if dT.n > 0 && skullSrc}
                <span class="econ-skulls" aria-hidden="true">
                  {#each Array.from({ length: dT.n }, (_, i) => i) as i (i)}
                    <img class="econ-skull" src={skullSrc} alt="" />
                  {/each}
                </span>
                <span class="sr-only">{dT.text}</span>
              {:else}
                <Slot read={dT.read} format={fmtInt} />
              {/if}
            </td>
            <td class="num econ-loss" title={fmtMoney(r.lossBonusCT)}>
              {#each PIP_SLOTS as pip (pip)}
                <span class="econ-loss-pip" class:ct={pip <= lossPips(r.lossBonusCT)}></span>
              {/each}
            </td>
            <td class="num econ-loss" title={fmtMoney(r.lossBonusT)}>
              {#each PIP_SLOTS as pip (pip)}
                <span class="econ-loss-pip" class:t={pip <= lossPips(r.lossBonusT)}></span>
              {/each}
            </td>
          </tr>
          {#if whyOpen.startsWith(r.round + ':')}
            <tr class="econ-why-row">
              <td colspan="9">
                <div class="econ-why">
                  <span class="chip econ-cls {whyText?.side === 'ct' ? ctc.cls : tc.cls}">
                    {whyText?.side === 'ct' ? ctc.cls : tc.cls}
                  </span>
                  <span class="econ-why-text">{whyText?.why || S.economy.noExplanation}</span>
                  <span class="spacer"></span>
                  <span class="econ-why-rules mono">
                    {S.economy.rulesPrefix}{whyText?.rule ?? r.ruleVersion}
                  </span>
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
              <td colspan="9">{@render gearBlock(r, ri)}</td>
            </tr>
          {/if}
        {/each}
      {/snippet}
    </DataTable>
  {/if}
</div>

<style>
  /* The gear expansion: one table, centred in the expanded row and capped in width so the
     columns stay near the midline. The midline is the table's centre: CT's three columns end there, T's three start there. Fixed layout:
     the name and value columns take a fixed share (names wrap), the two loadout columns
     share the rest equally, so each half is exactly half the table whatever the content.
     Loadouts wrap between items; an item's icon and count never split. */
  .econ-gear {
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
  .econ-gear th,
  .econ-gear td {
    overflow-wrap: anywhere;
  }
  .econ-gear th {
    white-space: normal;
  }
  .econ-gear td.mono {
    white-space: nowrap;
  }
  /* A long player name wraps inside its column (the shared name-link button is nowrap). */
  .econ-gear .name-link {
    white-space: normal;
    text-align: inherit;
    max-width: 100%;
  }
  .econ-gear th.econ-gear-ct,
  .econ-gear td.econ-gear-ct {
    text-align: right;
  }
  .econ-gear th.econ-gear-t,
  .econ-gear td.econ-gear-t {
    text-align: left;
  }
  /* The gap at the midline: each loadout keeps clear of the other half. */
  .econ-gear .econ-gear-ct.econ-gear-loadout {
    padding-right: 1.25rem;
  }
  .econ-gear .econ-gear-t.econ-gear-loadout {
    padding-left: 1.25rem;
  }
  .econ-gear-list {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 12px;
  }
  .econ-gear-ct .econ-gear-list {
    justify-content: flex-end;
  }
  .econ-gear-totals td {
    border-top: 1px solid var(--border);
    font-weight: 600;
  }
  /* One item's icon and its repeat count: kept on one line, never split. */
  .econ-gear-item {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    white-space: nowrap;
  }
  .econ-gear-qty {
    font-size: 0.8em;
    color: var(--muted);
  }
  /* The pending marker (a read still in flight): the MetricCell dot, in the CT side colour. */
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
