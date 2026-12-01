<script>
  // The Profile component (builtin): the player's panels, composed into the named
  // tabs (R1, PF-02). The tab strip and the scope controls are the surface's
  // (PlayerProfile.svelte); this component mounts the panels of the tab it is given
  // (`tab`, a key from PlayerProfile's PROFILE_TABS; default overview). It reads
  // nothing itself: each panel reads the context it inherits (steamId) through its
  // own read API. The header, the player picker and the profile load stay hardcoded
  // in the surface (PlayerProfile.svelte).
  // onTab: the surface's tab setter (PlayerProfile), handed to the Career panel.
  //
  // Owner ruling R-SUB: a profile tab shows at most two panels. A tab with more
  // (Overview, Aim, Combat, Playstyle, Matches) holds sub-tabs, each with at most two
  // panels. The selection is local and resets to the tab's first sub-tab when the tab changes.
  import { SubTabs, S } from 'spectra/helpers';

  let { spectra, tab = 'overview', onTab = null, scope = null, onScope = null } = $props();

  // The sub-tabs of a tab that holds more than one panel (R-SUB). Overview holds three
  // panels, so Career (Career and Trend, as before) and Sides are its sub-tabs. Aim holds
  // Encounters and Weapons; Combat holds Openings, Trades, Duels and Clutches; Playstyle
  // holds Style and Teammates; Matches holds History, Maps and Records, one panel each.
  // Utility, Positioning and Economy hold a single panel each, with no sub-tabs.
  const SUBS = {
    overview: [
      { id: 'career', label: S.profiles.careerHeading },
      { id: 'sides', label: S.profiles.sidesHeading },
    ],
    aim: [
      { id: 'encounters', label: S.profiles.subEncounters },
      { id: 'weapons', label: S.profiles.weaponsPrefix.trim() },
    ],
    combat: [
      { id: 'openings', label: S.profilePanels.openingsHeading },
      { id: 'trades', label: S.combat.tradesHeading },
      { id: 'duels', label: S.profilePanels.duelsLabel },
      { id: 'clutches', label: S.profilePanels.clutchesHeading },
    ],
    playstyle: [
      { id: 'style', label: S.profilePanels.styleHeading },
      { id: 'teammates', label: S.profilePanels.teammatesHeading },
    ],
    matches: [
      { id: 'matches', label: S.profiles.tabHistory },
      { id: 'maps', label: S.profiles.mapsHeading },
      { id: 'records', label: S.profilePanels.recordsHeading },
    ],
  };

  const TAB_NAMES = {
    overview: S.profiles.tabOverview,
    aim: S.profiles.tabAim,
    combat: S.profiles.tabCombat,
    playstyle: S.profiles.tabPlaystyle,
    matches: S.profiles.tabMatches,
  };

  // The sub-tab choice, keyed by the tab it was made on: a choice made on another tab
  // does not apply here, so the first sub-tab shows again when the tab changes.
  let picked = $state({ tab: '', id: '' });
  const subItems = $derived(SUBS[tab] || []);
  const sub = $derived(picked.tab === tab && picked.id ? picked.id : subItems[0]?.id);
  const current = $derived(subItems.find((s) => s.id === sub) || subItems[0]);
  function pickSub(id) {
    picked = { tab, id };
  }
</script>

{#if subItems.length}
  <SubTabs label={TAB_NAMES[tab]} items={subItems} selected={current?.id} onselect={pickSub} />
  {#if current?.id === 'career'}
    <spectra.Child name="profile-career" props={{ onTab }} />
    <spectra.Child name="profile-trend" props={{ scope, onScope }} />
  {:else if current?.id === 'sides'}
    <spectra.Child name="profile-sides" />
  {:else if current?.id === 'encounters'}
    <spectra.Child name="profile-aim" />
  {:else if current?.id === 'weapons'}
    <spectra.Child name="profile-weapons" />
  {:else if current?.id === 'openings'}
    <spectra.Child name="profile-openings" />
  {:else if current?.id === 'trades'}
    <spectra.Child name="profile-trades" />
  {:else if current?.id === 'duels'}
    <spectra.Child name="profile-matchups" />
  {:else if current?.id === 'clutches'}
    <spectra.Child name="profile-clutches" />
  {:else if current?.id === 'style'}
    <spectra.Child name="profile-style" />
  {:else if current?.id === 'teammates'}
    <spectra.Child name="profile-teammates" />
  {:else if current?.id === 'matches'}
    <spectra.Child name="profile-history" />
  {:else if current?.id === 'maps'}
    <spectra.Child name="profile-maps" />
  {:else if current?.id === 'records'}
    <spectra.Child name="profile-records" />
  {/if}
{:else if tab === 'utility'}
  <spectra.Child name="profile-utility" />
{:else if tab === 'positioning'}
  <spectra.Child name="profile-positioning" />
{:else if tab === 'economy'}
  <spectra.Child name="profile-economy" />
{:else if tab === 'reports'}
  <spectra.Child name="match-reports" props={{ profile: true }} />
{/if}
