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

  const SUBS = {
    combat: [
      { id: 'aim', label: S.profiles.aimHeading },
      { id: 'weapons', label: S.profiles.weaponsPrefix.trim() },
      { id: 'utility', label: S.profilePanels.utilityHeading },
      { id: 'matchups', label: S.profilePanels.matchupsHeading },
    ],
    matches: [
      { id: 'matches', label: S.profiles.tabMatches },
      { id: 'records', label: S.profilePanels.recordsHeading },
    ],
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
{:else if tab === 'moments'}
  <spectra.Child name="profile-openings" />
  <spectra.Child name="profile-clutches" />
{:else if tab === 'playstyle'}
  <spectra.Child name="profile-style" />
  <spectra.Child name="profile-teammates" />
{:else if tab === 'combat' || tab === 'matches'}
  <SubTabs label={tab === 'combat' ? S.profiles.tabCombat : S.profiles.tabMatches} items={subItems} selected={current?.id} onselect={pickSub} />
  {#if current?.id === 'aim'}
    <spectra.Child name="profile-aim" />
  {:else if current?.id === 'weapons'}
    <spectra.Child name="profile-weapons" />
  {:else if current?.id === 'utility'}
    <spectra.Child name="profile-utility" />
  {:else if current?.id === 'matchups'}
    <spectra.Child name="profile-matchups" />
  {:else if current?.id === 'matches'}
    <spectra.Child name="profile-history" />
    <spectra.Child name="profile-maps" />
  {:else if current?.id === 'records'}
    <spectra.Child name="profile-records" />
  {/if}
{:else if tab === 'reports'}
  <spectra.Child name="match-reports" props={{ profile: true }} />
{:else if tab === 'rounds'}
  <div class="prof-rounds">
    <div class="prof-rounds-pair">
      <spectra.Child name="profile-sides" />
      <spectra.Child name="profile-economy" />
    </div>
  </div>
{/if}

<style>
  .prof-rounds-pair {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
    gap: 16px;
    align-items: start;
  }
</style>
