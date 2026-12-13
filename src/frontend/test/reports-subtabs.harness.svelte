<script>
  // The mount the reports harnesses drive: the Reports builtin in its own
  // frame, with its required surface prop ('match' | 'profile' | 'map') and
  // the context the frame gives (test/reports-subtabs.dom.mjs).
  import ComponentFrame from '../src/lib/components/ComponentFrame.svelte';
  import ReportsView from '../src/lib/builtins/reports/ReportsView.svelte';

  let { context, props = {}, nav } = $props();
</script>

<ComponentFrame component={ReportsView} {context} {props} {nav} />
