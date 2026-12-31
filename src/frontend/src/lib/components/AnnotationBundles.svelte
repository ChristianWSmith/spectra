<script>
  // The notes without a demo in Settings: the notes whose demo is not on this install (orphans), each
  // deletable, and all at once. Importing a notes file is done from the replay's notes panel, for the
  // match loaded there.
  import { onMount } from 'svelte';
  import ConfirmDialog from './ConfirmDialog.svelte';
  import { annotationBundles as B, fill } from '../strings/index.js';
  import { refusalText } from '../annotations/records.js';
  import { listOrphanDocuments, deleteOrphanDocument, deleteOrphanDocuments } from '../annotations/bundles.js';

  let orphans = $state([]);
  let busy = $state(false);
  let msg = $state('');
  let error = $state('');
  let confirmDlg = $state(null);

  const when = (iso) => (iso ? new Date(iso).toLocaleString() : '');
  const shortHash = (h) => (h ? h.slice(0, 12) : '');
  const nameOf = (nick) => nick || B.unnamed;

  async function refreshOrphans() {
    try {
      orphans = await listOrphanDocuments();
    } catch (err) {
      error = refusalText(err, String(err?.message ?? err));
    }
  }

  onMount(refreshOrphans);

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
  {#if busy}<span class="muted" role="status">{B.checking}</span>{/if}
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
