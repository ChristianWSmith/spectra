<script>
  import { Slot } from 'spectra/helpers';
  import { DataTable } from 'spectra/helpers';
  import { bySide, openReplay, matchTab, openRoundsTab, economySource, whileCurrent, progressive, errText, S } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import { WinnerCell, sideAtRound } from 'spectra/helpers';
  import {
  DASH,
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
} from 'spectra/helpers';

  // Economy rounds: one row per counted round. Deaths are the stored round-grain
  // metric raw_player_round_deaths, read per round and summed per side; a round
  // with no stored value shows a dash.
  // Mounted by a composer, the economy comes from it (the props below). Mounted alone (a component preview),
  // the panel loads the match's economy itself, so it shows the real data either way.
  let { spectra, context, back = '', ...given } = $props();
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
    return { n, text: n == null ? DASH : fmtInt(n), read };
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
          <tr class:split-before={ri > 0 && sepFlags[ri - 1]}>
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
                <span class="chip side {winnerSide(r)}">{winnerSide(r).toUpperCase()}</span>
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
        {/each}
      {/snippet}
    </DataTable>
  {/if}
</div>

<style>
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
