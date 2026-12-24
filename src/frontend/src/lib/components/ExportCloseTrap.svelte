<script>
  // ExportCloseTrap — the main window's exit trap for an export. Closing the main
  // window ends a running export (exportwindow.go, main.go), so while a job runs the
  // Go side holds this window's close and the trap asks first. Confirming cancels
  // the export and closes; declining keeps the window open. It renders no progress.
  import { onMount, onDestroy } from 'svelte';
  import * as S from '../strings/index.js';
  import { onEvent, exportWindowIO } from '../services.js';
  import { activeJobs, cancelVideoExport } from '../replay/exportjob.js';
  import { EVENT_WINDOW_CLOSE_REQUEST } from '../replay/exportwindow.js';
  import ConfirmDialog from './ConfirmDialog.svelte';

  // One claim on the main window's close trap per live job: the trap stays armed
  // while any export runs, and is released only when the last one ends.
  let held = new Set();

  let confirm = $state(null);
  let asking = false;
  let unsubscribe = () => {};
  onMount(() => {
    unsubscribe = onEvent(EVENT_WINDOW_CLOSE_REQUEST, (req) => {
      if (req && req.target === 'main') askClose();
    });
  });

  // The trap is armed for the duration of each job: a job that starts claims it,
  // and a job that ends releases its claim.
  function setClaim(jobId, on) {
    Promise.resolve()
      .then(() => exportWindowIO.setMainCloseGuard(jobId, on))
      .catch((err) => console.error('the export close trap could not be set', err));
  }
  $effect(() => {
    const now = new Set($activeJobs);
    for (const id of now) if (!held.has(id)) setClaim(id, true);
    for (const id of held) if (!now.has(id)) setClaim(id, false);
    held = now;
  });
  onDestroy(() => {
    unsubscribe();
    for (const id of held) setClaim(id, false);
    held = new Set();
  });

  async function askClose() {
    if (asking) return;
    asking = true;
    try {
      const ok = await confirm?.ask({
        title: S.exportVideo.exitTitle,
        message: S.exportVideo.exitMainMessage,
        confirmLabel: S.exportVideo.exitConfirm,
        cancelLabel: S.exportVideo.exitKeep,
      });
      if (!ok) return;
      cancelVideoExport();
      await exportWindowIO.confirmMainClose();
    } catch (err) {
      console.error('the main window could not close after the export was cancelled', err);
    } finally {
      asking = false;
    }
  }
</script>

<ConfirmDialog bind:this={confirm} />
