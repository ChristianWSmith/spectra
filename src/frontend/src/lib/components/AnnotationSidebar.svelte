<script>
  // The replay's notes panel: the match's notes in order, a row per note with its moment, the first line of its text and a marks count. A paused
  // replay that rests on a note's moment shows that note in full (Replay draws its marks). Add,
  // edit and delete write through lib/annotations/api.js; the editor is bound to its own moment
  // and its draft is kept per match (drafts.js). The replay is driven through onSeek and onPause.
  import ConfirmDialog from './ConfirmDialog.svelte';
  import { annotations as A, fill } from '../strings/index.js';
  import * as S from '../strings/index.js';
  import { annotationTemplates as T } from '../strings/annotations.js';
  import { saveRecord, deleteRecord, getAnnotatorIdentity, setAnnotatorNickname } from '../annotations/api.js';
  import { parseMarks } from '../annotations/marks.js';
  import { compareRecords, isNicknameRequired, refusalText } from '../annotations/records.js';
  import { momentText, normaliseCommentary, commentaryCounter, previewText } from '../annotations/notes.js';
  import { draftOf, setDraft } from '../annotations/drafts.js';

  let {
    matchId,
    notes, // the createNotes store (records, status, error, unidentified)
    rounds = [],
    tickRate = 0,
    tick = 0, // the playhead's tick (what Add writes)
    resting = [], // the notes the paused replay rests on (Replay computes them)
    ready = false, // the replay has its frames: Add and the rows are usable
    onSeek, // (tick) => the replay pauses and seeks to the tick
    onPause, // () => the replay pauses
  } = $props();

  let confirmDlg = $state(null);
  let listEl = $state(null);
  // nickname: null until the identity loads; '' when none is set yet
  let nickname = $state(null);
  let editingNick = $state(false);
  let nickDraft = $state('');
  let nickError = $state('');
  // editor: null, or { id, tick, text, busy, error, askNick }
  let editor = $state(null);
  // choice: the moment already has notes and Add was pressed
  let choice = $state(false);
  // actionError: a delete that failed (the editor shows its own save errors)
  let actionError = $state('');

  const records = $derived(notes.records);
  const restingIds = $derived(new Set(resting.map((r) => r.id)));
  const counter = $derived(editor ? commentaryCounter(editor.text) : null);

  // Restore a draft the session kept for this match (leaving and returning keeps the text).
  $effect(() => {
    if (editor) return;
    const d = draftOf(matchId);
    if (d) editor = { id: d.id, tick: d.tick, text: d.text, busy: false, error: '', askNick: false };
  });

  // Keep the draft as the text changes (cleared only by save, cancel or delete).
  $effect(() => {
    if (!editor) return;
    setDraft(matchId, { id: editor.id, tick: editor.tick, text: editor.text });
  });

  // Scroll the first resting note into view so a paused playhead's note is on screen.
  $effect(() => {
    const first = resting[0];
    if (!first || !listEl) return;
    const el = [...listEl.querySelectorAll('[data-note-id]')].find((n) => n.dataset.noteId === first.id);
    el?.scrollIntoView?.({ block: 'nearest' });
  });

  // Load the signed-in install's nickname once, for the "Signed as" line.
  $effect(() => {
    if (nickname !== null) return;
    getAnnotatorIdentity()
      .then((ident) => (nickname = ident?.nickname ?? ''))
      .catch(() => (nickname = ''));
  });

  function momentLabel(t) {
    return momentText(rounds, t, tickRate);
  }

  function recordsAt(t) {
    return records.filter((r) => r.tick === t).sort(compareRecords);
  }

  function marksCount(r) {
    try {
      return parseMarks(r.marks || '[]').length;
    } catch {
      return 0;
    }
  }

  function onAdd() {
    if (!ready || notes.unidentified) return;
    onPause?.();
    if (recordsAt(tick).length) {
      choice = true;
      return;
    }
    openNew();
  }

  function openNew() {
    choice = false;
    editor = { id: '', tick, text: '', busy: false, error: '', askNick: false };
  }

  function openEdit(r) {
    choice = false;
    editor = { id: r.id, tick: r.tick, text: r.commentary || '', busy: false, error: '', askNick: false };
  }

  function editFirstHere() {
    const first = recordsAt(tick)[0];
    if (first) openEdit(first);
  }

  function cancelEditor() {
    editor = null;
    setDraft(matchId, null);
  }

  // save writes the note. The first save without a nickname is refused: the editor asks for one
  // inline, stores it, and retries this same save (the marks are passed through unchanged).
  async function save() {
    if (!editor || editor.busy) return;
    const text = normaliseCommentary(editor.text);
    if (commentaryCounter(text).over) {
      editor = { ...editor, error: A.commentaryTooLong };
      return;
    }
    editor = { ...editor, busy: true, error: '' };
    try {
      // An edit passes the note's marks through untouched: they are read from the stored record.
      const kept = editor.id ? records.find((r) => r.id === editor.id) : null;
      const marks = kept ? parseMarks(kept.marks || '[]') : [];
      await saveRecord(matchId, { id: editor.id, tick: editor.tick, commentary: text, marks });
      editor = null;
      setDraft(matchId, null);
      notes.reload();
    } catch (e) {
      if (isNicknameRequired(e)) {
        editor = { ...editor, busy: false, askNick: true, error: '' };
        return;
      }
      editor = { ...editor, busy: false, error: refusalText(e, A.saveFailed) };
    }
  }

  // useNickname stores the nickname (from the editor's ask or the Change line) and, from the
  // editor, retries the save.
  async function useNickname(name, retry) {
    nickError = '';
    const clean = String(name ?? '').trim();
    if (!clean) {
      nickError = A.nicknameEmpty;
      return;
    }
    try {
      nickname = await setAnnotatorNickname(clean);
      editingNick = false;
      if (retry && editor) {
        editor = { ...editor, askNick: false };
        await save();
      }
    } catch (e) {
      nickError = String(e?.message ?? e);
    }
  }

  async function remove(r) {
    const ok = await confirmDlg?.ask({
      title: A.deleteTitle,
      message: A.deleteMessage,
      confirmLabel: A.deleteConfirm,
      danger: true,
    });
    if (!ok) return;
    actionError = '';
    try {
      await deleteRecord(matchId, r.id);
      if (editor && editor.id === r.id) cancelEditor();
      notes.reload();
    } catch (e) {
      actionError = refusalText(e, A.deleteFailed);
    }
  }

  function onEditorKey(e) {
    if (e.key === 'Escape') {
      e.preventDefault();
      cancelEditor();
    } else if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
      e.preventDefault();
      save();
    }
  }

  function onNickKey(e) {
    if (e.key === 'Enter') {
      e.preventDefault();
      useNickname(nickDraft, !!editor?.askNick);
    }
  }
</script>

<aside class="replay-notes" aria-label={A.panelAria}>
  <header class="notes-head">
    <h2>{A.panelAria}</h2>
    <span class="spacer"></span>
    <button class="btn small primary" onclick={onAdd} disabled={!ready || notes.unidentified || !!editor}>
      <span class="codicon codicon-add" aria-hidden="true"></span>
      {A.addNote}
    </button>
  </header>

  {#if nickname}
    <p class="notes-sign muted">
      {fill(T.signedAs, { name: nickname })}
      {#if !editingNick}
        <button class="btn small ghost" onclick={() => { editingNick = true; nickDraft = nickname; nickError = ''; }}>{A.changeNickname}</button>
      {/if}
    </p>
  {/if}
  {#if editingNick}
    <div class="notes-nick">
      <label>
        {A.nicknameLabel}
        <input type="text" bind:value={nickDraft} onkeydown={onNickKey} maxlength="40" />
      </label>
      <button class="btn small primary" onclick={() => useNickname(nickDraft, false)}>{A.nicknameSave}</button>
      <button class="btn small ghost" onclick={() => (editingNick = false)}>{A.cancel}</button>
      {#if nickError}<p class="error" role="alert">{nickError}</p>{/if}
    </div>
  {/if}

  {#if choice}
    <div class="notes-choice" role="group">
      <p>{A.thisMomentHasNote}</p>
      <button class="btn small" onclick={editFirstHere}>{A.editNote}</button>
      <button class="btn small" onclick={openNew}>{A.addAnotherHere}</button>
      <button class="btn small ghost" onclick={() => (choice = false)}>{A.cancel}</button>
    </div>
  {/if}

  {#if editor}
    <div class="notes-editor" role="group" aria-label={editor.id ? T.editorEdit : T.editorNew}>
      <p class="notes-moment muted">
        {fill(editor.id ? T.editorEdit : T.editorNew, { moment: momentLabel(editor.tick) })}
      </p>
      {#if editor.askNick}
        <div class="notes-nick">
          <p>{A.nicknameAsk}</p>
          <label>
            {A.nicknameLabel}
            <input type="text" bind:value={nickDraft} onkeydown={onNickKey} maxlength="40" />
          </label>
          <button class="btn small primary" onclick={() => useNickname(nickDraft, true)}>{A.nicknameSave}</button>
          {#if nickError}<p class="error" role="alert">{nickError}</p>{/if}
        </div>
      {/if}
      <textarea
        rows="4"
        bind:value={editor.text}
        placeholder={S.annotations.placeholder}
        aria-label={S.annotations.placeholder}
        onkeydown={onEditorKey}
      ></textarea>
      <div class="notes-editor-foot">
        {#if counter?.show}
          <span class={["muted num", { over: counter.over }]}>{fill(T.counter, { count: counter.count, limit: counter.limit })}</span>
        {/if}
        <span class="spacer"></span>
        <button class="btn small" onclick={cancelEditor}>{A.cancel}</button>
        <button class="btn small primary" onclick={save} disabled={editor.busy || counter?.over}>{A.save}</button>
      </div>
      {#if editor.error}<p class="error" role="alert">{editor.error}</p>{/if}
    </div>
  {/if}

  {#if actionError}<p class="error" role="alert">{actionError}</p>{/if}
  <div class="notes-body">
    {#if notes.status === 'loading'}
      <p class="muted" role="status">{A.loading}</p>
    {:else if notes.unidentified}
      <p class="note-amber" role="status">{A.matchUnidentified}</p>
    {:else if notes.status === 'error'}
      <p class="error" role="alert">{notes.error}</p>
    {:else if !records.length}
      <p class="muted" role="status">{A.empty}</p>
    {:else}
      <ol class="notes-list" bind:this={listEl}>
        {#each records as r (r.id)}
          <li class={["note-item", { active: restingIds.has(r.id) }]} data-note-id={r.id}>
            <button
              class="note-select"
              aria-current={restingIds.has(r.id) ? 'true' : undefined}
              aria-label={fill(T.noteAt, { moment: momentLabel(r.tick) })}
              onclick={() => onSeek?.(r.tick)}
            >
              <span class="note-moment mono">{momentLabel(r.tick)}</span>
              {#if restingIds.has(r.id)}
                <span class="note-full">{r.commentary || A.marksOnly}</span>
              {:else}
                <span class="note-preview">{previewText(r.commentary) || A.marksOnly}</span>
              {/if}
              {#if marksCount(r)}
                <span class="note-marks muted" title={fill(T.marksCount, { n: marksCount(r) })}>
                  <span class="codicon codicon-edit" aria-hidden="true"></span>
                  {marksCount(r)}
                </span>
              {/if}
            </button>
            <span class="note-actions">
              <button class="btn small ghost" aria-label={A.editNote} title={A.editNote} onclick={() => openEdit(r)}>
                <span class="codicon codicon-pencil" aria-hidden="true"></span>
              </button>
              <button class="btn small ghost" aria-label={A.deleteNote} title={A.deleteNote} onclick={() => remove(r)}>
                <span class="codicon codicon-trash" aria-hidden="true"></span>
              </button>
            </span>
          </li>
        {/each}
      </ol>
    {/if}
  </div>
  <ConfirmDialog bind:this={confirmDlg} />
</aside>
