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
  import { untrack } from 'svelte';
  import { matchPath, matchTab, S, MATCH_TABS, matchTabSlug, seed, remember, matchKey, matchRecord, SubTabs } from 'spectra/helpers';
  import { withSubHash, staggerWarm } from 'spectra/helpers';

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
    // The round the URL asks open on the ECONOMY tab's rounds sub-tab
    // (?round=N on its own route — the two tables' params are scoped per
    // route by the view, so each surface gets only its own).
    expandEconRound = null,
    // The round the URL asks open on the UTILITY tab's log (?round=N), and the grenade types the log
    // shows (?kinds=a,b): both route state, set by a chart's bar (openUtilityLog).
    expandUtilRound = null,
    utilKinds = null,
    // The sub-tab the URL names for the active tab (#/match/:id/<tab>/<sub>), '' when
    // the URL names none. A sub-tab the user picks is written back into the hash (location.replace).
    sub = '',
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

  // This match's Utility filters (kind, thrower, round) are kept in the view
  // registry under the match.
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
    communication: MATCH_TABS[8],
    reports: MATCH_TABS[9],
  });
  // Sub-tabs: a Match tab that holds more than one panel shows one panel at a time, with one
  // sub-tab per panel, labelled with the panel's title — and since 2026-12-11 the panel draws
  // no heading of its own, so this label IS the panel's name (the one spelling). Each tab's
  // list is its own panels in display order. Each tab remembers its own sub-tab for the match
  // (see picks below); a tab with no choice yet shows its first sub-tab.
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
    [TAB.positioning]: [
      { id: 'heatmaps', label: S.heatmaps.subTabHeatmaps },
      { id: 'zones', label: S.heatmaps.subTabZones },
    ],
    [TAB.aim]: [
      { id: 'encounters', label: S.match.aimSubEncounters },
      { id: 'weapons', label: S.match.aimSubWeapons },
    ],
  });
  // Each tab remembers its own sub-tab for the match (picks: tab → sub-tab id). The record is the
  // view registry's (matchRecord, keyed by the match), so it survives a tab switch and a match
  // change without a remount. The URL's sub-tab wins for the active tab: a link that names one
  // opens it, and that choice is recorded as the tab's pick.
  const subRec = matchRecord('subtabs', () => matchId, {
    defaults: () => ({ subs: {} }),
    read: () => ({ subs: picks }),
    write: (s) => {
      picks = s.subs;
    },
  });
  let picks = $state(subRec.subs);
  const validSub = (t, id) => !!id && !!SUBS[t]?.some((s) => s.id === id);
  // A pick rewrites the hash without a hashchange, so the `sub` prop still names the old sub-tab:
  // the pick stands over it until the route next changes the tab, the sub-tab or the match.
  let picked = $state('');
  $effect.pre(() => {
    void tab;
    void sub;
    void matchId;
    picked = '';
  });
  const subOf = (t) => {
    if (t === tab && validSub(t, picked)) return picked;
    if (t === tab && validSub(t, sub)) return sub;
    if (validSub(t, picks[t])) return picks[t];
    return SUBS[t]?.[0]?.id;
  };
  // A sub-tab the URL names is recorded for its tab. A tab shown with no sub in its URL but a
  // remembered pick gets that pick written into the hash (replaceState, no new history entry).
  $effect(() => {
    const t = tab;
    const s = sub;
    if (!SUBS[t]) return;
    untrack(() => {
      if (validSub(t, s)) {
        if (picks[t] !== s) picks = { ...picks, [t]: s };
      } else if (validSub(t, picks[t])) {
        writeSubHash(picks[t]);
      }
    });
  });
  // Writes the sub-tab into the hash, with no new history entry. Only when the hash is this match's
  // route (a warm, off-route mount never rewrites another route). location.replace (not
  // history.replaceState) so the browser fires hashchange: App's route then always equals the hash.
  // `keepQuery` false (a user's pick) drops the query the old sub-tab was asked for (kinds, round);
  // other params (back=…) stay.
  function writeSubHash(id, keepQuery = true) {
    const hash = window.location.hash;
    const next = withSubHash(hash, matchId, tab, id, keepQuery);
    if (next !== null && next !== hash) window.location.replace(next);
  }
  function pickSub(id) {
    // The sub-tab being left stays mounted (hidden), as a pre-mounted one does.
    const left = subPanelKey(tab, subOf(tab));
    if (!subSeen[left]) subSeen = { ...subSeen, [left]: true };
    picked = id;
    picks = { ...picks, [tab]: id };
    writeSubHash(id, false);
  }

  // A pane is laid out (display: contents) only while its tab is active. An
  // inactive pane is hidden with the warm-hidden class instead of display: none,
  // so it keeps its width and its charts measure at the real size (see the panes below).
  const paneDisplay = (t) => (t === tab ? 'contents' : null);
  // Tabs that have been mounted stay mounted (see the panes below).
  let seen = $state({});
  $effect(() => {
    if (!seen[tab]) seen = { ...seen, [tab]: true };
  });
  // Pre-mount (owner request): the non-overview tabs mount hidden after the
  // overview, each after the adaptive warm gap (lib/warm.js), so each tab's reads run before the user
  // clicks it. The active tab mounts at once (above). A new match restarts the
  // stagger for the tabs not yet mounted; a mounted tab is never mounted twice;
  // unmount (or the match change) clears the pending timer.
  //
  // Sub-tab panels (owner request) ride the same queue, in route order: each tab is
  // followed by its own sub-tab panels that are not shown. A sub-tab panel therefore
  // mounts after its parent tab's first paint; the gap after each mount follows that
  // mount's measured cost, so a heavy panel is followed by a longer gap. The shown sub-tab mounts at once.
  // The walk itself is the shared staggerWarm (lib/warm.js): the queue is built
  // untracked at the match change, and the effect's cleanup cancels the pending timer.
  $effect(() => {
    void matchId;
    const queue = untrack(() => premountQueue());
    return staggerWarm(queue, {
      apply: (item) => {
        if (item.id === undefined) {
          if (!seen[item.tab]) seen = { ...seen, [item.tab]: true };
        } else {
          const k = subPanelKey(item.tab, item.id);
          if (!subSeen[k]) subSeen = { ...subSeen, [k]: true };
        }
      },
    });
  });
  // The pre-mount queue: a tab not yet mounted (the active one excepted), then the sub-tab
  // panels of each tab that are neither shown nor mounted. Built untracked, at the match change.
  function premountQueue() {
    const out = [];
    for (const t of MATCH_TABS) {
      if (t === TAB.overview) continue;
      if (t !== tab && !seen[t]) out.push({ tab: t });
      for (const s of SUBS[t] || []) {
        if (s.id !== subOf(t) && !subSeen[subPanelKey(t, s.id)]) out.push({ tab: t, id: s.id });
      }
    }
    return out;
  }
  // Sub-tab panels mounted so far (hidden while another sub-tab of their tab is shown). A panel
  // stays mounted once shown, as the tabs do.
  let subSeen = $state({});
  const subPanelKey = (t, id) => `${t}/${id}`;
  // The active tab mounts at once; the others mount on their first showing.
  const isShown = (t) => t === tab || !!seen[t];
  const roundsProps = $derived({ back: backPath, expandRound });
  const utilityProps = $derived({
    ...panelProps,
    filters: seed(matchKey('utility', matchId), { kindOff: [], throwerF: '', roundSel: '' }),
    expandRound: expandUtilRound,
    kinds: utilKinds,
    onfilters: (f) => remember(matchKey('utility', matchId), f),
  });
</script>

<nav class="tabs" aria-label={S.match.matchSectionsAria}>
  {#each TABS as t (t)}
    <button class={["tab", { active: tab === t }]} onclick={() => ontab(t)}>
      {t}
    </button>
  {/each}
</nav>

<!-- Each tab's panes mount the first time the tab is shown, then stay mounted
     (hidden while another tab is active), so switching tabs does not
     reload their data or lose their state. -->
{#if isShown(TAB.overview)}
  <div
    class={["tab-pane", { "warm-hidden": tab !== TAB.overview }]}
    data-tab={TAB.overview}
    style:display={paneDisplay(TAB.overview)}
  >
    <spectra.Child name="match-overview" props={panelProps} />
    <!-- The rosters are the Overview tab's second panel: the composer stacks them as
         siblings, each in its own frame (the Profile Overview's shape). -->
    <spectra.Child name="match-rosters" props={panelProps} />
  </div>
{/if}
{#if isShown(TAB.scoreboard)}
  <div
    class={["tab-pane", { "warm-hidden": tab !== TAB.scoreboard }]}
    data-tab={TAB.scoreboard}
    style:display={paneDisplay(TAB.scoreboard)}
  >
    <spectra.Child name="match-scoreboard" props={panelProps} />
  </div>
{/if}
{#if isShown(TAB.rounds)}
  <div
    class={["tab-pane", { "warm-hidden": tab !== TAB.rounds }]}
    data-tab={TAB.rounds}
    style:display={paneDisplay(TAB.rounds)}
  >
    <SubTabs label={TAB.rounds} items={SUBS[TAB.rounds]} selected={subOf(TAB.rounds)} onselect={pickSub} />
    {@render subPanes(TAB.rounds)}
  </div>
{/if}
{#if isShown(TAB.economy)}
  <div
    class={["tab-pane", { "warm-hidden": tab !== TAB.economy }]}
    data-tab={TAB.economy}
    style:display={paneDisplay(TAB.economy)}
  >
    <SubTabs label={TAB.economy} items={SUBS[TAB.economy]} selected={subOf(TAB.economy)} onselect={pickSub} />
    {@render subPanes(TAB.economy)}
  </div>
{/if}
{#if isShown(TAB.combat)}
  <div
    class={["tab-pane", { "warm-hidden": tab !== TAB.combat }]}
    data-tab={TAB.combat}
    style:display={paneDisplay(TAB.combat)}
  >
    <div class="view comb-view tab-root">
      <SubTabs label={TAB.combat} items={SUBS[TAB.combat]} selected={subOf(TAB.combat)} onselect={pickSub} />
      {@render subPanes(TAB.combat)}
    </div>
  </div>
{/if}
{#if isShown(TAB.utility)}
  <div
    class={["tab-pane", { "warm-hidden": tab !== TAB.utility }]}
    data-tab={TAB.utility}
    style:display={paneDisplay(TAB.utility)}
  >
    <SubTabs label={TAB.utility} items={SUBS[TAB.utility]} selected={subOf(TAB.utility)} onselect={pickSub} />
    {@render subPanes(TAB.utility)}
  </div>
{/if}
{#if isShown(TAB.aim)}
  <div
    class={["tab-pane", { "warm-hidden": tab !== TAB.aim }]}
    data-tab={TAB.aim}
    style:display={paneDisplay(TAB.aim)}
  >
    <SubTabs label={TAB.aim} items={SUBS[TAB.aim]} selected={subOf(TAB.aim)} onselect={pickSub} />
    {@render subPanes(TAB.aim)}
  </div>
{/if}
{#if isShown(TAB.positioning)}
  <div
    class={["tab-pane", { "warm-hidden": tab !== TAB.positioning }]}
    data-tab={TAB.positioning}
    style:display={paneDisplay(TAB.positioning)}
  >
    <div class="view comb-view tab-root">
      <SubTabs label={TAB.positioning} items={SUBS[TAB.positioning]} selected={subOf(TAB.positioning)} onselect={pickSub} />
      {@render subPanes(TAB.positioning)}
    </div>
  </div>
{/if}
{#if isShown(TAB.communication)}
  <div
    class={["tab-pane", { "warm-hidden": tab !== TAB.communication }]}
    data-tab={TAB.communication}
    style:display={paneDisplay(TAB.communication)}
  >
    <spectra.Child name="match-comms" props={panelProps} />
  </div>
{/if}
{#if isShown(TAB.reports)}
  <div
    class={["tab-pane", { "warm-hidden": tab !== TAB.reports }]}
    data-tab={TAB.reports}
    style:display={paneDisplay(TAB.reports)}
  >
    <spectra.Child name="match-reports" props={{ surface: 'match' }} />
  </div>
{/if}

<!-- A tab's sub-tab panels: the shown one, and each pre-mounted one hidden (warm-hidden), as the tabs are. -->
{#snippet subPanes(t)}
  {#each SUBS[t] || [] as s (s.id)}
    {#if s.id === subOf(t) || subSeen[subPanelKey(t, s.id)]}
      <div
        class={["tab-subpane", { "warm-hidden": s.id !== subOf(t) }]}
        data-sub={s.id}
        style:display={s.id === subOf(t) ? 'contents' : null}
      >
        {@render subChild(t, s.id)}
      </div>
    {/if}
  {/each}
{/snippet}
{#snippet subChild(t, id)}
  {#if t === TAB.rounds}
    {#if id === 'rounds'}
      <spectra.Child name="match-rounds" props={roundsProps} />
    {:else}
      <spectra.Child name="match-round-grid" props={panelProps} />
    {/if}
  {:else if t === TAB.economy}
    <spectra.Child name="match-economy" props={{ ...panelProps, sub: id, expandRound: expandEconRound }} />
  {:else if t === TAB.combat}
    {#if id === 'killTags'}
      <spectra.Child name="match-combat-kill-tags" />
    {:else if id === 'openings'}
      <spectra.Child name="match-duels" props={{ sub: 'openings' }} />
    {:else if id === 'trades'}
      <spectra.Child name="match-trades" />
    {:else if id === 'duels'}
      <spectra.Child name="match-duels" props={{ sub: 'duels' }} />
    {:else}
      <spectra.Child name="match-combat-clutches" />
    {/if}
  {:else if t === TAB.utility}
    <spectra.Child name="match-utility" props={{ ...utilityProps, sub: id }} />
  {:else if t === TAB.positioning}
    {#if id === 'heatmaps'}
      <spectra.Child name="match-heatmap" />
    {:else}
      <spectra.Child name="match-zones" />
    {/if}
  {:else if t === TAB.aim}
    <spectra.Child name="match-aim" props={{ ...panelProps, sub: id }} />
  {/if}
{/snippet}
