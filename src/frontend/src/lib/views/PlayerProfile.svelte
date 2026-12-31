<script>
  // Cross-match player profile (PRD §5.13). This is the surface around the
  // Profile component: the header (back button, name, Steam id, the player
  // picker) and the profile load stay hardcoded here. The body is the builtin
  // Profile component (lib/builtins/profile/ProfileView.svelte), mounted in its
  // own frame with the player as its read-only context (04 §3, ruling 34).
  import { untrack } from 'svelte';
  import { getProfile, listPlayers, onLibraryChanged, errText } from '../services.js';
  import { profileBackTarget } from '../nav.js';
  import { listedPlayers } from '../players.js';
  import ComponentFrame from '../components/ComponentFrame.svelte';
  import PlayerAvatar from '../components/PlayerAvatar.svelte';
  import ChildFrame from '../components/ChildFrame.svelte';
  import TabGroup from '../components/TabGroup.svelte';
  import { loadPlacements } from '../componentruntime/placements.js';
  import SuggestInput from '../components/SuggestInput.svelte';
  import ProfileView from '../builtins/profile/ProfileView.svelte';
  import * as S from '../strings/index.js';
  import { seed, remember, playerKey } from '../viewstate.svelte.js';
  import LoadBox from '../components/LoadBox.svelte';
  import { buildHash } from '../router.js';
  import { PROFILE_SCOPE_DEFAULTS, parseProfileScope, profileScopeQuery } from '../profilescope.js';

  // The named tabs (R-G): Overview, Aim, Utility, Combat, Economy, Playstyle, Matches,
  // Reports, Communication. The tab is the route's `tab` query key; an unknown or absent value (an old
  // key such as `others`) is the Overview. The scope controls live on the Trend panel (CR-112).
  // The subtabs of a tab are its `subs` (a tab with more than one panel): the TabGroup draws them, and
  // ProfileView draws each subtab's panels. Overview, Utility, Economy, Communication and Reports have none.
  const PROFILE_TABS = [
    { key: 'overview', label: S.profiles.tabOverview },
    {
      key: 'aim',
      label: S.profiles.tabAim,
      subs: [
        { id: 'speed', label: S.profiles.subSpeed },
        { id: 'weapons', label: S.profiles.subAccuracy },
      ],
    },
    { key: 'utility', label: S.profiles.tabUtility },
    {
      key: 'positioning',
      label: S.profiles.tabPositioning,
      subs: [
        { id: 'heatmaps', label: S.heatmaps.subTabHeatmaps },
        { id: 'zones', label: S.heatmaps.subTabZones },
      ],
    },
    {
      key: 'combat',
      label: S.profiles.tabCombat,
      subs: [
        { id: 'openings', label: S.profilePanels.openingsHeading },
        { id: 'trades', label: S.combat.tradesHeading },
        { id: 'clutches', label: S.profilePanels.clutchesHeading },
      ],
    },
    { key: 'economy', label: S.profiles.tabEconomy },
    {
      key: 'playstyle',
      label: S.profiles.tabPlaystyle,
      subs: [
        { id: 'teammates', label: S.profilePanels.teammatesHeading },
        { id: 'opponents', label: S.profilePanels.opponentsHeading },
      ],
    },
    { key: 'communication', label: S.profiles.tabCommunication },
    {
      key: 'matches',
      label: S.profiles.tabMatches,
      subs: [
        { id: 'matches', label: S.profiles.tabHistory },
        { id: 'maps', label: S.profiles.mapsHeading },
        { id: 'records', label: S.profilePanels.recordsHeading },
      ],
    },
    { key: 'reports', label: S.profiles.tabReports },
  ];
  const PROFILE_ITEMS = PROFILE_TABS.map((t) => ({ id: t.key, label: t.label, subs: t.subs }));
  const SUB_DEFAULTS = Object.fromEntries(PROFILE_TABS.filter((t) => t.subs).map((t) => [t.key, '']));

  // query is the route's own (?back= origin for the return trip).
  // profileBackTarget (lib/nav.js) resolves it.
  let { steamId = null, query = {}, nav = () => {} } = $props();

  let profile = $state(null);
  let profileError = $state('');
  let suggestError = $state('');

  // Player picker: every player in the library (listPlayers('') — the
  // same source the Profiles view and the Library's player facet use),
  // fetched once and filtered client-side by SuggestInput, which owns the
  // dropdown, the keyboard and the dismissal. Picking navigates to the
  // canonical /player/:steamid view. The finder's query is view-local state
  // that restores across navigation (viewstate.svelte.js).
  const finderSeed = seed('player', { q: '' });
  let q = $state(finderSeed.q);
  $effect(() => remember('player', { q }));
  let players = $state([]);

  // The list is read once on mount and again on every library-changed: the
  // read cache marks itself stale on that event, but a read only happens when
  // a view asks, so an import that lands while this view is open (the picker
  // read before the import finished) would otherwise leave the list empty.
  let playersGen = 0;
  function loadPlayers() {
    const my = ++playersGen;
    listPlayers('')
      .then((rows) => {
        if (my === playersGen) players = listedPlayers(rows) || [];
      })
      .catch((e) => {
        if (my === playersGen) suggestError = errText(e);
      });
  }
  $effect(() => {
    loadPlayers();
    const off = onLibraryChanged(() => loadPlayers());
    return () => {
      off?.();
      playersGen++;
    };
  });

  // One generation per profile read: a stale result never lands.
  let profileGen = 0;

  // The profile read (mount AND profileError's Retry): the body goes back to
  // "Loading…" for the flight, so a retry never leaves a stale failure on screen.
  // The profile is never cleared on a switch: the profile subtree (its panels)
  // stays mounted, and each panel shows its own loading state while the new
  // player's data arrives. The header shows only the profile of this player.
  function loadProfile() {
    const sid = steamId;
    const my = ++profileGen;
    profileError = '';
    if (!sid) return;
    getProfile(sid)
      .then((p) => {
        if (my !== profileGen) return;
        profile = p;
        profileError = p ? '' : 'Profile not found.';
      })
      .catch((e) => {
        if (my === profileGen) profileError = errText(e);
      });
  }

  $effect(() => {
    loadProfile();
  });

  function pick(steam) {
    q = '';
    nav(`/player/${steam}`);
  }

  // The Profile component's context: the player, no match or round.
  const profileContext = $derived({ matchId: null, steamId, round: null });
  // The Profile's scope (DESIGN 5.2) lives in the route's query. Its keys are
  // profilescope.js's; the rest of the query (?back=) is kept as it is.
  const scope = $derived(parseProfileScope(query));
  // Only the Trend panel follows the Profile scope (ProfileView passes it down); the other panels are all time.
  function setScope(next) {
    const rest = { ...(query || {}) };
    for (const key of Object.keys(PROFILE_SCOPE_DEFAULTS)) delete rest[key];
    nav(buildHash(`/player/${steamId}`, { ...rest, ...profileScopeQuery(next) }));
  }
  // The profile the header names: this player's, once it has loaded.
  const shownProfile = $derived(profile && profile.steamId === steamId ? profile : null);

  // The active tab, from the route; setTab writes it back and keeps the rest of the query.
  const tab = $derived(PROFILE_TABS.some((t) => t.key === query?.tab) ? query.tab : 'overview');
  function setTab(key) {
    nav(buildHash(`/player/${steamId}`, { ...(query || {}), tab: key }));
  }

  // The subtab picks, one field per tab, in THIS player's registry record (playerKey's
  // `player:<steamId>:subtabs`). A player switch re-seeds them from that player's record, so one
  // player's pick never surfaces under another. The TabGroup falls back to a tab's first subtab.
  // The init captures are wrapped in functions so the compiler's state_referenced_locally gate stays quiet.
  const subKey = $derived(playerKey('subtabs', steamId || ''));
  const initSubKey = () => playerKey('subtabs', steamId || '');
  let lastSubKey = initSubKey();
  let subPicks = $state(seed(lastSubKey, SUB_DEFAULTS));
  $effect(() => {
    const k = subKey;
    if (k !== lastSubKey) {
      lastSubKey = k;
      subPicks = seed(k, SUB_DEFAULTS);
      return;
    }
    if (Object.values(subPicks).some(Boolean)) remember(k, subPicks);
  });

  // A placed profile view (the profile-view surface) replaces the panes, the strip stays.
  let placedViews = $state([]);
  $effect(() => {
    let live = true;
    loadPlacements('profile-view').then(
      (entries) => {
        if (live) placedViews = entries;
      },
      () => {
        if (live) placedViews = [];
      },
    );
    return () => {
      live = false;
    };
  });

  // Return trip: where the button points, and how to name it (the default
  // target is the Profiles list, so the label names it; anything else is
  // simply "Back").
  const backHash = $derived(profileBackTarget(query));
  const backLabel = $derived(backHash === '/profiles' ? 'Profiles' : 'Back');
</script>

<div class="view">
  <header class="view-header prof-head">
    <button class="btn" onclick={() => nav(backHash)}>
      <span class="codicon codicon-arrow-left"></span>
      {backLabel}
    </button>
    {#if shownProfile}
      <PlayerAvatar steam={shownProfile.steamId} />
      <h1 class="prof-name">{shownProfile.name || '—'}</h1>
      <span class="mono muted">{shownProfile.steamId}</span>
    {:else}
      <h1>{S.profiles.h1Player}</h1>
    {/if}
    <div class="spacer"></div>
    <label class="sr-only" for="prof-q">{S.common.searchPlayersAria}</label>
    <SuggestInput
      onerror={(e) => (suggestError = errText(e))}
      id="prof-q"
      wrapClass="prof-picker"
      ariaLabel={S.common.searchPlayersAria}
      items={players}
      kind="player"
      align="end"
      bind:value={q}
      onselect={(p) => pick(p.steamId)}
    />
  </header>

  {#if suggestError}
    <p class="error" role="alert">
      {suggestError}
      <button class="btn small ghost" aria-label={S.common.dismissErrorLine} title={S.common.dismissErrorLine} onclick={() => (suggestError = '')}><span class="codicon codicon-close" aria-hidden="true"></span></button>
    </p>
  {/if}
  {#if profileError}
    <p class="error" role="alert">
      {profileError}
      <button class="btn small" onclick={loadProfile}>{S.profiles.retry}</button>
    </p>
  {/if}

  {#if steamId && !profileError}
    <!-- The profile's tab group: the strip, the panes (ProfileView, one per tab or subtab) and the premount
         walk over every tab and subtab (TabGroup). A placed view replaces the panes, the strip stays. -->
    <TabGroup
      level="top"
      label={S.profiles.tabsLabel}
      items={PROFILE_ITEMS}
      selected={tab}
      onselect={setTab}
      subOf={(id) => subPicks[id]}
      onsubselect={(id, sub) => (subPicks = { ...subPicks, [id]: sub })}
      walkKey={steamId}
      replaced={placedViews.length > 0}
    >
      {#snippet pane(id, sub)}
        <ComponentFrame component={ProfileView} props={{ tab: id, sub, onTab: setTab, scope, onScope: setScope }} context={profileContext} {nav} />
      {/snippet}
      {#snippet placed()}
        {#each placedViews as p (p.key)}
          <ChildFrame name={p.component} props={p.props} context={profileContext} {nav} />
        {/each}
      {/snippet}
    </TabGroup>
  {:else if !profileError}
    <!-- No player chosen yet: an identity placeholder (no steamId, so nothing to load). The shell draws at once. -->
    <div class="prof-hold" aria-hidden="true"></div>
  {/if}
</div>
