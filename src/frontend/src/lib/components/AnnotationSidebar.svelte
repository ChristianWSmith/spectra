<script>
  // The replay's notes panel: the match's notes in tick order, one row per note with its moment,
  // the first lines of its text and a marks count. A paused replay that rests on a note shows that
  // note in full (Replay draws its marks). Add, edit and delete write through lib/annotations/api.js.
  // The editor is bound to the moment it opened on and to its draft (drafts.js), which the session
  // keeps per match: a save clears the draft it wrote, whichever panel is showing it.
  import ConfirmDialog from './ConfirmDialog.svelte';
  import { annotations as A, fill } from '../strings/index.js';
  import * as S from '../strings/index.js';
  import { annotationTemplates as T } from '../strings/annotations.js';
  import { saveRecord, deleteRecord, getAnnotatorIdentity, setAnnotatorNickname } from '../annotations/api.js';
  import { parseMarks } from '../annotations/marks.js';
  import { compareRecords, isNicknameRequired, refusalText } from '../annotations/records.js';
  import {
    momentText,
    normaliseCommentary,
    commentaryCounter,
    previewText,
    restingRecords,
  } from '../annotations/notes.js';
  import { draftOf, newDraftKey, setDraft, subscribeDraft } from '../annotations/drafts.js';

  let {
    matchId,
    notes, // the createNotes store (records, status, error, unidentified)
    rounds = [],
    tickRate = 0,
    ticks = [], // the replay's frame ticks
    frame = 0, // the playhead's frame (paused or not)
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
  // editor: null, or { key, id, tick, text, busy, error, askNick }; key is its draft's key
  let editor = $state(null);
  // choice: the moment already has notes and Add was pressed
  let choice = $state(false);
  // actionError: a delete that failed (the editor shows its own save errors)
  let actionError = $state('');

  const records = $derived(notes.records);
  const restingIds = $derived(new Set(resting.map((r) => r.id)));
  const counter = $derived(editor ? commentaryCounter(editor.text) : null);

  // A draft the session kept for this match comes back as the open editor, locked while its save
  // runs. It is read once, when the panel mounts.
  let restored = false;
  $effect(() => {
    if (restored) return;
    restored = true;
    const d = draftOf(matchId);
    if (d) editor = editorFromDraft(d);
  });

  // The draft's changes: a cleared draft closes the editor showing it; a saving flag locks it.
  $effect(() => subscribeDraft(matchId, onDraft));

  function editorFromDraft(d) {
    return { key: d.key, id: d.id, tick: d.tick, text: d.text, busy: d.saving, error: '', askNick: false };
  }

  function onDraft(d) {
    if (!editor) return;
    if (d === null || d.key !== editor.key) editor = null;
    else if (editor.busy !== d.saving) editor = { ...editor, busy: d.saving };
  }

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

  // The notes on the playhead's frame, read from the props at the moment of the call: the same
  // frame rule as the resting notes, so Add and Edit see every note the paused replay rests on.
  function notesOnMoment() {
    return restingRecords(records, ticks, frame, false);
  }

  function marksCount(r) {
    try {
      return parseMarks(r.marks || '[]').length;
    } catch {
      return 0;
    }
  }

  function onAdd() {
    if (!ready || notes.unidentified || editor) return;
    onPause?.();
    if (notesOnMoment().length) {
      choice = true;
      return;
    }
    openNew();
  }

  function openNew() {
    choice = false;
    const key = newDraftKey();
    const tick = ticks.length ? ticks[Math.min(Math.max(0, frame), ticks.length - 1)] : 0;
    setDraft(matchId, { key, id: '', tick, text: '' });
    editor = { key, id: '', tick, text: '', busy: false, error: '', askNick: false };
  }

  function openEdit(r) {
    choice = false;
    const key = newDraftKey();
    setDraft(matchId, { key, id: r.id, tick: r.tick, text: r.commentary || '' });
    editor = { key, id: r.id, tick: r.tick, text: r.commentary || '', busy: false, error: '', askNick: false };
  }

  function editFirstHere() {
    const first = notesOnMoment()[0];
    if (first) openEdit(first);
  }

  // onTextInput keeps the text in the editor and in its draft, as it is typed.
  function onTextInput(e) {
    if (!editor || editor.busy) return;
    editor.text = e.currentTarget.value;
    setDraft(matchId, { key: editor.key, id: editor.id, tick: editor.tick, text: editor.text });
  }

  function cancelEditor() {
    if (!editor || editor.busy) return;
    editor = null;
    setDraft(matchId, null);
  }

  // save writes the editor it started from. The first save without a nickname is refused: the
  // editor asks for one inline, stores it, and retries this same save. The marks of an edit come
  // from the stored record, so they pass through unchanged. A success clears the draft it wrote
  // (even when this panel is gone); a failure keeps the draft and unlocks it.
  async function save() {
    const e = editor;
    if (!e || e.busy) return;
    const text = normaliseCommentary(e.text);
    if (commentaryCounter(text).over) {
      editor = { ...e, error: A.commentaryTooLong };
      return;
    }
    editor = { ...e, busy: true, error: '' };
    setDraft(matchId, { key: e.key, id: e.id, tick: e.tick, text: e.text, saving: true });
    try {
      const kept = e.id ? records.find((r) => r.id === e.id) : null;
      const marks = kept ? parseMarks(kept.marks || '[]') : [];
      await saveRecord(matchId, { id: e.id, tick: e.tick, commentary: text, marks });
      if (draftOf(matchId)?.key === e.key) setDraft(matchId, null);
      notes.reload();
    } catch (err) {
      const cur = draftOf(matchId);
      if (cur?.key === e.key) setDraft(matchId, { ...cur, saving: false });
      if (editor?.key === e.key) {
        if (isNicknameRequired(err)) editor = { ...editor, busy: false, askNick: true, error: '' };
        else editor = { ...editor, busy: false, error: refusalText(err, A.saveFailed) };
      }
    }
  }

  // nicknameErrorText: the nickname's refusals are our sentences. The one the store names
  // (control characters) keeps its meaning; any other failure is a plain save failure, never the
  // store's own text.
  function nicknameErrorText(err) {
    const text = String(err?.message ?? err ?? '');
    return /control characters/.test(text) ? A.nicknameControl : A.nicknameSaveFailed;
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
    } catch (err) {
      nickError = nicknameErrorText(err);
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
      if (editor && editor.id === r.id && !editor.busy) cancelEditor();
      notes.reload();
    } catch (err) {
      actionError = refusalText(err, A.deleteFailed);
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

<aside class="replay-notes" id="rp-notes" aria-label={A.panelAria}>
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
    <div class="notes-editor" role="group" aria-label={fill(editor.id ? T.editorEdit : T.editorNew, { moment: momentLabel(editor.tick) })}>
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
        value={editor.text}
        oninput={onTextInput}
        disabled={editor.busy}
        placeholder={S.annotations.placeholder}
        aria-label={S.annotations.placeholder}
        onkeydown={onEditorKey}
      ></textarea>
      <div class="notes-editor-foot">
        {#if counter?.show}
          <span class={["muted num", { over: counter.over }]}>{fill(T.counter, { count: counter.count, limit: counter.limit })}</span>
        {/if}
        <span class="spacer"></span>
        <button class="btn small" onclick={cancelEditor} disabled={editor.busy}>{A.cancel}</button>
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
              <button class="btn small ghost" aria-label={A.editNote} title={A.editNote} disabled={!!editor} onclick={() => openEdit(r)}>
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
