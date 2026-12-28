<script>
  // Test harness for Dialog's keyboard rule: a window bubble listener stands in
  // for a page-level handler (replay input, the zone editor, and the rest), so
  // the driver can see which keys reach the page behind a dialog. The dialog
  // is mounted with the prop set by the driver (dismissable false = locked).
  import Dialog from './Dialog.svelte';
  let { dismissable = false, onClose = () => {} } = $props();
  if (typeof window !== 'undefined' && !window.__pageKeys) {
    window.__pageKeys = [];
    window.addEventListener('keydown', (e) => window.__pageKeys.push(e.key));
  }
</script>

<Dialog open={true} label="Locked" {dismissable} {onClose}>
  <button id="inside">Inside</button>
</Dialog>
<button id="outside">Outside</button>
