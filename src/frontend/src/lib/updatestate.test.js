// Unit tests for the update dialog's state (updatestate.js): what opens and
// closes it, what each Go snapshot shows, and which buttons each state offers.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { initialModel, reduce, viewFor, dismissable, formatBytes, progressFraction, errorBody } from './updatestate.js';
import { update as U } from './strings/index.js';

const snap = (over) => ({ phase: 'idle', current: '1.0.0', ...over });
const feed = (model, s) => reduce(model, { type: 'snapshot', snap: s });

test('an idle snapshot never opens the dialog', () => {
  const m = feed(initialModel(), snap({}));
  assert.equal(m.open, false);
  assert.equal(feed(initialModel(), snap({ phase: '' })).open, false, 'no phase is idle too');
});

test('a found release opens the dialog (the launch check reports it this way)', () => {
  const m = feed(initialModel(), snap({ phase: 'available', version: '1.1.0', notes: 'x' }));
  assert.equal(m.open, true);
});

test('Later closes; the same state does not reopen by itself', () => {
  let m = feed(initialModel(), snap({ phase: 'available', version: '1.1.0' }));
  m = reduce(m, { type: 'close' });
  assert.equal(m.open, false);
  m = feed(m, snap({ phase: 'available', version: '1.1.0' }));
  assert.equal(m.open, false, 'a repeat of the dismissed state stays closed');
});

test('a manual check reopens the dialog after it was dismissed', () => {
  let m = feed(initialModel(), snap({ phase: 'available', version: '1.1.0', seq: 0 }));
  m = reduce(m, { type: 'close' });
  m = feed(m, snap({ phase: 'checking', seq: 1 }));
  assert.equal(m.open, true);
  m = feed(m, snap({ phase: 'available', version: '1.1.0', seq: 1 }));
  assert.equal(m.open, true, 'the release the manual check found is shown');
});

test('closing a check keeps its later results closed', () => {
  let m = feed(initialModel(), snap({ phase: 'checking', seq: 1 }));
  m = reduce(m, { type: 'close' });
  m = feed(m, snap({ phase: 'upToDate', seq: 1 }));
  assert.equal(m.open, false, 'a result that lands after the close does not pop the dialog back up');
});

test('a second manual check reopens after a dismissal of the same phase', () => {
  let m = feed(initialModel(), snap({ phase: 'checking', seq: 1 }));
  m = reduce(m, { type: 'close' });
  m = feed(m, snap({ phase: 'checking', seq: 2 }));
  assert.equal(m.open, true);
});

test('downloading, verifying and installing cannot be dismissed', () => {
  for (const phase of ['downloading', 'verifying', 'installing']) {
    let m = feed(initialModel(), snap({ phase, version: '1.1.0' }));
    m = reduce(m, { type: 'close' });
    assert.equal(m.open, true, phase);
    assert.equal(dismissable(phase), false, phase);
  }
});

test('an idle snapshot (after Skip) closes the dialog', () => {
  let m = feed(initialModel(), snap({ phase: 'available', version: '1.1.0' }));
  m = feed(m, snap({ phase: 'idle' }));
  assert.equal(m.open, false);
});

test('available offers install, skip and later', () => {
  const v = viewFor(snap({ phase: 'available', version: '1.1.0', notes: '## New' }));
  assert.deepEqual(v.buttons, ['install', 'skip', 'later']);
  assert.match(v.heading, /1\.1\.0/);
  assert.equal(v.body, '## New', 'notes pass through as raw markdown for the renderer');
});

test('downloading shows progress and only Cancel, and is not dismissable', () => {
  const v = viewFor(snap({ phase: 'downloading', version: '1.1.0', written: 5e6, total: 10e6, rate: 2e6 }));
  assert.deepEqual(v.buttons, ['cancel']);
  assert.equal(v.dismissable, false);
  assert.match(v.body, /5\.0 MB of 10\.0 MB/);
  assert.equal(progressFraction({ written: 5e6, total: 10e6 }), 0.5);
  assert.equal(progressFraction({ written: 5, total: 0 }), 0, 'unknown total is indeterminate');
});

test('ready offers restart and later', () => {
  const v = viewFor(snap({ phase: 'ready', version: '1.1.0' }));
  assert.deepEqual(v.buttons, ['restart', 'later']);
});

test('an error with a pending version retries the install; without one, the check', () => {
  const install = viewFor(snap({ phase: 'error', version: '1.1.0', reason: 'checksum' }));
  assert.match(install.body, /checksum/);
  assert.deepEqual(install.buttons, ['tryAgain', 'close']);
  assert.match(install.heading, /install/i);
  const check = viewFor(snap({ phase: 'error', reason: 'other' }));
  assert.match(check.heading, /check/i);
});

test('up to date and development builds offer only close', () => {
  assert.deepEqual(viewFor(snap({ phase: 'upToDate' })).buttons, ['close']);
  assert.deepEqual(viewFor(snap({ phase: 'dev' })).buttons, ['close']);
});

test('formatBytes uses megabytes with one decimal', () => {
  assert.equal(formatBytes(1500000), '1.5 MB');
  assert.equal(formatBytes(0), '0.0 MB');
});

test('each failed install reason has a plain line of at most 70 characters', () => {
  for (const reason of ['download', 'checksum', 'folder', 'other']) {
    const body = errorBody(reason);
    assert.ok(body.length <= 70, `${reason}: ${body.length} characters`);
    assert.ok(!body.includes('\u2014'), `${reason}: no em dash`);
    assert.ok(!/unexpected|mkdir|\//.test(body), `${reason}: no raw error text`);
  }
  assert.equal(errorBody('folder'), U.errorFolderBody);
  assert.equal(errorBody('nonsense'), U.errorOtherBody);
});
