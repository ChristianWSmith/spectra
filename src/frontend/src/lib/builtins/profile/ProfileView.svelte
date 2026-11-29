<script>
  // The Profile component (builtin): the player's panels, composed. It reads
  // nothing itself: each panel reads the context it inherits (steamId) through
  // its own read API. The header, the player picker and the profile load stay
  // hardcoded in the surface (PlayerProfile.svelte).
  let { spectra } = $props();
</script>

<spectra.Child name="profile-career" />
<spectra.Child name="profile-trend" />
<div class="prof-splits">
  <spectra.Child name="profile-sides" />
  <spectra.Child name="profile-maps" />
  <spectra.Child name="profile-weapons" />
</div>
<spectra.Child name="profile-aim" />
<spectra.Child name="profile-openings" />
<spectra.Child name="profile-clutches" />
<spectra.Child name="profile-utility" />
<spectra.Child name="profile-style" />
<spectra.Child name="profile-economy" />
<spectra.Child name="profile-teammates" />
<spectra.Child name="profile-records" />
<spectra.Child name="profile-history" />
