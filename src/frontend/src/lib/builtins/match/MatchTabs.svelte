<script>
  // The Match view's tab group (a TabGroup, level top): the tab bar, each tab's panes and the premount walk.
  // Match.svelte keeps the hardcoded header, the warnings and the URL, which owns the active tab (routeTab
  // and selectTab live there). Everything from the tab bar down is this component.
  //
  // Each tab is one of the three kinds (AGENTS.md "Tab groups, subtab groups and content groups"): a
  // content group (Overview, Scoreboard, Communication, Reports: a leaf pane), or a tab whose subtabs are
  // content groups (Rounds, Economy, Combat, Utility, Positioning, Aim). A subtab with one panel is no subtab:
  // TabGroup draws no strip for it. The pane for (tab, subtab) is `pane(tab, sub)` below.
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
  import { matchPath, matchTab, S, MATCH_TABS, matchTabSlug, seed, remember, matchKey, matchRecord, withSubHash, TabGroup } from 'spectra/helpers';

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
  const matchId = $derived(context ? context.matchId : null);
  // The origin path the drill-downs return to (?back=…): the replay, the round
  // and compare pages resolve it to this tab (plain match/:id for Overview).
  // The first tab of the route table is the Overview, the one plain match/:id route.
  const backPath = $derived(
    tab === MATCH_TABS[0] ? matchPath(matchId) : matchTab(matchId, matchTabSlug(tab)),
  );
  const panelProps = $derived({ back: backPath });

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
  // Subtabs: a Match tab that holds more than one panel shows one panel at a time, with one subtab per
  // panel, labelled with the panel's title (the panel draws no heading of its own, so this label IS its
  // name). Each tab's list is its own panels in display order. A tab with one panel has no entry here.
  const SUBS = Object.freeze({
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
  // The tab items the TabGroup draws: each tab's id is its name, its subtabs are SUBS.
  const ITEMS = MATCH_TABS.map((t) => ({ id: t, label: t, subs: SUBS[t] }));
  // Each tab remembers its own subtab for the match (picks: tab → subtab id). The record is the
  // view registry's (matchRecord, keyed by the match), so it survives a tab switch and a match
  // change without a remount. The URL's subtab wins for the active tab: a link that names one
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
  // A pick rewrites the hash without a hashchange, so the `sub` prop still names the old subtab:
  // the pick stands over it until the route next changes the tab, the subtab or the match.
  let picked = $state('');
  $effect.pre(() => {
    void tab;
    void sub;
    void matchId;
    picked = '';
  });
  // The subtab a tab shows: the pick (this tab's, the URL's for the active tab, else the record's), or
  // null, which TabGroup reads as the tab's first subtab.
  const subOf = (t) => {
    if (t === tab && validSub(t, picked)) return picked;
    if (t === tab && validSub(t, sub)) return sub;
    if (validSub(t, picks[t])) return picks[t];
    return null;
  };
  // A subtab the URL names is recorded for its tab. A tab shown with no sub in its URL but a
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
  // Writes the subtab into the hash, with no new history entry. Only when the hash is this match's
  // route (a warm, off-route mount never rewrites another route). location.replace (not
  // history.replaceState) so the browser fires hashchange: App's route then always equals the hash.
  // `keepQuery` false (a user's pick) drops the query the old subtab was asked for (kinds, round);
  // other params (back=…) stay.
  function writeSubHash(id, keepQuery = true) {
    const hash = window.location.hash;
    const next = withSubHash(hash, matchId, tab, id, keepQuery);
    if (next !== null && next !== hash) window.location.replace(next);
  }
  // A subtab the user picks: recorded for its tab, and written into the hash.
  function pickSub(t, id) {
    picked = t === tab ? id : picked;
    picks = { ...picks, [t]: id };
    if (t === tab) writeSubHash(id, false);
  }
  const roundsProps = $derived({ back: backPath, expandRound });
  const utilityProps = $derived({
    ...panelProps,
    filters: seed(matchKey('utility', matchId), { kindOff: [], throwerF: '', roundSel: '' }),
    expandRound: expandUtilRound,
    kinds: utilKinds,
    onfilters: (f) => remember(matchKey('utility', matchId), f),
  });
</script>

<!-- The tab group: the tab bar, and the panes of each tab (mounted on first show, kept warm-hidden after),
     with the premount walk over every tab and subtab (TabGroup). -->
<TabGroup
  level="top"
  label={S.match.matchSectionsAria}
  items={ITEMS}
  selected={tab}
  onselect={ontab}
  {subOf}
  onsubselect={pickSub}
  walkKey={matchId}
>
  {#snippet pane(t, id)}
    {#if t === TAB.overview}
      <!-- The Overview is one content group: its rosters stack under the match's overview, each in its own frame. -->
      <spectra.Child name="match-overview" props={panelProps} />
      <spectra.Child name="match-rosters" props={panelProps} />
    {:else if t === TAB.scoreboard}
      <spectra.Child name="match-scoreboard" props={panelProps} />
    {:else if t === TAB.rounds}
      {#if id === 'grid'}
        <spectra.Child name="match-round-grid" props={panelProps} />
      {:else}
        <spectra.Child name="match-rounds" props={roundsProps} />
      {/if}
    {:else if t === TAB.economy}
      {#if id === 'rounds'}
        <spectra.Child name="match-economy-rounds-view" props={{ ...panelProps, expandRound: expandEconRound }} />
      {:else}
        <spectra.Child name="match-economy-overview" props={panelProps} />
      {/if}
    {:else if t === TAB.combat}
      {#if id === 'killTags'}
        <spectra.Child name="match-combat-kill-tags" />
      {:else if id === 'openings'}
        <spectra.Child name="match-duels" />
      {:else if id === 'trades'}
        <spectra.Child name="match-trades" />
      {:else if id === 'duels'}
        <spectra.Child name="match-duels-matrix" />
      {:else}
        <spectra.Child name="match-combat-clutches" />
      {/if}
    {:else if t === TAB.utility}
      {#if id === 'summary'}
        <spectra.Child name="match-utility-summary" props={panelProps} />
      {:else if id === 'charts'}
        <spectra.Child name="match-utility-charts-view" props={panelProps} />
      {:else}
        <spectra.Child name="match-utility-log-view" props={utilityProps} />
      {/if}
    {:else if t === TAB.positioning}
      <div class="tab-root">
        {#if id === 'heatmaps'}
          <spectra.Child name="match-heatmap" />
        {:else}
          <spectra.Child name="match-zones" />
        {/if}
      </div>
    {:else if t === TAB.aim}
      {#if id === 'encounters'}
        <spectra.Child name="match-aim-encounters" props={panelProps} />
      {:else}
        <spectra.Child name="match-aim-weapons" props={panelProps} />
      {/if}
    {:else if t === TAB.communication}
      <spectra.Child name="match-comms" props={panelProps} />
    {:else if t === TAB.reports}
      <spectra.Child name="match-reports" props={{ surface: 'match' }} />
    {/if}
  {/snippet}
</TabGroup>
