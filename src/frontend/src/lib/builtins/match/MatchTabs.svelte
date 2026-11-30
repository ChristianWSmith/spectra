<script>
  // The Match view's tab bar and its tab set. Match.svelte keeps the hardcoded header, the warnings and the
  // URL, which owns the active tab (routeTab and selectTab live there). The round strip is this set's, on the
  // Rounds tab only. Everything from the tab bar down is this component: the bar, and
  // the content of the active tab. Each tab's content is a composer: a panel
  // source or a builtin component. A tab with one panel mounts that panel
  // directly, with no content wrapper.
  //
  // The data is this component's own: the match is the `context` the frame
  // mounts it with, and the panels read their facts through that context. The
  // per-match view state (the Utility filters) and the loop length are read
  // here, not handed in by the host.
  //
  // It renders no wrapper of its own, so the DOM under Match's `.view` is
  // the same as before (the frame it sits in is display: contents).
  //
  // Props: `context` (the match), `nav` (the navigation the panels use), and
  // the active tab with its select, `tab` and `ontab`, which only the URL can
  // supply (see the note at `tab` below).
  import { onMount } from 'svelte';
  import { matchPath, matchTab, loadLoopSecs, S, MATCH_TABS, matchTabSlug, LOOP_SECS_DEFAULT, seed, remember, matchKey, RoundStrip, SubTabs } from 'spectra/helpers';

  let {
    spectra,
    context = null,
    // The active tab is the URL's (#/match/:id/<slug>), and the view registry
    // never holds it (viewstate.svelte.js), so the host passes it with its
    // select. Defaults to the first tab: with no host, the tab bar and the
    // Overview panels still render from the context alone.
    tab = MATCH_TABS[0],
    ontab = () => {},
    nav = () => {},
    // The round the URL asks open on the Rounds tab (?round=N).
    expandRound = null,
    // The round strip (owner ruling R12): shown only on the Rounds tab, as its first item. Null
    // draws none. Its fields are the host's: rounds, matchId, the team labels above and below,
    // sideSwitches and the navigation a cell click uses.
    strip = null,
    // A warm mount (lib/warm.js): every tab mounts at once, its inactive panes laid out hidden at the real
    // width, so each panel loads and measures before the user opens its tab.
    warm = false,
  } = $props();

  // The tab bar is the canonical list from the route table, so a deep
  // link can never point at a tab that does not exist.
  const TABS = MATCH_TABS;

  const matchId = $derived(context ? context.matchId : null);
  // The origin path the drill-downs return to (?back=…): the replay, the round
  // and compare pages resolve it to this tab (plain match/:id for Overview).
  // The first tab of the route table is the Overview, the one plain match/:id route.
  const backPath = $derived(
    tab === MATCH_TABS[0] ? matchPath(matchId) : matchTab(matchId, matchTabSlug(tab)),
  );
  const panelProps = $derived({ back: backPath });

  // The Utility builtin's loop length, read once: a builtin's preference read
  // is the one plain pref the tabs share (ruling 33), and this match's filters
  // (kind, thrower, round) are kept in the view registry under the match.
  let loopSecs = $state(LOOP_SECS_DEFAULT);
  onMount(() => {
    loadLoopSecs().then((v) => (loopSecs = v));
  });
  // The tab names, by key, from the canonical list (router MATCH_TABS), so the
  // markup never compares against a bare string.
  const TAB = Object.freeze({
    overview: MATCH_TABS[0],
    scoreboard: MATCH_TABS[1],
    rounds: MATCH_TABS[2],
    economy: MATCH_TABS[3],
    openings: MATCH_TABS[4],
    trades: MATCH_TABS[5],
    utility: MATCH_TABS[6],
    positioning: MATCH_TABS[7],
    weapons: MATCH_TABS[8],
    aim: MATCH_TABS[9],
    reports: MATCH_TABS[10],
    details: MATCH_TABS[11],
  });
  // Sub-tabs (owner ruling R-SUB): a Match tab shows at most one panel, so a tab that holds more
  // has one sub-tab per panel, labelled with the panel's title. Each tab's list is its own panels
  // in display order. The choice is kept per tab and per match: a tab or a match change shows the
  // first sub-tab again. Only the active tab's choice is read; an inactive pane shows its first.
  const SUBS = Object.freeze({
    [TAB.scoreboard]: [
      { id: 'scoreboard', label: S.match.panelScoreboardLabel },
      { id: 'rosters', label: S.match.panelRostersLabel },
    ],
    [TAB.rounds]: [
      { id: 'rounds', label: S.match.panelRoundsLabel },
      { id: 'grid', label: S.match.roundGridHeading },
    ],
    [TAB.economy]: [
      { id: 'curve', label: S.economy.panelCurve },
      { id: 'cards', label: S.economy.panelCards },
      { id: 'rounds', label: S.economy.panelRounds },
    ],
    [TAB.openings]: [
      { id: 'killTags', label: S.combat.killTagsHeading },
      { id: 'duels', label: S.combat.openingsHeading },
    ],
    [TAB.trades]: [
      { id: 'trades', label: S.combat.tradesHeading },
      { id: 'clutches', label: S.combat.clutchesHeading },
    ],
    [TAB.utility]: [
      { id: 'log', label: S.utility.panelLog },
      { id: 'damage', label: S.utility.panelDamage },
      { id: 'blind', label: S.utility.panelBlind },
      { id: 'summary', label: S.utility.panelSummary },
    ],
    [TAB.positioning]: [
      { id: 'positioning', label: S.match.positionHeading },
      { id: 'heatmaps', label: S.match.heatmapsHeading },
    ],
  });
  let picked = $state({ key: '', id: '' });
  const subKey = $derived(`${tab}|${matchId}`);
  const subOf = (t) =>
    t === tab && picked.key === subKey && picked.id ? picked.id : SUBS[t]?.[0]?.id;
  function pickSub(id) {
    picked = { key: subKey, id };
  }

  // A pane is laid out (display: contents) only while its tab is active.
  const paneDisplay = (t) => (t === tab ? 'contents' : 'none');
  // Tabs that have been shown at least once stay mounted (see the panes below).
  let seen = $state({});
  // A warm mount has every tab seen from the start.
  $effect(() => {
    if (warm) seen = Object.fromEntries(MATCH_TABS.map((t) => [t, true]));
  });
  $effect(() => {
    if (!seen[tab]) seen = { ...seen, [tab]: true };
  });
  // The active tab mounts at once; the others mount on their first showing.
  const isShown = (t) => t === tab || !!seen[t];
  const roundsProps = $derived({ back: backPath, loopSecs, expandRound });
  const utilityProps = $derived({
    ...panelProps,
    loopSecs,
    filters: seed(matchKey('utility', matchId), { kindF: [], throwerF: '', roundSel: '' }),
    onfilters: (f) => remember(matchKey('utility', matchId), f),
  });
</script>

<nav class="tabs" aria-label={S.match.matchSectionsAria}>
  {#each TABS as t (t)}
    <button class="tab" class:active={tab === t} onclick={() => ontab(t)}>
      {t}
    </button>
  {/each}
</nav>

<!-- Each tab's panes mount the first time the tab is shown, then stay mounted
     (hidden while another tab is active), so switching tabs does not
     reload their data or lose their state. -->
{#if isShown(TAB.overview)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.overview}
    style:display={warm && tab !== TAB.overview ? null : paneDisplay(TAB.overview)}
  >
    <spectra.Child name="match-overview" props={panelProps} />
  </div>
{/if}
{#if isShown(TAB.scoreboard)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.scoreboard}
    style:display={warm && tab !== TAB.scoreboard ? null : paneDisplay(TAB.scoreboard)}
  >
    <SubTabs label={TAB.scoreboard} items={SUBS[TAB.scoreboard]} selected={subOf(TAB.scoreboard)} onselect={pickSub} />
    {#if subOf(TAB.scoreboard) === 'scoreboard'}
      <spectra.Child name="match-scoreboard" props={panelProps} />
    {:else}
      <spectra.Child name="match-rosters" props={panelProps} />
    {/if}
  </div>
{/if}
{#if isShown(TAB.rounds)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.rounds}
    style:display={warm && tab !== TAB.rounds ? null : paneDisplay(TAB.rounds)}
  >
    {#if strip}
      <RoundStrip
        rounds={strip.rounds}
        matchId={strip.matchId}
        teamAbove={strip.teamAbove}
        teamBelow={strip.teamBelow}
        sideSwitches={strip.sideSwitches}
        nav={strip.nav}
      />
    {/if}
    <SubTabs label={TAB.rounds} items={SUBS[TAB.rounds]} selected={subOf(TAB.rounds)} onselect={pickSub} />
    {#if subOf(TAB.rounds) === 'rounds'}
      <spectra.Child name="match-rounds" props={roundsProps} />
    {:else}
      <spectra.Child name="match-round-grid" props={panelProps} />
    {/if}
  </div>
{/if}
{#if isShown(TAB.economy)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.economy}
    style:display={warm && tab !== TAB.economy ? null : paneDisplay(TAB.economy)}
  >
    <SubTabs label={TAB.economy} items={SUBS[TAB.economy]} selected={subOf(TAB.economy)} onselect={pickSub} />
    <spectra.Child name="match-economy" props={{ ...panelProps, sub: subOf(TAB.economy) }} />
  </div>
{/if}
{#if isShown(TAB.openings)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.openings}
    style:display={warm && tab !== TAB.openings ? null : paneDisplay(TAB.openings)}
  >
    <div class="view comb-view tab-root">
      <SubTabs label={TAB.openings} items={SUBS[TAB.openings]} selected={subOf(TAB.openings)} onselect={pickSub} />
      {#if subOf(TAB.openings) === 'killTags'}
        <spectra.Child name="match-combat-kill-tags" />
      {:else}
        <spectra.Child name="match-duels" />
      {/if}
    </div>
  </div>
{/if}
{#if isShown(TAB.trades)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.trades}
    style:display={warm && tab !== TAB.trades ? null : paneDisplay(TAB.trades)}
  >
    <div class="view comb-view tab-root">
      <SubTabs label={TAB.trades} items={SUBS[TAB.trades]} selected={subOf(TAB.trades)} onselect={pickSub} />
      {#if subOf(TAB.trades) === 'trades'}
        <spectra.Child name="match-trades" />
      {:else}
        <spectra.Child name="match-combat-clutches" />
      {/if}
    </div>
  </div>
{/if}
{#if isShown(TAB.utility)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.utility}
    style:display={warm && tab !== TAB.utility ? null : paneDisplay(TAB.utility)}
  >
    <SubTabs label={TAB.utility} items={SUBS[TAB.utility]} selected={subOf(TAB.utility)} onselect={pickSub} />
    <spectra.Child name="match-utility" props={{ ...utilityProps, sub: subOf(TAB.utility) }} />
  </div>
{/if}
{#if isShown(TAB.aim)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.aim}
    style:display={warm && tab !== TAB.aim ? null : paneDisplay(TAB.aim)}
  >
    <spectra.Child name="match-aim" props={panelProps} />
  </div>
{/if}
{#if isShown(TAB.positioning)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.positioning}
    style:display={warm && tab !== TAB.positioning ? null : paneDisplay(TAB.positioning)}
  >
    <div class="view comb-view tab-root">
      <SubTabs label={TAB.positioning} items={SUBS[TAB.positioning]} selected={subOf(TAB.positioning)} onselect={pickSub} />
      {#if subOf(TAB.positioning) === 'positioning'}
        <spectra.Child name="match-positioning" props={panelProps} />
      {:else}
        <div class="comb-sec heatmaps-sub">
          <h2>{S.match.heatmapsHeading}</h2>
          <spectra.Child name="match-heatmaps" />
        </div>
      {/if}
    </div>
  </div>
{/if}
{#if isShown(TAB.weapons)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.weapons}
    style:display={warm && tab !== TAB.weapons ? null : paneDisplay(TAB.weapons)}
  >
    <spectra.Child name="match-weapons" />
  </div>
{/if}
{#if isShown(TAB.reports)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.reports}
    style:display={warm && tab !== TAB.reports ? null : paneDisplay(TAB.reports)}
  >
    <spectra.Child name="match-reports" props={{ embedded: true }} />
  </div>
{/if}
{#if isShown(TAB.details)}
  <!-- Details = technicals ONLY (owner ruling, 2026-11-15): the Key
       facts panel (server, tickrate, frames, size, import, parser,
       warnings, source), the voice and demo-copy facts, and Explorer's
       diagnostics (import details, advanced diagnostics), embedded and fixed
       to THIS match. Gameplay-derived facts (the first blood) live on the
       Rounds tab. Map/Duration live in the match header. -->
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.details}
    style:display={warm && tab !== TAB.details ? null : paneDisplay(TAB.details)}
  >
    <spectra.Child name="match-details" />
  </div>
{/if}
