<script>
  // The mount the map-reports harness drives: the map page's body (MapPanel)
  // in its own frame, the way the map view mounts it, with the context the
  // frame gives (test/reports-map.dom.mjs).
  import ComponentFrame from '../src/lib/components/ComponentFrame.svelte';
  import MapPanel from '../src/lib/builtins/map/MapPanel.svelte';

  let { context, props = {}, reads, nav } = $props();
</script>

<ComponentFrame component={MapPanel} {context} {props} {reads} {nav} />
