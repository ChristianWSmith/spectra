<script>
  // The notes files panel in Settings: import a bundle (a preview first, then the commit), and the
  // notes whose demo is not on this install (orphans), each deletable, and all at once.
  // The preview is what a commit would do: the recency decision is re-checked by the store at the
  // commit, so a bundle older than the stored notes is refused there even if the preview was stale.
  import { onMount, onDestroy } from 'svelte';
  import ConfirmDialog from './ConfirmDialog.svelte';
  import { annotationBundles as B, fill } from '../strings/index.js';
  import { refusalText } from '../annotations/records.js';
  import {
    pickNotesFile,
    previewBundleImport,
    commitBundleImport,
    cancelBundleImport,
    listOrphanDocuments,
    deleteOrphanDocument,
    deleteOrphanDocuments,
  } from '../annotations/bundles.js';

  let preview = $state(null);
  let orphans = $state([]);
  let busy = $state(false);
  let msg = $state('');
  let error = $state('');
  let confirmDlg = $state(null);

  const when = (iso) => (iso ? new Date(iso).toLocaleString() : '');
  const shortHash = (h) => (h ? h.slice(0, 12) : '');
  const nameOf = (nick) => nick || B.unnamed;

  // The commit is offered only for a decision that writes; an older or equal file is shown and refused.
  const canCommit = $derived(!!preview && (preview.decision === 'new' || preview.decision === 'replace'));
  const decisionText = $derived.by(() => {
    if (!preview) return '';
    switch (preview.decision) {
      case 'replace':
        return B.decisionReplace;
      case 'older':
        return B.decisionOlder;
      case 'equal':
        return B.decisionEqual;
      default:
        return B.decisionNew;
    }
  });

  async function refreshOrphans() {
    try {
      orphans = await listOrphanDocuments();
    } catch (err) {
      error = refusalText(err, String(err?.message ?? err));
    }
  }

  onMount(refreshOrphans);

  // Leaving the panel with a preview open drops its staging.
  onDestroy(() => {
    if (preview) cancelBundleImport().catch(() => {});
  });

  async function onImport() {
    if (busy) return;
    busy = true;
    msg = '';
    error = '';
    try {
      const path = await pickNotesFile();
      if (!path) return;
      preview = await previewBundleImport(path);
    } catch (err) {
      error = refusalText(err, String(err?.message ?? err));
    } finally {
      busy = false;
    }
  }

  async function onCommit() {
    if (!canCommit || busy) return;
    busy = true;
    error = '';
    try {
      await commitBundleImport();
      preview = null;
      msg = B.imported;
      await refreshOrphans();
    } catch (err) {
      error = refusalText(err, String(err?.message ?? err));
    } finally {
      busy = false;
    }
  }

  async function onCancel() {
    preview = null;
    error = '';
    await cancelBundleImport().catch(() => {});
  }

  async function onDeleteOne(o) {
    const ok = await confirmDlg?.ask({
      title: B.orphanDeleteTitle,
      message: B.orphanDeleteMessage,
      confirmLabel: B.orphanDelete,
    });
    if (!ok) return;
    busy = true;
    error = '';
    try {
      await deleteOrphanDocument(o.matchHash, o.annotatorUuid);
      msg = B.orphanDeleted;
      await refreshOrphans();
    } catch (err) {
      error = refusalText(err, String(err?.message ?? err));
    } finally {
      busy = false;
    }
  }

  async function onDeleteAll() {
    const ok = await confirmDlg?.ask({
      title: B.orphanDeleteAllTitle,
      message: B.orphanDeleteAllMessage,
      confirmLabel: B.orphanDeleteAllConfirm,
    });
    if (!ok) return;
    busy = true;
    error = '';
    try {
      await deleteOrphanDocuments();
      msg = B.orphanDeleted;
      await refreshOrphans();
    } catch (err) {
      error = refusalText(err, String(err?.message ?? err));
    } finally {
      busy = false;
    }
  }
</script>

<section class="panel">
  <h2>{B.heading}</h2>
  <p class="muted">{B.hint}</p>
  <div class="row-between">
    <button class="btn" onclick={onImport} disabled={busy || !!preview}>{B.importButton}</button>
    {#if busy}<span class="muted" role="status">{B.checking}</span>{/if}
  </div>

  {#if preview}
    <div class="sett-notes-preview">
      <p>
        {fill(B.previewSummary, {
          name: nameOf(preview.annotator.nickname),
          when: when(preview.exportedAt),
          records: preview.recordCount,
          pictures: preview.pictureCount,
        })}
      </p>
      {#if preview.voiceCount > 0}
        <p>{fill(B.previewVoices, { voices: preview.voiceCount })}</p>
      {/if}
      <p class="muted">{preview.ownAnnotator ? B.previewOwn : B.previewOther}</p>
      <p class="muted">{preview.matchCount > 0 ? B.previewMatched : B.previewOrphan}</p>
      {#if preview.localUpdatedAt}<p class="muted">{fill(B.localWhen, { when: when(preview.localUpdatedAt) })}</p>{/if}
      <p>{decisionText}</p>
      <div class="row-between">
        <button class="btn ghost" onclick={onCancel} disabled={busy}>{canCommit ? B.cancel : B.close}</button>
        {#if canCommit}
          <button class="btn primary" onclick={onCommit} disabled={busy}>{B.commit}</button>
        {/if}
      </div>
    </div>
  {/if}

  {#if msg}<p class="muted" role="status">{msg}</p>{/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}

  <h3>{B.orphanHeading}</h3>
  <p class="muted">{B.orphanHint}</p>
  {#if orphans.length === 0}
    <p class="muted">{B.orphanNone}</p>
  {:else}
    <ul class="sett-notes-orphans">
      {#each orphans as o (o.matchHash + ' ' + o.annotatorUuid)}
        <li class="row-between">
          <span>
            {fill(B.orphanRow, {
              name: nameOf(o.annotatorNickname),
              records: o.recordCount,
              when: when(o.updatedAt),
              hash: shortHash(o.matchHash),
            })}
          </span>
          <button class="btn small ghost" onclick={() => onDeleteOne(o)} disabled={busy}>{B.orphanDelete}</button>
        </li>
      {/each}
    </ul>
    <div class="row-between">
      <span></span>
      <button class="btn danger" onclick={onDeleteAll} disabled={busy}>{B.orphanDeleteAll}</button>
    </div>
  {/if}
</section>

<ConfirmDialog bind:this={confirmDlg} />
