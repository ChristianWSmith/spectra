<script>
  import { Slot, S, EChart, chartToken, colorblindOn, teamBarItemStyle, teamClass, openUtilityLog, cutClassesOf, escapeHtml, positiveMax, readDimUnitAsReady, dimPres, PENDING_UNIT, progressive, whileCurrent } from 'spectra/helpers';
  // Utility per-round bars, one card per measure: `measure` is 'damage' (utility
  // damage), 'blind' (blind time) or 'smokes' (smokes thrown). One bar per team per round, its colour the
  // team (lime or magenta, owner ruling R5); the colourblind mode adds a stripe to team-b. The bars are the
  // stored team-by-round metric of the measure (team_round_util_damage, team_round_util_blind_ms,
  // team_round_smokes_thrown: subject = the team's final side, dim = round), read for the whole match: the
  // view sums nothing, and the throw log's filters do not reach the charts. A round the read has no row for
  // draws no bar. The card hides when the match has nothing to draw; a read still pending, or not fresh with
  // no value, shows its state instead. The bars are an EChart over every round of the match, so the round
  // ribbon under each chart shares their round axis.
  import {
    fmtMs,
    roundIndexLabel,
    roundsByNumber,
  } from 'spectra/helpers';

  let {
    spectra,
    context,
    measure = 'damage',
    rounds = [],
    names = { ct: S.match.summaryTeam1, t: S.match.summaryTeam2 },
    sideSwitches = 0,
  } = $props();

  const MEASURE = $derived(measure);
  const METRIC = $derived(
    MEASURE === 'damage' ? 'team_round_util_damage' : MEASURE === 'smokes' ? 'team_round_smokes_thrown' : 'team_round_util_blind_ms',
  );
  const COPY = $derived(
    MEASURE === 'damage'
      ? {
          heading: S.utility.panelDamage,
          aria: S.utility.damageTeamTitle,
          panelClass: 'util-card-damage',
          unit: ' damage',
        }
      : MEASURE === 'smokes'
        ? {
            heading: S.utility.panelSmokes,
            aria: S.utility.smokesTeamTitle,
            panelClass: 'util-card-smokes',
            unit: S.utility.smokesSuffix,
          }
        : {
            heading: S.utility.panelBlind,
            aria: S.utility.blindTeamTitle,
            panelClass: 'util-card-blind',
            unit: S.utility.blindSuffix,
          },
  );
  // The grenade types a round's button asks the throw log for (openUtilityLog's kinds): the damage
  // card's kinds are the damaging grenades (incendiary is stored as 'molotov'), the blind card's the flashes.
  const LOG_KINDS = $derived(
    MEASURE === 'damage' ? ['he', 'molotov'] : MEASURE === 'smokes' ? ['smoke'] : ['flash'],
  );

  const rbn = $derived(roundsByNumber(rounds));
  // Team colours (owner ruling R5): the bars and legend are per TEAM, never per side.
  const clsCT = teamClass('ct');
  const clsT = teamClass('t');

  // ECharts cannot read CSS variables: the team colours come from the page tokens, re-read on a
  // theme switch (chartToken is reactive, so the option below re-derives in light and dark).
  const COLOR = $derived({
    ct: chartToken('--team-a', '#94cd2b'),
    t: chartToken('--team-b', '#ef3cb3'),
    muted: chartToken('--muted', '#888888'),
    panel: chartToken('--panel', '#181818'),
  });
  // Colourblind mode: team-b's bars are striped (a decal) and the legend below names the teams.
  const CB = $derived(colorblindOn());

  function valueText(v) {
    return MEASURE === 'blind' ? fmtMs(v) + COPY.unit : v + COPY.unit;
  }

  function roundLabel(round) {
    return roundIndexLabel(rbn.get(round) ?? round);
  }

  // The stored values of this card's metric for the match, read untracked (the frame never waits on it).
  // Its rows are per (team, round): a missing row is no data, never a zero.
  let unit = $state(PENDING_UNIT);
  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = context.matchId;
      unit = PENDING_UNIT;
      if (matchId == null) return;
      const reads = progressive({ isCurrent });
      reads.add('values', () => readDimUnitAsReady(spectra, METRIC), { apply: (u) => (unit = u) });
    }),
  );

  // Every round of the match, in order: the round ribbon's axis.
  const roundNumbers = $derived([...new Set(rounds.map((r) => r.number))].sort((a, b) => a - b));

  // The round ribbon under the chart (the Economy curve's pattern, EconCurve's strip): one button
  // per round on the chart's own category axis, cut corner to corner (the shared .rcut look,
  // lib/teams.js cutClassesOf): the winning team upper-left, the side it played lower-right.
  // No money-based symbols. A click opens the round.
  const ribbon = $derived(
    roundNumbers.map((round, i) => ({
      round,
      label: roundLabel(round),
      cut: cutClassesOf(rbn.get(round)?.winner || '', i, roundNumbers.length, sideSwitches),
    })),
  );

  // A round button opens the throw log filtered to this card's grenades, with the round expanded.
  const openRound = (round) => openUtilityLog(spectra, context.matchId, { kinds: LOG_KINDS, round });

  // One team's stored value in one round: a number, or null where the read has no row or the value is
  // missing (no bar). A missing value is never a 0 bar.
  function valueOf(team, round) {
    const p = dimPres(unit, team, String(round));
    const v = p.value == null ? NaN : Number(p.value);
    return p.kind === 'value' && Number.isFinite(v) ? v : null;
  }

  const bars = $derived.by(() => {
    const per = roundNumbers.map((round) => ({ round, ct: valueOf('ct', round), t: valueOf('t', round) }));
    const all = per.flatMap((p) => [p.ct, p.t]).filter((v) => v != null);
    return { per, max: positiveMax(all), any: all.some((v) => v > 0) };
  });

  // The per-round team values on the shared axis (null, no bar, where a round has no row).
  const series = $derived.by(() => {
    const cts = bars.per.map((p) => p.ct);
    const ts = bars.per.map((p) => p.t);
    // The max bar carries its value label: the first team bar that reaches the max.
    let maxAt = null;
    for (let i = 0; i < roundNumbers.length && maxAt === null; i++) {
      if (cts[i] === bars.max) maxAt = { team: 'ct', i };
      else if (ts[i] === bars.max) maxAt = { team: 't', i };
    }
    const item = (vals, team) =>
      vals.map((v, i) => {
        const isMax = maxAt && maxAt.team === team && maxAt.i === i;
        return isMax
          ? { value: v, label: { show: true, position: 'top', formatter: valueText(v), color: COLOR.muted, fontSize: 12 } }
          : { value: v };
      });
    return { cts: item(cts, 'ct'), ts: item(ts, 't') };
  });

  const option = $derived({
    grid: { left: 0, right: 0, top: 18, bottom: 0 },
    xAxis: {
      type: 'category',
      data: roundNumbers.map((n) => roundLabel(n)),
      show: false,
    },
    yAxis: { type: 'value', show: false, splitLine: { show: false }, min: 0, max: bars.max },
    tooltip: {
      trigger: 'item',
      formatter: (p) =>
        escapeHtml(`${S.utility.roundPrefix}${p.name} — ${p.seriesName} ${valueText(p.value)}`),
    },
    barCategoryGap: '24%',
    barGap: '8%',
    series: [
      { name: names.ct, type: 'bar', data: series.cts, itemStyle: teamBarItemStyle(COLOR.ct), z: 2 },
      { name: names.t, type: 'bar', data: series.ts, itemStyle: teamBarItemStyle(COLOR.t, CB ? COLOR.panel : null), z: 2 },
    ],
  });

</script>

{#if unit.pending || (unit.state !== 'fresh' && unit.map.size === 0)}
  <div class={COPY.panelClass}>
    <h2>{COPY.heading}</h2>
    <Slot read={unit.pending ? undefined : { state: unit.state, value: null, error: unit.error }} box={true} />
  </div>
{:else if bars.any}
  <div class={COPY.panelClass}>
    <h2>{COPY.heading}</h2>
    <EChart
      {option}
      summary={COPY.aria}
      captionHidden={true}
      height={110}
      onselect={(p) => {
        // A bar click behaves exactly like the ribbon button below it: the
        // category axis IS roundNumbers (same order), so dataIndex is the round.
        // A round with no stored row draws no bar, so it is only reachable from
        // the ribbon (ECharts fires nothing on empty plot area).
        const r = roundNumbers[p.dataIndex];
        if (r != null) openRound(r);
      }}
    />
    {#if CB}
      <!-- The colourblind legend: the bar's team by name and swatch (solid = team-a, striped = team-b). -->
      <div class="util-legend" aria-hidden="true">
        <span class="util-legend-item"><span class="util-swatch team-a"></span>{names.ct}</span>
        <span class="util-legend-item"><span class="util-swatch team-b"></span>{names.t}</span>
      </div>
    {/if}
    <div class="util-ribbon" aria-label={S.economy.stripLabel}>
      {#each ribbon as c (c.round)}
        <button
          class="util-ribbon-cell {c.cut}"
          title={S.utility.roundTitlePrefix + c.label + S.utility.roundLogSuffix}
          aria-label={S.utility.openRoundLogAria + c.label}
          onclick={() => openRound(c.round)}
        >
          <span class="util-ribbon-num">{c.label}</span>
        </button>
      {/each}
    </div>
  </div>
{/if}
