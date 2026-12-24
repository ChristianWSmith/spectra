<script>
  // ExportProgress — the "Export video" job panel. It reads the one job store
  // (lib/replay/exportjob.js) and the Go side's spectra:export-progress
  // reports, and offers Cancel while the export runs. The App shell mounts it,
  // so the panel stays up on every view. Renders nothing while idle.
  import { onMount, onDestroy } from 'svelte';
  import * as S from '../strings/index.js';
  import { onEvent } from '../services.js';
  import { exportJob, cancelVideoExport, applyExportProgress, dismissExportJob } from '../replay/exportjob.js';
  import ErrorBanner from './ErrorBanner.svelte';

  let unsubscribe = () => {};
  onMount(() => {
    unsubscribe = onEvent('spectra:export-progress', applyExportProgress);
  });
  onDestroy(() => unsubscribe());

  const job = $derived($exportJob);
  const active = $derived(['waiting', 'saving', 'rendering', 'finishing', 'cancelling'].includes(job.status));
  const visible = $derived(job.status !== 'idle');
  const written = $derived(job.bytes > 0 ? (job.bytes / (1024 * 1024)).toFixed(1) : '0.0');
</script>

{#if visible}
  <section class="export-job" aria-label={S.exportVideo.jobRegionLabel} role="status">
    {#if job.note}
      <p class="export-job-note">{job.note}</p>
    {/if}
    {#if job.status === 'error'}
      <ErrorBanner ondismiss={dismissExportJob} dismissLabel={S.exportVideo.jobDismiss}>
        {S.fill(S.exportVideo.jobError, { error: job.error })}
      </ErrorBanner>
    {:else}
      <p class="export-job-line">
        {#if job.status === 'waiting'}
          {S.exportVideo.analysisWaiting}
        {:else if job.status === 'saving'}
          {S.exportVideo.jobSaving}
        {:else if job.status === 'rendering'}
          {job.frameCount > 0
            ? S.fill(S.exportVideo.jobRendering, { done: job.frame, total: job.frameCount })
            : S.exportVideo.jobRenderingOpen}
          <span class="export-job-meta">{S.fill(S.exportVideo.jobWritten, { mb: written })}</span>
        {:else if job.status === 'finishing'}
          {S.exportVideo.jobFinishing}
        {:else if job.status === 'cancelling'}
          {S.exportVideo.jobCancelling}
        {:else if job.status === 'done'}
          {S.fill(S.exportVideo.jobDone, { path: job.dest })}
        {:else if job.status === 'cancelled'}
          {S.exportVideo.jobCancelled}
        {/if}
      </p>
      {#if active && job.status !== 'saving'}
        <!-- Disabled while cancelling. The guard covers a click that still reaches the handler. -->
        <button
          class="btn small"
          disabled={job.status === 'cancelling'}
          onclick={() => {
            if (job.status !== 'cancelling') cancelVideoExport();
          }}>{S.exportVideo.jobCancel}</button
        >
      {:else if !active}
        <button class="btn small" aria-label={S.exportVideo.jobDismiss} onclick={dismissExportJob}>
          <span class="codicon codicon-close" aria-hidden="true"></span>
        </button>
      {/if}
    {/if}
  </section>
{/if}

<style>
  .export-job {
    position: fixed;
    right: 16px;
    bottom: 16px;
    z-index: 40;
    display: flex;
    align-items: center;
    gap: 10px;
    max-width: min(520px, calc(100vw - 32px));
    padding: 8px 12px;
    border-radius: 6px;
    background: var(--surface-raised, #222);
    color: inherit;
    box-shadow: 0 2px 10px rgb(0 0 0 / 0.35);
  }
  .export-job-line {
    margin: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .export-job-meta {
    margin-left: 8px;
    opacity: 0.7;
  }
</style>
