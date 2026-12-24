<script>
  // ExportCloseTrap — the main window's exit trap for an export. Closing the main
  // window ends a running export (exportwindow.go, main.go), so while a job runs the
  // Go side holds this window's close and the trap asks first. Confirming cancels
  // the export and closes; declining keeps the window open. It renders no progress.
  import { onMount, onDestroy } from 'svelte';
  import * as S from '../strings/index.js';
  import { onEvent, exportWindowIO } from '../services.js';
  import { exportJob, cancelVideoExport } from '../replay/exportjob.js';
  import { EVENT_WINDOW_CLOSE_REQUEST } from '../replay/exportwindow.js';
  import ConfirmDialog from './ConfirmDialog.svelte';

  const active = $derived(['waiting', 'saving', 'rendering', 'finishing', 'cancelling'].includes($exportJob.status));

  let confirm = $state(null);
  let asking = false;
  let unsubscribe = () => {};
  onMount(() => {
    unsubscribe = onEvent(EVENT_WINDOW_CLOSE_REQUEST, (req) => {
      if (req && req.target === 'main') askClose();
    });
  });

  // The trap is armed for the duration of the job: a finished job disarms it.
  $effect(() => {
    const on = active;
    Promise.resolve()
      .then(() => exportWindowIO.setMainCloseGuard(on))
      .catch((err) => console.error('the export close trap could not be set', err));
  });
  onDestroy(() => {
    unsubscribe();
    Promise.resolve()
      .then(() => exportWindowIO.setMainCloseGuard(false))
      .catch(() => {});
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
