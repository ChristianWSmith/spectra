<script>
  // The mount the reports-subtabs harness drives: the Reports builtin in its
  // own frame, with the surface's props (embedded for the Match tab, profile
  // for the Profile tab, map for the Map tab, none for the standalone route)
  // and the context the frame gives (test/reports-subtabs.dom.mjs).
  import ComponentFrame from '../src/lib/components/ComponentFrame.svelte';
  import ReportsView from '../src/lib/builtins/reports/ReportsView.svelte';

  let { context, props = {}, nav } = $props();
</script>

<ComponentFrame component={ReportsView} {context} {props} {nav} />
