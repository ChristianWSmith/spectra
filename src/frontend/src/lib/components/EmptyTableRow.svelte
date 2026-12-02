<script>
  // EmptyTableRow — the one row a table shows when it has nothing to list: the red dot
  // while a table's metric failed (the `empty` presentation from a split table's emptyChip,
  // its tooltip is the failure), and the honest text otherwise.
  import PendingDot from './PendingDot.svelte';

  let { colspan, empty = null, text = '' } = $props();
  // The dot's tone for a failed read: a constant, so the markup names no literal (as Slot.svelte does).
  const FAILED = 'failed';
</script>

<tr>
  <td colspan={colspan} class="muted">
    {#if empty}
      <span title={empty.title || undefined}><PendingDot tone={FAILED} /></span>
    {:else}
      {text}
    {/if}
  </td>
</tr>
