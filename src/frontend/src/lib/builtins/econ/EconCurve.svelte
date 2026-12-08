<script>
  import { openEconRoundsTab, openRow, economySource, S, verdictRanks } from 'spectra/helpers';
  import { EmptyNote } from 'spectra/helpers';
  import { DASH } from 'spectra/helpers';
  import { WinnerCell } from 'spectra/helpers';
  import {
  fmtMoney,
  moneyResetIndexes,
  teamKeyAt,
  teamClass,
  econColumns,
  econValue,
  roundCutClasses,
} from 'spectra/helpers';

  // Economy curve: hand-drawn SVG, one line per team, the winner strip under it.
  // Mounted by a composer, the economy comes from it (the props below). Mounted alone (a component preview),
  // the panel loads the match's economy itself, so it shows the real data either way.
  let { spectra, context, back = '', ...given } = $props();
  const src = economySource(() => ({ spectra, context, given }));
  const rows = $derived(src.rows);
  const names = $derived(src.names);
  const sideSwitches = $derived(src.sideSwitches);

  const W = 1000;
  const H = 220;
  const PAD_TOP = 10;
  const PAD_BOTTOM = 10;
  const EQUIP_DEF = S.economy.equipDef;
  const NETWORTH_DEF = S.economy.netWorthDef;

  let metric = $state('equip');
  let hover = $state(-1);

  const n = $derived(rows.length);

  const series = $derived.by(() => {
    const ct = [];
    const tr = [];
    let max = 0;
    for (let i = 0; i < n; i++) {
      const r = rows[i];
      const ctKey = teamKeyAt('ct', i, n, sideSwitches);
      const ctVal = econValue(r, 'ct', metric);
      const tVal = econValue(r, 't', metric);
      const a = ctKey === 'ct' ? ctVal : tVal;
      const b = ctKey === 'ct' ? tVal : ctVal;
      ct.push(a);
      tr.push(b);
      if (a > max) max = a;
      if (b > max) max = b;
    }
    if (max <= 0) max = 1;
    return { ct, tr, max };
  });

  // The team colours (owner ruling R5): each line and legend entry is its TEAM, keyed by
  // the team's final side; the side it held is not the colour.
  const clsCT = teamClass('ct');
  const clsT = teamClass('t');
  const nameCT = $derived(names.ct || S.match.sideCt);
  const nameT = $derived(names.t || S.match.sideT);

  const hoverRow = $derived(hover >= 0 ? rows[hover] || null : null);
  const hoverPct = $derived(n > 0 && hover >= 0 ? ((hover + 0.5) / n) * 100 : 50);

  function xAt(i) {
    return n > 0 ? ((i + 0.5) / n) * W : 0;
  }

  function yAt(v) {
    return PAD_TOP + (1 - v / series.max) * (H - PAD_TOP - PAD_BOTTOM);
  }

  function vertex(vals, i) {
    return xAt(i).toFixed(1) + ',' + yAt(vals[i]).toFixed(1);
  }

  function pathOf(points) {
    const pts = points.length === 1 ? [points[0], points[0]] : points;
    return pts.map((p, i) => (i === 0 ? 'M' : 'L') + p).join(' ');
  }

  // One path per team per money era: never drawn across a money reset. Both lines are solid.
  const segments = $derived.by(() => {
    const bounds = [0, ...moneyResetIndexes(n), n];
    const out = [];
    for (const key of ['ct', 't']) {
      const vals = key === 'ct' ? series.ct : series.tr;
      for (let j = 0; j + 1 < bounds.length; j++) {
        const from = bounds[j];
        const to = bounds[j + 1] - 1;
        if (from > to) continue;
        const pts = [];
        for (let i = from; i <= to; i++) pts.push(vertex(vals, i));
        out.push({ d: pathOf(pts), cls: 'econ-line ' + teamClass(key) });
      }
    }
    return out;
  });

  const gridLines = $derived([0, 0.25, 0.5, 0.75, 1].map((f) => yAt(series.max * f)));

  // The buy-class verdict: the favourite held, the upset, an even buy or no verdict.
  function mark(r) {
    const rr = verdictRanks(r);
    if (!rr || rr[0] === null || rr[1] === null) return '·';
    if (rr[0] > rr[1]) return '✓';
    if (rr[0] < rr[1]) return '✗';
    return '=';
  }

  function verdict(r) {
    if (!r.winner) return S.economy.verdictNoWinner;
    const rr = verdictRanks(r);
    if (rr[0] === null || rr[1] === null) return S.economy.verdictUnknown;
    if (rr[0] > rr[1]) return S.economy.verdictFavorite;
    if (rr[0] < rr[1]) return S.economy.verdictUpset;
    return S.economy.verdictEven;
  }

  function cellTitle(r) {
    const w = r.winner ? r.winner.toUpperCase() : DASH;
    return (
      S.economy.cellRound +
      r.round +
      ' — ' +
      w +
      S.economy.cellWinsBuy +
      (r.classCT || 'unknown') +
      S.economy.cellBuySep +
      (r.classT || 'unknown') +
      ' · ' +
      verdict(r) +
      (r.pistolRound ? S.economy.cellPistol : '')
    );
  }

  // The round buttons (chart columns and the round strip) deep-link the Economy
  // rounds SUB-TAB with this round's gear expansion asked open (?round=N) — the
  // expansion of THIS table, not the Rounds tab's round detail.
  const openRound = (round) => openEconRoundsTab(spectra, context.matchId, round);

  // The strip button's cut (the shared .rcut look, lib/teams.js roundCutClasses): the winning
  // side, and the team that held it at this round (teamKeyAt maps the side to the team's final side).
  // An unknown winner keeps both halves neutral.
  function cutOf(r, i) {
    const side = r.winner === 'ct' || r.winner === 't' ? r.winner : '';
    return roundCutClasses(side, side ? teamKeyAt(side, i, n, sideSwitches) : '');
  }

  function columns(r, key) {
    return econColumns(r, key);
  }

  function onMove(e) {
    if (n <= 0) return;
    const rect = e.currentTarget.getBoundingClientRect();
    const frac = (e.clientX - rect.left) / rect.width;
    hover = Math.min(n - 1, Math.max(0, Math.floor(frac * n)));
  }
</script>

<div class="econ-curve-panel">
  <div class="row-between econ-curve-head">
    <h2>{metric === 'equip' ? S.economy.curveHeadEquip : S.economy.curveHeadNetWorth}</h2>
    <div class="econ-curve-meta">
      {#if n > 0}
        <span class="econ-axis-note mono">0 – {fmtMoney(series.max)}</span>
      {/if}
      <div class="econ-toggle" role="group" aria-label={S.economy.curveMetricGroup}>
        <button
          class="econ-toggle-btn"
          class:active={metric === 'equip'}
          aria-pressed={metric === 'equip'}
          title={EQUIP_DEF}
          onclick={() => (metric = 'equip')}
        >
          {S.economy.curveToggleEquip}
        </button>
        <button
          class="econ-toggle-btn"
          class:active={metric === 'networth'}
          aria-pressed={metric === 'networth'}
          title={NETWORTH_DEF}
          onclick={() => (metric = 'networth')}
        >
          {S.economy.curveToggleNetWorth}
        </button>
      </div>
    </div>
  </div>

  {#if n === 0}
    <EmptyNote>{S.economy.noRows}</EmptyNote>
  {:else}
    <div class="econ-legend" aria-label={S.economy.curveLegendLabel}>
      <span class="econ-legend-item {clsCT}">
        <span class="econ-legend-line" aria-hidden="true"></span>
        {nameCT}
      </span>
      <span class="econ-legend-item {clsT}">
        <span class="econ-legend-line" aria-hidden="true"></span>
        {nameT}
      </span>
    </div>

    <div
      class="econ-chart"
      onmousemove={onMove}
      onmouseleave={() => (hover = -1)}
      role="img"
      aria-label={(metric === 'equip' ? S.economy.curveAriaEquip : S.economy.curveAriaNetWorth) +
        S.economy.curveAriaSuffix}
    >
      <svg viewBox="0 0 {W} {H}" preserveAspectRatio="none">
        {#each gridLines as y, i (i)}
          <line class="econ-grid-line" x1="0" x2={W} y1={y} y2={y} />
        {/each}
        {#each segments as s, i (i)}
          <path class={s.cls} d={s.d} />
        {/each}
        {#if hover >= 0}
          <line class="econ-guide" x1={xAt(hover)} x2={xAt(hover)} y1="0" y2={H} />
        {/if}
        {#each rows as r, i (r.round)}
          <rect
            class="econ-hit"
            x={i * (W / n)}
            y="0"
            width={W / n}
            height={H}
            role="button"
            tabindex="0"
            aria-label={S.economy.openRoundAria + r.round}
            {...openRow(() => openRound(r.round))}
          >
            <title>{S.economy.cellRound}{r.round}</title>
          </rect>
        {/each}
      </svg>

      {#if hoverRow}
        {@const ctCols = columns(hoverRow, 'ct')}
        {@const tCols = columns(hoverRow, 't')}
        <div class="econ-tooltip" style="left:{hoverPct}%">
          <div class="econ-tip-head">
            <strong>{S.economy.cellRound}{hoverRow.round}</strong>
            <WinnerCell winner={hoverRow.winner} />
            {#if hoverRow.pistolRound}
              <span class="chip econ-cls pistol">{S.economy.chipPistol}</span>
            {/if}
          </div>
          <div class="econ-tip-cols" aria-hidden="true">
            <span class:active={metric === 'equip'}>{S.economy.tipEquip}</span>
            <span class:active={metric === 'networth'}>{S.economy.curveAriaNetWorth}</span>
          </div>
          <div class="econ-tip-row">
            <span class={clsCT}>{nameCT}</span>
            <span class="mono">{fmtMoney(ctCols.equip)}</span>
            <span class="mono">{fmtMoney(ctCols.net)}</span>
          </div>
          <div class="econ-tip-row">
            <span class={clsT}>{nameT}</span>
            <span class="mono">{fmtMoney(tCols.equip)}</span>
            <span class="mono">{fmtMoney(tCols.net)}</span>
          </div>
        </div>
      {/if}
    </div>

    <div class="econ-strip" aria-label={S.economy.stripLabel}>
      {#each rows as r, i (r.round)}
        {@const cut = cutOf(r, i)}
        <button
          class="econ-strip-cell {cut}"
          class:pistol={r.pistolRound}
          title={cellTitle(r)}
          aria-label={S.economy.openRoundAria + r.round}
          onclick={() => openRound(r.round)}
        >
          <span class="econ-strip-num">{r.round}</span>
          <span class="econ-strip-mark" class:hold={mark(r) === '✓'} class:upset={mark(r) === '✗'}>
            {#if mark(r) === '✓'}<span class="codicon codicon-check"></span>{:else if mark(r) === '✗'}<span
                class="codicon codicon-error"
              ></span>{:else if mark(r) === '='}<span class="codicon codicon-grabber"></span>{:else}<span
                class="codicon codicon-circle-small"
              ></span>{/if}
          </span>
        </button>
      {/each}
    </div>
    <p class="econ-strip-note muted">
      <span class="econ-strip-swatch pistol" aria-hidden="true"></span>
      {S.economy.stripPistol}
      <span class="econ-strip-key"><span class="codicon codicon-check"></span> {S.economy.stripFavorite}</span>
      <span class="econ-strip-key"><span class="codicon codicon-error"></span> {S.economy.stripUpset}</span>
      <span class="econ-strip-key"><span class="codicon codicon-grabber"></span> {S.economy.stripEven}</span>
      <span class="econ-strip-key"><span class="codicon codicon-circle-small"></span> {S.economy.stripNoVerdict}</span>
      <span class="econ-strip-key">{S.common.roundCutKey}</span>
    </p>
  {/if}
</div>
