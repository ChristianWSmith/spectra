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
  // The Overview tab shows its three panels together (Career, Trend, Sides), with no sub-tabs.
  // A tab with more than one panel holds sub-tabs; the selection is local and resets to the
  // tab's first sub-tab when the tab changes.
  import { untrack } from 'svelte';
  import { SubTabs, S } from 'spectra/helpers';

  // `premounted`: the ids of this tab's sub-tab panels the surface has pre-mounted (hidden), one
  // per step (PlayerProfile). A sub-tab panel is kept mounted once shown, as the tabs are.
  let { spectra, tab = 'overview', onTab = null, scope = null, onScope = null, premounted = [] } = $props();

  // The sub-tabs of a tab that holds more than one panel. Aim holds Encounters and
  // Weapons; Combat holds Openings, Trades and Clutches; Playstyle holds Teammates
  // and Opponents; Matches holds History, Maps and Records. Overview, Utility, Positioning and
  // Economy have no sub-tabs.
  const SUBS = {
    aim: [
      { id: 'encounters', label: S.profiles.subEncounters },
      { id: 'weapons', label: S.profiles.weaponsPrefix.trim() },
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
  };

  const TAB_NAMES = {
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
      <div class="prof-subpane" data-sub={s.id} class:warm-hidden={s.id !== current?.id} style:display={s.id === current?.id ? 'contents' : null}>
        {@render subChild(s.id)}
      </div>
    {/if}
  {/each}
{:else if tab === 'utility'}
  <spectra.Child name="profile-utility" />
{:else if tab === 'positioning'}
  <spectra.Child name="profile-positioning" />
{:else if tab === 'economy'}
  <spectra.Child name="profile-economy" />
{:else if tab === 'reports'}
  <spectra.Child name="match-reports" props={{ profile: true }} />
{/if}

{#snippet subChild(id)}
  {#if id === 'encounters'}
    <spectra.Child name="profile-aim" />
    <spectra.Child name="profile-aim-byweapon" />
  {:else if id === 'weapons'}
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
  {/if}
{/snippet}
