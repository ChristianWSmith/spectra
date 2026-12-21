<script>
  // The in-app update dialog. The Go flow (updatecheck.go) owns the state
  // and publishes it on spectra:update-state; this component asks for the
  // current state on mount too, because the launch check can finish before
  // it listens. blocked (App's setupActive) holds the dialog back while the
  // required CS2 data screen is up.
  import Dialog from './Dialog.svelte';
  import StatusChip from './StatusChip.svelte';
  import { renderMarkdown } from '../docs/render.js';
  import * as S from '../strings/index.js';
  import {
    onUpdateState,
    getUpdateState,
    checkForUpdateNow,
    installUpdate,
    cancelUpdate,
    restartForUpdate,
    skipUpdateVersion,
  } from '../services.js';
  import { initialModel, reduce, viewFor, progressFraction, parserNote } from '../updatestate.js';

  let { blocked = false } = $props();

  let model = $state(initialModel());
  let view = $derived(viewFor(model.snap));
  let shown = $derived(model.open && !blocked && model.snap !== null);

  $effect(() => {
    const off = onUpdateState((snap) => {
      model = reduce(model, { type: 'snapshot', snap });
    });
    getUpdateState()
      .then((snap) => {
        model = reduce(model, { type: 'snapshot', snap });
      })
      .catch(() => {});
    return off;
  });

  const LABELS = {
    install: S.update.install,
    skip: S.update.skip,
    later: S.update.later,
    cancel: S.update.cancel,
    restart: S.update.restart,
    tryAgain: S.update.tryAgain,
    close: S.update.close,
  };

  function close() {
    model = reduce(model, { type: 'close' });
  }

  // Try again retries the failed step: an install when a release is pending,
  // otherwise the check.
  function act(name) {
    if (name === 'install' || (name === 'tryAgain' && model.snap?.version)) return installUpdate();
    if (name === 'cancel') return cancelUpdate();
    if (name === 'restart') return restartForUpdate();
    if (name === 'skip') return skipUpdateVersion();
    if (name === 'tryAgain') return checkForUpdateNow();
    return close();
  }

  // Later and Close only hide the dialog; they never touch the update itself.
  function onButton(name) {
    if (name === 'later' || name === 'close') return close();
    return act(name);
  }
</script>

<Dialog
  open={shown}
  label={S.update.heading}
  panelClass="up-dlg"
  dismissable={view.dismissable}
  onClose={close}
>
  <div class="up-body">
    <h2 class="up-title">{view.heading}</h2>
    {#if model.snap?.phase === 'available'}
      <div class="up-notes">
        {#if model.snap.notes}
          <!-- Raw GitHub markdown, sanitized by renderMarkdown (DOMPurify). -->
          {@html renderMarkdown(model.snap.notes)}
        {:else}
          <p class="muted">{S.update.noNotes}</p>
        {/if}
      </div>
    {:else if model.snap?.phase === 'downloading'}
      <StatusChip
        block
        progress={progressFraction(model.snap)}
        detail={view.body}
      />
    {:else if view.body}
      <p class="muted up-msg">{view.body}</p>
    {/if}
    {#if parserNote(model.snap)}
      <p class="muted up-msg up-parser">{parserNote(model.snap)}</p>
    {/if}
    {#if view.buttons.length}
      <div class="toolbar up-actions">
        {#each view.buttons as name (name)}
          <button
            class="btn {name === 'install' || name === 'restart' || name === 'tryAgain' ? 'primary' : ''}"
            onclick={() => onButton(name)}
          >
            {LABELS[name]}
          </button>
        {/each}
      </div>
    {/if}
  </div>
</Dialog>

<style>
  /* The panel element belongs to Dialog.svelte, so the size reaches it
     through a global selector (up- = UpdateDialog). */
  :global(.dlg-panel.up-dlg) {
    width: min(520px, 94vw);
    padding: 18px 20px;
  }
  .up-title {
    margin: 0 0 8px;
    font-size: 1.1em;
  }
  .up-msg {
    margin: 0;
    line-height: 1.45;
  }
  .up-notes {
    max-height: min(320px, 50vh);
    overflow-y: auto;
    line-height: 1.45;
    padding-right: 6px;
  }
  .up-parser {
    margin-top: 10px;
  }
  .up-actions {
    margin-top: 16px;
    justify-content: flex-end;
    flex-wrap: wrap;
  }
</style>
