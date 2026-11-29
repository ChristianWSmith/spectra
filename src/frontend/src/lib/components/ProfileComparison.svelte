<script>
  // ProfileComparison: the Profile's window-versus-baseline summary (DESIGN 3.1,
  // 3.2). The window win rate, the baseline win rate and their difference all
  // come from the Go live read (getProfileScope). The difference is a metric
  // computed in SQL; this component only displays it.
  import { getProfileScope, errText } from '../services.js';
  import { fmtMetric, DASH } from '../fmt.js';
  import { comparisonState, formatRatePoints, deltaTone, BASELINE_MIN_MATCHES } from '../profilecompare.js';
  import * as S from '../strings/index.js';
  import { fill } from '../strings/index.js';

  let { steamId, scope } = $props();

  let read = $state(null);
  let error = $state('');
  let gen = 0;

  // One generation per read: a stale answer never lands on a newer scope.
  $effect(() => {
    const sid = steamId;
    const sc = scope;
    const my = ++gen;
    read = null;
    error = '';
    if (!sid || !sc) return;
    getProfileScope(sid, sc)
      .then((r) => {
        if (my === gen) read = r;
      })
      .catch((e) => {
        if (my === gen) error = errText(e);
      });
  });

  const BASIS = {
    all_other: () => S.profiles.compareBasisOwn,
    same_map: () => S.profiles.compareBasisSameMap,
    previous: () => fill(S.profiles.compareBasisPrevious, { n: scope.window }),
    none: () => S.profiles.compareNoSet,
  };

  // The one measure the comparison shows: win rate (the Profile's summary).
  // Its window and baseline values and the difference are the read's fields.
  const winRate = $derived.by(() => {
    const w = read?.window ?? null;
    const b = read?.baseline ?? null;
    const state = w ? comparisonState(w.matches, b, w.winRate, b ? b.winRate : null) : 'none';
    const delta = state === 'ok' && Number.isFinite(read.winRateDelta) ? read.winRateDelta : null;
    return {
      windowText: w ? fmtMetric(w.winRate, 'percent') : '',
      baselineText: b ? fmtMetric(b.winRate, 'percent') : '',
      state,
      thinText: fill(S.profiles.compareNoBaseline, { n: w ? w.matches : 0, min: BASELINE_MIN_MATCHES }),
      deltaText: delta === null ? DASH : formatRatePoints(delta, S.profiles.compareUnitPts),
      tone: deltaTone(delta),
    };
  });
  const basisText = $derived(BASIS[scope?.baseline] ? BASIS[scope.baseline]() : '');
  const hasBaseline = $derived(scope?.baseline !== 'none');
  const windowMatches = $derived(read ? read.window.matches : null);
</script>

<section class="cmp" aria-label={S.profiles.compareHeading}>
  {#if error}
    <p class="error" role="alert">{error}</p>
  {:else if !read}
    <p class="muted">{S.profiles.compareLoading}…</p>
  {:else}
    <table class="cmp-table">
      <caption class="sr-only">{S.profiles.compareHeading}</caption>
      <thead>
        <tr>
          <th scope="col"></th>
          <th scope="col">{S.profiles.compareWindowRow}<span class="cmp-sub">{fill(S.profiles.compareMatches, { n: windowMatches })}</span></th>
          {#if hasBaseline}
            <th scope="col">{S.profiles.compareBaselineRow}<span class="cmp-sub">{basisText}</span></th>
            <th scope="col">{S.profiles.compareDiffRow}</th>
          {/if}
        </tr>
      </thead>
      <tbody>
        <tr>
          <th scope="row">{S.profiles.compareMetricWinRate}</th>
          <td class="cmp-val">{winRate.windowText || DASH}</td>
          {#if hasBaseline}
            {#if winRate.state === 'thin'}
              <td class="cmp-thin" colspan="2">{winRate.thinText}</td>
            {:else}
              <td class="cmp-val">{winRate.baselineText || DASH}</td>
              <td class="cmp-val cmp-{winRate.tone}">{winRate.deltaText}</td>
            {/if}
          {/if}
        </tr>
      </tbody>
    </table>
  {/if}
</section>

<style>
  .cmp {
    margin: 0 0 12px;
  }
  .cmp-table {
    border-collapse: collapse;
    font-size: 13px;
  }
  .cmp-table th,
  .cmp-table td {
    padding: 4px 14px 4px 0;
    text-align: left;
    vertical-align: top;
  }
  .cmp-sub {
    display: block;
    font-size: 11px;
    font-weight: normal;
    opacity: 0.7;
  }
  .cmp-val {
    font-variant-numeric: tabular-nums;
  }
  .cmp-good {
    color: var(--success);
  }
  .cmp-bad {
    color: var(--danger);
  }
  .cmp-thin {
    opacity: 0.7;
  }
</style>
