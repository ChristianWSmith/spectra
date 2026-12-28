<script>
  // CrashNotice — the one-time line after a session ended during heavy work
  // (crashnotice.svelte.js). Closable; the text names the maps when it knows them.
  import { crashNotice, closeCrashNotice } from '../crashnotice.svelte.js';
  import * as S from '../strings/index.js';
</script>

{#if crashNotice.show}
  <div class="crash-notice" role="status">
    <p class="crash-text">
      {S.common.crashNoticeTitle}
      <span class="muted">{S.common.crashNoticeAdvice}</span>
      {#if crashNotice.jobs.length > 0}
        <span class="muted mono">{S.fill(S.common.crashNoticeMaps, { maps: crashNotice.jobs.join(', ') })}</span>
      {/if}
    </p>
    <button class="btn small" aria-label={S.common.crashNoticeClose} onclick={closeCrashNotice}>
      <span class="codicon codicon-close"></span>
    </button>
  </div>
{/if}

<style>
  .crash-notice {
    display: flex;
    align-items: flex-start;
    gap: 0.75rem;
    padding: 0.5rem 0.75rem;
    margin: 0.5rem 0;
    border: 1px solid var(--border, rgba(127, 127, 127, 0.25));
    border-radius: 6px;
  }
  .crash-text {
    flex: 1;
    margin: 0;
    color: var(--text);
  }
  .crash-text > span {
    display: block;
  }
</style>
