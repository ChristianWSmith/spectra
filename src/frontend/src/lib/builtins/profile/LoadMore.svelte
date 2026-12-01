<script>
  // The load-more control under a paged Profile table: it shows while the table holds
  // rows past the shown page, and each press adds the next page (paging.svelte.js).
  import { S, fill } from 'spectra/helpers';

  let { pager, total } = $props();
</script>

{#if total > pager.shown}
  <div class="prof-more">
    <button type="button" class="btn small" onclick={pager.more}>{fill(S.profilePanels.loadMoreRows, { n: pager.size })}</button>
  </div>
{/if}

<style>
  .prof-more {
    display: flex;
    justify-content: center;
    margin-top: 8px;
  }
</style>
