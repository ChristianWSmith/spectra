<script>
  import { groupBy, sideBySteam, S } from 'spectra/helpers';
  // Utility per-round bars, one card per measure: `measure` is 'damage' (utility
  // damage) or 'blind' (blind time). One bar per team per round, its colour the
  // team (yellow or magenta, owner ruling R5), one team striped. The card hides when the
  // filtered throws have nothing to draw.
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
  } = $props();

  const MEASURE = $derived(measure);
  const COPY = $derived(
    MEASURE === 'damage'
      ? {
          heading: S.utility.panelDamage,
          aria: S.utility.damageTeamTitle,
          stripeId: 'util-stripe',
          panelClass: 'util-card-damage',
          unit: ' damage',
          maxSuffix: S.utility.damageSub,
          maxTitle: S.utility.damageTotalTitle,
        }
      : {
          heading: S.utility.panelBlind,
          aria: S.utility.blindTeamTitle,
          stripeId: 'util-stripe-blind',
          panelClass: 'util-card-blind',
          unit: S.utility.blindSuffix,
          maxSuffix: S.utility.blindSub,
          maxTitle: S.utility.blindTotalTitle,
        },
  );
  const STRIPED_KEY = 't';
  const barW = 1000;
  const barH = 90;

  const rbn = $derived(roundsByNumber(rounds));
  const teamBySteam = $derived(sideBySteam(players));
  // Team colours (owner ruling R5): the bars and legend are per TEAM, never per side.
  const clsCT = 'team-a';
  const clsT = 'team-b';

  function amount(r) {
    return MEASURE === 'damage' ? r.damage || 0 : r.flashMsTotal || 0;
  }

  function valueText(v) {
    return MEASURE === 'damage' ? v + COPY.unit : fmtMs(v) + COPY.unit;
  }

  const groups = $derived.by(() => {
    const m = groupBy(rows, (r) => r.round);
    return [...m.entries()].sort((a, b) => a[0] - b[0]);
  });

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

  const maxText = $derived(MEASURE === 'damage' ? String(bars.max) : fmtMs(bars.max));
  // The max bar's value label, placed over the centre of the first bar that reaches the max
  // (left as a percentage of the plot width). Null when nothing draws.
  const maxLabel = $derived.by(() => {
    if (!bars.any) return null;
    const slot = barW / bars.per.length;
    const bw = Math.max(2, slot * 0.32);
    for (let i = 0; i < bars.per.length; i++) {
      const p = bars.per[i];
      const x = i * slot;
      if (p.ct === bars.max) return { pct: ((x + slot * 0.08 + bw / 2) / barW) * 100, text: valueText(p.ct) };
      if (p.t === bars.max) return { pct: ((x + slot * 0.08 + bw + 2 + bw / 2) / barW) * 100, text: valueText(p.t) };
    }
    return null;
  });
</script>

{#if bars.any}
  <div class={COPY.panelClass}>
    <h2>{COPY.heading}</h2>
    <div style="position: relative; padding-top: 1.1rem">
    {#if maxLabel}
      <span
        class="muted"
        style="position: absolute; top: 0; left: {maxLabel.pct}%; transform: translateX(-50%); font-size: 0.75rem; white-space: nowrap"
        >{maxLabel.text}</span
      >
    {/if}
    <svg class="util-bars" viewBox="0 0 {barW} {barH}" preserveAspectRatio="none" aria-label={COPY.aria}>
      <defs>
        <pattern
          id={COPY.stripeId}
          patternUnits="userSpaceOnUse"
          width="7"
          height="7"
          patternTransform="rotate(45)"
        >
          <rect x="0" y="0" width="3" height="7" class="util-stripe-line" />
        </pattern>
      </defs>
      {#each bars.per as p, i (p.round)}
        {@const slot = barW / bars.per.length}
        {@const x = i * slot}
        {@const bw = Math.max(2, slot * 0.32)}
        {@const hCt = (p.ct / bars.max) * (barH - 4)}
        {@const hT = (p.t / bars.max) * (barH - 4)}
        {@const ctX = x + slot * 0.08}
        {@const tX = x + slot * 0.08 + bw + 2}
        <rect class="util-bar team-a" x={ctX} y={barH - hCt} width={bw} height={hCt}>
          <title>
            {S.utility.roundPrefix}{roundIndexLabel(rbn.get(p.round) ?? p.round)} — {names.ct}{' '}{valueText(
              p.ct,
            )}
          </title>
        </rect>
        <rect class="util-bar team-b" x={tX} y={barH - hT} width={bw} height={hT}>
          <title>
            {S.utility.roundPrefix}{roundIndexLabel(rbn.get(p.round) ?? p.round)} — {names.t}{' '}{valueText(
              p.t,
            )}
          </title>
        </rect>
        {#if STRIPED_KEY === 't'}
          <rect
            class="util-bar-stripe"
            x={tX}
            y={barH - hT}
            width={bw}
            height={hT}
            fill={'url(#' + COPY.stripeId + ')'}
            pointer-events="none"
          />
        {/if}
      {/each}
    </svg>
    </div>
    <div class="util-legend">
      <span>
        <span class="util-dot {clsCT}"></span>{names.ct}{#if MEASURE === 'damage'}
          <span class="chip badge-computed">{S.utility.badgeComputed}</span>{:else}
          <span class="chip badge-inferred" title={S.utility.titleComputedBlind}>
            {S.utility.badgeInferred}
          </span>{/if}
      </span>
      <span><span class="util-dot {clsT}" class:striped={STRIPED_KEY === 't'}></span>{names.t}</span>
      <span class="muted" title={COPY.maxTitle}>{S.utility.axisMax}{maxText}{COPY.maxSuffix}</span>
    </div>
  </div>
{/if}
