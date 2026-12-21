<script>
  // Analysis primitives — the power-user folder's entry for the
  // analysis-side editors (owner ruling: the tab is called "Analysis
  // primitives", a folder entry with two sub-tabs, not a rail-level
  // tab). This view is the container:
  //
  //   Zones           the zone set editor (views/ZoneSetEditor.svelte),
  //                   mounted here as a child — its route, ?map and ?set
  //                   are unchanged.
  //   Analysis rules  the rules panel extracted from Settings (owner
  //                   ruling: Analysis rules leaves Settings entirely) —
  //                   the trade window, the trade-opportunity distance
  //                   and the four loadout threshold cards. There is no
  //                   expression builder in it; the editor it hosts is
  //                   the loadout dialog.
  //
  // Sub-tab state is DURABLE NAVIGATION STATE, so it lives in the route
  // query (AGENTS "State placement"; the PlayerProfile `?tab=` shape):
  // `#/zones?tab=rules`. The route NAME stays `zones` — no legacy
  // redirect (router.js legacyTabRedirect precedent), so warm.js's
  // 'zones' entry and the router pins hold — and ?map/?set keep working
  // beside it. Absent `?tab=` shows Zones, which keeps today's URLs
  // behaving exactly as before; an unknown `?tab=` value falls back to
  // Zones too (the PlayerProfile pattern): the URL is never rejected and
  // the view never renders an empty screen.
  import { onMount, onDestroy } from 'svelte';
  import * as S from '../strings/index.js';
  import { buildHash } from '../router.js';
  import {
    TRADE_WINDOW_S,
    TRADE_OPP_DISTANCE,
    UTIL_BLIND_FLOOR_MS,
    UTIL_BLIND_CAP_MS,
    AIM_ENGAGE_WINDOW_MS,
    AIM_SHOT_CONE_DEG,
    AIM_TTK_KILL_GRACE_MS,
    BURST_GAP_MS,
    BURST_MIN_SHOTS,
    AIM_ENGAGE_WINDOW_MAX_MS,
    AIM_SHOT_CONE_MAX_DEG,
    AIM_TTK_KILL_GRACE_MAX_MS,
    BURST_GAP_MAX_MS,
    BURST_MIN_SHOTS_MIN,
    BURST_MIN_SHOTS_MAX,
    TRADE_WINDOW_MIN_S,
    TRADE_WINDOW_MAX_S,
    VIS_GRID_N,
    VIS_GRID_N_MIN,
    VIS_GRID_N_MAX,
    VIS_REQUIRED,
    VIS_MIN_TICKS,
    VIS_GAP_TICKS,
    VIS_MAX_DISTANCE,
  } from '../thresholds.generated.js';
  import HelpButton from '../components/HelpButton.svelte';
  import Popover from '../components/Popover.svelte';
  import LoadBox from '../components/LoadBox.svelte';
  import LoadoutEditor from '../components/LoadoutEditor.svelte';
  import ZoneSetEditor from './ZoneSetEditor.svelte';
  import { createLoadState } from '../loadstate.svelte.js';
  // The staged-rule edits are view-local working state (AGENTS "State
  // placement"): the process-scoped registry keeps an accepted-but-
  // uncommitted loadout across navigation, so returning to the view
  // still shows its Unsaved chip — never the URL, never web storage,
  // and never a silent write (Save rules is the only commit).
  import { seed, remember } from '../viewstate.svelte.js';
  import { catalogMap, loadoutLines, loadoutValue, TEAM_SIZE } from '../loadoutdefs.js';
  import { iconURL } from '../replay/icons.js';
  import {
    getAnalysisConfig,
    setAnalysisConfig,
    getEquipmentCatalog,
    getIconManifest,
    onAssetsChanged,
    recomputeAll,
    errText,
  } from '../services.js';

  let { nav = () => {}, openDocs = () => {}, query = {} } = $props();

  // --- The sub-tabs (route query) ------------------------------------------
  const SUBTABS = [
    { id: 'zones', label: S.analysisrules.zonesTab },
    { id: 'rules', label: S.analysisrules.rulesTab },
  ];
  const DEFAULT_TAB = 'zones';
  const tab = $derived(SUBTABS.some((t) => t.id === query?.tab) ? query.tab : DEFAULT_TAB);
  function setTab(id) {
    // Writes the tab back into the route query, keeping ?map/?set (and
    // every other query key) exactly as they were. No confirmation here:
    // the switch HIDES the inactive sub-tab instead of destroying it (see
    // the panes below), so nothing of either one is lost and there is
    // nothing to ask about.
    nav(buildHash('/zones', { ...(query || {}), tab: id }));
  }
  // The strip's keyboard: the arrow keys (and Home/End) move between the
  // tabs and select, with the roving tabindex the markup carries — the
  // handler the SubTabs strip this element replaced had, so switching the
  // ELEMENT never changed the keyboard contract (without it the roving
  // tabindex would strand the unselected tab one Tab-stop away).
  function stripKey(e, i) {
    const last = SUBTABS.length - 1;
    let next = null;
    if (e.key === 'ArrowRight') next = i >= last ? 0 : i + 1;
    else if (e.key === 'ArrowLeft') next = i <= 0 ? last : i - 1;
    else if (e.key === 'Home') next = 0;
    else if (e.key === 'End') next = last;
    if (next === null) return;
    e.preventDefault();
    setTab(SUBTABS[next].id);
    e.currentTarget.parentElement?.children[next]?.focus();
  }

  // Analysis rules (the Analysis rules sub-tab: classification + trade
  // window configurable here; the save's `changed` flag says whether
  // anything moved).
  // The buy thresholds are no longer two money fields: they are the FOUR
  // side-specific loadout definitions (T/CT × force/full) the backend
  // derives its dollar values from (getAnalysisConfig's `loadouts` +
  // `values`), edited in LoadoutEditor and shown on the four lo- cards.
  let cfg = $state({
    tradeWindowS: TRADE_WINDOW_S,
    tradeOppDistance: TRADE_OPP_DISTANCE,
    blindFloorMS: UTIL_BLIND_FLOOR_MS,
    aimEngageWindowMS: AIM_ENGAGE_WINDOW_MS,
    aimShotConeDeg: AIM_SHOT_CONE_DEG,
    aimTTKGraceMS: AIM_TTK_KILL_GRACE_MS,
    burstGapMS: BURST_GAP_MS,
    burstMinShots: BURST_MIN_SHOTS,
    visGridN: VIS_GRID_N,
    visRequired: VIS_REQUIRED,
    visMinTicks: VIS_MIN_TICKS,
    visGapTicks: VIS_GAP_TICKS,
    visMaxDistance: VIS_MAX_DISTANCE,
    loadouts: null, // {force:{t,ct}, full:{t,ct}} — Item = {id, qty}
    values: null, // derived: {force:{t,ct}, full:{t,ct}, teamForce, teamFull}
    pricesAvailable: false,
  });
  let cfgError = $state('');
  let cfgMsg = $state('');
  const cfgState = createLoadState();

  // Pristine tracking (save-UX honesty): cfgPristine snapshots the
  // editable fields as a save would submit them (Number(...) || 0 — the
  // exact payload saveCfg sends), set on load and re-set after every
  // successful save. tradeDirty is that comparison, so the scalar fields
  // never re-arm Save on their own. The loadout definitions are NOT in
  // the snapshot: the editor's Accept stages them in stagedLoadouts
  // (below) and Save rules is the one commit, so they are never pending
  // in cfg. Bump semantics stay server-side (SetAnalysisConfig no-ops an
  // identical save); this only reports them.
  const CFG_FIELDS = [
    'tradeWindowS',
    'tradeOppDistance',
    'blindFloorMS',
    'aimEngageWindowMS',
    'aimShotConeDeg',
    'aimTTKGraceMS',
    'burstGapMS',
    'burstMinShots',
    'visGridN',
    'visRequired',
    'visMinTicks',
    'visGapTicks',
    'visMaxDistance',
  ];
  let cfgPristine = $state(null);
  // A trade value is a number or nothing: a blank or non-numeric field is NaN, is never sent as 0,
  // and blocks Save. A typed 0 is a real 0 (the server judges it).
  const tradeNum = (x) => (x == null || String(x).trim() === '' ? NaN : Number(x));
  // The bounds are the registry's (thresholds TRADE_WINDOW_MIN_S..TRADE_WINDOW_MAX_S,
  // distance >= 0, the blind floor 0..the game's blind cap); SetAnalysisConfig enforces
  // the same bounds (models.MinTradeWindowS reads the registry too).
  const CFG_RANGE = {
    tradeWindowS: [TRADE_WINDOW_MIN_S, TRADE_WINDOW_MAX_S],
    tradeOppDistance: [0, Infinity],
    blindFloorMS: [0, UTIL_BLIND_CAP_MS],
    aimEngageWindowMS: [0, AIM_ENGAGE_WINDOW_MAX_MS],
    aimShotConeDeg: [0, AIM_SHOT_CONE_MAX_DEG],
    aimTTKGraceMS: [0, AIM_TTK_KILL_GRACE_MAX_MS],
    burstGapMS: [0, BURST_GAP_MAX_MS],
    burstMinShots: [BURST_MIN_SHOTS_MIN, BURST_MIN_SHOTS_MAX],
    visGridN: [VIS_GRID_N_MIN, VIS_GRID_N_MAX],
    visRequired: [1, Infinity],
    visMinTicks: [0, Infinity],
    visGapTicks: [0, Infinity],
    visMaxDistance: [0, Infinity],
  };
  const inRange = (f) => {
    const x = tradeNum(cfg[f]);
    return Number.isFinite(x) && x >= CFG_RANGE[f][0] && x <= CFG_RANGE[f][1];
  };
  const tradeValid = $derived(CFG_FIELDS.every(inRange));
  const tradeDirty = $derived.by(() => {
    if (!cfgPristine) return false;
    return CFG_FIELDS.some((f) => tradeNum(cfg[f]) !== cfgPristine[f]);
  });
  function snapCfg() {
    const s = {};
    for (const f of CFG_FIELDS) s[f] = tradeNum(cfg[f]);
    cfgPristine = s;
  }

  // --- The accept/commit flow for the four loadout definitions ----------
  // (owner brief 2026-12-07). The editor's Accept STAGES: it writes this
  // working copy and touches nothing server-side — no SetAnalysisConfig,
  // no rule bump, no recompute. Save rules (saveCfg) commits EVERY staged
  // definition in the ONE SetAnalysisConfig call it already makes, so N
  // accepts → one commit → one rule bump → one RecomputeAll. The staged
  // copy lives in the viewstate registry (view-local, process-scoped):
  // navigation away keeps it and its Unsaved chip, an app restart drops it
  // (the stored rules simply apply again) — never silently persisted.
  const RULES_STATE_KEY = 'analysis-rules';
  let stagedLoadouts = $state(seed(RULES_STATE_KEY, { loadouts: null }).loadouts);
  $effect(() => remember(RULES_STATE_KEY, { loadouts: stagedLoadouts }));

  // sameItemsJs — staged-vs-stored equality for ONE definition (the same
  // shape models.sameItems pins server-side): same ids, same order, same
  // quantities. An accept that changes nothing leaves the card Saved.
  function sameItemsJs(a, b) {
    const x = a || [];
    const y = b || [];
    if (x.length !== y.length) return false;
    return x.every(
      (it, i) => !!it && !!y[i] && it.id === y[i].id && (Number(it.qty) || 0) === (Number(y[i].qty) || 0),
    );
  }

  // stagedOf is one definition's staged items, or null when nothing is
  // staged for that slot (the card then reads the stored definition).
  function stagedOf(kind, side) {
    const half = stagedLoadouts && stagedLoadouts[kind];
    return half ? half[side] || null : null;
  }

  // loadoutsNow is what a commit would send: the staged set when anything
  // is staged, else the stored one.
  const loadoutsNow = $derived(stagedLoadouts || cfg.loadouts || null);

  // The four threshold cards (label + where its numbers live) and the
  // editor's open slot. One dialog instance serves all four: it is
  // handed the slot on open, so its reset-per-open effect seeds the
  // draft from that definition.
  const LOADOUT_SLOTS = [
    { kind: 'force', side: 't', label: S.analysisrules.loadoutForceTLabel },
    { kind: 'force', side: 'ct', label: S.analysisrules.loadoutForceCtLabel },
    { kind: 'full', side: 't', label: S.analysisrules.loadoutFullTLabel },
    { kind: 'full', side: 'ct', label: S.analysisrules.loadoutFullCtLabel },
  ];
  let loSlot = $state(null); // {kind, side, label} | null — the open card

  // A slot is unsaved when its staged definition differs from the stored
  // one (an accept that mirrors storage is not a change). Derived after
  // LOADOUT_SLOTS, the one slot list.
  const stagedSlots = $derived.by(() => {
    const out = [];
    if (!stagedLoadouts || !cfg.loadouts) return out;
    for (const slot of LOADOUT_SLOTS) {
      const staged = stagedOf(slot.kind, slot.side);
      if (staged && !sameItemsJs(staged, (cfg.loadouts[slot.kind] || {})[slot.side])) {
        out.push(slot.kind + slot.side);
      }
    }
    return out;
  });
  const loadoutsDirty = $derived(stagedSlots.length > 0);
  // Save rules arms on EITHER half: a typed trade value or any accepted
  // loadout. One button commits both.
  const cfgDirty = $derived(tradeDirty || loadoutsDirty);

  // stageSlot reports whether one card carries an uncommitted accept —
  // the chip's saved/unsaved switch.
  function stageSlot(slot) {
    return stagedSlots.includes(slot.kind + slot.side);
  }
  // The editor seeds from the STAGED definition when the card carries an
  // uncommitted accept, else from the stored one.
  const loItems = $derived.by(() => {
    if (!loSlot) return [];
    const staged = stagedOf(loSlot.kind, loSlot.side);
    if (staged) return staged;
    return cfg.loadouts ? (cfg.loadouts[loSlot.kind] || {})[loSlot.side] || [] : [];
  });
  let loCatalog = $state([]);
  function loValue(slot, half) {
    const v = cfg.values;
    if (!v || !cfg.pricesAvailable) return null;
    const t = v[half];
    if (!t) return null;
    const n = t[slot.side];
    return typeof n === 'number' ? n : null;
  }
  // loShownValue is a card's displayed figure: the STORED definition's
  // server-derived value, or — while that card carries a staged accept —
  // the staged items priced client-side from the SAME extracted catalog
  // the editor shows (display-only arithmetic, the backend stays the
  // derivation authority; see loadoutdefs.js). Unknown price → null, the
  // dash, never a fabricated number. The catalog must have arrived or the
  // card keeps the stored figure rather than flashing a dash.
  function loShownValue(slot, half) {
    const staged = stagedOf(slot.kind, slot.side);
    if (!staged || !cfg.pricesAvailable || !loCatalog.length) return loValue(slot, half);
    const per = loadoutValue(staged, catalogMap(loCatalog));
    if (per == null) return null;
    return half === 'force' || half === 'full' ? per : per * TEAM_SIZE;
  }
  function openLoadout(slot) {
    loSlot = slot;
  }
  // acceptLoadout is the editor's Accept: stage the definition on its
  // card and close — no SetAnalysisConfig, no rule bump, no recompute.
  // Save rules (saveCfg) is the commit that persists every staged
  // definition at once. Nothing here is written to the store, so a
  // navigation away can never leave a half-committed rule behind.
  function acceptLoadout(items) {
    const slot = loSlot;
    if (!slot) return;
    const base = stagedLoadouts || cfg.loadouts || {};
    const next = {
      force: { t: [], ct: [], ...(base.force || {}) },
      full: { t: [], ct: [], ...(base.full || {}) },
    };
    next[slot.kind] = { ...(next[slot.kind] || {}), [slot.side]: items };
    const stored = cfg.loadouts || {};
    // An accept that mirrors the stored definitions stages NOTHING — the
    // card stays Saved and Save rules has nothing to apply.
    const unchanged = LOADOUT_SLOTS.every((s) =>
      sameItemsJs((next[s.kind] || {})[s.side], (stored[s.kind] || {})[s.side]),
    );
    stagedLoadouts = unchanged ? null : next;
  }

  // --- The icon manifest behind the four cards' gear icons ------------------
  let iconManifest = $state(null); // IconManifest: the loadout cards' equipment icons
  async function refreshIcons() {
    try {
      iconManifest = await getIconManifest();
    } catch {
      iconManifest = null; // no manifest → the cards fall back to text ids
    }
  }

  // Re-read what CS2 extraction changes: the analysis config's extracted
  // prices and the equipment catalog. The loadout cards, the editor and the
  // catalog are answered from them, and the mount-time answer ("prices not
  // extracted yet") would otherwise stick for the whole visit. Runs on
  // every extraction, from any surface (Settings' Read CS2 data button or
  // the first-run screen); the icon manifest re-reads beside it (below). A
  // pristine form only: an unsaved trade edit is never clobbered. Staged
  // loadout definitions live OUTSIDE cfg (stagedLoadouts), so this cannot
  // touch them either.
  function rereadExtractedPrices() {
    if (tradeDirty) return;
    cfgState
      .track(getAnalysisConfig(), 'cfg', (c) => {
        if (c) cfg = { ...cfg, ...c };
        snapCfg();
      })
      .catch((e) => {
        cfgError = errText(e);
      });
    getEquipmentCatalog()
      .then((rows) => {
        loCatalog = Array.isArray(rows) ? rows : [];
      })
      .catch(() => {
        loCatalog = [];
      });
  }

  // Re-read what CS2 extraction changes: the analysis config's extracted
  // prices, the equipment catalog and the icon manifest, together with the
  // rule panel's own mount-time reads above. The cards, the editor and the
  // catalog are answered from them, and the mount-time answer ("prices not
  // extracted yet") would otherwise stick for the whole visit. Runs on
  // every extraction, from any surface (Settings' Read CS2 data button or
  // the first-run screen). A pristine form only: an unsaved trade edit is
  // never clobbered. Staged loadout definitions live OUTSIDE cfg
  // (stagedLoadouts), so this cannot touch them either.
  const offAssetsChanged = onAssetsChanged(() => {
    rereadExtractedPrices();
    refreshIcons();
  });
  onDestroy(offAssetsChanged);

  onMount(() => {
    cfgState
      .track(getAnalysisConfig(), 'cfg', (c) => {
        // Merge (not replace) so a missing key falls back to the default
        // above instead of binding an empty input that would save 0.
        if (c) cfg = { ...cfg, ...c };
        snapCfg(); // pristine = the loaded rules — Save starts disabled
      })
      .catch((e) => {
        cfgError = errText(e);
      });
    // The equipment catalog behind the four loadout cards' dollar values
    // and the editor's item list. A failed read leaves the catalog empty:
    // the cards then show the setup note instead of numbers (never a
    // guessed price) and the editor offers nothing to add.
    getEquipmentCatalog()
      .then((rows) => {
        loCatalog = Array.isArray(rows) ? rows : [];
      })
      .catch(() => {
        loCatalog = [];
      });
    refreshIcons();
  });

  async function saveCfg() {
    cfgError = '';
    cfgMsg = '';
    if (!tradeValid) return; // Save is disabled and the rules panel names the blank field
    try {
      // THE commit (owner brief 2026-12-07): every accepted loadout plus
      // the two trade values go in ONE SetAnalysisConfig — one fingerprint
      // move for the whole batch, then ONE RecomputeAll below. N accepts
      // and a single accept behave identically.
      const saved = await setAnalysisConfig({
        tradeWindowS: tradeNum(cfg.tradeWindowS),
        tradeOppDistance: tradeNum(cfg.tradeOppDistance),
        blindFloorMS: tradeNum(cfg.blindFloorMS),
        aimEngageWindowMS: tradeNum(cfg.aimEngageWindowMS),
        aimShotConeDeg: tradeNum(cfg.aimShotConeDeg),
        aimTTKGraceMS: tradeNum(cfg.aimTTKGraceMS),
        burstGapMS: tradeNum(cfg.burstGapMS),
        burstMinShots: tradeNum(cfg.burstMinShots),
        visGridN: tradeNum(cfg.visGridN),
        visRequired: tradeNum(cfg.visRequired),
        visMinTicks: tradeNum(cfg.visMinTicks),
        visGapTicks: tradeNum(cfg.visGapTicks),
        visMaxDistance: tradeNum(cfg.visMaxDistance),
        loadouts: loadoutsNow || undefined,
      });
      if (saved) cfg = { ...cfg, ...saved };
      // The staged set is committed with it (or the server judged the
      // rules identical): every card goes back to Saved.
      stagedLoadouts = null;
      // The pristine snapshot follows the save: whatever the form says now
      // IS the stored rules (stored or byte-identical), so Save goes back
      // to disabled until the next edit.
      snapCfg();
      if (saved && saved.changed === false) {
        // Defensive (the pristine gate should already prevent this): the
        // server judged the values identical and stored nothing — say "No
        // changes", never the recompute note that implies a moved rule.
        cfgMsg = S.analysisrules.saveNoChanges;
      } else {
        // Save = recompute: the moved fingerprints send the matches behind
        // the new rules off in the background (RecomputeAll — no manual
        // re-run step). RecomputeAll resolves AT SUBMISSION (services.js),
        // so awaiting it never waits on the compute itself.
        cfgMsg = S.analysisrules.saveRecomputing;
        try {
          await recomputeAll();
        } catch (e) {
          // The rules ARE saved; only the batch kick failed — say so
          // instead of a confirmation for work that never started.
          cfgMsg = '';
          cfgError = errText(e);
        }
      }
    } catch (e) {
      cfgError = errText(e);
    }
  }

  // Field help popovers: one open at a time, keyed by the field's input id.
  // Escape hands focus back to the field's info button; a click outside just closes.
  let infoKey = $state(null);
  const infoAnchors = {};
  function closeInfo(id) {
    infoKey = null;
    document.getElementById(`${id}-info`)?.focus();
  }
  // The always-visible line under each input: its unit, then its accepted range.
  function unitLine(unit, min, max = null) {
    return max == null
      ? S.fill(S.analysisrules.unitRangeFrom, { unit, min })
      : S.fill(S.analysisrules.unitRangeBetween, { unit, min, max });
  }
</script>

{#snippet fieldHead(id, label, text, labelTitle)}
  <div class="ap-field-head" bind:this={infoAnchors[id]}>
    <label class="field-label" for={id} title={labelTitle}>{label}</label>
    <button
      type="button"
      class="btn small ap-info"
      id={`${id}-info`}
      aria-expanded={infoKey === id}
      aria-controls={infoKey === id ? `${id}-pop` : undefined}
      aria-label={S.fill(S.analysisrules.infoAria, { label })}
      title={S.analysisrules.infoTitle}
      onclick={() => (infoKey = infoKey === id ? null : id)}
    >
      <span class="codicon codicon-info" aria-hidden="true"></span>
    </button>
    <Popover open={infoKey === id} anchor={infoAnchors[id]} onClose={() => closeInfo(id)} onOutside={() => (infoKey = null)}>
      <div class="ap-pop" id={`${id}-pop`}>{text}</div>
    </Popover>
  </div>
{/snippet}

<div class="view ap-view">
  <header class="view-header">
    <h1>{S.analysisrules.heading}</h1>
    <!-- The header note: the same `<p class="muted …-head-note">` line the
         other top-level tabs carry under their title (Metric builder,
         Reports builder, Component builder, SQL console) — what this tab
         holds and why it is here. -->
    <p class="muted ap-head-note">{S.analysisrules.headNote}</p>
    <div class="spacer"></div>
    <!-- The view's help affordance: one `?` at the header's right end,
         opening the guide's zone-sets section (retitled "Analysis
         primitives", which documents both sub-tabs). -->
    <HelpButton section="zone-sets" {openDocs} />
  </header>
  <!-- The container's own tab strip: the FIRST level inside a top-level
       tab wears the top bar's tab element (`.tabs` + `role="tablist"`),
       exactly as the Match and Profile views draw theirs — SubTabs is the
       SECOND-level strip inside those panels. The ARIA shape is the
       PlayerProfile strip's (the other `?tab=` route-query writer); the
       arrow-key handler below is the one the SubTabs strip had. The
       selection still lives in the route query. -->
  <div class="tabs" role="tablist" aria-label={S.analysisrules.heading}>
    {#each SUBTABS as t, i (t.id)}
      <button
        type="button"
        role="tab"
        class="tab"
        class:active={tab === t.id}
        aria-selected={tab === t.id}
        tabindex={tab === t.id ? 0 : -1}
        onclick={() => setTab(t.id)}
        onkeydown={(e) => stripKey(e, i)}>{t.label}</button
      >
    {/each}
  </div>
  <!-- Both sub-tabs stay MOUNTED: the switch HIDES the inactive one instead of
       destroying it. The `{#if}` this replaced was the destroy path the zones
       audit found (AnalysisPrimitives became the editor's whole lifetime when
       the IA wave made zones a sub-tab): a sub-tab click killed the editor
       instance and every unsaved edit in it — a dirty set, a New set's drawn
       polygons — and switching back remounted a clean pane from the server (or
       the pick prompt). Keeping both alive is the App.svelte warm-pane shape.
       The active pane's `display: contents` keeps the layout exactly what the
       `{#if}` had: the CHILD is the box, never this wrapper. -->
  <div class="ap-pane" style:display={tab === 'zones' ? 'contents' : 'none'}>
    <!-- The zone set editor as a child: it keeps its own view shell and
         drops only its header (embedded), so the container's header is
         the one h1 on screen. ?map/?set pass straight through. -->
    <ZoneSetEditor {nav} {openDocs} {query} embedded />
  </div>
  <div class="ap-pane" style:display={tab === 'rules' ? 'contents' : 'none'}>
    <section class="panel">
      {#if !tradeValid}
        <p class="error" role="alert">{S.analysisrules.rangeError}</p>
      {/if}
      {#if cfgError}
        <p class="error" role="alert">{cfgError}</p>
      {/if}
      <LoadBox tag="div" class="ap-rules-body" busy={cfgState.busy && cfgState.settled} key={cfgState.key} name="view:analysis-rules">
      <div class="ap-groups">
        <!-- Combat Event Detection: the trade, aim and burst detectors. -->
        <section class="ap-group ap-wide" aria-labelledby="ap-combat-head">
          <h3 id="ap-combat-head" class="ap-group-head">{S.analysisrules.combatHeading}</h3>
          <div class="ap-subs">
            <div class="ap-sub">
              <h4 class="ap-sub-head">{S.analysisrules.tradeHeading}</h4>
              <div class="ap-fields">
                <div class="field-col ap-field">
                  {@render fieldHead('ap-trade', S.analysisrules.tradeWindowLabel, S.analysisrules.tradeWindowHint)}
                  <input class="input ap-input" id="ap-trade" type="number" min={TRADE_WINDOW_MIN_S} max={TRADE_WINDOW_MAX_S} step="0.5" bind:value={cfg.tradeWindowS} />
                  <span class="muted ap-hint">{unitLine(S.analysisrules.unitSeconds, TRADE_WINDOW_MIN_S, TRADE_WINDOW_MAX_S)}</span>
                </div>
                <div class="field-col ap-field">
                  {@render fieldHead('ap-trade-dist', S.analysisrules.tradeOppLabel, S.analysisrules.tradeOppHint, S.analysisrules.tradeOppTitle)}
                  <input class="input ap-input" id="ap-trade-dist" type="number" min="0" step="10" bind:value={cfg.tradeOppDistance} />
                  <span class="muted ap-hint">{unitLine(S.analysisrules.unitWorldUnits, 0)}</span>
                </div>
              </div>
            </div>
            <div class="ap-sub">
              <h4 class="ap-sub-head">{S.analysisrules.aimHeading}</h4>
              <div class="ap-fields">
                <div class="field-col ap-field">
                  {@render fieldHead('ap-aim-engage', S.analysisrules.aimEngageLabel, S.analysisrules.aimEngageHint)}
                  <input class="input ap-input" id="ap-aim-engage" type="number" min="0" max={AIM_ENGAGE_WINDOW_MAX_MS} step="50" bind:value={cfg.aimEngageWindowMS} />
                  <span class="muted ap-hint">{unitLine(S.analysisrules.unitMs, 0, AIM_ENGAGE_WINDOW_MAX_MS)}</span>
                </div>
                <div class="field-col ap-field">
                  {@render fieldHead('ap-aim-cone', S.analysisrules.aimConeLabel, S.analysisrules.aimConeHint)}
                  <input class="input ap-input" id="ap-aim-cone" type="number" min="0" max={AIM_SHOT_CONE_MAX_DEG} step="1" bind:value={cfg.aimShotConeDeg} />
                  <span class="muted ap-hint">{unitLine(S.analysisrules.unitDegrees, 0, AIM_SHOT_CONE_MAX_DEG)}</span>
                </div>
                <div class="field-col ap-field">
                  {@render fieldHead('ap-aim-grace', S.analysisrules.aimGraceLabel, S.analysisrules.aimGraceHint)}
                  <input class="input ap-input" id="ap-aim-grace" type="number" min="0" max={AIM_TTK_KILL_GRACE_MAX_MS} step="10" bind:value={cfg.aimTTKGraceMS} />
                  <span class="muted ap-hint">{unitLine(S.analysisrules.unitMs, 0, AIM_TTK_KILL_GRACE_MAX_MS)}</span>
                </div>
              </div>
            </div>
            <div class="ap-sub">
              <h4 class="ap-sub-head">{S.analysisrules.burstHeading}</h4>
              <div class="ap-fields">
                <div class="field-col ap-field">
                  {@render fieldHead('ap-burst-gap', S.analysisrules.burstGapLabel, S.analysisrules.burstGapHint)}
                  <input class="input ap-input" id="ap-burst-gap" type="number" min="0" max={BURST_GAP_MAX_MS} step="10" bind:value={cfg.burstGapMS} />
                  <span class="muted ap-hint">{unitLine(S.analysisrules.unitMs, 0, BURST_GAP_MAX_MS)}</span>
                </div>
                <div class="field-col ap-field">
                  {@render fieldHead('ap-burst-min', S.analysisrules.burstMinLabel, S.analysisrules.burstMinHint)}
                  <input class="input ap-input" id="ap-burst-min" type="number" min={BURST_MIN_SHOTS_MIN} max={BURST_MIN_SHOTS_MAX} step="1" bind:value={cfg.burstMinShots} />
                  <span class="muted ap-hint">{unitLine(S.analysisrules.unitShots, BURST_MIN_SHOTS_MIN, BURST_MIN_SHOTS_MAX)}</span>
                </div>
              </div>
            </div>
          </div>
        </section>
        <div class="ap-pair">
          <!-- Utility: the flash blind floor, its own group. -->
          <section class="ap-group" aria-labelledby="ap-utility-head">
            <h3 id="ap-utility-head" class="ap-group-head">{S.analysisrules.utilityHeading}</h3>
            <div class="ap-fields">
              <div class="field-col ap-field">
                {@render fieldHead('ap-blind-floor', S.analysisrules.blindFloorLabel, S.analysisrules.blindFloorHint)}
                <input class="input ap-input" id="ap-blind-floor" type="number" min="0" max={UTIL_BLIND_CAP_MS} step="10" bind:value={cfg.blindFloorMS} />
                <span class="muted ap-hint">{unitLine(S.analysisrules.unitMs, 0, UTIL_BLIND_CAP_MS)}</span>
              </div>
            </div>
          </section>
          <!-- Visibility Sampling (the EncounterBuild rule): the visible-face grid
               density and points required, then the timeline rules. Saving moves
               the EncounterBuild fingerprint, so analyzed matches recompute. The
               cost note says what a denser grid costs. -->
          <section class="ap-group ap-vis-group" aria-labelledby="ap-vis-head">
            <h3 id="ap-vis-head" class="ap-group-head">{S.analysisrules.visHeading}</h3>
            <p class="muted ap-hint ap-vis-note">{S.analysisrules.visCostNote}</p>
            <div class="ap-fields">
              <div class="field-col ap-field">
                {@render fieldHead('ap-vis-grid', S.analysisrules.visGridLabel, S.analysisrules.visGridHint)}
                <input class="input ap-input" id="ap-vis-grid" type="number" min={VIS_GRID_N_MIN} max={VIS_GRID_N_MAX} step="1" bind:value={cfg.visGridN} />
                <span class="muted ap-hint">{unitLine(S.analysisrules.unitPointsPerEdge, VIS_GRID_N_MIN, VIS_GRID_N_MAX)}</span>
              </div>
              <div class="field-col ap-field">
                {@render fieldHead('ap-vis-required', S.analysisrules.visRequiredLabel, S.analysisrules.visRequiredHint)}
                <input class="input ap-input" id="ap-vis-required" type="number" min="1" step="1" bind:value={cfg.visRequired} />
                <span class="muted ap-hint">{unitLine(S.analysisrules.unitPoints, 1)}</span>
              </div>
              <div class="field-col ap-field">
                {@render fieldHead('ap-vis-min', S.analysisrules.visMinLabel, S.analysisrules.visMinHint)}
                <input class="input ap-input" id="ap-vis-min" type="number" min="0" step="1" bind:value={cfg.visMinTicks} />
                <span class="muted ap-hint">{unitLine(S.analysisrules.unitTicks, 0)}</span>
              </div>
              <div class="field-col ap-field">
                {@render fieldHead('ap-vis-gap', S.analysisrules.visGapLabel, S.analysisrules.visGapHint)}
                <input class="input ap-input" id="ap-vis-gap" type="number" min="0" step="1" bind:value={cfg.visGapTicks} />
                <span class="muted ap-hint">{unitLine(S.analysisrules.unitTicks, 0)}</span>
              </div>
              <div class="field-col ap-field">
                {@render fieldHead('ap-vis-dist', S.analysisrules.visDistLabel, S.analysisrules.visDistHint)}
                <input class="input ap-input" id="ap-vis-dist" type="number" min="0" step="10" bind:value={cfg.visMaxDistance} />
                <span class="muted ap-hint">{unitLine(S.analysisrules.unitWorldUnits, 0)}</span>
              </div>
            </div>
          </section>
        </div>
        <!-- Buy Classification: the four side-specific buy thresholds, card grid only. -->
        <section class="ap-group ap-wide" aria-labelledby="ap-buy-head">
          <h3 id="ap-buy-head" class="ap-group-head">{S.analysisrules.buyHeading}</h3>
      <!-- The four side-specific buy thresholds (T/CT × force/full): each
           card shows the definition's label, its saved/unsaved chip (an
           accepted-but-uncommitted edit reads Unsaved until Save rules
           commits it), the equipment icons it holds on the gear table's
           two lines, ONE player's loadout value and the resulting
           five-player team threshold (the two
           figures are deliberately spelled apart — a per-player value is
           not a team threshold), plus the edit affordance that opens
           LoadoutEditor. Without extracted prices there are no dollar
           figures to show: the card says so instead of guessing. -->
      <div class="lo-grid">
        {#each LOADOUT_SLOTS as slot (slot.kind + slot.side)}
          {@const val = loShownValue(slot, slot.kind)}
          {@const team = loShownValue(slot, slot.kind === 'force' ? 'teamForce' : 'teamFull')}
          {@const staged = stageSlot(slot)}
          {@const items =
            stagedOf(slot.kind, slot.side) ||
            (cfg.loadouts && cfg.loadouts[slot.kind] && cfg.loadouts[slot.kind][slot.side]) ||
            []}
          <div class="lo-card">
            <div class="lo-card-head">
              <span class="field-label">{slot.label}</span>
              {#if staged}
                <span class="chip bad" title={S.analysisrules.loadoutCardUnsavedTitle}
                  >{S.analysisrules.loadoutCardUnsaved}</span
                >
              {:else}
                <span class="chip ok">{S.analysisrules.loadoutCardSaved}</span>
              {/if}
              <button
                class="btn small lo-edit"
                title={S.analysisrules.loadoutEditTitle}
                aria-label={`${S.analysisrules.loadoutEdit}: ${slot.label}`}
                onclick={() => openLoadout(slot)}
              >
                <span class="codicon codicon-edit" aria-hidden="true"></span>
                {S.analysisrules.loadoutEdit}
              </button>
            </div>
            <div class="lo-icons gear-list">
              {#if items.length}
                <!-- The gear table's two lines (loadoutdefs loadoutLines): guns and armour
                     first, then the kit, Zeus and grenades. An empty line is not drawn. -->
                {@const ln = loadoutLines(items)}
                {#each [ln.top, ln.rest] as line, i (i)}
                  {#if line.length}
                    <div class="gear-line">
                      {#each line as it (it.id)}
                        <span class="gear-item">
                          {#if iconURL(it.id, iconManifest)}
                            <img
                              class="lo-ico"
                              src={iconURL(it.id, iconManifest)}
                              alt={it.id}
                              title={it.id}
                            />
                          {:else}
                            <span class="lo-ico lo-ico-text" title={it.id}>{it.id}</span>
                          {/if}
                          {#if Number(it.qty) > 1}<span class="lo-qn">×{Number(it.qty)}</span>{/if}
                        </span>
                      {/each}
                    </div>
                  {/if}
                {/each}
              {:else}
                <span class="muted lo-empty">{S.analysisrules.loadoutNoItems}</span>
              {/if}
            </div>
            {#if cfg.pricesAvailable && val != null}
              <div class="lo-vals">
                <span class="lo-val"
                  ><span class="lo-amt">${val}</span>
                  <span class="muted lo-unit">{S.analysisrules.loadoutPerPlayer}</span></span
                >
                <span class="lo-val"
                  ><span class="lo-amt">${team != null ? team : '—'}</span>
                  <span class="muted lo-unit">{S.analysisrules.loadoutTeamOfFive}</span></span
                >
              </div>
            {:else}
              <p class="muted lo-noprices" title={S.analysisrules.loadoutNoPricesTitle}>
                {S.analysisrules.loadoutNoPrices}
              </p>
            {/if}
          </div>
        {/each}
      </div>
      <p class="muted ap-hint lo-hint">{S.analysisrules.loadoutCardsHint}</p>
        </section>
      </div>
      </LoadBox>
      <LoadoutEditor
        open={!!loSlot}
        kind={loSlot ? loSlot.kind : 'force'}
        side={loSlot ? loSlot.side : 't'}
        items={loItems}
        loadouts={loadoutsNow}
        catalog={loCatalog}
        pricesAvailable={cfg.pricesAvailable}
        icons={iconManifest}
        onSave={acceptLoadout}
        onClose={() => (loSlot = null)}
      />
      <!-- Save rules is the ONE commit: honest about dirtiness —
           pristine (loaded/saved values, nothing accepted) → disabled,
           its status slot reading "No changes", never a nudge. A save
           that bumped the rules commits every accepted loadout with the
           trade values in ONE call and kicks ONE background recompute
           (saveCfg). The status and the button share ONE .row-between so
           the button sizes to its label and parks right in every state:
           the post-save message, the pristine "No changes", or an empty
           left slot while the form is dirty. -->
      <div class="row-between">
        {#if cfgMsg}
          <p class="ok-msg" role="status">{cfgMsg}</p>
        {:else if !cfgState.busy && !cfgError && !cfgDirty}
          <p class="muted" role="status">{S.analysisrules.noChanges}</p>
        {:else}
          <span></span>
        {/if}
        <button class="btn primary" disabled={cfgState.pending > 0 || !cfgDirty || !tradeValid} onclick={saveCfg}>
          <span class="codicon codicon-save" aria-hidden="true"></span>
          {S.analysisrules.saveRules}
        </button>
      </div>
    </section>
  </div>
</div>
