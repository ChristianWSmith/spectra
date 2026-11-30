<script>
  // The Profile component (builtin): the player's panels, composed into six named
  // tabs (R1, PF-02). The tab strip and the scope controls are the surface's
  // (PlayerProfile.svelte); this component mounts the panels of the tab it is given
  // (`tab`, a key from PlayerProfile's PROFILE_TABS; default overview). It reads
  // nothing itself: each panel reads the context it inherits (steamId) through its
  // own read API. The header, the player picker and the profile load stay hardcoded
  // in the surface (PlayerProfile.svelte).
  // onTab: the surface's tab setter (PlayerProfile), handed to the Career panel.
  //
  // Owner ruling R-SUB: a profile tab shows at most two panels. A tab with more
  // (Combat, Matches) holds sub-tabs, each with at most two panels. The selection is local and resets to the tab's first sub-tab when the tab changes.
  import { SubTabs, S } from 'spectra/helpers';

  let { spectra, tab = 'overview', onTab = null, scope = null, onScope = null } = $props();

  // The sub-tabs of a tab that holds more than one panel (R-SUB). Playstyle holds three panels
  // (Style, Sides, Economy), so each is a sub-tab of one panel. Matches holds three
  // (History, Maps, Records), one panel each.
  const SUBS = {
    playstyle: [
      { id: 'style', label: S.profilePanels.styleHeading },
      { id: 'sides', label: S.profiles.sidesHeading },
      { id: 'economy', label: S.economy.panelEconomy },
    ],
    combat: [
      { id: 'aim', label: S.profiles.aimHeading },
      { id: 'weapons', label: S.profiles.weaponsPrefix.trim() },
      { id: 'utility', label: S.profilePanels.utilityHeading },
      { id: 'trades', label: S.combat.tradesHeading },
      { id: 'openings', label: S.profilePanels.openingsHeading },
      { id: 'clutches', label: S.profilePanels.clutchesHeading },
    ],
    others: [
      { id: 'teammates', label: S.profilePanels.teammatesHeading },
      { id: 'opponents', label: S.profilePanels.opponentsLabel },
    ],
    matches: [
      { id: 'matches', label: S.profiles.tabHistory },
      { id: 'maps', label: S.profiles.mapsHeading },
      { id: 'records', label: S.profilePanels.recordsHeading },
    ],
  };

  const TAB_NAMES = {
    combat: S.profiles.tabCombat,
    playstyle: S.profiles.tabPlaystyle,
    others: S.profiles.tabOthers,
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

{#if tab === 'overview'}
  <spectra.Child name="profile-career" props={{ onTab }} />
  <spectra.Child name="profile-trend" props={{ scope, onScope }} />
{:else if subItems.length}
  <SubTabs label={TAB_NAMES[tab]} items={subItems} selected={current?.id} onselect={pickSub} />
  {#if current?.id === 'style'}
    <spectra.Child name="profile-style" />
  {:else if current?.id === 'sides'}
    <spectra.Child name="profile-sides" />
  {:else if current?.id === 'economy'}
    <spectra.Child name="profile-economy" />
  {:else if current?.id === 'aim'}
    <spectra.Child name="profile-aim" />
  {:else if current?.id === 'weapons'}
    <spectra.Child name="profile-weapons" />
  {:else if current?.id === 'utility'}
    <spectra.Child name="profile-utility" />
  {:else if current?.id === 'trades'}
    <spectra.Child name="profile-trades" />
  {:else if current?.id === 'openings'}
    <spectra.Child name="profile-openings" />
  {:else if current?.id === 'clutches'}
    <spectra.Child name="profile-clutches" />
  {:else if current?.id === 'teammates'}
    <spectra.Child name="profile-teammates" />
  {:else if current?.id === 'opponents'}
    <spectra.Child name="profile-matchups" />
  {:else if current?.id === 'matches'}
    <spectra.Child name="profile-history" />
  {:else if current?.id === 'maps'}
    <spectra.Child name="profile-maps" />
  {:else if current?.id === 'records'}
    <spectra.Child name="profile-records" />
  {/if}
{:else if tab === 'reports'}
  <spectra.Child name="match-reports" props={{ profile: true }} />
{/if}
