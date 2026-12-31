import test from 'node:test';
import assert from 'node:assert/strict';
import { formatElapsed, clockText, meterPercent, createVoiceRecorder, createNotePlayer, recordingErrorText } from './voice.js';

test('formatElapsed reads m:ss, and h:mm:ss past an hour', () => {
  assert.equal(formatElapsed(0), '0:00');
  assert.equal(formatElapsed(4999), '0:04');
  assert.equal(formatElapsed(65_000), '1:05');
  assert.equal(formatElapsed(3_661_000), '1:01:01');
  assert.equal(formatElapsed(-5), '0:00');
});

test('clockText reads mm:ss with two digits each', () => {
  assert.equal(clockText(0), '00:00');
  assert.equal(clockText(1), '00:01');
  assert.equal(clockText(1.9), '00:01');
  assert.equal(clockText(7), '00:07');
  assert.equal(clockText(65), '01:05');
  assert.equal(clockText(-2), '00:00');
  assert.equal(clockText(undefined), '00:00');
});

test('meterPercent clamps and stretches a quiet level so speech reads mid-meter', () => {
  assert.equal(meterPercent(0), 0);
  assert.equal(meterPercent(undefined), 0);
  assert.equal(meterPercent(2), 100);
  assert.ok(meterPercent(0.04) >= 20);
});

test('the recorder starts, reports, and stops through its ops', async () => {
  const calls = [];
  const seen = [];
  const ops = {
    start: async () => {
      calls.push('start');
      return { device: 'Mic', fellBack: true };
    },
    stop: async () => {
      calls.push('stop');
      return { sha256: 'abc', mime: 'audio/wav' };
    },
    discard: async () => calls.push('discard'),
  };
  const rec = createVoiceRecorder(ops, (s) => seen.push(s));
  await rec.start();
  assert.equal(rec.recording, true);
  assert.equal(seen.at(-1).fellBack, true);
  await rec.start();
  assert.deepEqual(calls, ['start'], 'a second start while recording is ignored');
  const out = await rec.stop();
  assert.deepEqual(out, { sha256: 'abc', mime: 'audio/wav' });
  assert.equal(rec.recording, false);
  await rec.discard();
  assert.deepEqual(calls, ['start', 'stop'], 'discard with nothing running calls nothing');
});

test('a refused start leaves the recorder idle and rethrows the refusal', async () => {
  const rec = createVoiceRecorder({
    start: async () => {
      throw new Error('recording is not available');
    },
    stop: async () => null,
    discard: async () => {},
  });
  await assert.rejects(rec.start(), /not available/);
  assert.equal(rec.recording, false);
  assert.equal(recordingErrorText(new Error('recording is not available')), 'Recording is not available on this computer.');
});

test('the player plays one note at a time and pauses where it was', async () => {
  const started = [];
  const contexts = [];
  const makeContext = () => {
    const ctx = {
      currentTime: 0,
      state: 'running',
      destination: {},
      decodeAudioData: async (bytes) => ({ duration: 10, bytes }),
      createBufferSource() {
        const node = {
          buffer: null,
          onended: null,
          connect() {},
          start(when, offset) {
            started.push(offset);
          },
          stop() {},
        };
        return node;
      },
    };
    contexts.push(ctx);
    return ctx;
  };
  const playing = [];
  const player = createNotePlayer({
    fetchBytes: async () => new ArrayBuffer(8),
    makeContext,
    onChange: (sha) => playing.push(sha),
  });
  await player.toggle('one');
  assert.equal(player.playing, 'one');
  contexts[0].currentTime = 2.5;
  await player.toggle('one');
  assert.equal(player.playing, '');
  await player.toggle('one');
  assert.deepEqual(started, [0, 2.5], 'a resumed note starts where it was paused');
  assert.deepEqual(playing, ['one', '', 'one']);
});

test('the player reports each note\'s progress: live while it plays, where it was left when not', async () => {
  const contexts = [];
  const makeContext = () => {
    const ctx = {
      currentTime: 0,
      state: 'running',
      destination: {},
      decodeAudioData: async () => ({ duration: 7 }),
      createBufferSource: () => ({ buffer: null, onended: null, connect() {}, start() {}, stop() {} }),
    };
    contexts.push(ctx);
    return ctx;
  };
  const player = createNotePlayer({ fetchBytes: async () => new ArrayBuffer(8), makeContext });
  assert.equal(player.positionOf('one'), 0, 'a note not yet played is at 0');
  await player.toggle('one');
  contexts[0].currentTime = 1;
  assert.equal(player.positionOf('one'), 1, 'the playing note reports its live position');
  assert.equal(player.positionOf('two'), 0, 'another note is at 0');
  contexts[0].currentTime = 3;
  await player.toggle('one');
  contexts[0].currentTime = 9;
  assert.equal(player.positionOf('one'), 3, 'a paused note keeps where it was left');
});
