<script>
  import { PendingDot } from 'spectra/helpers';
  import { groupBy, sideBySteam, S, EChart, chartToken, colorblindOn, teamBarItemStyle, teamKeyAt, teamClass, openUtilityLog, roundCutClasses } from 'spectra/helpers';
  // Utility per-round bars, one card per measure: `measure` is 'damage' (utility
  // damage), 'blind' (blind time) or 'smokes' (smokes thrown). One bar per team per round, its colour the
  // team (lime or magenta, owner ruling R5); the colourblind mode adds a stripe to team-b. The card hides when the
  // filtered throws have nothing to draw. The bars are an EChart over every round of the
  // match, so the round ribbon under each chart shares their round axis.
  import {
    fmtMs,
    roundIndexLabel,
    roundsByNumber,
  } from 'spectra/helpers';

  let {
    spectra,
    context,
    measure = 'damage',
    rows = [],
    rounds = [],
    players = [],
    names = { ct: S.match.summaryTeam1, t: S.match.summaryTeam2 },
    sideSwitches = 0,
    pending = false,
  } = $props();

  const MEASURE = $derived(measure);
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
  const teamBySteam = $derived(sideBySteam(players));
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

  function amount(r) {
    if (MEASURE === 'damage') return r.damage || 0;
    if (MEASURE === 'smokes') return r.kind === 'smoke' ? 1 : 0;
    return r.flashMsTotal || 0;
  }

  function valueText(v) {
    return MEASURE === 'blind' ? fmtMs(v) + COPY.unit : v + COPY.unit;
  }

  function escapeHtml(s) {
    return String(s).replace(/[&<>"']/g, (c) => '&#' + c.charCodeAt(0) + ';');
  }

  function roundLabel(round) {
    return roundIndexLabel(rbn.get(round) ?? round);
  }

  const groups = $derived.by(() => {
    const m = groupBy(rows, (r) => r.round);
    return [...m.entries()].sort((a, b) => a[0] - b[0]);
  });

  // Every round of the match, in order: the round ribbon's axis. A round with no throws in the
  // filter keeps its slot with empty bars.
  const roundNumbers = $derived.by(() => {
    const set = new Set(rounds.map((r) => r.number));
    for (const [round] of groups) set.add(round);
    return [...set].sort((a, b) => a - b);
  });

  // The round ribbon under the chart (the Economy curve's pattern, EconCurve's strip): one button
  // per round on the chart's own category axis, cut corner to corner (the shared .rcut look,
  // lib/teams.js roundCutClasses): the winning team upper-left, the side it played lower-right.
  // No money-based symbols. A click opens the round.
  const ribbon = $derived.by(() => {
    const n = roundNumbers.length;
    return roundNumbers.map((round, i) => {
      const winner = rbn.get(round)?.winner || '';
      const side = winner === 'ct' || winner === 't' ? winner : '';
      const key = side ? teamKeyAt(side, i, n, sideSwitches) : '';
      return { round, label: roundLabel(round), cut: roundCutClasses(side, key) };
    });
  });

  // A round button opens the throw log filtered to this card's grenades, with the round expanded.
  const openRound = (round) => openUtilityLog(spectra, context.matchId, { kinds: LOG_KINDS, round });

  const bars = $derived.by(() => {
    const per = groups.map(([round, list]) => {
      let ct = 0;
      let t = 0;
      for (const r of list) {
        const team = teamBySteam.get(r.thrower) || '';
        if (team === 'ct') ct += amount(r);
        else if (team === 't') t += amount(r);
      }
      return { round, ct, t };
    });
    let max = 0;
    for (const p of per) max = Math.max(max, p.ct, p.t);
    return { per, max: max || 1, any: max > 0 };
  });

  // The per-round team totals on the shared axis (0 where a round has no throws).
  const series = $derived.by(() => {
    const byRound = new Map(bars.per.map((p) => [p.round, p]));
    const cts = [];
    const ts = [];
    for (const round of roundNumbers) {
      const p = byRound.get(round);
      cts.push(p ? p.ct : 0);
      ts.push(p ? p.t : 0);
    }
    // The max bar carries its value label: the first team bar that reaches the max, as before.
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

{#if pending}
  <div class={COPY.panelClass}>
    <h2>{COPY.heading}</h2>
    <PendingDot box />
  </div>
{:else if bars.any}
  <div class={COPY.panelClass}>
    <h2>{COPY.heading}</h2>
    <EChart
      {option}
      summary={COPY.aria}
      captionHidden={true}
      height={110}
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
