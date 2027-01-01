<script>
  // Test harness for CopyButton: the button as a row or the popup mounts it.
  import CopyButton from '../src/lib/components/CopyButton.svelte';
  let { text = 'setpos 1 2 3', onerror = null } = $props();
</script>

<CopyButton {text} label="Copy setup" doneLabel="Copied" {onerror} />
