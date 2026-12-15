<script>
  import DataTable from '../components/DataTable.svelte';
  import { fillHeight } from '../fillheight.js';
  import { expandable } from '../expandable.svelte.js';
  const editorPanel = expandable();
  // The preview results open full screen (PreviewOverlay) from the Preview control on the editor card.
  let previewOpen = $state(false);
  import { createLoadState } from '../loadstate.svelte.js';
  import LoadBox from '../components/LoadBox.svelte';
  import * as S from '../strings/index.js';
  import ConfirmDialog from '../components/ConfirmDialog.svelte';
  import {
    listMetricsPage,
    listMetrics,
    listMatches,
    listPlayers,
    saveMetric,
    deleteMetric,
    setMetricEnabled,
    saveBuiltinMetric,
    restoreBuiltinMetric,
    previewMetric,
    getMetricValuesForMatch,
    getMetricValuesForPlayer,
    getMetricValuesForMap,
    getMetricComputeState,
    subscribeMetricProgress,
    onMetricDone,
    validateExpr,
    listPlugins,
    errText,
  } from '../services.js';
  import {
    liveMetricState,
    metricStateTitle,
    metricProgressFrac,
    metricProgressStage,
  } from '../metricstate.js';
  import { fmtMetric } from '../fmt.js';
  import { METRIC_FORMATS, formatFilterWord } from '../metricformats.js';
  import { originFilterWord } from '../metricorigins.js';
  import ProfileLink from '../components/ProfileLink.svelte';
  import SortTh from '../components/SortTh.svelte';
  import StatusChip from '../components/StatusChip.svelte';
  import PendingDot from '../components/PendingDot.svelte';
  import RunningMetricsDialog from '../components/RunningMetricsDialog.svelte';
  import Popover from '../components/Popover.svelte';
  import HelpButton from '../components/HelpButton.svelte';
  import SourceEditor from '../components/SourceEditor.svelte';
  import PreviewOverlay from '../components/PreviewOverlay.svelte';
  import ToggleSwitch from '../components/ToggleSwitch.svelte';
  import Chip from '../components/Chip.svelte';
  import { formatMetricSql } from '../format/format.js';
  import { sqlItems, METRIC_BINDS } from '../editor/sqlCompletions.js';
  import { metricTables, savedMetrics } from '../editor/completionSources.js';
  import { seed, remember } from '../viewstate.svelte.js';
  import { nextCopyName } from '../copyname.js';

  // The expression's completions: the metric-readable tables with their columns,
  // the reserved binds, the saved metrics a metric('…') reference may name, and the bot filter.
  async function builderCompletions() {
    const [tables, saved] = await Promise.all([metricTables(), savedMetrics()]);
    return sqlItems({ tables, binds: METRIC_BINDS, metrics: saved, botFilter: true });
  }

  let { nav = () => {}, openDocs = () => {} } = $props();

  const PREVIEW_LIMIT = 200;
  // Placeholder shown while the expression box is empty (SQL — the language
  // the box is set to): the metric-language manual's Worked example *Kills in
  // one match*, verbatim — TestBuilderExpressionPlaceholderPassesTheSaveGate
  // pins the string to the manual and through the save gate.
  const EXAMPLE = 'SELECT \'\' AS subject_key, \'\' AS dim, COUNT(*) AS value\nFROM events\nWHERE kind = \'kill\' AND match_id = :match_id';

  // Window size for the metric list: one page per fetch, one more per
  // Load-more click (backend default store.ListMetricsPageSize is the
  // same 100 — the button's row counts and the store's window agree).
  const PAGE_SIZE = 100;

  // metrics is the ACCUMULATED keyset windows (never a whole-library
  // fetch) in the store's canonical builtin → user → plugin / name
  // order — the group headers below are derived from those contiguous
  // origin runs. hasNext is the backend's limit+1 probe.
  let metrics = $state([]);
  let hasNext = $state(false);
  // First-window gate for the empty state — transient by the
  // State-placement rule: never seeded, never remembered, never in the
  // URL (it re-arms on every refresh, but only shows while the list is
  // still empty).
  // The list’s load: a new query or filter is busy (the rows dim under a spinner); a refresh of the same query
  // is not. The first page draws at once: until it settles (listReady) the list shows skeleton rows, and no
  // empty claim is made. Busy is only ever a swap of rows already on screen, never a first-paint hold.
  const load = createLoadState();
  let listReady = $state(false);
  let loadingMore = $state(false);
  let disabledPlugins = $state(new Set());
  let listError = $state('');
  let runningOpen = $state(false);

  // The filter multi-select's open state + its two anchors — transient
  // by the state-placement rule (a popover): never seeded, never
  // remembered, never in the URL, so every mount starts closed. The
  // anchor is the canonical Popover's outside/Escape target, the
  // trigger is where a keyboard dismissal returns focus.
  let filterOpen = $state(false);
  let filterAnchor = $state(null);
  let filterTrigger = $state(null);

  // Dismissal split (MatchPicker's): Escape returns focus to the
  // trigger — focus must not strand on a node the panel just removed —
  // while a pointer dismissal leaves it where the click put it.
  function closeFilters() {
    filterOpen = false;
    filterTrigger?.focus();
  }

  function closeFiltersOutside() {
    filterOpen = false;
  }

  // --- Compute state + progress (design §4/§5) -----------------------------
  // The Builder is THE compute-state surface: every list item and the
  // editor card wear the state chip (all five words), and processing
  // quantifies with the live k/N feed. The state map is fetched on mount
  // and refetched on every spectra:metric-done (the sweep's outcome —
  // the transient words plus fresh/behind both move there); the
  // progress map is the live feed (a sweep starting mid-session flips
  // the chips without a refetch).
  let computeStates = $state(new Map()); // metricId → {state, error}
  let metricProgress = $state(new Map()); // metricId → {stage, done, total}

  function loadComputeState() {
    getMetricComputeState()
      .then((rows) => {
        computeStates = new Map((rows || []).map((s) => [s.metricId, s]));
      })
      .catch(() => {
        // A failed state read leaves the map as it was — a chip is
        // never GUESSED; the list's own error slot covers the reads
        // that gate this view (both come from the same backend).
      });
  }

  $effect(() => {
    loadComputeState();
    return onMetricDone(() => {
      loadComputeState();
      reloadPreview(); // a clean-saved preview re-reads its replaced rows
    });
  });
  $effect(() => subscribeMetricProgress((snap) => (metricProgress = snap)));

  // stateOf/stateErrorOf: the LIVE word (progress feed wins over the
  // refetch-time state — lib/metricstate.js) and the failed metric's
  // engine error (the chip's tooltip; never a stamp).
  function stateOf(id) {
    return liveMetricState(metricProgress, computeStates, id);
  }
  function stateErrorOf(id) {
    const s = computeStates.get(id);
    return (s && s.error) || '';
  }
  // A chip's title.
  function chipTitleOf(id) {
    return metricStateTitle(stateOf(id), stateErrorOf(id));
  }
  // Owner rulings (metric states): no state draws a chip. Behind and processing are noise (most metrics are
  // partly recomputed most of the time), no-data is the yellow dot, and failed is the red dot (drawn at each chip site).
  // The block progress indicator for processing is not a chip and stays.
  const CHIPLESS_STATES = new Set(['processing', 'behind', 'no-data', 'failed']);
  // The dot's tone for a failed metric: a constant, so the markup names no literal.
  const FAILED = 'failed';
  // The behind word (owner ruling 10): a constant for the same reason, used at the
  // ONE site that shows it — the preview toolbar chip.
  const BEHIND = 'behind';
  function chipStateOf(id) {
    const s = stateOf(id);
    return s && !CHIPLESS_STATES.has(s) ? s : '';
  }
  // The editor card's honest k/N detail (design §4: "k/N detail
  // underneath"); falls back to the plain word while the feed carries
  // no denominator for this metric yet (never a fabricated 0 of 0).
  function computeDetail(id) {
    const p = metricProgress.get(id);
    if (p && p.total > 0) return `computing ${p.done} of ${p.total} metrics`;
    return 'recomputing';
  }

  // The editor form (fields + the dirty-check baseline), the list's
  // search text and the filter multi-select's FIFTEEN CHECKBOXES are
  // view-local state: they restore across navigation through the
  // process-scoped registry (viewstate.svelte.js — flat key; they
  // travel together so the unsaved-changes flag, the search and the
  // filter checks read exactly as they did on leave; the search is the
  // Profiles precedent). The panel's OPEN state is transient (above).
  // Saving, previews, errors and the window cursor stay transient / their
  // own store.
  const bldSeed = seed('builder', {
    form: newForm(),
    // The baseline the dirty check compares against: the fresh form's own
    // snapshot, so an untouched editor starts CLEAN (the Component
    // builder's rule). `baseline: ''` made every fresh editor read dirty.
    baseline: snapshot(newForm()),
    query: '',
    // Origin group: every box ON, so the first render is unfiltered (built-in,
    // yours and plugin metrics together). A box narrows SERVER-side when it goes
    // off (originFilter below), and all-off is legal.
    builtin: true,
    custom: true,
    plugin: true,
    // Type group: the owner's ruling ("all six checked — auto + int +
    // float1 + float2 + percent + currency") extended by the seventh
    // Identity box (metrics Phase 7, 2026-11-18 — the key-valued
    // metrics' filter treatment; seed() merges over defaults, so a
    // registry record written before it still starts checked). Every box
    // starts on: the first render is unfiltered.
    formatAuto: true,
    formatInt: true,
    formatFloat1: true,
    formatFloat2: true,
    formatPercent: true,
    formatCurrency: true,
    formatIdentity: true,
  });
  let form = $state(bldSeed.form);
  let baseline = $state(bldSeed.baseline);
  let query = $state(bldSeed.query);
  let builtin = $state(bldSeed.builtin);
  let custom = $state(bldSeed.custom);
  let plugin = $state(bldSeed.plugin);
  let formatAuto = $state(bldSeed.formatAuto);
  let formatInt = $state(bldSeed.formatInt);
  let formatFloat1 = $state(bldSeed.formatFloat1);
  let formatFloat2 = $state(bldSeed.formatFloat2);
  let formatPercent = $state(bldSeed.formatPercent);
  let formatCurrency = $state(bldSeed.formatCurrency);
  let formatIdentity = $state(bldSeed.formatIdentity);
  $effect(() =>
    remember('builder', {
      form,
      baseline,
      query,
      builtin,
      custom,
      plugin,
      formatAuto,
      formatInt,
      formatFloat1,
      formatFloat2,
      formatPercent,
      formatCurrency,
      formatIdentity,
    }),
  );
  let saveError = $state('');
  let saving = $state(false);

  // Live expression check: debounced 400 ms → validateExpr.
  // state: idle | pending | valid | error
  let exprCheck = $state({ state: 'idle' });
  let exprSeq = 0;
  // The error line's full text — ONE spelling for the visible message
  // AND for the slot's title tooltip (w19 23d: the validity slot
  // ellipsizes a long line inside the actions row instead of pushing
  // the right-side cluster onto a second line, so the whole message
  // stays reachable on hover).
  const exprErrorText = $derived(
    exprCheck.state === 'error'
      ? `${exprCheck.msg}${exprCheck.pos != null ? ` · byte ${exprCheck.pos}` : ''}`
      : '',
  );

  let preview = $state(null); // {rows, format, sql, ms?, truncated?, match?, scope?}
  let previewAdhoc = $state(false);
  // previewKey identifies the SAVED definition a clean-saved preview
  // read ({id, scope}; null for an ad-hoc draft) — what a completed
  // sweep reloads and what decides the draft-vs-saved criterion.
  let previewKey = $state(null);
  let previewError = $state('');
  let previewBusy = $state(false);
  // Preview rows sort CLIENT-side (the bound is small — an ad-hoc run is
  // capped, a stored read is a roster or a career bucket), the same way
  // Profiles/Match keep their table sorts: transient view state, never in
  // the URL (a sort is not shareable) and never in the registry (this
  // view's own placement comment above keeps previews transient).
  //
  // Each header sorts its column. The NUMERIC column (value) compares
  // by VALUE — never the formatted text, so "5%" cannot sort before
  // "41.2%" as text — and it takes DESCENDING as its natural
  // direction, so the default order is value highest-first; text columns
  // start A→Z. Rows whose key is not a number sort
  // last either way (a gap is not a zero), and ties keep arrival order
  // (Array#sort is stable), so a fresh preview still renders what the
  // read returned.
  const PREVIEW_SORT_DEFAULT_DESC = { group: false, label: false, value: true };
  let previewSortKey = $state('value');
  let previewSortDesc = $state(true);

  // numKey reads a sort key as a NUMBER: numeric text ("13", "0.412")
  // compares as its value, anything unnumbered ("", null, "abc") is a
  // gap — never 0, which would let a gap win an ascending sort.
  function numKey(v) {
    if (typeof v === 'number') return Number.isFinite(v) ? v : null;
    if (typeof v === 'string' && v.trim() !== '') {
      const n = Number(v);
      return Number.isFinite(n) ? n : null;
    }
    return null;
  }

  const sortedPreviewRows = $derived.by(() => {
    const key = previewSortKey;
    const dir = previewSortDesc ? -1 : 1;
    const rows = [...(preview ? preview.rows : [])];
    rows.sort((a, b) => {
      if (key === 'value') {
        const av = numKey(a[key]);
        const bv = numKey(b[key]);
        if (av === null || bv === null) {
          if (av === null && bv === null) return 0; // both gaps: keep arrival order
          return av === null ? 1 : -1; // gaps sort LAST either way
        }
        return (av - bv) * dir;
      }
      return String(a[key] ?? '').localeCompare(String(b[key] ?? '')) * dir;
    });
    return rows;
  });

  // First click on an inactive header → that column's natural direction;
  // a second click on the ACTIVE header flips it (SortTh's contract, as
  // in Library/Profiles).
  function togglePreviewSort(key) {
    if (previewSortKey === key) previewSortDesc = !previewSortDesc;
    else {
      previewSortKey = key;
      previewSortDesc = !!PREVIEW_SORT_DEFAULT_DESC[key];
    }
  }
  // The format the preview's value column renders with: every preview
  // carries the format it was rendered for — an AD-HOC preview echoes
  // the FORM's (the definition being edited), a SAVED preview the stored
  // definition's. The distinction matters because the row play can
  // preview a BUILT-IN without loading it, so the form may hold a
  // different metric (or none) than the one on screen.
  const previewFormat = $derived(preview ? preview.format || '' : '');

  function newForm() {
    return {
      id: 0,
      name: '',
      title: '',
      shortName: '',
      expr: '',
      scope: 'match',
      format: '',
      direction: 'neutral',
      doc: '',
      origin: 'user',
      pluginId: '',
      edited: false,
    };
  }

  function snapshot(f) {
    return JSON.stringify({
      name: f.name,
      title: f.title,
      shortName: f.shortName,
      expr: f.expr,
      scope: f.scope,
      format: f.format,
      direction: f.direction,
      doc: f.doc,
    });
  }

  // The left list's group runs: the paged read is origin-contiguous
  // (store metricOrder — builtin → user → plugin, name ASC), so the
  // accumulated windows form one run per origin present. The markup
  // renders ONE header per run, so a window boundary inside a group
  // never repeats a header — the final look matches the unpaginated
  // grouped list. Runs derive from the accumulated rows.
  // The list's origin run headers (2026-11-18, metrics Phase 7): the
  // strings catalog is THE home for the labels (one spelling per
  // concept) — the user group's header reads "Custom", the same word
  // the Origin filter's box uses for exactly those rows (W45's ruling;
  // it replaced the inline "Yours").
  const GROUP_LABEL = {
    builtin: S.builder.groupBuiltins,
    user: S.builder.groupCustom,
    plugin: S.builder.groupPlugins,
  };

  const dirty = $derived(snapshot(form) !== baseline);
  // readOnly — a loaded definition the API never updates in place: a
  // PLUGIN row forks on save (payload id 0 → a new user copy), a
  // BUILT-IN row is not savable at all (saveDisabled below). Both wear
  // the form's read-only chip; neither ever shows a delete control.
  const readOnly = $derived(form.origin !== 'user');
  // A built-in edits in place (owner ruling 44): only its SQL is editable.
  // Save stays off until the SQL is dirty, and saving stores the SQL as the
  // built-in's override. Its name, title, format and addressing stay shipped.
  const builtinLoaded = $derived(form.origin === 'builtin');
  const saveDisabled = $derived(saving || (builtinLoaded && !dirty));

  // originFilter — THE one checked-set → server-word derivation (the
  // multi-select's Origin group): the group's boxes are exactly the
  // origin column's three values (Built-in / Custom / Plugin), so the
  // word is originFilterWord's canonical comma-subset of the checked
  // set — all three = '' (no predicate), none = 'none', otherwise the
  // subset ("builtin,plugin") — the ONE composer in lib/metricorigins.js
  // mirroring the store's metricOriginTokens, so the options can never
  // disagree with the store about what an origin means. It rides the
  // list read's args — see refreshList — so it restarts the window
  // exactly like a search change does (the effect below reads it) and
  // joins listMetricsPage's cache key for free (services.js).
  const originFilter = $derived(
    originFilterWord({ builtin, user: custom, plugin }),
  );

  const runs = $derived.by(() => {
    const out = [];
    for (const m of metrics) {
      const last = out[out.length - 1];
      if (last && last.origin === m.origin) last.rows.push(m);
      else out.push({ origin: m.origin, rows: [m] });
    }
    return out;
  });

  // formatFilter — the fourth group's (Type) checked-set → server word:
  // unlike the pair-shaped Origin group it is
  // seven checkboxes, so the derivation is the canonical one
  // in lib/metricformats.js (all seven = '' no
  // predicate, none = 'none', otherwise the canonical comma-subset —
  // "auto" being the format select's Auto, the '' format, "identity"
  // the key-valued metrics). Same
  // plumbing as the others: it rides the list read's args (refreshList
  // below restarts the window on any flip) and joins
  // listMetricsPage's cache key for free (services.js).
  const formatFilter = $derived(
    formatFilterWord({
      auto: formatAuto,
      int: formatInt,
      float1: formatFloat1,
      float2: formatFloat2,
      percent: formatPercent,
      currency: formatCurrency,
      identity: formatIdentity,
    }),
  );

  // The editor Format select's options: the SELECTABLE members of THE
  // canonical list, plus a filter-only token the loaded definition
  // already carries (identity on the M1 built-ins) so a read-only row
  // shows its own format instead of a mismatched one — a filter-only
  // format is never offered as a fresh choice (metricformats.js).
  const editorFormats = $derived(METRIC_FORMATS.filter((f) => !f.filterOnly || f.value === form.format));

  // The search text AND the four filters the current window sequence
  // serves: refreshList writes them, loadMore reads them (the cursor's
  // query + filters) and the empty-result copy below names the query —
  // $state because the template references them.
  let appliedQuery = $state('');
  let appliedFilter = $state('');
  let appliedFormat = $state('');
  // listGen distinguishes the current window sequence from stale replies
  // (see refreshList/loadMore); non-reactive on purpose — it is not state.
  let listGen = 0;

  // The plugin states fire-and-forget on mount AND on Retry: they never
  // wait on the metric read (nor on its failure).
  function loadPluginStates() {
    listPlugins()
      .then((states) => {
        disabledPlugins = new Set(
          (states || []).filter((s) => !s.enabled).map((s) => s.manifest.id),
        );
      })
      .catch(() => {});
  }

  // Mount (runs once — it reads no reactive value): the plugin states.
  $effect(() => {
    loadPluginStates();
  });

  // The list read (mount AND listError's Retry): the first run is
  // immediate (the list loads without the debounce delay), later runs
  // fire 250 ms after a query OR filter change (the Library's debounce)
  // so typing doesn't hammer the store — and ANY checkbox flip in the
  // multi-select's two groups (origin, type) are both
  // SERVER-side, so any checkbox flip lands on this SAME path, which
  // restarts the window at cursor 0 (a filter change never appends onto
  // the previous filter's windows).
  let firstList = true;
  $effect(() => {
    const q = query;
    const f = originFilter;
    const fm = formatFilter;
    if (firstList) {
      firstList = false;
      refreshList(q, f, fm);
      return;
    }
    const t = setTimeout(() => refreshList(q, f, fm), 250);
    return () => clearTimeout(t);
  });

  // Retry: the error slot's button — plugin states + a fresh first
  // window for the query/filters currently in play.
  async function loadLists() {
    loadPluginStates();
    await refreshList(query, originFilter, formatFilter);
  }

  // refreshList RESTARTS the window sequence: cursor 0, replace — a
  // search change, a filter change (any of the four SERVER-side
  // groups), a save/delete refresh or a Retry must never APPEND onto
  // the previous window's rows. listGen tags the sequence so a
  // Load-more reply landing after a restart is dropped instead of
  // appended (the Library's refreshList/loadMore shape). Every
  // narrowing here is SERVER-side (query LIKE + originFilter +
  // formatFilter — store.ListMetricsPage),
  // never a client-side slice of a window: every filter group is
  // server-side (metrics above).
  async function refreshList(q = '', f = '', fm = '') {
    appliedQuery = q;
    appliedFilter = f;
    appliedFormat = fm;
    const gen = ++listGen;
    try {
      await load.track(listMetricsPage(q, f, fm, 0, PAGE_SIZE), [q, JSON.stringify(f), fm].join('|'), (page) => {
        if (gen !== listGen) return;
        metrics = (page && page.rows) || [];
        hasNext = !!(page && page.hasNext);
        listError = '';
      });
    } catch (e) {
      if (gen === listGen) {
        listError = errText(e);
      }
    } finally {
      if (gen === listGen) listReady = true;
    }
  }

  // loadMore appends the NEXT window: the cursor is the last FETCHED
  // row's id (metrics — the server's list, so the cursor keeps tiling the
  // store's order; the store resolves it to its stored origin-rank/name
  // key, so windows never skip or duplicate a row).
  // Duplicate ids are filtered out anyway — a repeated keyed {#each} id
  // would throw.
  async function loadMore() {
    if (loadingMore || !hasNext || !metrics.length) return;
    loadingMore = true;
    const gen = listGen;
    try {
      const last = metrics[metrics.length - 1];
      const page = await listMetricsPage(
        appliedQuery,
        appliedFilter,
        appliedFormat,
        last.id,
        PAGE_SIZE,
      );
      if (gen !== listGen) return; // a refresh replaced the list meanwhile
      const seen = new Set(metrics.map((m) => m.id));
      const add = ((page && page.rows) || []).filter((m) => !seen.has(m.id));
      metrics = [...metrics, ...add];
      hasNext = !!(page && page.hasNext);
      listError = '';
    } catch (e) {
      if (gen === listGen) listError = errText(e);
    } finally {
      loadingMore = false;
    }
  }

  // The live check validates the statement alone: its scope is derived
  // from its binds, so there is no addressing to send.
  $effect(() => {
    const expr = form.expr;
    const seq = ++exprSeq;
    if (!expr.trim()) {
      exprCheck = { state: 'idle' };
      return;
    }
    exprCheck = { state: 'pending' };
    const t = setTimeout(() => {
      validateExpr(expr)
        .then(([ok, e]) => {
          if (seq !== exprSeq) return;
          exprCheck = ok
            ? { state: 'valid' }
            : { state: 'error', msg: e.message || 'invalid', pos: e.pos == null || e.pos === '' || !Number.isFinite(Number(e.pos)) ? null : Number(e.pos) };
        })
        .catch((err) => {
          if (seq !== exprSeq) return;
          exprCheck = { state: 'error', msg: errText(err), pos: null };
        });
    }, 400);
    return () => clearTimeout(t);
  });

  // editMetric loads ANY stored definition into the form — a BUILT-IN
  // included (owner wave: the user reads how a built-in is written in
  // the editor), presented read-only: Save stays disabled for it
  // (saveDisabled above) and the read-only chip names the reason.
  // Plugin rows load the same way with their own chip and fork-on-save.
  //
  // This is the LIST's click handler: switching away from another
  // document asks first when the editor holds unsaved edits
  // (confirmDiscardEdits), and clicking the metric already open never
  // asks and never reloads over the edits in progress. applyMetric is
  // the raw loader the programmatic switches use (a restore, a delete).
  async function editMetric(m) {
    if (form.id === m.id) return; // the open document: no prompt, no reload
    if (!(await confirmDiscardEdits())) return;
    applyMetric(m);
  }

  function applyMetric(m) {
    form = {
      id: m.id,
      name: m.name,
      title: m.title || '',
      shortName: m.shortName || '',
      expr: formatExpr(m.expr),
      scope: m.scope || 'match',
      format: m.format || '',
      // The stored side (neutral when the row carries none) — the select
      // shows it, and Save sends it back untouched until the user moves it.
      direction: m.direction || 'neutral',
      doc: m.doc || '',
      origin: m.origin,
      pluginId: m.pluginId || '',
      edited: !!m.edited,
    };
    baseline = snapshot(form);
    saveError = '';
  }

  // The New button is exempt from the switch guard (owner ruling: its
  // label already says the edits go), so the list header's button calls
  // this raw loader directly and switches at once; the delete fallback
  // also calls applyNewMetric, and neither asks.
  function applyNewMetric() {
    form = newForm();
    baseline = snapshot(form);
    saveError = '';
  }

  // Turns a metric on or off. The service refuses what cannot change (its
  // message lands in the save-error line); a success refreshes the list so
  // the state chip and the row follow the new flag.
  async function toggleMetric(m, on) {
    if (sweepRunning) return;
    saveError = '';
    try {
      await setMetricEnabled(m.id, on);
      // The chip's state is read from the compute state, which only a mount or a finished compute
      // refreshes, so a toggle reloads it here: disabled shows at once, and a metric switched on
      // shows its own state once the sweep it schedules starts it.
      loadComputeState();
      await refreshList(appliedQuery, appliedFilter, appliedFormat);
    } catch (e) {
      saveError = errText(e);
    }
  }

  // Why a row's switch cannot move (empty = it can): the server's reason for the direction the
  // switch would go. A fixed switch shows that reason as its title.
  function toggleBlockOf(m) {
    return m.enabled ? m.disableBlock || '' : m.enableBlock || '';
  }
  // A sweep holds the switches still: the progress feed has an entry for each metric the sweep is
  // computing, and it clears when the sweep is done.
  const sweepRunning = $derived(metricProgress.size > 0);
  function toggleTitleOf(m) {
    if (sweepRunning) return S.builder.toggleSweepLocked;
    const blocked = toggleBlockOf(m);
    if (blocked) {
      return S.fill(m.enabled ? S.builder.toggleBlockedOff : S.builder.toggleBlockedOn, { reason: blocked });
    }
    return m.enabled ? S.builder.toggleOnTitle : S.builder.toggleOffTitle;
  }

  // The one confirmation modal (ConfirmDialog.svelte) gates every metric
  // delete, every restore to default, and every document switch away from
  // unsaved edits — the New button excepted (its label already means the
  // edits go); cancel, Escape and a backdrop click leave the metric
  // untouched.
  let confirmDlg = $state(null);

  // The document-switch guard (owner ruling: an editor with unsaved edits
  // asks before another document replaces them). A clean editor switches
  // at once; a dirty one asks, and only a confirm proceeds. Every
  // programmatic switch — a delete's fallback, a restore to default, the
  // New button — calls the loaders below directly and never asks.
  async function confirmDiscardEdits() {
    if (!dirty) return true;
    const ok = await confirmDlg?.ask({
      title: S.builder.discardConfirmTitle,
      message: S.builder.discardConfirmMessage,
      confirmLabel: S.builder.discardConfirmLabel,
    });
    return !!ok;
  }

  async function removeMetric(m) {
    saveError = '';
    const ok = await confirmDlg?.ask({
      title: S.builder.deleteConfirmTitle,
      message: S.fill(S.builder.deleteConfirmMessage, { name: m.name }),
      confirmLabel: S.builder.deleteConfirmLabel,
    });
    if (!ok) return;
    try {
      await deleteMetric(m.id);
      if (form.id === m.id) applyNewMetric();
      if (previewKey && previewKey.id === m.id) {
        preview = null;
        previewKey = null;
      }
      await refreshList(appliedQuery, appliedFilter, appliedFormat);
    } catch (e) {
      saveError = errText(e);
    }
  }

  // Copy — a NEW metric stored from the definition in the editor, then
  // loaded here. The name follows copyname.js (the one copy-naming rule),
  // capped at the metric name's 64 characters; everything else is the
  // editor's own save payload with a fresh id, so SaveMetricWithDeps
  // re-derives the touched tables and the dependencies instead of copying
  // them. Only a SAVED metric can be copied — a built-in is edited in
  // place (owner ruling 43) and a new draft has nothing stored yet. A name
  // the store already holds comes back as its "already exists" refusal
  // here (the list is paged, so the client cannot always see the
  // collision itself) — never a silent second row.
  let copying = $state(false);
  async function copyMetric() {
    if (copying || builtinLoaded || !form.id) return;
    saveError = '';
    const name = nextCopyName(form.name.trim(), 64);
    copying = true;
    try {
      const saved = await saveMetric({
        id: 0,
        name,
        title: form.title.trim() || name,
        shortName: form.shortName.trim(),
        expr: formatExpr(form.expr),
        format: form.format,
        direction: form.direction,
        doc: form.doc.trim(),
        origin: 'user',
        pluginId: '',
      });
      form.id = saved.id;
      form.origin = saved.origin;
      form.name = saved.name;
      form.title = saved.title;
      form.shortName = saved.shortName;
      baseline = snapshot(form);
      await refreshList(appliedQuery, appliedFilter, appliedFormat);
    } catch (e) {
      saveError = errText(e);
    } finally {
      copying = false;
    }
  }

  // A built-in's Save stores its edited SQL as the override (owner ruling 44).
  // The save gate is the same live check the user save uses; the service
  // refuses anything else. Name, doc and addressing are not part of the edit.
  // The canonical layout, applied when an expression opens in the editor and again before it is saved.
  // An expression the formatter cannot read is kept as typed (the server reports its error when it is saved).
  function formatExpr(expr) {
    try {
      return formatMetricSql(expr);
    } catch {
      return expr;
    }
  }

  async function saveBuiltin() {
    saveError = '';
    if (exprCheck.state === 'error') {
      saveError = `Fix the expression error first: ${exprCheck.msg}`;
      return;
    }
    form.expr = formatExpr(form.expr);
    saving = true;
    try {
      const edit = await saveBuiltinMetric(form.id, form.expr);
      form.expr = edit.expr;
      form.edited = edit.edited;
      baseline = snapshot(form);
      await refreshList(appliedQuery, appliedFilter, appliedFormat);
    } catch (e) {
      saveError = errText(e);
    } finally {
      saving = false;
    }
  }

  // Restore to default (owner ruling 44): the override is deleted, the shipped
  // SQL is back in the form, and the metric recomputes with it.
  async function restoreBuiltin() {
    saveError = '';
    const ok = await confirmDlg?.ask({
      title: S.builder.restoreConfirmTitle,
      message: S.fill(S.builder.restoreConfirmMessage, { name: form.name }),
      confirmLabel: S.builder.restoreConfirmLabel,
    });
    if (!ok) return;
    saving = true;
    try {
      const shipped = await restoreBuiltinMetric(form.id);
      applyMetric(shipped); // already confirmed by the restore prompt — never a second one
      await refreshList(appliedQuery, appliedFilter, appliedFormat);
    } catch (e) {
      saveError = errText(e);
    } finally {
      saving = false;
    }
  }

  async function save() {
    saveError = '';
    if (builtinLoaded) return saveBuiltin();
    const name = form.name.trim();
    if (!name) {
      saveError = 'Name is required.';
      return;
    }
    if (!form.expr.trim()) {
      saveError = 'Expression is required.';
      return;
    }
    form.expr = formatExpr(form.expr);
    // The short-name cap (N3): thirty characters, counted as characters
    // (never UTF-16 units) — the same bound SaveMetric enforces
    // server-side, surfaced here before the round trip. The input's
    // maxlength keeps new typing inside the cap; this guard is what
    // reports an EXISTING over-limit value on save (plain reject — no
    // validate-only-on-change, no truncation).
    if ([...form.shortName.trim()].length > 30) {
      saveError = S.builder.shortNameTooLong;
      return;
    }
    if (exprCheck.state === 'error') {
      saveError = `Fix the expression error first: ${exprCheck.msg}`;
      return;
    }
    saving = true;
    try {
      // A PLUGIN row is immutable through SaveMetric (the service and
      // store reject updates on it) — saving one forks a user copy
      // (id 0). A loaded BUILT-IN keeps its id, so a save that somehow
      // reached here would hit SaveMetric's built-in guard instead of
      // forking a copy of it — and in the UI the button never gets
      // there (saveDisabled), the guard being the backstop behind it.
      const payload = {
        id: form.origin === 'plugin' ? 0 : form.id,
        name,
        title: form.title.trim() || name,
        shortName: form.shortName.trim(),
        expr: form.expr,
        format: form.format,
        // The catalog side the user picked: sent as loaded (or 'neutral' for
        // a new metric), so an untouched edit saves the stored side back.
        direction: form.direction,
        doc: form.doc.trim(),
        origin: 'user',
        pluginId: '',
      };
      const saved = await saveMetric(payload);
      form.id = saved.id;
      form.origin = saved.origin;
      form.name = saved.name;
      form.title = saved.title;
      form.shortName = saved.shortName;
      baseline = snapshot(form);
      await refreshList(appliedQuery, appliedFilter, appliedFormat);
    } catch (e) {
      saveError = errText(e);
    } finally {
      saving = false;
    }
  }

  // runPreview() previews the FORM (the panel's Preview button);
  // runPreview(row) previews that STORED definition straight off its id
  // — the row play's path for a BUILT-IN, which preview leaves out of
  // the form entirely (preview is not edit).
  //
  // DESIGN §5 PREVIEW CRITERION (THE saved-form criterion): a metric
  // VALUE is read from stored rows iff it is addressed by a SAVED
  // definition whose form is unmodified — `adhoc = dirty || id === 0`
  // is exactly that predicate. A clean-saved preview reads the
  // canonical stored rows (profile → every player's career rows; match
  // → the NEWEST READY MATCH's per-player rows, the match named in the
  // panel) and shows the no-execution Compile as provenance beside a
  // plain state indicator — no `ms`, because it timed nothing. A dirty
  // or unsaved draft is authoring state with NO rows: it stays an
  // on-demand calculation through PreviewMetric (timing included — it
  // genuinely computed) under the draft's own statement.
  async function runPreview(target) {
    previewOpen = true;
    previewError = '';
    const id = target ? target.id : form.id;
    const expr = target ? '' : form.expr;
    if (!target && !expr.trim()) {
      preview = null;
      previewKey = null;
      previewError = 'Enter an expression to preview.';
      return;
    }
    const adhoc = !target && (dirty || form.id === 0);
    await doPreview({
      id,
      expr: adhoc ? expr : '',
      adhoc,
      scope: target ? target.scope || 'match' : form.scope,
      format: target ? target.format || '' : form.format,
    });
  }

  // doPreview runs one preview leg (shared by the button, the row play
  // and the metric-done reload below).
  async function doPreview(spec) {
    previewBusy = true;
    previewAdhoc = spec.adhoc;
    try {
      if (spec.adhoc) {
        const pv = await previewMetric(spec.id, spec.expr, PREVIEW_LIMIT);
        preview = {
          rows: (pv && pv.rows) || [],
          format: spec.format,
          ms: pv?.ms ?? null,
          truncated: pv ? !!pv.truncated : false,
        };
        previewKey = null;
      } else {
        preview = await storedPreview(spec.id, spec.scope, spec.format);
        previewKey = { id: spec.id, scope: spec.scope };
      }
    } catch (e) {
      preview = null;
      previewKey = null;
      previewError = errText(e);
    } finally {
      previewBusy = false;
    }
  }

  // reloadPreview re-reads a clean-saved preview after spectra:metric-
  // done replaced its rows (the read cache already flushed through
  // services' listener). Ad-hoc previews are never reloaded — they
  // calculated once, on demand.
  function reloadPreview() {
    if (!previewKey || previewBusy || !preview) return;
    void doPreview({
      id: previewKey.id,
      expr: '',
      adhoc: false,
      scope: previewKey.scope,
      format: preview.format,
    });
  }

  // storedPreview is the SAVED-form read: rows from the canonical read
  // (never calculated). Metrics are raw SQL, so there is no compile step to show.
  async function storedPreview(id, scope, format) {
    if (scope === 'profile') {
      const [values, names] = await Promise.all([getMetricValuesForPlayer('', [id]), playerNameMap()]);
      return { rows: toPreviewRows(values, names), format, scope };
    }
    const match = await newestReadyMatch();
    if (!match) return { rows: [], format, scope, match: null };
    if (scope === 'map') {
      // A map-scoped metric reads the newest ready match's map (one value per official map).
      const [values, names] = await Promise.all([getMetricValuesForMap(match.map, [id]), playerNameMap()]);
      return { rows: toPreviewRows(values, names), format, scope, match };
    }
    const [values, names] = await Promise.all([
      getMetricValuesForMatch(match.id, [id]),
      playerNameMap(),
    ]);
    return { rows: toPreviewRows(values, names), format, scope, match };
  }

  // toPreviewRows shapes stored rows exactly like a preview's (group =
  // the subject key, label = the player's name) so the SAME table
  // renders both — names come from the library-wide player list (one
  // cached read, shared with the profile finder).
  function toPreviewRows(values, names) {
    return (values || []).map((v) => ({
      group: v.subjectKey,
      label: names.get(v.subjectKey) || v.subjectKey,
      value: v.value,
    }));
  }

  async function playerNameMap() {
    const rows = await listPlayers('');
    const m = new Map();
    for (const r of rows || []) if (r.steamId) m.set(r.steamId, r.name || '');
    return m;
  }

  // newestReadyMatch resolves the match-scope saved preview's unit —
  // the NEWEST READY match (design §5), from the same list and
  // ordering Reports' target defaults to (listMatches extracted_at
  // DESC, first ready row), so the two views never disagree about
  // "newest". null = no ready match yet (the panel says so).
  async function newestReadyMatch() {
    const rows = await listMatches('', 'extracted_at', true);
    return (rows || []).find((r) => r.status === 'ready' || r.status === '') || null;
  }

  // The row play control: preview THIS row. Non-builtin rows load into
  // the form first (existing behaviour — the panel then reads that
  // definition); a built-in previews off its STORED id and leaves the
  // form exactly as it was (preview is not edit), so a builtin still
  // previews while the form stays untouched.
</script>
<!-- Escape collapses whichever card is expanded (each key handler checks its own). -->
<svelte:window
  onkeydown={(e) => {
    editorPanel.key(e);
  }}
/>

{#snippet rowMain(m)}
  <!-- Line 1 = the display title, then the doc info icon; line 2 holds
       ONLY chips. The raw metric name is not shown: an empty title falls
       back to the name (the one case it renders). A long title truncates
       with an ellipsis (.bld-row-title-text in style-m3a.css) and the
       full text stays in the tooltip on the title element. -->
  <span class="bld-row-title" title={m.title || m.name}>
    <span class="bld-row-title-text">{m.title || m.name}</span>
    {#if m.doc}
      <span class="m5-ib" title={m.doc}><span class="codicon codicon-info"></span></span>
    {/if}
  </span>
  <span class="bld-row-sub">
    <Chip>{m.format || 'raw'}</Chip>
    <!-- The compute-state surface (design §4/§5): EVERY list item wears
         its state chip through StatusChip — processing quantifies with
         the live k/N feed, failed carries the engine error as its
         tooltip. Absent until the state read lands (a chip is never
         guessed). -->
    {#if chipStateOf(m.id)}
      <StatusChip
        status={chipStateOf(m.id)}
        title={chipTitleOf(m.id)}
        progress={metricProgressFrac(metricProgress, m.id)}
        stage={metricProgressStage(metricProgress, m.id)}
      />
    {:else if stateOf(m.id) === FAILED}
      <span title={chipTitleOf(m.id)}><PendingDot tone={FAILED} /></span>
    {/if}
    {#if m.origin === 'builtin'}
      <Chip tone="accent">{S.common.chipBuiltin}</Chip>
    {:else if m.origin === 'plugin'}
      <Chip tone="plugin">{S.common.chipPlugin}</Chip>
      {#if disabledPlugins.has(m.pluginId)}
        <Chip tone="bad">{S.common.chipPluginDisabled}</Chip>
      {/if}
    {/if}
    <!-- An edited built-in wears the Edited chip in the list too (owner
         ruling 50): the service sets Edited only on a builtin whose
         override is in place, and the chip goes when it is restored. -->
    {#if m.edited}
      <Chip title={S.common.chipEditedTitle}>{S.common.chipEdited}</Chip>
    {/if}
  </span>
{/snippet}

{#snippet metricRow(m)}
  <div class="bld-row" class:active={form.id === m.id} data-metric-name={m.name}>
    <!-- Every stored row loads into the editor: a user row edits, a
         plugin row forks, a BUILT-IN loads read-only (Save disabled —
         owner wave, so the user can read how it is written). The switch
         turns any row on or off; delete stays user-only. -->
    <button class="bld-row-main" onclick={() => editMetric(m)}>{@render rowMain(m)}</button>
    <span class="bld-row-acts">
      <ToggleSwitch
        checked={m.enabled}
        disabled={sweepRunning || toggleBlockOf(m) !== ''}
        label={S.fill(S.builder.toggleAria, { name: m.name })}
        title={toggleTitleOf(m)}
        onchange={(on) => toggleMetric(m, on)}
      />
      <!-- Delete is the user-row control: built-ins are guarded
           server-side (SaveMetric/DeleteMetric) and plugins are the
           loader's territory, so neither ever shows one. The trash
           glyph is the ONE app-wide destructive glyph (w19 23b — it
           used to be the ✕, which reads "dismiss"). -->
      {#if m.origin === 'user'}
        <button
          class="btn small ghost"
          title={S.builder.deleteMetric}
          aria-label={S.fill(S.builder.deleteAria, { name: m.name })}
          onclick={() => removeMetric(m)}><span class="codicon codicon-trash"></span></button
        >
      {/if}
    </span>
  </div>
{/snippet}

<div class="view bld-view">
  <header class="view-header">
    <h1>{S.builder.heading}</h1>
    <p class="muted bld-head-note">
      {S.builder.headNoteScopes}
    </p>
    <!-- Metric-language help: the shared header `?` (HelpButton.svelte
         — the ONE spelling of this idiom) opened AT the metric-language
         section (openDocs prop — no navigation, the Builder stays
         mounted behind the sheet). The global .spacer inside
         .view-header right-aligns it (every view header does the same).
         Not a route: no hash change, no active treatment. Builder is
         the one caller that names its target — the label says which
         section opens; the view headers share the common copy. -->
    <div class="spacer"></div>
    <HelpButton section="metric-language" {openDocs} label={S.builder.metricLanguageHelp} />
  </header>

  {#if listError}
    <p class="error" role="alert">
      {listError}
      <button class="btn small" onclick={loadLists}>{S.builder.retry}</button>
    </p>
  {/if}
  {#if saveError}
    <p class="error" role="alert">{saveError}</p>
  {/if}

  <div class="bld-grid">
    <section class="panel bld-list" use:fillHeight>
      <div class="row-between">
        <h2>{S.builder.metricsHeading}</h2>
        <div class="toolbar">
          <button
            class="btn small"
            onclick={() => (runningOpen = true)}
            title={S.builder.runningTitle}
            ><span class="codicon codicon-pulse"></span> {S.builder.runningLabel}</button
          >
          <button class="btn small" onclick={applyNewMetric}
            ><span class="codicon codicon-add"></span> {S.builder.newLabel}</button
          >
        </div>
      </div>
      <!-- ONE multi-select for every list filter (owner ruling:
           "probably just a multi-select is good enough") — it replaces
           the three toggle-button lines: a trigger opens ONE checkbox
           panel with two labelled groups (Origin / Type) over the SAME viewstate booleans and the SAME debounced
           list read below — all four SERVER-side. The FilterBar
           vein — the control commits, the parent owns the filter state,
           the debounced refetch follows — without reusing FilterBar
           itself (that is the landmark feed's conditional-fields
           panel). Dismissal is the canonical Popover's (Escape /
           outside pointerdown); focus returns to the trigger on Escape
           only. -->
      <div class="bld-search-row">
        <!-- Server-side search: the debounced query reaches the store
             (LIKE over name/title) and restarts the window at cursor 0. -->
        <input
    class="input bld-search"
        type="search"
        aria-label={S.builder.searchAria}
        placeholder={S.builder.searchPlaceholder}
        bind:value={query}
      />
        <span class="bld-filter-host" bind:this={filterAnchor}>
          <button
            class="btn small bld-filter-btn"
            class:multi-open={filterOpen}
            bind:this={filterTrigger}
            aria-haspopup="true"
            aria-expanded={filterOpen}
            aria-controls={filterOpen ? 'bld-filter-pop' : null}
            aria-label={S.builder.filtersLabel}
            title={S.builder.filtersTitle}
            onclick={() => (filterOpen = !filterOpen)}
          >
            <span class="codicon codicon-filter" aria-hidden="true"></span>
            <span class="codicon codicon-chevron-{filterOpen ? 'up' : 'down'}" aria-hidden="true"></span>
          </button>
          <Popover
            open={filterOpen}
            anchor={filterAnchor}
            onClose={closeFilters}
            onOutside={closeFiltersOutside}
          >
            <div
              class="bld-filter-pop"
              id="bld-filter-pop"
              role="group"
              aria-label={S.builder.metricFiltersAria}
            >
              <div class="bld-filter-group" role="group" aria-label={S.builder.originLabel}>
                <span class="filt-lab">{S.builder.originLabel}</span>
                <label class="filt-check"
                  ><input
                    type="checkbox"
                    checked={builtin}
                    onchange={(e) => (builtin = e.currentTarget.checked)}
                  /> {S.builder.filterBuiltIn}</label
                >
                <label class="filt-check"
                  ><input
                    type="checkbox"
                    checked={custom}
                    onchange={(e) => (custom = e.currentTarget.checked)}
                  /> {S.builder.filterCustom}</label
                >
                <label class="filt-check"
                  ><input
                    type="checkbox"
                    checked={plugin}
                    onchange={(e) => (plugin = e.currentTarget.checked)}
                  /> {S.builder.filterPlugin}</label
                >
              </div>
              <!-- Type = the metric's format (the canonical format
                   vocabulary, lib/metricformats.js): every
                   option its own checkbox, ALL seven checked by default
                   (the owner's six-box ruling extended by Identity,
                   metrics Phase 7 2026-11-18) — only Built-in starts off — so
                   the first render carries format '' (no predicate). -->
              <div class="bld-filter-group" role="group" aria-label={S.builder.typeLabel}>
                <span class="filt-lab">{S.builder.typeLabel}</span>
                <label class="filt-check"
                  ><input
                    type="checkbox"
                    checked={formatAuto}
                    onchange={(e) => (formatAuto = e.currentTarget.checked)}
                  /> {S.builder.filterAuto}</label
                >
                <label class="filt-check"
                  ><input
                    type="checkbox"
                    checked={formatInt}
                    onchange={(e) => (formatInt = e.currentTarget.checked)}
                  /> {S.builder.filterInt}</label
                >
                <label class="filt-check"
                  ><input
                    type="checkbox"
                    checked={formatFloat1}
                    onchange={(e) => (formatFloat1 = e.currentTarget.checked)}
                  /> {S.builder.filterFloat1}</label
                >
                <label class="filt-check"
                  ><input
                    type="checkbox"
                    checked={formatFloat2}
                    onchange={(e) => (formatFloat2 = e.currentTarget.checked)}
                  /> {S.builder.filterFloat2}</label
                >
                <label class="filt-check"
                  ><input
                    type="checkbox"
                    checked={formatPercent}
                    onchange={(e) => (formatPercent = e.currentTarget.checked)}
                  /> {S.builder.filterPercent}</label
                >
                <label class="filt-check"
                  ><input
                    type="checkbox"
                    checked={formatCurrency}
                    onchange={(e) => (formatCurrency = e.currentTarget.checked)}
                  /> {S.builder.filterCurrency}</label>
                <label class="filt-check"
                  ><input
                    type="checkbox"
                    checked={formatIdentity}
                    onchange={(e) => (formatIdentity = e.currentTarget.checked)}
                  /> {S.builder.filterIdentity}</label>
              </div>
            </div>
          </Popover>
        </span>
      </div>
      <LoadBox tag="div" class="bld-list-body" busy={load.busy && listReady} key={load.key} name="view:builder">
      {#if !listReady && metrics.length === 0}
        <!-- The first page is in flight: the frame is drawn, the rows fill in over these skeleton rows. -->
        <div class="bld-rows" aria-hidden="true">
          {#each [0, 1, 2, 3, 4, 5] as r (r)}
            <div class="bld-skel-row"><span class="lib-skel-bar"></span></div>
          {/each}
        </div>
      {:else if metrics.length === 0 && !listError}
        {#if metrics.length === 0 && appliedQuery}
          <p class="muted" role="status">{S.fill(S.builder.noMetricsMatch, { q: appliedQuery })}</p>
        {:else}
          <!-- Empty: either a server-side filter group narrowed the
               window to nothing (an empty My-metrics side, both origin
               options off, Match+Profile off, every Type box off) or the
               filter hid every fetched row — legal, and said so here
               instead of leaving a blank panel. The gate is the FILTERED
               count (metrics), so a fully filtered list shows this copy
               instead of rendering blank. -->
          <p class="muted" role="status">{S.builder.noMetricsToShow}</p>
        {/if}
      {:else}
        <!-- The list BODY is the view's one scroll region (N1): the
             panel header, the search box and the Filters trigger stay
             put above it (the filter popover is anchored to that
             trigger, so it must never scroll away), while the rows and
             the Load-more footer ride the height-capped scroller
             (.bld-rows in style-m3a.css — the .sql-side calc idiom). -->
        <div class="bld-rows">
          <!-- One header per contiguous origin run (runs above): a window
               boundary inside a group never repeats the header. -->
          {#each runs as run (run.origin + ':' + run.rows[0].id)}
            <div class="bld-group">
              <h3>{GROUP_LABEL[run.origin] || run.origin}</h3>
              {#each run.rows as m (m.id)}
                {@render metricRow(m)}
              {/each}
            </div>
          {/each}
          {#if hasNext}
            <div class="row-between">
              <span class="muted" role="status">{S.fill(S.builder.showingMetrics, { n: metrics.length })}</span>
              <button class="btn" disabled={loadingMore} onclick={loadMore}>
                {loadingMore ? S.builder.loadingMore : S.builder.loadMore}
              </button>
            </div>
          {/if}
        </div>
      {/if}
      </LoadBox>
    </section>

    <div class="bld-right" use:fillHeight>
      <section class="panel bld-editor" class:editor-expanded={editorPanel.on}>
        <div class="row-between">
          <h2>{form.id ? S.builder.editMetric : S.builder.newMetric}</h2>
          <!-- The header's right slot holds the compact state chip FIRST
               (w19 item 2), then the read-only chip — every state word
               but processing renders here, top-right, left of the
               built-in/plugin chip (processing keeps its BLOCK form
               below: PRODUCT.md "Progress presentation" — never both,
               one progress widget). -->
          <div class="toolbar">
            {#if form.id > 0 && chipStateOf(form.id)}
              <StatusChip
                status={chipStateOf(form.id)}
                title={chipTitleOf(form.id)}
              />
            {:else if form.id > 0 && stateOf(form.id) === FAILED}
              <span title={chipTitleOf(form.id)}><PendingDot tone={FAILED} /></span>
            {/if}
            {#if builtinLoaded}
              <!-- A built-in edits in place (owner ruling 44): the chip names
                   it in the user's words, and an edit shows beside it. -->
              <Chip tone="accent" title={S.builder.builtinEditNote}>{S.common.chipBuiltin}</Chip>
              {#if form.edited}
                <Chip title={S.common.chipEditedTitle}>{S.common.chipEdited}</Chip>
              {/if}
            {:else if readOnly}
              <!-- Plugin rows: immutable through Save — saving stores a
                   copy of this definition as your own metric. -->
              <Chip tone="accent" title={S.builder.pluginImmutable}>{S.common.chipReadOnly}</Chip>
            {/if}
            <!-- The expand toggle belongs to the card: the whole editor
                 (fields and expression) takes the window, not just the source. -->
            <button
              type="button"
              class="btn small card-expand"
              aria-label={editorPanel.on ? S.common.collapseEditor : S.common.expandEditor}
              title={editorPanel.on ? S.common.collapseEditor : S.common.expandEditor}
              aria-expanded={editorPanel.on}
              onclick={editorPanel.toggle}
            >
              <span class="codicon codicon-{editorPanel.on ? 'screen-normal' : 'screen-full'}"></span>
            </button>
          </div>
        </div>

        <!-- The editor card's compute state (design §4): processing is
             the BLOCK form — centered indicator with the honest k/N
             underneath (PRODUCT.md "Progress presentation": outside a
             table cell). Every OTHER state is the compact chip in the
             header above (w19 item 2) — never both: one progress
             widget. -->
        {#if form.id > 0 && stateOf(form.id) === 'processing'}
          <div class="bld-card-prog">
            <StatusChip
              block
              progress={metricProgressFrac(metricProgress, form.id)}
              detail={computeDetail(form.id)}
            />
          </div>
        {/if}

        <!-- Fixed rows (owner rulings): row 1 = Name / Title / Short
             name, row 2 = Format with Direction stacked under it (both
             small, left) beside Doc (the rest of the row, spanning BOTH
             of those rows) — the grid below is six columns, so the DOM
             order IS the row order. Expression takes the full-width row
             under them and the rest of the card's height. -->
        <div class="bld-fields">
          <!-- readonly, never disabled, on the text fields (owner wave):
               a built-in's contents stay selectable and copyable while
               backspace/delete/caret editing are blocked — WebKit greys
               a disabled input out and forbids selection, which is
               exactly what the owner ruled out. The selects take
               disabled instead: a dropdown is not a copy surface. -->
          <div class="bld-field">
            <label class="field-label" for="bld-name">{S.builder.fieldName}</label>
            <input
              id="bld-name"
              class="input mono"
              bind:value={form.name}
              placeholder={S.builder.namePlaceholder}
              readonly={builtinLoaded}
            />
          </div>
          <div class="bld-field">
            <label class="field-label" for="bld-title">{S.builder.fieldTitle}</label>
            <input
              id="bld-title"
              class="input"
              bind:value={form.title}
              placeholder={S.builder.titlePlaceholder}
              readonly={builtinLoaded}
            />
          </div>
          <div class="bld-field">
            <label class="field-label" for="bld-short">{S.builder.fieldShortName}</label>
            <input
              id="bld-short"
              class="input"
              maxlength="30"
              bind:value={form.shortName}
              placeholder={S.builder.shortNamePlaceholder}
              readonly={builtinLoaded}
            />
          </div>
          <div class="bld-field">
            <label class="field-label" for="bld-format">{S.builder.fieldFormat}</label>
            <!-- The vocabulary renders from THE canonical list
                 (lib/metricformats.js — same order and tokens as the
                 Type filter's options; auto's value is the '' format)
                 minus its FILTER-ONLY members — except one the loaded
                 definition already carries, which renders so a read-only
                 identity built-in shows its own format (editorFormats). -->
            <select id="bld-format" class="input" bind:value={form.format} disabled={builtinLoaded}>
              {#each editorFormats as f (f.token)}
                <option value={f.value}>{f.token}</option>
              {/each}
            </select>
          </div>
          <!-- Direction: the catalog's side a larger value favours — the
               tables that mark the best value read it. The three words are
               the whole vocabulary; a built-in keeps the side it ships with,
               so its select is disabled like Format's. -->
          <div class="bld-field dir">
            <label class="field-label" for="bld-direction">{S.builder.fieldDirection}</label>
            <select id="bld-direction" class="input" bind:value={form.direction} disabled={builtinLoaded} title={S.builder.directionHint}>
              <option value="neutral">{S.builder.dirNeutral}</option>
              <option value="higher">{S.builder.dirHigher}</option>
              <option value="lower">{S.builder.dirLower}</option>
            </select>
          </div>
          <div class="bld-field doc">
            <label class="field-label" for="bld-doc">{S.builder.fieldDoc}</label>
            <textarea
              id="bld-doc"
              class="input"
              rows="3"
              bind:value={form.doc}
              placeholder={S.builder.docPlaceholder}
              readonly={builtinLoaded}
            ></textarea>
          </div>
          <div class="bld-field wide">
            <label class="field-label" for="bld-expr">{S.builder.fieldExpression}</label>
            <SourceEditor
              id="bld-expr"
              cls="bld-expr"
              language="sql"
              rows={4}
              expandable={false}
              fill
              ariaLabel={S.builder.fieldExpression}
              placeholder={EXAMPLE}
              bind:value={form.expr}
              completions={builderCompletions}
            />
          </div>
        </div>

        <!-- ONE actions line (N6): the expression validity indicator and
             the hint + Save cluster share a single row — the left
             slot ALWAYS renders (empty while the check is idle) so the
             right cluster sits flush right in every state, and there is
             exactly ONE validity indicator (the block below moved here
             from under the Expression textarea — never a second one; the
             short-name length error stays up in saveError with the other
             save guards, so this slot is expression-only). The row's
             DESTRUCTIVE action leads it (w19 item 23): the editor delete
             sits at the line's left edge while the positive actions
             (hint, Save) stay right — USER metrics only, the list
             row's criterion (built-ins are guarded server-side, plugins
             are the loader's territory), and it routes through the SAME
             removeMetric path, so the delete-blocked-while-referenced
             error still surfaces through saveError unchanged. The
             validity slot is also the row's FLEXIBLE item (w19 23d —
             the .bld-valid rule): a long error ellipsizes inside it
             instead of pushing the cluster to a second line, with the
             full text on the message's title. -->
        <div class="row-between bld-actions">
          {#if builtinLoaded && form.edited}
            <button class="btn" onclick={restoreBuiltin} title={S.builder.restoreTitle}
              >{S.builder.restoreDefault}</button
            >
          {/if}
          {#if form.id > 0 && form.origin === 'user'}
            <button
              class="btn danger"
              title={S.builder.deleteMetric}
              aria-label={S.fill(S.builder.deleteAria, { name: form.name })}
              onclick={() => removeMetric(form)}
            >
              <span class="codicon codicon-trash"></span>
            </button>
          {/if}
          <!-- Copy leads the validity slot (the destructive group's
               rightmost control, bottom-left of the editor): a SAVED
               metric of any origin but built-in — a built-in is edited in
               place (owner ruling 43). -->
          {#if form.id > 0 && !builtinLoaded}
            <button
              class="btn"
              title={S.builder.copyTitle}
              aria-label={S.fill(S.builder.copyAria, { name: form.name })}
              disabled={copying}
              onclick={copyMetric}
            >
              {S.builder.copyMetric}
            </button>
          {/if}
          <span class="bld-valid">
            {#if exprCheck.state === 'pending'}
              <span class="validity muted">{S.builder.exprChecking}</span>
            {:else if exprCheck.state === 'valid'}
              <span class="validity ok"><span class="codicon codicon-check"></span> {S.builder.exprValid}</span>
            {:else if exprCheck.state === 'error'}
              <!-- w19 23d: the full line rides the title — the slot
                   ellipsizes a long error in place. -->
              <span class="validity bad" title={exprErrorText}>
                <span class="codicon codicon-error"></span> {exprErrorText}
              </span>
            {/if}
          </span>
          <span class="toolbar">
            <button class="btn" onclick={() => runPreview()} disabled={previewBusy}>
              <span class="codicon codicon-play"></span>
              {previewBusy ? S.builder.running : S.builder.preview}
            </button>
            <button
              class="btn primary"
              onclick={save}
              disabled={saveDisabled}
            >
              <span class="codicon codicon-save"></span>
              {saving
                ? S.builder.saving
                : (builtinLoaded ? form.edited : form.id) && !dirty
                  ? S.builder.saved
                  : S.builder.saveMetric}
            </button>
          </span>
        </div>
      </section>

      <PreviewOverlay open={previewOpen} title={S.builder.previewHeading} onClose={() => (previewOpen = false)}>
        {#snippet chips()}
          {#if preview && !previewAdhoc && previewKey && chipStateOf(previewKey.id)}
          <StatusChip
            status={chipStateOf(previewKey.id)}
            title={chipTitleOf(previewKey.id)}
            progress={metricProgressFrac(metricProgress, previewKey.id)}
            stage={metricProgressStage(metricProgress, previewKey.id)}
          />
          {:else if preview && !previewAdhoc && previewKey && stateOf(previewKey.id) === FAILED}
          <span title={chipTitleOf(previewKey.id)}><PendingDot tone={FAILED} /></span>
          {:else if preview && !previewAdhoc && previewKey && stateOf(previewKey.id) === BEHIND}
          <!-- Owner ruling 10: the preview toolbar is the ONE site that shows
               `behind` — the metric vocabulary's pending dot, never a StatusChip
               word (the list rows and the editor card stay marker-less, at
               CHIPLESS_STATES above). Known imprecision, deliberate: the word
               comes from the LIBRARY-wide compute state (GetMetricComputeState)
               while the preview's unit is the newest ready match
               (newestReadyMatch), so a metric fresh library-wide yet behind for
               that one match reads current here, and the reverse. -->
          <span title={S.builtins.stateOutOfDate}><PendingDot /></span>
          {/if}
          <!-- Timing is provenance ONLY for an ad-hoc run (it genuinely
             computed — design §5). A clean-saved preview shows the
             STATE instead: it read stored rows and timed nothing. -->
          {#if preview && previewAdhoc && preview.ms != null}
          <Chip>{preview.ms} ms</Chip>
          {/if}
          {#if preview && preview.truncated}
          <Chip>{S.builder.previewTruncated}</Chip>
          {/if}
        {/snippet}
    {#if previewError}
      <p class="error" role="alert">{previewError}</p>
    {:else if preview}
      {#if !previewAdhoc}
        <!-- Which unit the stored rows came from (design §5: the
             match is stated in the panel; profile reads every
             player's career rows). -->
        <p class="muted bld-note">
          {S.builder.storedValuesLabel}
          {#if preview.scope === 'profile'}
            {S.builder.storedProfileScope}
          {:else if preview.scope === 'map'}
            {S.builder.storedMapScope}{preview.match ? preview.match.map : ''}
          {:else if preview.match}
            {S.builder.storedMatchScope}{preview.match.id}{preview.match.map
              ? ` (${preview.match.map})`
              : ''}
          {:else}
            {S.builder.storedNoMatch}
          {/if}
        </p>
      {/if}
      {#if preview.rows.length === 0}
        <p class="muted" role="status">
          {previewAdhoc ? S.builder.noGroups : S.builder.noStoredValues}
        </p>
      {:else}
        <DataTable>
          {#snippet thead()}
            <tr>
              <SortTh
                label={S.builder.colGroup}
                active={previewSortKey === 'group'}
                desc={previewSortDesc}
                onclick={() => togglePreviewSort('group')}
              />
              <SortTh
                label={S.builder.colLabel}
                active={previewSortKey === 'label'}
                desc={previewSortDesc}
                onclick={() => togglePreviewSort('label')}
              />
              <SortTh
                label={S.builder.colValue}
                cls="num"
                active={previewSortKey === 'value'}
                desc={previewSortDesc}
                onclick={() => togglePreviewSort('value')}
              />
            </tr>
          {/snippet}
          {#snippet tbody()}
            {#each sortedPreviewRows as r, i (i)}
              <tr
                class:bld-missing={r.value == null}
                class:bld-egroup={!r.group}
                title={r.value == null ? S.builder.noDataBehind : ''}
              >
                <td class="mono">{r.group || '—'}</td>
                <td>
                  <!-- A player grouping carries the Steam id in r.group
                       (ProfileLink's own isSteam guard makes that a
                       link); every other grouping — side, weapon, … —
                       stays plain text. -->
                  <ProfileLink steam={r.group} name={r.label || '—'} {nav} />
                </td>
                <td class="num">{fmtMetric(r.value, previewFormat, r.valueKey, () => r.label)}</td>
              </tr>
            {/each}
          {/snippet}
        </DataTable>
      {/if}
    {:else}
      <p class="muted" role="status">
        {S.builder.noPreviewYetLead} <span class="codicon codicon-play"></span> {S.builder.noPreviewYetTail}
      </p>
    {/if}
      </PreviewOverlay>
    </div>
  </div>

  <RunningMetricsDialog open={runningOpen} onClose={() => (runningOpen = false)} />
  <ConfirmDialog bind:this={confirmDlg} />
</div>
