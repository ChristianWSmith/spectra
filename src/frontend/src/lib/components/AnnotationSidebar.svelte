<script>
  // The replay's notes panel: the match's notes in tick order, one row per note with its moment,
  // the first lines of its text and a marks count. Another annotator's notes (imported from a
  // bundle) are in the same list, labelled with their nickname and read-only: they have no edit,
  // draw or add, and their whole set is removed by one action in the list's head. A paused replay
  // that rests on a note shows that note in full (Replay draws its marks). Add, edit and delete of
  // this install's notes write through lib/annotations/api.js.
  // The editor is bound to the moment it opened on and to its draft (drafts.js), which the session
  // keeps per match: a save clears the draft it wrote, whichever panel is showing it.
  import ConfirmDialog from './ConfirmDialog.svelte';
  import PreviewOverlay from './PreviewOverlay.svelte';
  import MarkIcon from './MarkIcon.svelte';
  import { annotations as A, fill } from '../strings/index.js';
  import * as S from '../strings/index.js';
  import { annotationTemplates as T, annotationBundles as B } from '../strings/annotations.js';
  import { saveRecord, deleteRecord, deleteOtherDocument, getAnnotatorIdentity, setAnnotatorNickname, uploadImage, imageUrl, exportBundle, voiceNoteOps } from '../annotations/api.js';
  import { createVoiceRecorder, createNotePlayer, formatElapsed, meterPercent, onReplayAudioStop, recordingErrorText } from '../annotations/voice.js';
  import { parseMarks } from '../annotations/marks.js';
  import { pickNotesFile, previewBundleImport, commitBundleImport, cancelBundleImport } from '../annotations/bundleimport.js';
  import { compareRecords, isNicknameRequired, refusalText } from '../annotations/records.js';
  import {
    momentText,
    normaliseCommentary,
    previewText,
    restingRecords,
    imagesOf,
    audioOf,
    imageAltText,
  } from '../annotations/notes.js';
  import { draftOf, newDraftKey, setDraft, subscribeDraft } from '../annotations/drafts.js';
  import { TOOLS } from '../annotations/telestration.js';
  import { COLOR_KEYS, PALETTE } from '../annotations/palette.js';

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
    session = null, // the draw mode (drawsession.svelte.js) of this replay; null leaves the toolbar out
  } = $props();

  let confirmDlg = $state(null);
  let listEl = $state(null);
  // nickname: null until the identity loads; '' when none is set yet
  let nickname = $state(null);
  let editingNick = $state(false);
  let nickDraft = $state('');
  let nickError = $state('');
  // editor: null, or { key, id, tick, text, images, busy, error, askNick }; key is its draft's key
  let editor = $state(null);
  // adding: an image is being uploaded for the editor (Save is locked meanwhile)
  let adding = $state(false);
  // rec: the voice note recorder's state (voice.js); voiceError and voiceNotice are the last
  // recording message (a refusal, or the fallback to the default input); playError a playback failure
  let rec = $state({ recording: false, elapsedMs: 0, level: 0, fellBack: false, device: '', error: '' });
  let voiceError = $state('');
  let voiceNotice = $state('');
  let playError = $state('');
  let playingSha = $state('');
  const recorder = createVoiceRecorder(voiceNoteOps, (s) => (rec = s));
  const player = createNotePlayer({ onChange: (sha) => (playingSha = sha) });
  let fileEl = $state(null);
  // large: the picture open in the full-screen view, { sha256, n, total }, or null
  let large = $state(null);
  // choice: the moment already has notes and Add was pressed
  let choice = $state(false);
  // actionError: a delete that failed (the editor shows its own save errors)
  let actionError = $state('');
  // bundle: the notes file being imported into this match, previewed and waiting for the owner's
  // confirm ({ matchId, ...preview }), or null. bundleBusy locks the import while a call runs.
  let bundle = $state(null);
  let bundleBusy = $state(false);
  let bundleMsg = $state('');
  let bundleError = $state('');
  // exporting: the bundle is being written; exportDone and exportError are the last outcome
  let exporting = $state(false);
  let exportDone = $state(false);
  let exportError = $state('');

  // The telestration copy by tool and by colour key (strings/annotations.js).
  const TOOL_TEXT = {
    line: A.toolLine,
    arrow: A.toolArrow,
    circle: A.toolCircle,
    cross: A.toolCross,
    square: A.toolSquare,
    triangle: A.toolTriangle,
    number: A.toolNumber,
    letter: A.toolLetter,
    delete: A.toolDelete,
  };
  // The tool grid, in order: each button shows the mark it makes (MarkIcon). Delete has its own button.
  const SHAPE_TOOLS = ['line', 'arrow', 'number', 'letter', 'cross', 'triangle', 'square', 'circle'];
  const COLOUR_TEXT = { c1: A.colourC1, c2: A.colourC2, c3: A.colourC3, c4: A.colourC4, c5: A.colourC5, c6: A.colourC6 };

  // records: every annotator's notes in order. own: this install's, the only ones the editor, the
  // export and the Add choice act on.
  const records = $derived(notes.records);
  const own = $derived(notes.own);
  // The export is offered for a loaded list of this install's notes; with none, the panel says why it is off.
  const exportReady = $derived(notes.status === 'ready' && !notes.unidentified && own.length > 0);
  const restingIds = $derived(new Set(resting.map((r) => r.id)));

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

  // The replay's start stops a recording and any note playing; leaving the panel does the same.
  $effect(() => {
    const off = onReplayAudioStop(stopVoiceAndPlay);
    return () => {
      off();
      stopVoiceAndPlay();
      recorder.destroy();
    };
  });

  // Switching match ends a recording and any note playing (the panel may stay mounted).
  $effect(() => {
    void matchId;
    return () => stopVoiceAndPlay();
  });

  function stopVoiceAndPlay() {
    player.stop();
    void recorder.discard();
  }

  function editorFromDraft(d) {
    return { key: d.key, id: d.id, tick: d.tick, text: d.text, images: d.images ?? [], audio: d.audio ?? [], busy: d.saving, error: '', askNick: false };
  }

  // persist writes the editor's text and images to its draft, as they change.
  // The marks of the draft are the draw mode's; persist keeps them unless a caller sets them.
  function persist(extra = {}) {
    if (!editor) return;
    const cur = draftOf(matchId);
    setDraft(matchId, {
      marks: cur?.marks ?? [],
      key: editor.key,
      id: editor.id,
      tick: editor.tick,
      text: editor.text,
      images: editor.images,
      audio: editor.audio,
      ...extra,
    });
  }

  function onDraft(d) {
    if (!editor) return;
    if (d === null || d.key !== editor.key) {
      editor = null;
      stopVoiceAndPlay();
    }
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

  // The notes of this install on the playhead's frame, read from the props at the moment of the
  // call: the same frame rule as the resting notes, so Add and Edit see every note of ours the
  // paused replay rests on. Another annotator's note on the frame does not make it "a note here".
  function notesOnMoment() {
    return restingRecords(own, ticks, frame, false);
  }

  // nameOf is the label of an annotator: the nickname, or the unnamed copy when there is none.
  function nameOf(annotator) {
    return annotator?.nickname || B.unnamed;
  }

  function marksCount(r) {
    try {
      return parseMarks(r.marks || '[]').length;
    } catch {
      return 0;
    }
  }

  // onImport picks a notes file and previews it for the match loaded here. Nothing is written until
  // the owner confirms; a file of another match is refused with the plain sentence.
  async function onImport() {
    if (bundleBusy || bundle || !ready || notes.unidentified || editor) return;
    bundleBusy = true;
    bundleMsg = '';
    bundleError = '';
    try {
      const path = await pickNotesFile();
      if (!path) return;
      bundle = { matchId, ...(await previewBundleImport(matchId, path)) };
    } catch (err) {
      bundleError = refusalText(err, B.importFailed);
    } finally {
      bundleBusy = false;
    }
  }

  // commitImport writes the previewed file to the match it was previewed for, then refreshes the list.
  async function commitImport() {
    if (!bundle || bundleBusy) return;
    bundleBusy = true;
    bundleError = '';
    try {
      await commitBundleImport(bundle.matchId);
      bundle = null;
      bundleMsg = B.imported;
      notes.reload();
    } catch (err) {
      bundleError = refusalText(err, B.importFailed);
    } finally {
      bundleBusy = false;
    }
  }

  async function cancelImport() {
    bundle = null;
    bundleError = '';
    await cancelBundleImport().catch(() => {});
  }

  // Leaving the panel with a preview open drops its staging.
  $effect(() => () => {
    if (bundle) void cancelBundleImport().catch(() => {});
  });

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
    editor = { key, id: '', tick, text: '', images: [], audio: [], busy: false, error: '', askNick: false };
    persist({ marks: [] });
  }

  function openEdit(r) {
    if (r.foreign) return;
    choice = false;
    const key = newDraftKey();
    editor = { key, id: r.id, tick: r.tick, text: r.commentary || '', images: imagesOf(r), audio: audioOf(r), busy: false, error: '', askNick: false };
    persist({ marks: marksOf(r) });
  }

  // marksOf(r): the record's marks as the draft holds them (a damaged row keeps its text, no marks).
  function marksOf(r) {
    try {
      return parseMarks(r.marks || '[]');
    } catch {
      return [];
    }
  }

  function editFirstHere() {
    const first = notesOnMoment()[0];
    if (first) openEdit(first);
  }

  // onTextInput keeps the text in the editor and in its draft, as it is typed.
  function onTextInput(e) {
    if (!editor || editor.busy) return;
    editor.text = e.currentTarget.value;
    persist();
  }

  // addImages uploads each picked or pasted image and adds it to the editor's list. A refusal
  // names its reason and keeps the images already added. An editor closed mid-upload drops the
  // rest; the uploaded file is swept unless a note keeps it.
  async function addImages(files) {
    if (!editor || editor.busy || adding) return;
    const list = [...files];
    if (!list.length) return;
    const key = editor.key;
    adding = true;
    editor = { ...editor, error: '' };
    try {
      for (const f of list) {
        const info = await uploadImage(f);
        if (!editor || editor.key !== key) break;
        editor = { ...editor, images: [...editor.images, info] };
        persist();
      }
    } catch (err) {
      if (editor?.key === key) editor = { ...editor, error: refusalText(err, A.imageAddFailed) };
    } finally {
      adding = false;
    }
  }

  function onPick(e) {
    addImages(e.currentTarget.files ?? []);
    e.currentTarget.value = '';
  }

  // onPaste takes the images on the clipboard into the editor; text pastes as usual.
  function onPaste(e) {
    const items = [...(e.clipboardData?.items ?? [])];
    const files = items.filter((i) => i.kind === 'file' && i.type.startsWith('image/')).map((i) => i.getAsFile()).filter(Boolean);
    if (!files.length) return;
    e.preventDefault();
    addImages(files);
  }

  function removeImage(i) {
    if (!editor || editor.busy || adding) return;
    editor = { ...editor, images: editor.images.filter((_, j) => j !== i), error: '' };
    persist();
  }

  // startVoice begins a voice note in the editor. The replay stops first, so the recording is the
  // only thing playing. A fallback to the default input is said, not refused.
  async function startVoice() {
    if (!editor || editor.busy || adding || rec.recording) return;
    player.stop();
    voiceError = '';
    voiceNotice = '';
    try {
      await recorder.start();
      if (rec.fellBack) voiceNotice = A.voiceFellBack;
    } catch (err) {
      voiceError = recordingErrorText(err, A.voiceStartFailed);
    }
  }

  // stopVoice ends the recording and adds it to the editor as a voice note. An editor closed while
  // it ran drops the note (the file is kept by the store only once a save names it).
  async function stopVoice() {
    if (!editor || !rec.recording) return;
    const key = editor.key;
    try {
      const info = await recorder.stop();
      if (!editor || editor.key !== key) return;
      editor = { ...editor, audio: [...editor.audio, { sha256: info.sha256, mime: info.mime }], error: '' };
      if (info.lost) voiceNotice = A.voiceLost;
      persist();
    } catch (err) {
      voiceError = recordingErrorText(err, A.voiceStopFailed);
    }
  }

  function discardVoice() {
    voiceNotice = '';
    void recorder.discard();
  }

  function removeVoice(i) {
    if (!editor || editor.busy || rec.recording) return;
    if (playingSha === editor.audio[i]?.sha256) player.stop();
    editor = { ...editor, audio: editor.audio.filter((_, j) => j !== i), error: '' };
    persist();
  }

  // togglePlayVoice starts or pauses one voice note by a press. A failure is shown beside the list.
  function togglePlayVoice(sha) {
    playError = '';
    player.toggle(sha).catch(() => {
      playError = A.voicePlayFailed;
    });
  }

  // wordless is what the list says for a note with no text.
  function wordless(r) {
    if (marksCount(r)) return A.marksOnly;
    if (imagesOf(r).length) return A.imagesOnly;
    return A.voiceOnly;
  }

  // openLarge opens one picture of a note (or of the editor) full screen: PreviewOverlay shows only it.
  // The thumb that opened it takes focus back when it closes.
  let largeReturn = null;
  function openLarge(list, i) {
    if (!list[i]) return;
    largeReturn = document.activeElement;
    large = { sha256: list[i].sha256, n: i + 1, total: list.length };
  }
  function closeLarge() {
    large = null;
    const back = largeReturn;
    largeReturn = null;
    if (back?.isConnected && typeof back.focus === 'function') back.focus();
  }
  // Escape closes the picture in the capture phase, so the editor under it (which cancels on Escape)
  // and the replay never see the key.
  function onLargeKey(e) {
    if (large && e.key === S.common.keyEscape) {
      e.preventDefault();
      e.stopImmediatePropagation();
      closeLarge();
    }
  }

  function cancelEditor() {
    if (!editor || editor.busy) return;
    stopVoiceAndPlay();
    voiceError = '';
    voiceNotice = '';
    editor = null;
    setDraft(matchId, null);
  }

  // The draw mode's toolbar and its Draw button: shown while the editor is open.
  const drawOn = $derived(!!session?.on);
  const drawMarks = $derived(session?.marks ?? []);

  function toggleDraw() {
    if (!session || editor?.busy) return;
    session.toggle();
  }

  // save writes the editor it started from. The first save without a nickname is refused: the
  // editor asks for one inline, stores it, and retries this same save. The marks of an edit come
  // from the stored record, so they pass through unchanged. A success clears the draft it wrote
  // (even when this panel is gone); a failure keeps the draft and unlocks it.
  async function save() {
    const e = editor;
    if (!e || e.busy || adding) return;
    // A recording in progress is a refusal the owner can see, never a silent no-op.
    if (rec.recording) {
      voiceError = A.voiceStillRecording;
      return;
    }
    // Everything that can throw sits inside the try, so a failure always reaches the editor.
    try {
      // The marks are read at the save and must not change while it is in flight: draw mode ends here.
      session?.exit();
      const text = normaliseCommentary(e.text);
      editor = { ...e, busy: true, error: '', errorDetail: '' };
      persist({ saving: true });
      const marks = draftOf(matchId)?.marks ?? [];
      await saveRecord(matchId, { id: e.id, tick: e.tick, commentary: text, marks, images: e.images.map((im) => im.sha256), audio: e.audio.map((a) => a.sha256) });
      if (draftOf(matchId)?.key === e.key) setDraft(matchId, null);
      notes.reload();
    } catch (err) {
      console.error('save note failed', err);
      const cur = draftOf(matchId);
      if (cur?.key === e.key) setDraft(matchId, { ...cur, saving: false });
      if (editor?.key === e.key) {
        if (isNicknameRequired(err)) editor = { ...editor, busy: false, askNick: true, error: '', errorDetail: '' };
        else editor = { ...editor, busy: false, error: refusalText(err, A.saveFailed), errorDetail: rawErrorText(err) };
      }
    }
  }

  // rawErrorText is the error's own text, shown in small print under the plain sentence.
  function rawErrorText(err) {
    return String(err?.message ?? err ?? '').slice(0, 300);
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

  // importDecisionText is the sentence for a preview's decision (a commit writes only new and replace).
  function importDecisionText(decision) {
    switch (decision) {
      case 'replace':
        return B.decisionReplace;
      case 'older':
        return B.decisionOlder;
      case 'equal':
        return B.decisionEqual;
      default:
        return B.decisionNew;
    }
  }

  // removeOthers deletes another annotator's whole set on this match, after the confirm.
  async function removeOthers(set) {
    const name = nameOf(set.annotator);
    const ok = await confirmDlg?.ask({
      title: A.othersDeleteTitle,
      message: fill(T.othersDeleteMessage, { name }),
      confirmLabel: A.othersDelete,
      danger: true,
    });
    if (!ok) return;
    actionError = '';
    try {
      await deleteOtherDocument(matchId, set.annotator.uuid);
      notes.reload();
    } catch (err) {
      actionError = refusalText(err, A.deleteFailed);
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

  // onExport writes this install's notes to a file the owner picks. Only saved notes of ours are in the bundle.
  async function onExport() {
    if (!exportReady || exporting) return;
    exporting = true;
    exportDone = false;
    exportError = '';
    try {
      exportDone = !!(await exportBundle(matchId));
    } catch (err) {
      exportError = refusalText(err, A.exportFailed);
    } finally {
      exporting = false;
    }
  }

  function onEditorKey(e) {
    if (e.key === 'Escape') {
      e.preventDefault();
      // Escape leaves draw mode first; the editor (and its draft) stays until the next Escape.
      if (session?.on) session.exit();
      else cancelEditor();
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
    <button class="btn small" onclick={onImport} disabled={!ready || notes.unidentified || !!editor || bundleBusy || !!bundle}>
      <span class="codicon codicon-cloud-upload" aria-hidden="true"></span>
      {B.importButton}
    </button>
    <button class="btn small primary" onclick={onAdd} disabled={!ready || notes.unidentified || !!editor}>
      <span class="codicon codicon-add" aria-hidden="true"></span>
      {A.addNote}
    </button>
  </header>

  {#if bundle}
    <div class="notes-import" role="group" aria-label={B.importButton}>
      <p>
        {fill(B.previewSummary, {
          name: bundle.annotator.nickname || B.unnamed,
          when: new Date(bundle.exportedAt).toLocaleString(),
          records: bundle.recordCount,
          pictures: bundle.pictureCount,
        })}
      </p>
      {#if bundle.voiceCount > 0}<p>{fill(B.previewVoices, { voices: bundle.voiceCount })}</p>{/if}
      <p class="muted">{bundle.ownAnnotator ? B.previewOwn : B.previewOther}</p>
      {#if bundle.localUpdatedAt}<p class="muted">{fill(B.localWhen, { when: new Date(bundle.localUpdatedAt).toLocaleString() })}</p>{/if}
      <p>{importDecisionText(bundle.decision)}</p>
      <div class="notes-editor-foot">
        <button class="btn small" onclick={cancelImport} disabled={bundleBusy}>
          <span class="codicon codicon-close" aria-hidden="true"></span>
          {bundle.decision === 'new' || bundle.decision === 'replace' ? A.cancel : B.close}
        </button>
        {#if bundle.decision === 'new' || bundle.decision === 'replace'}
          <button class="btn small primary" onclick={commitImport} disabled={bundleBusy}>
            <span class="codicon codicon-check" aria-hidden="true"></span>
            {B.commit}
          </button>
        {/if}
      </div>
    </div>
  {/if}
  {#if bundleMsg}<p class="muted" role="status">{bundleMsg}</p>{/if}
  {#if bundleError}<p class="error" role="alert">{bundleError}</p>{/if}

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
      <div class="notes-editor-body">
      <textarea
        rows="4"
        value={editor.text}
        oninput={onTextInput}
        disabled={editor.busy}
        placeholder={S.annotations.placeholder}
        aria-label={S.annotations.placeholder}
        onkeydown={onEditorKey}
        onpaste={onPaste}
      ></textarea>
      {#if session}
        <div class="draw-open">
          <button
            class="btn small draw-toggle"
            aria-pressed={drawOn}
            onclick={toggleDraw}
            disabled={editor.busy}
          >
            <span class="codicon codicon-edit" aria-hidden="true"></span>
            {drawOn ? A.drawStop : A.draw}
          </button>
        </div>
        {#if drawOn}
          <div class="draw-bar" role="toolbar" aria-label={A.drawToolbar}>
            <div class="draw-grid" role="group" aria-label={A.toolGroup}>
              {#each SHAPE_TOOLS as t (t)}
                <button
                  class={["btn small draw-tool", { selected: session.tool === t }]}
                  aria-pressed={session.tool === t}
                  aria-label={TOOL_TEXT[t]}
                  title={TOOL_TEXT[t]}
                  onclick={() => session.setTool(t)}
                >
                  <MarkIcon tool={t} colour={PALETTE[session.colour]} />
                </button>
              {/each}
            </div>
            <button
              class={["btn small draw-delete", { selected: session.tool === 'delete' }]}
              aria-pressed={session.tool === 'delete'}
              title={A.toolDelete}
              onclick={() => session.setTool('delete')}
            >
              <span class="codicon codicon-eraser" aria-hidden="true"></span>
              {A.toolDelete}
            </button>
            <div class="draw-row draw-row-centre" role="group" aria-label={A.colourGroup}>
              {#each COLOR_KEYS as c (c)}
                <button
                  class={["swatch", { selected: session.colour === c }]}
                  style="--swatch: {PALETTE[c]}"
                  aria-pressed={session.colour === c}
                  aria-label={COLOUR_TEXT[c]}
                  title={COLOUR_TEXT[c]}
                  onclick={() => session.setColour(c)}
                >
                  {#if session.colour === c}<span class="codicon codicon-check" aria-hidden="true"></span>{/if}
                </button>
              {/each}
            </div>
            <div class="draw-row draw-row-centre">
              <button class="btn small draw-icon" aria-label={A.undo} title={A.undo} onclick={() => session.undo()} disabled={!session.canUndo}>
                <span class="codicon codicon-reply" aria-hidden="true"></span>
              </button>
              <button class="btn small draw-icon" aria-label={A.redo} title={A.redo} onclick={() => session.redo()} disabled={!session.canRedo}>
                <span class="codicon codicon-redo" aria-hidden="true"></span>
              </button>
              <button class="btn small draw-icon" aria-label={A.clearMarks} title={A.clearMarks} onclick={() => session.clear()} disabled={!drawMarks.length}>
                <span class="codicon codicon-clear-all" aria-hidden="true"></span>
              </button>
            </div>
            <p class="muted draw-note">{A.drawHint}</p>
          </div>
        {/if}
      {/if}
        <div class="notes-editor-add">
        <input
          type="file"
          accept="image/png,image/jpeg,image/webp"
          multiple
          hidden
          bind:this={fileEl}
          onchange={onPick}
        />
        <button
          class="btn small"
          onclick={() => fileEl?.click()}
          disabled={editor.busy || adding}
        >
          <span class="codicon codicon-file-media" aria-hidden="true"></span>
          {adding ? A.addingImage : A.addImage}
        </button>
        <button
          class="btn small"
          onclick={startVoice}
          disabled={editor.busy || adding || rec.recording}
          aria-label={A.voiceNote}
          title={A.voiceNote}
        >
          <span class="codicon codicon-mic" aria-hidden="true"></span>
          {A.voiceNote}
        </button>
        </div>
      {#if editor.images.length}
        <ul class="note-pictures-edit" aria-label={A.imageLarge}>
          {#each editor.images as im, i (im.sha256 + ':' + i)}
            <li class="note-thumb-edit">
              <button class="note-thumb" aria-label={A.imageOpen} title={A.imageOpen} onclick={() => openLarge(editor.images, i)}>
                <img
                  src={imageUrl(im.sha256)}
                  alt={imageAltText(i + 1, editor.images.length)}
                  width={im.width}
                  height={im.height}
                  loading="lazy"
                />
              </button>
              <button
                class="btn small ghost note-thumb-x"
                aria-label={A.imageRemove}
                title={A.imageRemove}
                onclick={() => removeImage(i)}
                disabled={editor.busy || adding}
              >
                <span class="codicon codicon-close" aria-hidden="true"></span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
      {#if editor.audio.length}
        <ul class="note-voices-edit" aria-label={A.voiceNote}>
          {#each editor.audio as va, i (va.sha256 + ':' + i)}
            <li class="note-voice-edit">
              <button
                class="btn small ghost"
                aria-label={playingSha === va.sha256 ? A.voicePause : A.voicePlay}
                title={playingSha === va.sha256 ? A.voicePause : A.voicePlay}
                onclick={() => togglePlayVoice(va.sha256)}
              >
                <span class={["codicon", playingSha === va.sha256 ? "codicon-debug-pause" : "codicon-play"]} aria-hidden="true"></span>
              </button>
              <span class="muted">{A.voiceAdded} {i + 1}</span>
              <button
                class="btn small ghost"
                aria-label={A.voiceRemove}
                title={A.voiceRemove}
                onclick={() => removeVoice(i)}
                disabled={editor.busy || rec.recording}
              >
                <span class="codicon codicon-close" aria-hidden="true"></span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
      {#if rec.recording}
        <div class="voice-rec" role="group" aria-label={A.voiceRecording}>
          <span class="codicon codicon-record voice-dot" aria-hidden="true"></span>
          <span>{A.voiceRecording}</span>
          <span class="mono" aria-live="off">{formatElapsed(rec.elapsedMs)}</span>
          <span class="voice-meter" role="meter" aria-label={A.voiceLevel} aria-valuemin="0" aria-valuemax="100" aria-valuenow={meterPercent(rec.level)}>
            <span class="voice-meter-fill" style="width: {meterPercent(rec.level)}%"></span>
          </span>
          <span class="spacer"></span>
          <button class="btn small" onclick={stopVoice} title={A.voiceStop} aria-label={A.voiceStop}>
            <span class="codicon codicon-debug-stop" aria-hidden="true"></span>
          </button>
          <button class="btn small ghost" onclick={discardVoice} title={A.voiceDiscard} aria-label={A.voiceDiscard}>
            <span class="codicon codicon-trash" aria-hidden="true"></span>
          </button>
        </div>
      {/if}
      {#if rec.recording && rec.error}<p class="error" role="alert">{rec.error}</p>{/if}
      {#if voiceNotice}<p class="muted" role="status">{voiceNotice}</p>{/if}
      {#if voiceError}<p class="error" role="alert">{voiceError}</p>{/if}
      </div>
      {#if editor.error}<p class="error" role="alert">{editor.error}</p>{/if}
      {#if editor.errorDetail}<small class="muted note-error-detail">{editor.errorDetail}</small>{/if}
      <div class="notes-editor-foot">
        <span class="spacer"></span>
        <button class="btn small" onclick={cancelEditor} disabled={editor.busy}>
          <span class="codicon codicon-close" aria-hidden="true"></span>
          {A.cancel}
        </button>
        <button class="btn small primary" onclick={save} disabled={editor.busy || adding || rec.recording}>
          <span class="codicon codicon-check" aria-hidden="true"></span>
          {A.save}
        </button>
      </div>
    </div>
  {/if}

  {#if actionError}<p class="error" role="alert">{actionError}</p>{/if}
  {#if playError}<p class="error" role="alert">{playError}</p>{/if}
  {#if notes.status === 'ready' && !notes.unidentified && notes.foreignSets.length}
    <ul class="notes-others" aria-label={A.othersLabel}>
      {#each notes.foreignSets as set (set.annotator.uuid)}
        <li class="notes-other">
          <span class="note-by">{fill(T.othersHeading, { name: nameOf(set.annotator) })}</span>
          <span class="muted">{fill(T.othersCount, { n: set.count })}</span>
          <span class="spacer"></span>
          <button class="btn small ghost" aria-label={A.othersDelete} title={A.othersDelete} onclick={() => removeOthers(set)}>
            <span class="codicon codicon-trash" aria-hidden="true"></span>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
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
          <li class={["note-item", { active: restingIds.has(r.id), foreign: r.foreign }]} data-note-id={r.id}>
            <button
              class="note-select"
              aria-current={restingIds.has(r.id) ? 'true' : undefined}
              onclick={() => onSeek?.(r.tick)}
            >
              <span class="note-moment mono">{momentLabel(r.tick)}</span>
              {#if r.foreign}
                <span class="note-by">{fill(T.from, { name: nameOf(r.annotator) })}</span>
              {/if}
              {#if restingIds.has(r.id)}
                <span class="note-full">{r.commentary || wordless(r)}</span>
              {:else}
                <span class="note-preview">{previewText(r.commentary) || wordless(r)}</span>
              {/if}
              {#if marksCount(r)}
                <span class="note-marks muted" title={fill(T.marksCount, { n: marksCount(r) })}>
                  <span class="codicon codicon-edit" aria-hidden="true"></span>
                  {marksCount(r)}
                </span>
              {/if}
              {#if imagesOf(r).length}
                <span class="note-images muted" title={fill(T.imageCount, { n: imagesOf(r).length })}>
                  <span class="codicon codicon-file-media" aria-hidden="true"></span>
                  {imagesOf(r).length}
                </span>
              {/if}
              {#if audioOf(r).length}
                <span class="note-voices muted" title={A.voiceNoteCount}>
                  <span class="codicon codicon-mic" aria-hidden="true"></span>
                  {audioOf(r).length}
                </span>
              {/if}
            </button>
            {#if (restingIds.has(r.id) || r.foreign) && audioOf(r).length}
              <span class="note-voices-play">
                {#each audioOf(r) as va, i (va.sha256 + ':' + i)}
                  <button
                    class="btn small ghost"
                    aria-label={playingSha === va.sha256 ? A.voicePause : A.voicePlay}
                    title={playingSha === va.sha256 ? A.voicePause : A.voicePlay}
                    onclick={() => togglePlayVoice(va.sha256)}
                  >
                    <span class={["codicon", playingSha === va.sha256 ? "codicon-debug-pause" : "codicon-play"]} aria-hidden="true"></span>
                  </button>
                {/each}
              </span>
            {/if}
            {#if restingIds.has(r.id) && imagesOf(r).length}
              <span class="note-pictures">
                {#each imagesOf(r) as im, i (im.sha256 + ':' + i)}
                  <button class="note-thumb" aria-label={A.imageOpen} title={A.imageOpen} onclick={() => openLarge(imagesOf(r), i)}>
                    <img
                      src={imageUrl(im.sha256)}
                      alt={imageAltText(i + 1, imagesOf(r).length)}
                      width={im.width}
                      height={im.height}
                      loading="lazy"
                    />
                  </button>
                {/each}
              </span>
            {/if}
            {#if !r.foreign}
              <span class="note-actions">
                <button class="btn small ghost" aria-label={A.editNote} title={A.editNote} disabled={!!editor} onclick={() => openEdit(r)}>
                  <span class="codicon codicon-pencil" aria-hidden="true"></span>
                </button>
                <button class="btn small ghost" aria-label={A.deleteNote} title={A.deleteNote} onclick={() => remove(r)}>
                  <span class="codicon codicon-trash" aria-hidden="true"></span>
                </button>
              </span>
            {/if}
          </li>
        {/each}
      </ol>
    {/if}
  </div>
  <footer class="notes-foot">
    <button class="btn small ghost" onclick={onExport} disabled={!exportReady || exporting}>
      <span class="codicon codicon-save" aria-hidden="true"></span>
      {exporting ? A.exporting : A.exportNotes}
    </button>
    {#if exportDone}<span class="muted" role="status">{A.exportDone}</span>{/if}
    {#if exportError}<span class="error" role="alert">{exportError}</span>{/if}
  </footer>
  <ConfirmDialog bind:this={confirmDlg} />
</aside>

<svelte:window onkeydowncapture={onLargeKey} />
{#if large}
  <PreviewOverlay open title={imageAltText(large.n, large.total)} onClose={closeLarge}>
    <div class="note-lightbox">
      <img class="note-lightbox-img" src={imageUrl(large.sha256)} alt={imageAltText(large.n, large.total)} />
    </div>
  </PreviewOverlay>
{/if}

<style>
  .note-lightbox {
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .note-lightbox-img {
    max-width: 100%;
    max-height: 100%;
    width: auto;
    height: auto;
    object-fit: contain;
  }
  .voice-rec {
    display: flex;
    align-items: center;
    gap: 0.5em;
    margin: 0.4em 0;
  }
  .voice-dot {
    color: var(--danger, #d33);
  }
  .voice-meter {
    display: inline-block;
    width: 8em;
    height: 0.5em;
    border-radius: 0.25em;
    background: var(--surface-2, rgba(128, 128, 128, 0.25));
    overflow: hidden;
  }
  .voice-meter-fill {
    display: block;
    height: 100%;
    background: var(--accent, #4a9);
    transition: width 100ms linear;
  }
  .note-voices-edit,
  .note-voices-play {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.25em;
    list-style: none;
    padding: 0;
    margin: 0.3em 0;
  }
  .note-voice-edit {
    display: inline-flex;
    align-items: center;
    gap: 0.2em;
  }
</style>
