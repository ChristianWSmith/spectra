// The update dialog's state, as pure functions. The Go flow (updatecheck.go)
// publishes an UpdateState snapshot on every change; the dialog feeds each
// snapshot through reduce() and renders viewFor() of the result.

import { fill, update as U } from './strings/index.js';

// Phases in which the dialog must stay open: the framework is writing the
// download or the install, and closing it would leave no way to see or stop
// the work. Cancel (downloading only) is the one way out.
const LOCKED_PHASES = new Set(['downloading', 'verifying', 'installing']);

export function dismissable(phase) {
  return !LOCKED_PHASES.has(phase);
}

// The check a snapshot belongs to (seq counts the manual checks; the launch
// check is 0). Closing records it, so the rest of that check's results stay
// closed, even a result that arrives after the close. A new manual check
// reopens the dialog.
export function checkKey(snap) {
  return snap ? snap.seq || 0 : null;
}

export function initialModel() {
  return { open: false, snap: null, dismissed: null };
}

// reduce takes a model and an event ({type:'snapshot', snap} or
// {type:'close'}) and returns the next model. A snapshot opens the dialog
// when it carries a state the user has not dismissed (the launch check
// reports a found release this way); an idle or phaseless snapshot closes it.
export function reduce(model, event) {
  if (event.type === 'snapshot') {
    const snap = event.snap;
    if (!snap?.phase || snap.phase === 'idle') return { ...model, snap, open: false };
    // The state the user dismissed stays closed; any other state opens, and
    // clears the record so that its own later repeat is not mistaken for it.
    if (checkKey(snap) === model.dismissed) return { ...model, snap };
    return { ...model, snap, open: true, dismissed: null };
  }
  if (event.type === 'close') {
    const snap = model.snap;
    if (snap && !dismissable(snap.phase)) return model;
    return { ...model, open: false, dismissed: checkKey(snap) };
  }
  return model;
}

// formatBytes renders a byte count for the progress line (MB, one decimal).
export function formatBytes(n) {
  return (Math.max(0, Number(n) || 0) / 1e6).toFixed(1) + ' MB';
}

// progressFraction is the download's share (0..1); 0 means unknown, which
// the progress chip shows as indeterminate.
export function progressFraction(snap) {
  if (!snap || !snap.total) return 0;
  return Math.min(1, Math.max(0, snap.written / snap.total));
}

// parserNote is the demo parser notice a manual check attaches ('' when
// there is none). It is information only: no action is offered for it.
export function parserNote(snap) {
  const p = snap && snap.parser;
  if (!p) return '';
  if (p.outdated) return fill(U.parserOutdatedBody, { latest: p.latest, pinned: p.pinned });
  if (p.error) return U.parserErrorBody;
  return '';
}

// errorBody is the plain line for a failed install. The Go side names the
// case (UpdateState.reason) and logs the raw error; the dialog never shows it.
export function errorBody(reason) {
  switch (reason) {
    case 'download':
      return U.errorDownloadBody;
    case 'checksum':
      return U.errorChecksumBody;
    case 'folder':
      return U.errorFolderBody;
    default:
      return U.errorOtherBody;
  }
}

// viewFor maps a snapshot to what the dialog shows: a heading, a body, the
// buttons (by action name) and whether the panel may be dismissed.
export function viewFor(snap) {
  const v = snap ? snap.version || '' : '';
  const base = { phase: snap ? snap.phase : 'idle', heading: '', body: '', buttons: [], dismissable: true };
  if (!snap) return base;
  switch (snap.phase) {
    case 'checking':
      return { ...base, heading: U.checkingHeading };
    case 'upToDate':
      return { ...base, heading: U.upToDateHeading, body: fill(U.upToDateBody, { version: snap.current }), buttons: ['close'] };
    case 'available':
      return { ...base, heading: fill(U.availableHeading, { version: v }), body: snap.notes || '', buttons: ['install', 'skip', 'later'] };
    case 'downloading': {
      const detail = snap.total
        ? fill(U.downloadProgress, { done: formatBytes(snap.written), total: formatBytes(snap.total), rate: formatBytes(snap.rate) })
        : U.downloadPending;
      return { ...base, heading: fill(U.downloadingHeading, { version: v }), body: detail, buttons: ['cancel'], dismissable: false };
    }
    case 'verifying':
      return { ...base, heading: fill(U.verifyingHeading, { version: v }), body: U.verifyingBody, dismissable: false };
    case 'installing':
      return { ...base, heading: fill(U.installingHeading, { version: v }), body: U.installingBody, dismissable: false };
    case 'ready':
      return { ...base, heading: fill(U.readyHeading, { version: v }), body: U.readyBody, buttons: ['restart', 'later'] };
    case 'error':
      if (v) return { ...base, heading: U.errorInstallHeading, body: errorBody(snap.reason), buttons: ['tryAgain', 'close'] };
      return { ...base, heading: U.errorCheckHeading, body: U.errorOtherBody, buttons: ['tryAgain', 'close'] };
    case 'dev':
      return { ...base, heading: U.devHeading, body: U.devBody, buttons: ['close'] };
    default:
      return base;
  }
}
