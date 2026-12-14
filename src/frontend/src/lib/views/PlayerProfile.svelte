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
  import SurfaceView from '../components/SurfaceView.svelte';
  import SuggestInput from '../components/SuggestInput.svelte';
  import ProfileView from '../builtins/profile/ProfileView.svelte';
  import * as S from '../strings/index.js';
  import { seed, remember } from '../viewstate.svelte.js';
  import LoadBox from '../components/LoadBox.svelte';
  import { buildHash } from '../router.js';
  import { PROFILE_SCOPE_DEFAULTS, parseProfileScope, profileScopeQuery } from '../profilescope.js';
  import { PREMOUNT_TAB_STEP_MS, PREMOUNT_SUBTAB_STEP_MS, staggerWarm } from '../warm.js';

  // The named tabs (R-G): Overview, Aim, Utility, Combat, Economy, Playstyle, Matches,
  // Reports. The tab is the route's `tab` query key; an unknown or absent value (an old
  // key such as `others`) is the Overview. The scope controls live on the Trend panel (CR-112).
  const PROFILE_TABS = [
    { key: 'overview', label: S.profiles.tabOverview },
    { key: 'aim', label: S.profiles.tabAim },
    { key: 'utility', label: S.profiles.tabUtility },
    { key: 'positioning', label: S.profiles.tabPositioning },
    { key: 'combat', label: S.profiles.tabCombat },
    { key: 'economy', label: S.profiles.tabEconomy },
    { key: 'playstyle', label: S.profiles.tabPlaystyle },
    { key: 'matches', label: S.profiles.tabMatches },
    { key: 'reports', label: S.profiles.tabReports },
  ];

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

  // Pre-mount (owner request): the other profile tabs mount hidden after the
  // overview, one per PREMOUNT_TAB_STEP_MS (lib/warm.js), so each tab's reads run
  // before the user clicks it. The active tab mounts at once.
  // Sub-tab panels ride the same queue (ProfileView renders them): each tab is followed
  // by its own sub-tab panels that are not shown, one per PREMOUNT_SUBTAB_STEP_MS, so a
  // sub-tab panel mounts after its tab's first paint. A new player restarts the stagger
  // for what is not yet mounted; a mounted panel is never mounted twice; a failed profile
  // or unmount clears the pending timer.
  // The sub-tab ids of each tab, in ProfileView's SUBS order (the first is the one shown
  // when the tab mounts, so it is not pre-mounted). premounted.test.js pins them to SUBS.
  const PROFILE_SUB_IDS = {
    aim: ['speed', 'weapons'],
    combat: ['openings', 'trades', 'clutches'],
    playstyle: ['teammates', 'opponents'],
    matches: ['matches', 'maps', 'records'],
    positioning: ['heatmaps', 'zones'],
  };
  let seen = $state({});
  let subSeen = $state({});
  $effect(() => {
    if (!seen[tab]) seen = { ...seen, [tab]: true };
  });
  const premountedOf = (t) => (PROFILE_SUB_IDS[t] || []).filter((id) => subSeen[`${t}/${id}`]);
  function premountQueue() {
    const out = [];
    for (const { key: t } of PROFILE_TABS) {
      if (t === 'overview') continue;
      if (t !== tab && !seen[t]) out.push({ tab: t });
      for (const id of (PROFILE_SUB_IDS[t] || []).slice(1)) {
        if (!subSeen[`${t}/${id}`]) out.push({ tab: t, id });
      }
    }
    return out;
  }
  $effect(() => {
    void steamId;
    if (!steamId || profileError) return;
    const queue = untrack(() => premountQueue());
    // The walk is the shared staggerWarm (lib/warm.js): one item per step on the
    // setTimeout chain, the queue built once above, and this effect's cleanup
    // cancelling the pending timer (unmount, or a new player's stagger).
    return staggerWarm(queue, {
      delayOf: (item) => (item.id === undefined ? PREMOUNT_TAB_STEP_MS : PREMOUNT_SUBTAB_STEP_MS),
      apply: (item) => {
        if (item.id === undefined) {
          if (!seen[item.tab]) seen = { ...seen, [item.tab]: true };
        } else {
          const k = `${item.tab}/${item.id}`;
          if (!subSeen[k]) subSeen = { ...subSeen, [k]: true };
        }
      },
    });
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
    <div class="tabs" role="tablist" aria-label={S.profiles.tabsLabel}>
      {#each PROFILE_TABS as t (t.key)}
        <button
          type="button"
          role="tab"
          id="prof-tab-{t.key}"
          class="tab"
          class:active={tab === t.key}
          aria-selected={tab === t.key}
          aria-controls="prof-tabpanel"
          tabindex={tab === t.key ? 0 : -1}
          onclick={() => setTab(t.key)}>{t.label}</button
        >
      {/each}
    </div>
    <div class="prof-tabpanel" id="prof-tabpanel" role="tabpanel" aria-labelledby="prof-tab-{tab}">
      <!-- The Profile view: the placed component(s) when the user has used one as
           their profile view, else the default Profile component, mounted with the
           active tab. It mounts with the player, so the panels hold their place while
           the profile loads, and it leaves with a failed profile read (the error line
           stands instead). A placed view replaces the tabs' panels. -->
      <SurfaceView surface="profile-view" context={profileContext} {nav}>
        {#snippet fallback()}
          {#each PROFILE_TABS as t (t.key)}
            {#if t.key === tab || seen[t.key]}
              <div class="prof-premount" data-tab={t.key} class:warm-hidden={t.key !== tab} style:display={t.key === tab ? 'contents' : null}>
                <ComponentFrame component={ProfileView} props={{ tab: t.key, onTab: setTab, scope, onScope: setScope, premounted: premountedOf(t.key) }} context={profileContext} {nav} />
              </div>
            {/if}
          {/each}
        {/snippet}
      </SurfaceView>
    </div>
  {:else if !profileError}
    <!-- No player chosen yet: an identity placeholder (no steamId, so nothing to load). The shell draws at once. -->
    <div class="prof-hold" aria-hidden="true"></div>
  {/if}
</div>
