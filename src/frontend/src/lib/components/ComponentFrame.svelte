<script>
  import { liveMetrics } from '../metricslive.svelte.js';
  import { readMetrics, readEach } from '../metricreads.js';
  import { metricPresentation } from '../metricstate.js';
  import { fmtMetric, fmtDate, fmtDuration } from '../fmt.js';
  import { activateOnKey, openRow } from '../keys.js';
  import { whileCurrent, loadForMatch, loadThen, latestOnly } from '../current.js';
  import { DASH, openMatch, openPlayer, followPlayer } from '../helperdefs.js';
  import ErrorBanner from './ErrorBanner.svelte';
  import ConfirmDialog from './ConfirmDialog.svelte';
  import EmptyNote from './EmptyNote.svelte';
  import EmptyTableRow from './EmptyTableRow.svelte';
  import MetricCell from './MetricCell.svelte';
  import RetryButton from './RetryButton.svelte';
  import WinnerCell from './WinnerCell.svelte';
  import StatCard from './StatCard.svelte';
  import StatusChip from './StatusChip.svelte';
  import MetricTd from './MetricTd.svelte';
  import PendingDot from './PendingDot.svelte';
  import Slot from './Slot.svelte';
  import SortTh from './SortTh.svelte';
  // ComponentFrame — the frame every mounted component sits in
  // A failing component shows a dismissible error inside its own frame, and the
  // rest of the surface keeps rendering.
  //
  // What reaches the frame:
  //   render / $effect errors   <svelte:boundary> → the failed snippet
  //                             replaces the component; Try again
  //                             re-renders it, Dismiss empties the slot
  //   event-handler errors      componentruntime/eventerrors.js
  //   read API failures, guard  componentruntime/readapi.js
  //                             → the banner above the still-running
  //                             component; Dismiss hides the banner
  //   source refusals           compile.js (line + message) → in the slot
  //   a missing component       `name` given, no component, no source
  // Every error shown is dismissible in place (PRODUCT.md Defaults).
  //
  // Exactly one of `component` (a builtin: app source the bundler already
  // compiled) or `source` (a user component: compiled lazily here, the
  // compiler loaded on first use) is given. `props` are the component's
  // own; the read API rides beside them as the reserved `spectra` prop.
  //
  // `context` (04 §3, ruling 34) is the surface's read-only context
  // { matchId, steamId, round }. It reaches the component as the `context`
  // prop, frozen, and the read API's binds default from it. A component
  // that does not read it ignores it.
  //
  // Nested mount (04 §3.5, ruling 36): `spectra.Child` mounts a child
  // component inside this frame (components/ChildFrame.svelte), which gets
  // this frame's context and its own frame for its own failures.
  import { getContext, setContext, untrack } from 'svelte';
  import * as S from '../strings/index.js';
  import { errText } from '../services.js';
  import { loadComponent } from '../componentruntime/compile.js';
  import { createReadApi } from '../componentruntime/readapi.js';
  import { seed, remember, componentKey } from '../viewstate.svelte.js';
  import { createOwner } from '../componentruntime/owner.js';
  import LoadBox from './LoadBox.svelte';
  import { serviceReads, serviceWrites } from '../componentruntime/reads.js';
  import { attachFrame } from '../componentruntime/eventerrors.js';
  import { FRAME_KEY, frozenContext } from '../componentruntime/frameContext.js';
  import ChildFrame from './ChildFrame.svelte';

  let {
    component = null,
    source = null,
    name = '',
    props = {},
    reads = null,
    nav = undefined,
    context = null,
    builtinDir = null,
    // The builtin's declared chrome (builtins/panels.js BUILTIN_CHROME): 'panel' draws the panel box,
    // 'bare' draws none and the component's own cards are the boxes.
    chrome = 'panel',
  } = $props();

  const ctx = $derived(frozenContext(context));
  // The frames above this one (null at the top of a surface).
  const parent = getContext(FRAME_KEY) || null;
  const depth = parent ? parent.depth + 1 : 0;
  // What the nested frames below this one inherit (see ChildFrame).
  // svelte-ignore state_referenced_locally
  setContext(FRAME_KEY, {
    reads: reads || serviceReads,
    nav,
    depth,
    context: () => ctx,
    // This frame's owned onMetricDone (the metricDoneListener of metricslive.svelte.js reads it).
    onMetricDone: (callback) => api.onMetricDone(callback),
    // A nested frame registers here on mount and leaves on unmount.
    adopt: (delta) => untrack(() => (childCount += delta)),
  });

  let el = $state(null);
  let routed = $state(''); // banner: handler / async / read failures
  let dismissed = $state(false); // the slot's own failure was dismissed
  let loaded = $state(null); // the compiled user component
  let loadError = $state('');

  const report = (e) => {
    routed = errText(e);
  };
  // One owner per mounted frame: its reads refuse once the frame is torn down (componentruntime/owner.js).
  const owner = createOwner();
  $effect(() => () => owner.end());
  // This frame's confirmation prompt. It lives here (not at the app root) so it paints
  // above an open Component Builder preview, whose overlay would sit over a root dialog.
  // A write that asks (freeDemoCopy) gets it as a dependency; dismissal is always Cancel.
  let confirmDlg = $state(null);
  // spectra.state's cell (the component-scoped persistence cell): the key comes
  // from this component's name, its LIVE context and the cell's name
  // (viewstate's componentKey), the value from the registry (seed/remember —
  // process-scoped, never storage), and stateStamp is this frame's reactive
  // channel: a set() writes through and bumps it, so every get() — which reads
  // it — re-runs against the registry. Reading `ctx` here tracks the frame's
  // context, so a cell follows a context change without a remount (a frame is
  // not remounted when its match or player changes).
  let stateStamp = $state(0);
  const stateCell = (cellName, initial) => ({
    get: () => {
      void stateStamp;
      return seed(componentKey(name, ctx, cellName), { v: initial }).v;
    },
    set: (value) => {
      remember(componentKey(name, ctx, cellName), { v: value });
      stateStamp += 1;
    },
  });
  // One read API per mounted frame (its failures belong to this frame).
  // svelte-ignore state_referenced_locally
  const api = createReadApi({
    reads: reads || serviceReads,
    writes: serviceWrites,
    report,
    nav,
    context: () => ctx,
    owner,
    confirm: (ask) => (confirmDlg ? confirmDlg.ask(ask) : Promise.reject(new Error(S.components.freeCopyConfirmMissing))),
    cell: stateCell,
  });
  // Nested frames mounted in this one (the layout class reads childCount).
  let childCount = $state(0);
  // What the panel shows, by identity: a new match or player is new content (its own held height).
  const contentKey = $derived(
    [ctx.matchId, ctx.steamId, ctx.round].map((v) => (v == null ? '' : String(v))).join('|'),
  );

  $effect(() => {
    if (!parent) return;
    parent.adopt(1);
    return () => parent.adopt(-1);
  });
  // The failure sink a load falls back to: the frame's own banner.
  const frameFailure = (e) => report(e);
  // The `spectra` value a component receives: the read API plus the
  // nested mount component, and whether a read is in flight.
  // liveMetrics: the progress and reload wiring a panel mounts (metricslive.svelte.js).
  const spectra = Object.freeze({
    ...api,
    liveMetrics,
    // The shared helpers a component may use (the same modules the builtins import):
    // readMetrics for several reads, metricPresentation for a cell's value, dash
    // or state, fmtMetric for a stored value's text, activateOnKey for a clickable
    // row's keyboard, whileCurrent for a load that must not apply late.
    // readMetrics(names): several stored reads at once, a failed one its own
    // state. Bound here to this frame's read API and error text, so a component
    // never passes them.
    readMetrics: (names) => readMetrics(spectra, names, errText),
    // readMetricsAsReady(names, onRead): the same reads, each handed to onRead as it settles. Not a
    // tracked read: the cells a panel fills in one by one do not hold the frame's content behind the spinner.
    readMetricsAsReady: (names, onRead) => readEach(api.metric, names, errText, onRead),
    // queryAsReady(sql, binds): the query, untracked: a panel's SQL reads settle into their own slots and do not hold the frame.
    queryAsReady: (sql, binds) => api.query(sql, binds),
    // metricAsReady(name, binds?): spectra.metric, untracked (the bound per-round reads of a panel settle as they arrive).
    metricAsReady: (name, binds) => api.metric(name, binds),
    metricPresentation,
    fmtMetric,
    activateOnKey,
    openRow,
    // latestOnly(): a runner for one kind of load; a failure goes to the frame banner unless fail takes it.
    latestOnly: () => {
      const run = latestOnly();
      return (promise, apply, fail = frameFailure) => run(promise, apply, fail);
    },
    loadThen: (isCurrent, promise, apply, failed = frameFailure) => loadThen(isCurrent, promise, apply, failed),
    whileCurrent,
    // The one dash a missing cell shows, and the shared display pieces (the same
    // components the builtins use): <spectra.ui.ErrorBanner>…</spectra.ui.ErrorBanner>.
    dash: DASH,
    ui: { ErrorBanner, EmptyNote, EmptyTableRow, LoadBox, MetricCell, MetricTd, PendingDot, RetryButton, Slot, SortTh, WinnerCell, StatCard, StatusChip },
    // Navigation and formatting the built-ins share: openMatch(id) and openPlayer(steamId) open a view
    // (through this frame's navigate); the formatters are the ones the built-ins use.
    openMatch: (matchId) => openMatch(spectra, matchId),
    openPlayer: (steamId) => openPlayer(spectra, steamId),
    // followPlayer(steamId, back?): the replay of the context's match, following this player. `back`
    // is the route the replay returns to; without it the replay returns to the match.
    followPlayer: (steamId, back = '') => followPlayer(spectra, ctx.matchId, back, steamId),
    // report(error): shows a failure in this frame's banner (a failed load a panel has no banner for).
    report: (e) => report(e),
    // loadForMatch(getMatchId, load, apply, failed?): the effect body of a load for the match, applied
    // only while current. A failure goes to the frame banner unless `failed` takes it.
    loadForMatch: (getMatchId, load, apply, failed = frameFailure) => loadForMatch(getMatchId, load, apply, failed),
    fmtDate,
    fmtDuration,
    // One data path: metric, query and metricsByMatch are the plain reads. They never hold the component's
    // body; a component draws each piece as it arrives (lib/progressive.js), with pending markers.
    metric: api.metric,
    query: api.query,
    metricsByMatch: api.metricsByMatch,
    // track(promise): a curated pass-through. It returns the promise unchanged and holds nothing: a load the
    // component runs through its own services does not hide the body or set spectra.busy.
    track: (promise) => promise,
    // spectra.busy: kept for components that read it. No read holds the frame now, so it is always false.
    busy: false,
    Child: ChildFrame,
  });

  $effect(() => (el ? attachFrame(el, report) : undefined));

  // A new source (or component) is a new mount: earlier failures go. The first run is the
  // mount itself, which a child may already have reported into (spectra.report in its own
  // mount effect runs first), so the first run keeps the banner.
  let sourceArmed = false;
  // A new match or player is new content: an error routed for the old one does not stay above it.
  // The first run keeps the banner for the same reason as above.
  let contentArmed = false;
  $effect(() => {
    void contentKey;
    if (contentArmed) routed = '';
    contentArmed = true;
  });

  $effect(() => {
    const src = source;
    void component;
    dismissed = false;
    if (sourceArmed) routed = '';
    sourceArmed = true;
    loaded = null;
    loadError = '';
    if (src == null) return;
    let live = true;
    loadComponent(src, 'Component.svelte', builtinDir).then(
      (c) => {
        if (live) loaded = c;
      },
      (e) => {
        if (live) loadError = errText(e);
      },
    );
    return () => {
      live = false;
    };
  });

  const Comp = $derived(component || loaded);
  const missing = $derived(!component && source == null);
</script>

<div class="cframe" bind:this={el}>
  {#if routed}
    <ErrorBanner ondismiss={() => (routed = '')} dismissLabel={S.components.frameDismiss}>{S.fill(S.components.frameFailed, { err: routed })}</ErrorBanner>
  {/if}
  <ConfirmDialog bind:this={confirmDlg} />
  {#if dismissed}
    <!-- dismissed: the slot stays empty until a new mount -->
  {:else if missing}
    <ErrorBanner ondismiss={() => (dismissed = true)} dismissLabel={S.components.frameDismiss}>{S.fill(S.components.frameMissing, { name })}</ErrorBanner>
  {:else if loadError}
    <ErrorBanner ondismiss={() => (dismissed = true)} dismissLabel={S.components.frameDismiss}>{S.fill(S.components.frameFailed, { err: loadError })}</ErrorBanner>
  {:else if !Comp}
    <!-- Compiling: the placeholder holds the component's remembered height (its whole block, a composer's
         panels included), with the spinner over it, so the real content replaces it in the same space. -->
    <LoadBox tag="section" class="panel frame-panel" busy name={name} key=""></LoadBox>
  {:else}
    <LoadBox tag="section" class={'panel frame-panel' + (chrome === 'bare' ? ' frame-chrome-bare' : '') + (childCount > 0 ? ' frame-composer' : '')} name={name} key={contentKey}>
      <svelte:boundary>
        <Comp {...props} {spectra} context={ctx} />
        {#snippet failed(error, reset)}
          <ErrorBanner onretry={reset} retryLabel={S.components.frameRetry} ondismiss={() => (dismissed = true)} dismissLabel={S.components.frameDismiss}>{S.fill(S.components.frameFailed, { err: errText(error) })}</ErrorBanner>
        {/snippet}
      </svelte:boundary>
    </LoadBox>
  {/if}
</div>

<style>
  .cframe {
    display: contents;
  }
</style>
