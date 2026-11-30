<script>
  // The Profile component (builtin): the player's panels, composed into six named
  // tabs (R1, PF-02). The tab strip and the scope controls are the surface's
  // (PlayerProfile.svelte); this component mounts the panels of the tab it is given
  // (`tab`, a key from PlayerProfile's PROFILE_TABS; default overview). It reads
  // nothing itself: each panel reads the context it inherits (steamId) through its
  // own read API. The header, the player picker and the profile load stay hardcoded
  // in the surface (PlayerProfile.svelte).
  // onTab: the surface's tab setter (PlayerProfile), handed to the Career panel.
  let { spectra, tab = 'overview', onTab = null } = $props();
</script>

{#if tab === 'overview'}
  <spectra.Child name="profile-career" props={{ onTab }} />
  <spectra.Child name="profile-trend" />
{:else if tab === 'combat'}
  <spectra.Child name="profile-aim" />
  <spectra.Child name="profile-weapons" />
  <spectra.Child name="profile-utility" />
  <spectra.Child name="profile-matchups" />
{:else if tab === 'moments'}
  <spectra.Child name="profile-openings" />
  <spectra.Child name="profile-clutches" />
{:else if tab === 'rounds'}
  <div class="prof-rounds">
    <div class="prof-rounds-pair">
      <spectra.Child name="profile-sides" />
      <spectra.Child name="profile-economy" />
    </div>
    <spectra.Child name="profile-maps" />
  </div>
{:else if tab === 'playstyle'}
  <spectra.Child name="profile-style" />
  <spectra.Child name="profile-teammates" />
{:else}
  <spectra.Child name="profile-history" />
  <spectra.Child name="profile-records" />
{/if}

<style>
  .prof-rounds-pair {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
    gap: 16px;
    align-items: start;
  }
</style>
