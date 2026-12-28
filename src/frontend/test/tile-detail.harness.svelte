<script>
  // Test harness for TileDetailChoice: the map detail selector as the CS2 data dialog mounts it.
  import TileDetailChoice from '../src/lib/components/TileDetailChoice.svelte';
  let { disabled = false } = $props();
</script>

<TileDetailChoice {disabled} />
