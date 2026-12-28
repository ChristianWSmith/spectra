<script>
  // The corrupted-library panel: shown in place of the app when the backend
  // started without a library (src/degraded.go). It explains what happened,
  // what a reset does, and offers the reset behind a confirmation. Nothing
  // here reads the library; the reset is the only call it makes.
  import ConfirmDialog from './ConfirmDialog.svelte';
  import { resetLibrary } from '../libraryhealth.js';
  import * as S from '../strings/index.js';

  let { health } = $props();

  let confirm;
  let resetting = $state(false);
  let resetDone = $state(false);
  let failure = $state('');

  async function onReset() {
    if (!(await confirm?.ask({
      title: S.library.degradedResetTitle,
      message: S.library.degradedResetMessage + ' ' + S.library.degradedResetKeep,
      confirmLabel: S.library.degradedResetConfirm,
      danger: true,
    }))) return;
    resetting = true;
    failure = '';
    try {
      await resetLibrary();
      resetDone = true;
    } catch (err) {
      failure = S.library.degradedResetFailed + (err?.message || String(err));
    } finally {
      resetting = false;
    }
  }
</script>

<section class="degraded" aria-labelledby="degraded-title">
  {#if health.version}
    <h1 id="degraded-title">{S.library.versionTitle}</h1>
    <p>{S.library.versionBody} {S.library.versionUpdate}</p>
  {:else}
    <h1 id="degraded-title">{S.library.degradedTitle}</h1>
    <p>{S.library.degradedBody} {S.library.degradedDamage} {S.library.degradedNothingDeleted}</p>
    <p>{S.library.degradedResetHow} {S.library.degradedKeepDemos} {S.library.degradedReimport}</p>
  {/if}

  {#if resetDone || health.restart}
    <p role="status">{S.library.degradedResetDone}</p>
  {:else if health.canReset}
    <button class="btn danger" type="button" onclick={onReset} disabled={resetting}>
      {S.library.degradedResetButton}
    </button>
  {/if}

  {#if failure}
    <p role="alert" class="degraded-error">{failure}</p>
  {/if}

  {#if health.detail}
    <details class="degraded-detail">
      <summary>{S.library.degradedDetailLabel}</summary>
      <pre class="mono">{health.detail}</pre>
    </details>
  {/if}
</section>

<ConfirmDialog bind:this={confirm} />

<style>
  .degraded {
    max-width: 40rem;
    margin: 12vh auto 0;
    padding: 0 1.5rem;
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }
  .degraded-error {
    color: var(--danger, #b00020);
  }
  .degraded-detail pre {
    white-space: pre-wrap;
    word-break: break-word;
  }
</style>
