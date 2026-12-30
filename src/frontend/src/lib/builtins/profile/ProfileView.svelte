<script>
  // The Profile component (builtin): the player's panels, composed into the named
  // tabs (R1, PF-02). The tab strip and the scope controls are the surface's
  // (PlayerProfile.svelte); this component mounts the panels of the tab it is given
  // (`tab`, a key from PlayerProfile's PROFILE_TABS; default overview). It makes
  // no data reads itself: each panel reads the context it inherits (steamId) through its
  // own read API. The header, the player picker and the profile load stay hardcoded
  // in the surface (PlayerProfile.svelte).
  // onTab: the surface's tab setter (PlayerProfile), handed to the Career panel.
  //
  // The Overview tab shows its three panels together (Career, Trend, Sides), with no sub-tabs.
  // A tab with more than one panel holds sub-tabs; each tab keeps its own pick in the view
  // registry under the player (playerKey, viewstate.svelte.js) — a top-tab switch and a
  // leave-and-return restore it, and a player switch re-seeds from that player's record.
  // The URL keeps owning the top tab (PlayerProfile's ?tab=); the registry never touches it.
  import { untrack } from 'svelte';
  import { SubTabs, S, seed, remember, playerKey } from 'spectra/helpers';

  // `premounted`: the ids of this tab's sub-tab panels the surface has pre-mounted (hidden), one
  // per step (PlayerProfile). A sub-tab panel is kept mounted once shown, as the tabs are.
  // `context`: the surface's read-only context, which carries the player (steamId) the record is
  // keyed by; the host always mounts this component with it (PlayerProfile's profile context).
  let { spectra, context = null, tab = 'overview', onTab = null, scope = null, onScope = null, premounted = [] } = $props();

  // The sub-tabs of a tab that holds more than one panel. Aim holds Speed and
  // Accuracy; Combat holds Openings, Trades and Clutches; Playstyle holds Teammates
  // and Opponents; Matches holds History, Maps and Records; Positioning holds
  // Heatmaps and Zones. Overview, Utility and Economy have no sub-tabs.
  const SUBS = {
    aim: [
      { id: 'speed', label: S.profiles.subSpeed },
      { id: 'weapons', label: S.profiles.subAccuracy },
    ],
    combat: [
      { id: 'openings', label: S.profilePanels.openingsHeading },
      { id: 'trades', label: S.combat.tradesHeading },
      { id: 'clutches', label: S.profilePanels.clutchesHeading },
    ],
    playstyle: [
      { id: 'teammates', label: S.profilePanels.teammatesHeading },
      { id: 'opponents', label: S.profilePanels.opponentsHeading },
    ],
    matches: [
      { id: 'matches', label: S.profiles.tabHistory },
      { id: 'maps', label: S.profiles.mapsHeading },
      { id: 'records', label: S.profilePanels.recordsHeading },
    ],
    positioning: [
      { id: 'heatmaps', label: S.heatmaps.subTabHeatmaps },
      { id: 'zones', label: S.heatmaps.subTabZones },
    ],
  };

  const TAB_NAMES = {
    aim: S.profiles.tabAim,
    combat: S.profiles.tabCombat,
    playstyle: S.profiles.tabPlaystyle,
    matches: S.profiles.tabMatches,
    positioning: S.profiles.tabPositioning,
  };

  // The sub-tab choice: one field per tab in THIS player's registry record (playerKey's
  // `player:<steamId>:subtabs`, the Match sub-tabs' record shape at the player's key). Each
  // tab keeps its own pick across a top-tab switch and a leave-and-return; a tab with no
  // pick yet shows its first sub-tab; a player switch re-seeds the field from the incoming
  // player's record, so one player's pick never surfaces under another.
  const subItems = $derived(SUBS[tab] || []);
  const subKey = $derived(playerKey('subtabs', context?.steamId || ''));
  // The init capture reads the context's id directly (a derived value read at init would
  // keep only its first value); the effect reads the derived key, so it re-runs when the
  // player changes without a remount (matchRecord's self-ordering: the new record lands
  // before any write can reach the key). Both captures are wrapped in functions so their
  // references are not in the initializers — the compiler's state_referenced_locally
  // gate stays quiet — and are still called right here, so they capture the same values
  // at the same time as before.
  const initLastKey = () => playerKey('subtabs', context?.steamId || '');
  let lastKey = initLastKey();
  const initPicked = () => seed(lastKey, { [tab]: '' })[tab] || '';
  let picked = $state(initPicked());
  $effect(() => {
    const k = subKey;
    if (k !== lastKey) {
      lastKey = k;
      picked = seed(k, { [tab]: '' })[tab] || '';
      return;
    }
    if (picked) remember(k, { [tab]: picked });
  });
  const sub = $derived(subItems.some((s) => s.id === picked) ? picked : subItems[0]?.id);
  const current = $derived(subItems.find((s) => s.id === sub) || subItems[0]);
  function pickSub(id) {
    picked = id;
  }
  // The sub-tab panels shown at least once: they stay mounted, hidden while another is shown.
  let shownOnce = $state({});
  $effect(() => {
    const id = current?.id;
    if (id) untrack(() => {
      if (!shownOnce[id]) shownOnce = { ...shownOnce, [id]: true };
    });
  });
  const isMounted = (id) => id === current?.id || premounted.includes(id) || !!shownOnce[id];
</script>

{#if tab === 'overview'}
  <spectra.Child name="profile-career" props={{ onTab }} />
  <spectra.Child name="profile-trend" props={{ scope, onScope }} />
  <spectra.Child name="profile-sides" />
{:else if subItems.length}
  <SubTabs label={TAB_NAMES[tab]} items={subItems} selected={current?.id} onselect={pickSub} />
  {#each subItems as s (s.id)}
    {#if isMounted(s.id)}
      <div class={["prof-subpane", { "warm-hidden": s.id !== current?.id }]} data-sub={s.id} style:display={s.id === current?.id ? 'contents' : null}>
        {@render subChild(s.id)}
      </div>
    {/if}
  {/each}
{:else if tab === 'utility'}
  <spectra.Child name="profile-utility" />
{:else if tab === 'economy'}
  <spectra.Child name="profile-economy" />
{:else if tab === 'communication'}
  <spectra.Child name="profile-comms" />
{:else if tab === 'reports'}
  <spectra.Child name="match-reports" props={{ surface: 'profile' }} />
{/if}

{#snippet subChild(id)}
  {#if id === 'speed'}
    <!-- The Speed sub-tab: its cards first, then the by-weapon times. -->
    <spectra.Child name="profile-aim" props={{ stats: 'speed' }} />
    <spectra.Child name="profile-aim-byweapon" />
  {:else if id === 'weapons'}
    <!-- The Accuracy sub-tab: its cards first, then the weapons table. -->
    <spectra.Child name="profile-aim" props={{ stats: 'accuracy' }} />
    <spectra.Child name="profile-weapons" />
  {:else if id === 'openings'}
    <spectra.Child name="profile-openings" />
    <spectra.Child name="profile-openings-bymatch" />
  {:else if id === 'trades'}
    <spectra.Child name="profile-trades" />
  {:else if id === 'clutches'}
    <spectra.Child name="profile-clutches" />
    <spectra.Child name="profile-clutches-situations" />
  {:else if id === 'teammates'}
    <spectra.Child name="profile-teammates" />
  {:else if id === 'opponents'}
    <spectra.Child name="profile-opponents" />
  {:else if id === 'matches'}
    <spectra.Child name="profile-history" />
  {:else if id === 'maps'}
    <spectra.Child name="profile-maps" />
  {:else if id === 'records'}
    <spectra.Child name="profile-records" />
  {:else if id === 'heatmaps'}
    <spectra.Child name="profile-positioning" />
  {:else if id === 'zones'}
    <spectra.Child name="profile-zones" />
  {/if}
{/snippet}
