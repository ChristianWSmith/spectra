<script>
  // The Profile content (builtin): the panels of one tab, or of one of its subtabs. PlayerProfile's
  // TabGroup draws the strips and the panes and passes each pane its `tab` and `sub` (sub is null for a
  // tab with no subtabs). This component holds no pick and no walk; each panel reads the context it
  // inherits (steamId) through its own read API. The header, the player picker and the profile load
  // stay hardcoded in the surface (PlayerProfile.svelte).
  // onTab: the surface's tab setter (PlayerProfile), handed to the Career panel.
  // The Overview tab shows its three panels together (Career, Trend, Sides).
  let { spectra, tab = 'overview', sub = null, onTab = null, scope = null, onScope = null } = $props();
</script>

{#if sub}
  {@render subChild(sub)}
{:else if tab === 'overview'}
  <spectra.Child name="profile-career" props={{ onTab }} />
  <spectra.Child name="profile-trend" props={{ scope, onScope }} />
  <spectra.Child name="profile-sides" />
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
