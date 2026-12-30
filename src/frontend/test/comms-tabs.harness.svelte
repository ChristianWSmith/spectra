<script>
  // The mount the comms-tabs harness drives: one of the three Communication surfaces (the Match tab
  // set, the Profile view or the Map panel), each in its own frame with the context the page gives it
  // (comms-tabs.dom.mjs). The Match tab set mounts the Communication tab as its panel, so the tab's
  // pre-mount and its state are the real ones.
  import ComponentFrame from '../src/lib/components/ComponentFrame.svelte';
  import MatchTabs from '../src/lib/builtins/match/MatchTabs.svelte';
  import ProfileView from '../src/lib/builtins/profile/ProfileView.svelte';
  import MapPanel from '../src/lib/builtins/map/MapPanel.svelte';

  let { which, context, props = {}, reads, nav } = $props();
  const COMPONENT = $derived(which === 'match' ? MatchTabs : which === 'profile' ? ProfileView : MapPanel);
</script>

<ComponentFrame component={COMPONENT} {context} {props} {reads} {nav} />
