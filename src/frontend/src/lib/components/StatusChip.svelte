<script>
  import { DASH } from '../fmt.js';
  import * as S from '../strings/index.js';
  import { chipStage } from '../jobview.js';
  // Status chip for match/job lifecycle states. progress (0..1) renders a
  // mini bar inside the chip — used for "parsing" match rows. progress is
  // the JOB-WIDE point (models.Job / JobProgressEvent), not a per-stage
  // fraction: 0 means "indeterminate" (moving bar, no number — never
  // "0%"), anything else renders the rounded percentage. stage (optional)
  // names what the bar is measuring (hash/copy/parse/store/analyze): it
  // always rides the tooltip and the text beside the bar, at every
  // percent. The ONE progress widget, no second bar anywhere.
  //
  // Work that is active always MOVES, whether or not the number changes:
  // a sheen runs over the fill (inline: a band across the bar; block: a
  // glint around the ring). Under reduced motion it slows, it does not
  // stop.
  //
  // BLOCK mode (`block: true`) is the presentation for a progress display
  // OUTSIDE a table cell or row-shaped list item — THE rule lives in
  // PRODUCT.md "### Defaults": a CENTERED column with the indicator on
  // top and its details text underneath. The indicator is one ring: a
  // determinate arc when the work is quantified (progress > 0), an
  // indeterminate turning arc when it is not (progress 0 or absent — an
  // unknown denominator is indeterminate, never a fabricated number).
  // The element and its size never change with the state; only its class
  // does. The details line is the caller's `detail` (what is actually
  // happening), plus the stage label, plus the honest percentage —
  // non-empty parts joined by " · ".
  //
  // Inline mode (the default) is a table cell or row-shaped list item: the
  // compact pill + 44px bar. The sheen is an overlay inside the bar, so it
  // adds no width. The Library's stacked status cell (below) is this chip
  // with two lines inside it, at a fixed width (style.css, .chip-stack). The
  // stage text sits
  // on the LEFT of the bar and the percent on the RIGHT; nothing sits between
  // the bar and the percent (the silence count rides the tooltip). `status`
  // means nothing in block mode (there is no chip label to paint) and is
  // simply not rendered there.
  //
  // STACKED mode (`stacked: true`, inline only) is the Library's status
  // column: the status chip (same colour, border and shape in every state) with
  // two fixed-height lines inside it. Line one is the stage (a queued stage reads
  // "waiting"), or the status word when there is no stage; line two is the bar and
  // the percent. With no bar (ready, failed, or no progress) the label alone fills
  // the chip's full height, centred both ways (the `no-bar` class). The chip is one
  // size in every state. The full text rides the tooltip (tip).

  let {
    status = '',
    progress = null,
    title = '',
    stage = '',
    block = false,
    detail = '',
    // Pill layout (App's .wk-pill): the stage names the phase on the LEFT of
    // the bar, in place of the status word, and the percent (and the silence
    // count) sits on the right. The Library row chip (inline) uses the same
    // left text, but its right text is the percent alone.
    stageLeft = false,
    stacked = false,
  } = $props();

  // Stage constants are the Go data contract (models.StageHash … for jobs,
  // heatmapStageLoad/heatmapStageRaster in analyticservice.go for
  // spectra:heatmap-progress); they are translated to player language HERE,
  // at the display layer, so the payload values (jobprogress.test.js)
  // stay untouched. Unknown stages pass through raw.
  const STAGE_LABELS = {
    hash: 'checking file',
    copy: 'copying',
    decompress: 'unpacking',
    parse: 'reading demo',
    // The parse has ended and the match is being assembled (before the save).
    build: 'finishing demo',
    store: 'saving',
    analyze: 'analyzing',
    // The analyze pass's 100% point: the import is being closed (jobview.js chipStage).
    finishing: S.library.stageFinishing,
    // The sidecar write after the build (voice, analysis and replay files close).
    sidecar: S.library.stageSidecar,
    // The replay documents written from the saved match (rows and details).
    details: S.library.stageDetails,
    // The career rebuild after a recompute batch's last member (RecomputeAll).
    career: 'updating profiles',
    // Waiting for the shared analysis lock (a recompute may hold it).
    analyze_wait: 'analysis queued',
    queued: 'waiting',
    // A queued import parked until the allowance admits it (budget.MemoryShort).
    memory: 'waiting for memory',
    load: 'reading replay data',
    raster: 'building heatmap',
    // A metric's units are being computed in a read (metrics.StageCompute).
    compute: 'computing',
  };

  // The stage a bar names: analyze at 100% is the post-analysis dwell ("finishing").
  let stageKey = $derived(chipStage(stage, progress));
  let stageText = $derived(STAGE_LABELS[stageKey] || stageKey);

  // Silence rule (frontend only, no backend polling): a stage whose point has
  // not changed for ELAPSED_AFTER_S seconds names how long it has been quiet,
  // e.g. "analyzing · 12 s" (or "saving 40% · 12 s" at a percent). Any stage
  // counts: a long quiet stage is the case the rule exists for. The clock
  // restarts at every change of stage or point, and stops with the chip (or
  // when it shows no stage).
  const ELAPSED_AFTER_S = 5;
  let elapsedS = $state(0);
  $effect(() => {
    void stage;
    void progress;
    elapsedS = 0;
    if (!stage) return;
    const since = Date.now();
    const timer = setInterval(() => {
      elapsedS = Math.floor((Date.now() - since) / 1000);
    }, 1000);
    return () => clearInterval(timer);
  });
  let stageWithElapsed = $derived(
    elapsedS > ELAPSED_AFTER_S && stageText ? stageText + ' · ' + elapsedS + ' s' : stageText,
  );

  const LABELS = {
    ready: 'ready',
    queued: 'queued',
    parsing: 'parsing',
    failed: 'failed',
    running: 'running',
    done: 'done',
    cancelled: 'cancelled',
    // The metric compute-state vocabulary (stored-metrics design §5) —
    // the words a compute state reads as, rendered through THIS chip
    // (never a second widget): the five Go states (failed, fresh, no-data,
    // behind, disabled — metriccompute.go) plus processing, which the
    // progress feed supplies, never Go. 'fresh'/'no-data' appear on the
    // Builder's state surface; value slots render fresh as the number and
    // no-data as the '—'.
    processing: 'processing',
    fresh: 'fresh',
    'no-data': 'no-data',
    behind: 'behind',
    disabled: 'disabled',
  };

  // Lifecycle state → the shared .chip palette modifier (style.css). An
  // unknown state falls back to `idle` — the base .chip look.
  const PALETTE = {
    ready: 'ok',
    done: 'ok',
    failed: 'bad',
    queued: 'busy',
    parsing: 'busy',
    running: 'busy',
    cancelled: 'idle',
    // Metric states: processing = .chip.busy (design §5 state 1),
    // failed = .chip.bad, behind/no-data = .chip.idle, fresh = .chip.ok.
    processing: 'busy',
    fresh: 'ok',
    'no-data': 'idle',
    behind: 'idle',
    disabled: 'idle',
  };

  let pct = $derived(progress != null ? Math.round(progress * 100) : null);
  // The bar (and the percent beside it) shows while work is measured; a ready or
  // failed row has none, and its stacked label fills the chip instead.
  let barShown = $derived(pct != null && status !== 'ready' && status !== 'failed');
  let palette = $derived(PALETTE[status] || 'idle');

  // Quantified = a real fraction above 0. 0 and null both mean "no honest
  // denominator" → the indeterminate ring.
  let quantified = $derived(pct != null && pct > 0);

  // Ring geometry — same 12-o'clock start as PlayerCard's reload ring
  // (the only other ring in the app): the arc is swept by stroke-dashoffset.
  const RING_R = 12;
  const RING_CIRC = 2 * Math.PI * RING_R;
  const RING_ARC = RING_CIRC * 0.25; // the indeterminate turning arc
  const RING_SHEEN = RING_CIRC * 0.15; // the glint that circles the ring
  let ringOffset = $derived(RING_CIRC * (1 - (pct || 0) / 100));

  // The percentage shows between 0 and 100 only (never "0%", and a finished
  // bar needs no number beside it). The stage label shows at every percent.
  let pctShown = $derived(pct != null && pct > 0 && pct < 100 ? pct : null);

  // The pill's right-hand text: the percent (between 0 and 100) and the
  // silence count, no stage (the stage is on the left in this layout).
  let pillRight = $derived.by(() => {
    const parts = [];
    if (pctShown != null) parts.push(pctShown + '%');
    if (elapsedS > ELAPSED_AFTER_S && stage) parts.push(elapsedS + ' s');
    return parts.join(' · ');
  });
  // The inline (row) chip's right-hand text is the percent alone: nothing
  // may sit between the bar and the percent, so the silence count is in the
  // tooltip only.
  let rightText = $derived(stageLeft ? pillRight : pctShown != null ? pctShown + '%' : '');
  // The stacked mode's first line: the stage a bar measures (a queued stage reads
  // "waiting", its stage text), else the status word. One line of text, never a chip.
  // The stacked chip's first line: the stage (a "queued" stage says nothing the
  // status word does not, so the status word stands), else the status word.
  let stackWord = $derived(stageKey && stageKey !== 'queued' ? stageText : LABELS[status] || status);
  // The stage is on the left whenever a bar shows it (the pill always; the
  // inline chip while the bar is drawn). Otherwise the status word stands,
  // and so does a queued stage: 'queued' says nothing the status word does not.
  let leftText = $derived(
    stageText && (stageLeft || (pct != null && stage !== 'queued'))
      ? stageText
      : LABELS[status] || status || (pct != null ? '' : DASH),
  );

  // The details line under the block indicator: caller text + stage +
  // percent, each only when it has something to say.
  let blockDetail = $derived.by(() => {
    const parts = [];
    if (detail) parts.push(detail.trim());
    if (stage) parts.push(stageWithElapsed);
    if (pctShown != null) parts.push(pctShown + '%');
    return parts.join(' · ');
  });

  // Tooltip = the caller's title (a match's error text) + the stage + the
  // determinate percentage, in that order; absent parts are dropped.
  let tip = $derived.by(() => {
    const parts = [];
    if (title) parts.push(title);
    if (stage) parts.push(stageWithElapsed);
    if (pctShown != null) parts.push(pctShown + '%');
    return parts.join(' · ');
  });
</script>

{#if block}
  <span class="chip-block" title={tip}>
    <svg
      class={["chip-ring", { indeterminate: !quantified }]}
      viewBox="0 0 28 28"
      width="28"
      height="28"
      aria-hidden="true"
      focusable="false"
    >
      <circle class="chip-ring-track" cx="14" cy="14" r={RING_R} />
      <circle
        class="chip-ring-fill"
        cx="14"
        cy="14"
        r={RING_R}
        transform="rotate(-90 14 14)"
        stroke-dasharray={quantified ? `${RING_CIRC} ${RING_CIRC}` : `${RING_ARC} ${RING_CIRC}`}
        stroke-dashoffset={quantified ? ringOffset : 0}
      />
      <circle
        class="chip-ring-sheen"
        cx="14"
        cy="14"
        r={RING_R}
        stroke-dasharray="{RING_SHEEN} {RING_CIRC}"
      />
    </svg>
    {#if blockDetail}
      <span class="chip-detail">{blockDetail}</span>
    {/if}
  </span>
{:else if stacked}
  <span class={["chip status chip-stack", palette, { 'no-bar': !barShown }]} title={tip}>
    <span class="chip-stack-word">{stackWord}</span>
    {#if barShown}
      <span class="chip-stack-bar">
        <span class="chip-bar" aria-hidden="true">
          <span class={["chip-bar-fill", { indeterminate: pct === 0 }]} style="width:{pct || 100}%"></span><span class="chip-bar-sheen"></span>
        </span>
        {#if pctShown != null}
          <span class="chip-pct">{pctShown}%</span>
        {/if}
      </span>
    {/if}
  </span>
{:else}
  <span class="chip status {palette}" title={tip}>
    {leftText}
    {#if pct != null && status !== 'ready' && status !== 'failed'}
      <span class="chip-bar" aria-hidden="true">
        <span class={["chip-bar-fill", { indeterminate: pct === 0 }]} style="width:{pct || 100}%"></span><span class="chip-bar-sheen"></span>
      </span>
      {#if rightText}
        <span class="chip-pct">{rightText}</span>
      {/if}
    {/if}
  </span>
{/if}
