<script>
  // ExportProgress — the export window's panel. The export window (exportwindow.js)
  // shows only this: the output path, the settings, a full-width progress bar with
  // the remaining time and the written size, and then the result (no button: the
  // window's own close control closes it). The main window mounts ExportCloseTrap
  // instead and shows no progress.
  // The panel reads the one job store (lib/replay/exportjob.js) and the Go side's
  // spectra:export-progress reports. Closing the window is asked for here (the
  // close trap): during a job the user confirms, which cancels the export first.
  import { onMount, onDestroy } from 'svelte';
  import * as S from '../strings/index.js';
  import { onEvent, exportWindowIO } from '../services.js';
  import { exportJob, applyExportProgress, exitExportWindow } from '../replay/exportjob.js';
  import { exportPixelSize } from '../replay/exportSettings.js';
  import { EVENT_WINDOW_CLOSE_REQUEST, readExportWindowRequest } from '../replay/exportwindow.js';
  import { isExportDestination } from '../replay/exportSettings.js';
  import {
    estimateRemainingMs,
    progressFraction,
    writtenMb,
    remainingText,
    settingsText,
  } from '../replay/exportprogress.js';

  // The close question is drawn here, inside this panel, not in a ConfirmDialog:
  // the export window's App rule hides every shell child except this panel, so a
  // modal mounted beside it would be invisible and still take a keypress.
  let question = $state(null); // { title, message, confirmLabel, cancelLabel } while asked
  let settle = null; // resolves the pending question: true = cancel the export and close
  let keepButton = $state(null);
  let asking = false;
  let unsubscribeProgress = () => {};
  let unsubscribeClose = () => {};
  onMount(() => {
    unsubscribeProgress = onEvent('spectra:export-progress', applyExportProgress);
    unsubscribeClose = onEvent(EVENT_WINDOW_CLOSE_REQUEST, (req) => {
      // Every export window hears the request; only this window's job asks.
      if (req && req.target === 'export' && req.jobId === ownJobId) askExit();
    });
  });
  onDestroy(() => {
    unsubscribeProgress();
    unsubscribeClose();
  });

  // A window opened for a job (its route carries the request) holds that job from
  // the moment it opens: the panel shows and the close is asked for until the job's
  // final result is shown. Without a request, only a running job needs agreement.
  const request = typeof location !== 'undefined' ? readExportWindowRequest(location.hash, { isDestination: isExportDestination }) : null;
  const requested = request !== null;
  const ownJobId = request ? request.jobId : '';
  const job = $derived($exportJob);
  const active = $derived(['queued', 'waiting', 'saving', 'rendering', 'finishing', 'cancelling'].includes(job.status));
  const final = $derived(['done', 'cancelled', 'error'].includes(job.status));
  const needsAgreement = $derived(requested ? !final : active);
  const visible = $derived(requested || job.status !== 'idle');
  const size = $derived(job.settings ? exportPixelSize(job.settings) : null);
  const settingsLine = $derived(size ? settingsText(size, job.settings.fps, S.exportVideo) : '');
  const fraction = $derived(progressFraction(job));
  // The job ended while the question was up: the export is no longer at stake,
  // so the question goes away and the result shows (a later close needs no question).
  $effect(() => {
    if (final && question) answer(false);
  });
  // Focus the safe answer when the question opens, so Enter keeps exporting.
  $effect(() => {
    if (question && keepButton) keepButton.focus();
  });
  const remaining = $derived(
    remainingText(
      estimateRemainingMs({ startedAt: job.startedAt, now: Date.now(), frame: job.frame, frameCount: job.frameCount }),
      S.exportVideo,
    ),
  );
  // The line under the bar: the written size while rendering, else what the job waits on.
  const underBar = $derived.by(() => {
    switch (job.status) {
      case 'waiting':
        return S.exportVideo.analysisWaiting;
      case 'queued':
        return S.exportVideo.jobQueued;
      case 'idle':
      case 'saving':
        return S.exportVideo.jobStarting;
      case 'finishing':
        return S.exportVideo.jobFinishing;
      case 'cancelling':
        return S.exportVideo.jobCancelling;
      case 'rendering':
        return S.fill(S.exportVideo.jobWritten, { mb: writtenMb(job.bytes) });
      default:
        return '';
    }
  });
  const resultText = $derived.by(() => {
    switch (job.status) {
      case 'done':
        return S.fill(S.exportVideo.jobDone, { path: job.dest }) + (job.notice ? ` ${job.notice}` : '');
      case 'cancelled':
        return S.exportVideo.jobCancelled;
      case 'error':
        return S.fill(S.exportVideo.jobError, { error: job.error });
      default:
        return '';
    }
  });

  function answer(ok) {
    const resolve = settle;
    settle = null;
    question = null;
    if (resolve) resolve(ok);
  }
  function ask(q) {
    return new Promise((resolve) => {
      settle = resolve;
      question = q;
    });
  }
  // Escape keeps exporting; Enter activates the focused button (Keep, see above).
  function onQuestionKey(e) {
    if (e.key === 'Escape') {
      e.preventDefault();
      answer(false);
    }
  }

  // The close request from the Go trap. Closing with no job running, or after the
  // job has ended, needs no question. During a job: confirm, then cancel and close.
  // A second close while the question is up is ignored: the question stays.
  async function askExit() {
    if (asking) return;
    asking = true;
    try {
      if (!needsAgreement) {
        await exitExportWindow(exportWindowIO, ownJobId);
        return;
      }
      const ok = await ask({
        title: S.exportVideo.exitTitle,
        message: S.exportVideo.exitExportMessage,
        confirmLabel: S.exportVideo.exitConfirm,
        cancelLabel: S.exportVideo.exitKeep,
      });
      if (!ok) return;
      await exitExportWindow(exportWindowIO, ownJobId);
    } catch (err) {
      console.error('export window: the exit could not complete', err);
    } finally {
      asking = false;
    }
  }

</script>

{#if visible}
  <section class="export-job" aria-label={S.exportVideo.jobRegionLabel} role="status">
    {#if question}
      <div class="export-job-ask" role="alertdialog" tabindex="-1" aria-labelledby="export-ask-title" aria-describedby="export-ask-message" onkeydown={onQuestionKey}>
        <p id="export-ask-title" class="export-ask-title">{question.title}</p>
        <p id="export-ask-message" class="export-ask-message">{question.message}</p>
        <div class="export-ask-actions">
          <button type="button" class="btn" bind:this={keepButton} onclick={() => answer(false)}>{question.cancelLabel}</button>
          <button type="button" class="btn danger" onclick={() => answer(true)}>{question.confirmLabel}</button>
        </div>
      </div>
    {:else if final}
      <p class={["export-job-result", { "export-job-failed": job.status === 'error' }]}>{resultText}</p>
    {:else}
      <div class="export-job-head">
        <p class="export-job-path" title={job.dest}>{job.dest}</p>
        {#if settingsLine}
          <p class="export-job-settings">{settingsLine}</p>
        {/if}
      </div>
      <div class="export-job-bar-row">
        <div
          class={["export-job-bar", { "export-job-bar-indeterminate": fraction === null }]}
          role="progressbar"
          aria-label={S.exportVideo.jobRegionLabel}
          aria-valuemin="0"
          aria-valuemax="100"
          aria-valuenow={fraction === null ? undefined : Math.round(fraction * 100)}
        >
          <div class="export-job-fill" style:width={fraction === null ? '100%' : `${fraction * 100}%`}></div>
        </div>
        {#if job.status === 'rendering'}
          <p class="export-job-remaining">{remaining}</p>
        {/if}
      </div>
      <p class="export-job-under">{underBar}</p>
    {/if}
  </section>
{/if}

<style>
  .export-job {
    box-sizing: border-box;
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 6px;
    padding: 10px 12px;
    background: var(--surface-raised, #222);
    color: inherit;
    font-size: 13px;
  }
  .export-job-head {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .export-job-path,
  .export-job-settings,
  .export-job-result,
  .export-job-under {
    margin: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .export-job-settings {
    opacity: 0.7;
  }
  .export-job-result {
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .export-job-failed {
    color: var(--danger, #e5484d);
  }
  .export-job-bar-row {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .export-job-bar {
    position: relative;
    flex: 1 1 auto;
    height: 8px;
    border-radius: 4px;
    background: rgb(255 255 255 / 0.12);
    overflow: hidden;
  }
  .export-job-fill {
    height: 100%;
    background: var(--accent, #4c8dff);
    transition: width 0.2s linear;
  }
  .export-job-bar-indeterminate .export-job-fill {
    width: 30% !important;
    animation: export-job-slide 1.2s ease-in-out infinite;
  }
  @keyframes export-job-slide {
    from {
      transform: translateX(-100%);
    }
    to {
      transform: translateX(340%);
    }
  }
  .export-job-remaining {
    margin: 0;
    flex: 0 0 auto;
    white-space: nowrap;
    opacity: 0.8;
  }
  .export-job-under {
    opacity: 0.7;
  }
  /* The close question: wraps instead of cutting, and the buttons wrap too. */
  .export-job-ask {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  .export-ask-title,
  .export-ask-message {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .export-ask-title {
    font-weight: 600;
  }
  .export-ask-message {
    opacity: 0.85;
  }
  .export-ask-actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 6px;
  }
  .export-ask-actions .btn {
    flex: 0 1 auto;
    white-space: normal;
  }
</style>
