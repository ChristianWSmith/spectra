<script>
  // The shutdown "Saving" dialog — the quit gate's drain popup. The gate
  // emits spectra:saving (no payload) when it cancels a quit and starts the
  // drain, and spectra:saving-error {message} when the drain fails because
  // the writer halted. Transient by contract (never restored, never URL, never
  // the view-state registry): open only while those events say so, with no
  // cancel button, no timeout and no close control — Dialog's
  // dismissable={false} gates Escape and the backdrop click through the one
  // dismiss() path, and the fixed backdrop blocks input behind the popup
  // while it is up. Closing after a successful drain is Go's job; the dialog
  // simply goes with the window.
  import Dialog from './Dialog.svelte';
  import * as S from '../strings/index.js';
  import { onSaving, onSavingError, quitAnyway, errText } from '../services.js';

  let open = $state(false);
  // null = the drain is running (spinner); a string = the halted-writer
  // message the error state shows.
  let error = $state(null);

  $effect(() => {
    const offSaving = onSaving(() => {
      open = true;
      error = null;
    });
    const offError = onSavingError((payload) => {
      open = true;
      // An absent or empty message reads as errText's own unknown error.
      error = errText((payload && payload.message) || null);
    });
    return () => {
      offSaving();
      offError();
    };
  });

  // Quit anyway takes the gate's escape hatch. A rejected call — the Go
  // binding not regenerated yet, or a Go-side failure — lands in the same
  // error line through errText, never silently.
  function quitForced() {
    quitAnyway().catch((e) => {
      error = errText(e);
    });
  }
</script>

<Dialog open={open} label={S.common.savingHeading} panelClass="sv-dlg" dismissable={false}>
  <div class="sv-body">
    {#if error === null}
      <span class="chip-spin sv-spin" aria-hidden="true"></span>
      <p class="sv-text">{S.common.savingHeading}</p>
    {:else}
      <p class="sv-error" role="alert">{error}</p>
      <div class="sv-actions">
        <button class="btn primary" onclick={quitForced}>{S.common.savingQuitAnyway}</button>
      </div>
    {/if}
  </div>
</Dialog>

<style>
  /* The panel element belongs to Dialog.svelte, so its size reaches it
     through a global selector (sv- = SavingDialog), as UpdateDialog's does. */
  :global(.dlg-panel.sv-dlg) {
    width: min(420px, 92vw);
    padding: 22px 24px;
  }
  .sv-body {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 14px;
  }
  /* The ring itself is the shared .chip-spin styling (public/style.css —
     one keyframe with the LoadBox spinner); only its placement here is
     local, since the ring is sized for inline rows. */
  .sv-spin {
    display: block;
  }
  .sv-text {
    margin: 0;
    font-weight: 600;
    font-size: 1.05em;
  }
  .sv-error {
    margin: 0;
    line-height: 1.45;
    text-align: left;
  }
  .sv-actions {
    display: flex;
    justify-content: flex-end;
    width: 100%;
  }
</style>
