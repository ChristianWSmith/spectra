<script>
  // The Match view's tab bar and its tab set. Match.svelte keeps the hardcoded header, the warnings and the
  // URL, which owns the active tab (routeTab and selectTab live there). Everything from the tab bar down is this component: the bar, and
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
  import { matchPath, matchTab, loadLoopSecs, S, MATCH_TABS, matchTabSlug, LOOP_SECS_DEFAULT, seed, remember, matchKey, SubTabs } from 'spectra/helpers';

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
    // The sub-tab the URL names for the active tab (#/match/:id/<tab>/<sub>), '' when
    // the URL names none. A sub-tab the user picks is written back into the hash (replaceState).
    sub = '',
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
    combat: MATCH_TABS[4],
    utility: MATCH_TABS[5],
    positioning: MATCH_TABS[6],
    aim: MATCH_TABS[7],
    reports: MATCH_TABS[8],
  });
  // Sub-tabs (owner ruling R-SUB): a Match tab shows at most one panel, so a tab that holds more
  // has one sub-tab per panel, labelled with the panel's title. Each tab's list is its own panels
  // in display order. The choice is kept per tab and per match: a tab or a match change shows the
  // first sub-tab again. Only the active tab's choice is read; an inactive pane shows its first.
  const SUBS = Object.freeze({
    [TAB.scoreboard]: [{ id: 'scoreboard', label: S.match.panelScoreboardLabel }],
    [TAB.rounds]: [
      { id: 'rounds', label: S.match.panelRoundsLabel },
      { id: 'grid', label: S.match.roundGridHeading },
    ],
    [TAB.economy]: [
      { id: 'overview', label: S.economy.panelOverview },
      { id: 'rounds', label: S.economy.panelRounds },
    ],
    [TAB.combat]: [
      { id: 'killTags', label: S.combat.killTagsHeading },
      { id: 'openings', label: S.combat.openingsHeading },
      { id: 'trades', label: S.combat.tradesHeading },
      { id: 'duels', label: S.combat.duelsHeading },
      { id: 'clutches', label: S.combat.clutchesHeading },
    ],
    [TAB.utility]: [
      { id: 'summary', label: S.utility.panelSummary },
      { id: 'charts', label: S.utility.panelCharts },
      { id: 'log', label: S.utility.panelLog },
    ],
    [TAB.aim]: [
      { id: 'encounters', label: S.match.aimSubEncounters },
      { id: 'weapons', label: S.match.aimSubWeapons },
    ],
  });
  // The URL's sub-tab wins when the user has not picked one since the URL last changed. A pick
  // is kept only for the tab and match it was made on; a new route sub (or tab, or match) clears it.
  let picked = $state({ key: '', id: '' });
  $effect(() => {
    void sub;
    picked = { key: '', id: '' };
  });
  const subKey = $derived(`${tab}|${matchId}`);
  const subOf = (t) => {
    if (t !== tab) return SUBS[t]?.[0]?.id;
    if (picked.key === subKey && picked.id) return picked.id;
    if (sub && SUBS[t]?.some((s) => s.id === sub)) return sub;
    return SUBS[t]?.[0]?.id;
  };
  // Writes the picked sub-tab into the hash, keeping the query, with no new history entry. Only
  // when the hash is this match's route (a warm, off-route mount never rewrites another route).
  function writeSubHash(id) {
    const hash = window.location.hash;
    const [, route, routeId] = hash.replace(/^#/, '').split(/[/?]/);
    if (matchId == null || route !== 'match' || routeId !== String(matchId)) return;
    const q = hash.indexOf('?');
    const query = q >= 0 ? hash.slice(q) : '';
    const path = ['', 'match', matchId, matchTabSlug(tab), id.toLowerCase()].join('/');
    window.history.replaceState(window.history.state, '', `#${path}${query}`);
  }
  function pickSub(id) {
    picked = { key: subKey, id };
    writeSubHash(id);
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
    filters: seed(matchKey('utility', matchId), { kindOff: [], throwerF: '', roundSel: '' }),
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
    <spectra.Child name="match-scoreboard" props={panelProps} />
  </div>
{/if}
{#if isShown(TAB.rounds)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.rounds}
    style:display={warm && tab !== TAB.rounds ? null : paneDisplay(TAB.rounds)}
  >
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
{#if isShown(TAB.combat)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.combat}
    style:display={warm && tab !== TAB.combat ? null : paneDisplay(TAB.combat)}
  >
    <div class="view comb-view tab-root">
      <SubTabs label={TAB.combat} items={SUBS[TAB.combat]} selected={subOf(TAB.combat)} onselect={pickSub} />
      {#if subOf(TAB.combat) === 'killTags'}
        <spectra.Child name="match-combat-kill-tags" />
      {:else if subOf(TAB.combat) === 'openings'}
        <spectra.Child name="match-duels" props={{ sub: 'openings' }} />
      {:else if subOf(TAB.combat) === 'trades'}
        <spectra.Child name="match-trades" />
      {:else if subOf(TAB.combat) === 'duels'}
        <spectra.Child name="match-duels" props={{ sub: 'duels' }} />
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
    <SubTabs label={TAB.aim} items={SUBS[TAB.aim]} selected={subOf(TAB.aim)} onselect={pickSub} />
    <spectra.Child name="match-aim" props={{ ...panelProps, sub: subOf(TAB.aim) }} />
  </div>
{/if}
{#if isShown(TAB.positioning)}
  <div
    class="tab-pane"
    class:warm-hidden={warm && tab !== TAB.positioning}
    style:display={warm && tab !== TAB.positioning ? null : paneDisplay(TAB.positioning)}
  >
    <div class="view comb-view tab-root">
      <div class="comb-sec heatmaps-sub">
        <spectra.Child name="match-heatmap" />
      </div>
    </div>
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
