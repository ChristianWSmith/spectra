// Offline export audio mixer tests (lib/replay/exportAudio.js). DOM-free:
// the sfx/bank/voice seams are fakes. Same module-hook stubs as sfx.test.js
// (sfx.js imports services.js, which needs the Wails runtime stubs).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';

const stub = (name) => new URL(`../../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const { createExportAudio, resampleLinear, EXPORT_AUDIO_RATE } = await import('./exportAudio.js');
const { AUDIO_VOL_DEFAULT, GUNS_GAIN_SCALE, C4_GAIN_SCALE, busGain, C4_WHINE_GROUP, C4_WARN_GROUP } = await import('./sfx.js');
const { voiceWindowTicks } = await import('./voicewindows.js');

const SR = EXPORT_AUDIO_RATE;
const TR = 64;
const GUN = GUNS_GAIN_SCALE * AUDIO_VOL_DEFAULT; // the guns bus gain at the default fader

// bufferOf — an AudioBuffer-like for a mono Float32Array at the bank rate.
function bufferOf(data, sampleRate = SR) {
  return {
    sampleRate,
    numberOfChannels: 1,
    length: data.length,
    duration: data.length / sampleRate,
    getChannelData: () => data,
  };
}

// bankOf — { name: [Float32Array, ...] } → the bank seam.
function bankOf(map) {
  const bufs = new Map(Object.entries(map).map(([k, arrs]) => [k, arrs.map((a) => bufferOf(a))]));
  return { variants: (name) => bufs.get(name) || null };
}

// A deterministic LCG for the injected rand.
function seeded(seed) {
  let s = seed >>> 0;
  return () => {
    s = (Math.imul(s, 1664525) + 1013904223) >>> 0;
    return s / 4294967296;
  };
}

// A short click: 0.01 s of ones.
const CLICK = Float32Array.from({ length: 480 }, () => 1);

function block(from, to, samples = 4800) {
  return { fromTick: from, toTick: to, samples, sampleRate: SR, channels: 2 };
}

test('a gunshot at a known tick lands at the expected sample on both channels', async () => {
  const audio = createExportAudio({
    matchId: 'm',
    tickRate: TR,
    cueInputs: { bullets: [{ tick: 50, weapon: 'AK-47', slot: 0, frame: 0 }] },
    settings: {},
    bank: bankOf({ 'AK-47': [CLICK] }),
    rand: seeded(1),
  });
  // 100 ticks over 4800 samples: tick 50 is sample 2400.
  const planes = await audio.render(block(0, 100));
  assert.equal(planes.length, 2);
  assert.equal(planes[0].length, 4800);
  assert.equal(planes[0][2399], 0);
  assert.ok(Math.abs(planes[0][2400] - GUN) < 1e-6);
  assert.ok(Math.abs(planes[1][2400] - GUN) < 1e-6, 'both channels carry the mono source');
  assert.equal(audio.attenuation, 'absent', 'spatial requested, no projection');
});

test('a bucket mute silences its cues', async () => {
  const audio = createExportAudio({
    matchId: 'm',
    tickRate: TR,
    cueInputs: { bullets: [{ tick: 50, weapon: 'AK-47', slot: 0, frame: 0 }] },
    settings: { mutes: { guns: true } },
    bank: bankOf({ 'AK-47': [CLICK] }),
    rand: seeded(1),
  });
  const planes = await audio.render(block(0, 100));
  assert.ok(planes[0].every((v) => v === 0));
});

test('the bucket fader scales the bus gain', async () => {
  const audio = createExportAudio({
    matchId: 'm',
    tickRate: TR,
    cueInputs: { bullets: [{ tick: 50, weapon: 'AK-47', slot: 0, frame: 0 }] },
    settings: { levels: { guns: 0.4 } },
    bank: bankOf({ 'AK-47': [CLICK] }),
    rand: seeded(1),
  });
  const planes = await audio.render(block(0, 100));
  assert.ok(Math.abs(planes[0][2400] - GUNS_GAIN_SCALE * 0.4) < 1e-6);
});

test('a seeded rand gives identical output for two renders of the same span', async () => {
  const variants = { 'AK-47': [CLICK, CLICK.map((v) => v * 0.5), CLICK.map((v) => v * 0.25)] };
  const bullets = [10, 90, 170, 250].map((tick) => ({ tick, weapon: 'AK-47', slot: 0, frame: 0 }));
  const run = async (seed) => {
    const audio = createExportAudio({
      matchId: 'm',
      tickRate: TR,
      cueInputs: { bullets },
      settings: {},
      bank: bankOf(variants),
      rand: seeded(seed),
    });
    const out = [];
    for (let i = 0; i < 4; i++) out.push(await audio.render(block(i * 64, (i + 1) * 64, 1600)));
    return out;
  };
  const a = await run(42);
  const b = await run(42);
  for (let i = 0; i < a.length; i++) {
    assert.deepEqual(Array.from(a[i][0]), Array.from(b[i][0]));
  }
  const c = await run(7);
  const same = a.every((p, i) => Array.from(p[0]).join() === Array.from(c[i][0]).join());
  assert.equal(same, false, 'a different seed picks different variants');
});

test('a span rendered in blocks matches the same span on a fresh instance', async () => {
  const mk = () =>
    createExportAudio({
      matchId: 'm',
      tickRate: TR,
      cueInputs: { bullets: [{ tick: 70, weapon: 'AK-47', slot: 0, frame: 0 }] },
      settings: {},
      bank: bankOf({ 'AK-47': [CLICK] }),
      rand: seeded(3),
    });
  const one = await mk().render(block(0, 128, 9600));
  const parts = mk();
  const first = await parts.render(block(0, 64, 4800));
  const second = await parts.render(block(64, 128, 4800));
  const joined = Float32Array.from([...first[0], ...second[0]]);
  assert.deepEqual(Array.from(joined), Array.from(one[0]));
});

test('the output length equals the requested span', async () => {
  const audio = createExportAudio({ matchId: 'm', tickRate: TR, cueInputs: {}, settings: {}, bank: bankOf({}), rand: seeded(1) });
  const planes = await audio.render(block(0, 37, 1234));
  assert.equal(planes.length, 2);
  for (const p of planes) assert.equal(p.length, 1234);
});

test('projection-driven attenuation lowers an out-of-view cue and reports projection', async () => {
  const audio = createExportAudio({
    matchId: 'm',
    tickRate: TR,
    cueInputs: { bullets: [{ tick: 50, weapon: 'AK-47', slot: 0, frame: 0 }] },
    settings: {},
    bank: bankOf({ 'AK-47': [CLICK] }),
    rand: seeded(1),
    projection: {
      project: () => ({ x: 5000, y: 5000 }),
      size: () => ({ w: 800, h: 600 }),
      playerPos: () => ({ x: 1, y: 2 }),
    },
  });
  assert.equal(audio.attenuation, 'projection');
  const planes = await audio.render(block(0, 100));
  assert.ok(planes[0][2400] < GUN, 'a source far outside the viewport is attenuated');
});

test('resampleLinear returns the expected length and interpolates', () => {
  const up = resampleLinear(new Float32Array(16000), 16000, 48000);
  assert.equal(up.length, 48000);
  const ramp = resampleLinear(Float32Array.from([0, 1]), 1, 2);
  assert.equal(ramp.length, 4);
  assert.ok(Math.abs(ramp[1] - 0.5) < 1e-6);
  assert.equal(resampleLinear(new Float32Array(0), 16000, 48000).length, 0);
});

test('voice: a window is fetched and resampled to the output rate', async () => {
  const fetched = [];
  const wt = voiceWindowTicks(TR); // 64
  const audio = createExportAudio({
    matchId: 'm',
    tickRate: TR,
    cueInputs: {},
    settings: { players: ['1'], voice: { level: 1 } },
    bank: bankOf({}),
    rand: seeded(1),
    fetchVoicePCM: async (matchId, sid, from, to) => {
      fetched.push({ sid, from, to });
      return { sampleRate: 16000, samples: Int16Array.from({ length: 16000 }, () => 16384) };
    },
  });
  const planes = await audio.render(block(0, 64));
  assert.deepEqual(fetched, [{ sid: '1', from: 0, to: wt }]);
  assert.ok(planes[0][0] > 0.4 && planes[0][0] < 0.6, 'half-scale voice sample');
});

test('sparse voice windows skip the fetch when the server index proves them empty', async () => {
  const fetched = [];
  const wt = voiceWindowTicks(TR);
  const audio = createExportAudio({
    matchId: 'm',
    tickRate: TR,
    cueInputs: {},
    settings: {
      players: ['1'],
      voiceWindows: { windowTicks: wt, players: [{ steamId: '1', starts: [0] }] },
    },
    bank: bankOf({}),
    rand: seeded(1),
    fetchVoicePCM: async (matchId, sid, from) => {
      fetched.push(from);
      return { sampleRate: 16000, samples: new Int16Array(160) };
    },
  });
  await audio.render(block(0, 256));
  assert.deepEqual(fetched, [0], 'only the window the index lists is fetched');
});

// routeFetch — a fake global fetch that answers the sidecar voice/pcm route
// with the Go handler's rules (handleVoice in main.go): a missing steamId is
// 400, an empty tick range (to <= from after the duration clamp) is 400, and
// a valid window is 200 with the 8-byte header. Every URL is recorded.
function routeFetch(urls) {
  return async (url) => {
    urls.push(String(url));
    const q = new URL(String(url), 'http://app.test').searchParams;
    const steamId = q.get('steamId') || '';
    const from = Number(q.get('fromTick'));
    const to = Number(q.get('toTick'));
    const status = (code, body) => ({
      ok: code === 200,
      status: code,
      arrayBuffer: async () => new TextEncoder().encode(body).buffer,
    });
    if (!steamId) return status(400, 'voice: missing steamId');
    if (!(to > from)) return status(400, 'voice: empty tick range');
    const hdr = new ArrayBuffer(8);
    new DataView(hdr).setInt32(0, from, true);
    new DataView(hdr).setInt32(4, 16000, true);
    return { ok: true, status: 200, arrayBuffer: async () => hdr };
  };
}

// The export's real fetch path: exportHost hands createExportAudio the
// replay's fetchVoicePCM unchanged (Replay.svelte), so the test wires audio.js's
// own fetchVoicePCM the same way and records what the server would receive.
test('voice: the export requests a well-formed window for every player (no 400)', async () => {
  const { fetchVoicePCM } = await import('./audio.js');
  const urls = [];
  const realFetch = globalThis.fetch;
  globalThis.fetch = routeFetch(urls);
  try {
    const wt = voiceWindowTicks(TR);
    const sid = '76561198000000001';
    const audio = createExportAudio({
      matchId: '4242',
      tickRate: TR,
      cueInputs: {},
      settings: { players: [sid], voice: { level: 1 } },
      bank: bankOf({}),
      rand: seeded(1),
      fetchVoicePCM,
    });
    await audio.render(block(0, 64));
    assert.equal(urls.length, 1, 'one window for the first 64 ticks');
    const u = new URL(urls[0], 'http://app.test');
    assert.equal(u.pathname, '/api/sidecar/4242/voice/pcm');
    assert.equal(u.searchParams.get('steamId'), sid);
    assert.equal(u.searchParams.get('fromTick'), '0');
    assert.equal(u.searchParams.get('toTick'), String(wt));
  } finally {
    globalThis.fetch = realFetch;
  }
});

test('voice: a real server 400 still surfaces from the export render', async () => {
  const { fetchVoicePCM } = await import('./audio.js');
  const realFetch = globalThis.fetch;
  globalThis.fetch = async () => ({
    ok: false,
    status: 400,
    arrayBuffer: async () => new ArrayBuffer(0),
  });
  try {
    const audio = createExportAudio({
      matchId: '4242',
      tickRate: TR,
      cueInputs: {},
      settings: { players: ['1'], voice: { level: 1 } },
      bank: bankOf({}),
      rand: seeded(1),
      fetchVoicePCM,
    });
    await assert.rejects(audio.render(block(0, 64)), /voice PCM unavailable \(HTTP 400\)/);
  } finally {
    globalThis.fetch = realFetch;
  }
});

// A span that runs past the match end (matchEndTick = 100 of a 256-tick span):
// no voice window is requested at or past the end, the window that straddles
// the end is clipped to it, and the output keeps the requested length and is
// silent from the end on. 48 kHz output at 64 ticks/s: 750 samples per tick.
test('voice: a span past the match end fetches nothing at or past the end and is silent after it', async () => {
  const fetched = [];
  const END = 100;
  const audio = createExportAudio({
    matchId: 'm',
    tickRate: TR,
    cueInputs: {},
    settings: { players: ['1'], voice: { level: 1 }, matchEndTick: END },
    bank: bankOf({}),
    rand: seeded(1),
    fetchVoicePCM: async (matchId, sid, from, to) => {
      fetched.push({ from, to });
      const n = Math.round(((to - from) / TR) * 16000);
      return { sampleRate: 16000, samples: Int16Array.from({ length: n }, () => 16384) };
    },
  });
  const samples = 256 * 750;
  const planes = await audio.render(block(0, 256, samples));
  assert.equal(planes.length, 2);
  for (const p of planes) assert.equal(p.length, samples, 'the requested length is kept');
  assert.ok(fetched.length > 0, 'the voice inside the match is still fetched');
  for (const { from, to } of fetched) {
    assert.ok(from < END, `no window starts at or past the end (from ${from})`);
    assert.ok(to <= END, `every window is clipped to the end (to ${to})`);
  }
  assert.deepEqual(fetched.find((f) => f.from === 64), { from: 64, to: END }, 'the straddling window is clipped');
  const endSample = END * 750;
  assert.ok(Math.abs(planes[0][endSample - 1000]) > 0.1, 'voice is audible just before the end');
  for (const p of planes) {
    for (let i = endSample; i < p.length; i++) {
      if (p[i] !== 0) assert.fail(`sample ${i} past the end is not silent`);
    }
  }
});

test('a muted or soloed-out player is never fetched', async () => {
  let calls = 0;
  const audio = createExportAudio({
    matchId: 'm',
    tickRate: TR,
    cueInputs: {},
    settings: { players: ['1', '2'], voice: { muted: new Set(['1']), solo: new Set(['2']) } },
    bank: bankOf({}),
    rand: seeded(1),
    fetchVoicePCM: async () => {
      calls++;
      return { sampleRate: 16000, samples: new Int16Array(160) };
    },
  });
  await audio.render(block(0, 64));
  assert.equal(calls, 1, 'solo keeps player 2 only');
});

test('a cue inside a skipped freeze span is dropped', async () => {
  const audio = createExportAudio({
    matchId: 'm',
    tickRate: TR,
    cueInputs: { bullets: [{ tick: 50, weapon: 'AK-47', slot: 0, frame: 0 }] },
    settings: { skipWindows: [{ start: 40, end: 60 }] },
    bank: bankOf({ 'AK-47': [CLICK] }),
    rand: seeded(1),
  });
  const planes = await audio.render(block(0, 100));
  assert.ok(planes[0].every((v) => v === 0));
});

// The whole-match path end to end: the sidecar meta.json carries durationTicks,
// getReplayMeta keeps it, exportAudioSettings turns it into matchEndTick, and the
// voice windows of a span past the match end are never requested at or past the
// end (so routeFetch's 400 "empty tick range" never fires). A getReplayMeta that
// drops durationTicks fails this test with the 400 the user saw.
test('voice: a whole-match export from the sidecar meta requests no window past the match end', async () => {
  const { fetchVoicePCM } = await import('./audio.js');
  const { getReplayMeta } = await import('../services.js');
  const { exportAudioSettings } = await import('./exportHost.js');
  const { defaultExportSettings } = await import('./exportSettings.js');
  const MATCH_TICKS = 128;
  const sid = '76561198000000001';
  const sidecar = {
    roster: [{ steamId: sid, name: 'p', side: 'CT', isBot: false }],
    rounds: [],
    players: [sid],
    frames: 1200,
    sampleRate: 16,
    tickRate: TR,
    durationTicks: MATCH_TICKS,
    map: 'de_test',
  };
  const realFetch = globalThis.fetch;
  const urls = [];
  const routed = routeFetch(urls);
  globalThis.fetch = async (url, opts) => {
    if (String(url).endsWith('/meta')) {
      // The Go sidecar writes steam ids as bare JSON numbers (uint64); fetchSidecarMeta quotes them.
      const text = JSON.stringify(sidecar).replaceAll(`"${sid}"`, sid);
      return { ok: true, status: 200, text: async () => text };
    }
    return routed(url, opts);
  };
  try {
    const meta = await getReplayMeta('4242');
    assert.equal(meta.durationTicks, MATCH_TICKS, 'the replay meta carries the sidecar durationTicks');
    const settings = exportAudioSettings(defaultExportSettings({ players: [] }), {
      rounds: [],
      players: meta.players,
      durationTicks: meta.durationTicks,
    });
    assert.equal(settings.matchEndTick, MATCH_TICKS);
    const audio = createExportAudio({
      matchId: '4242',
      tickRate: TR,
      cueInputs: {},
      settings,
      bank: bankOf({}),
      rand: seeded(1),
      fetchVoicePCM,
    });
    // A span that runs well past the match end (256 ticks of a 128-tick match).
    await audio.render(block(0, 256));
    const froms = urls.map((u) => Number(new URL(u, 'http://app.test').searchParams.get('fromTick')));
    assert.ok(froms.length > 0, 'the voice windows before the end are requested');
    for (const from of froms) assert.ok(from < MATCH_TICKS, `window from ${from} is before the match end`);
  } finally {
    globalThis.fetch = realFetch;
  }
});

// --- the C4 ending sounds (whine at -2 s, warning beeps at -1 s) ----------
// One bomb: planted at tick 1000, detonated 41 s later (the bomb_explode row
// at 1000 + 41·TR). Samples == ticks in these renders, so the cue's sample is
// its tick. The whine is a 480-sample run of ones, the warning a 240-sample one.
const C4_OUT = busGain('c4', AUDIO_VOL_DEFAULT, false); // the C4 bus gain at the default fader
const BLAST = 1000 + 41 * TR; // 3624
const WHINE = Float32Array.from({ length: 480 }, () => 1);
const WARN = Float32Array.from({ length: 240 }, () => 1);
const endingBank = () => bankOf({ [C4_WHINE_GROUP]: [WHINE], [C4_WARN_GROUP]: [WARN] });
const bombRows = (extra = []) => [
  { kind: 'bomb_plant', bucket: 'plant', tick: 1000, round: 5, site: 'A', c4TimerS: 40 },
  { kind: 'bomb_explode', bucket: 'explode', tick: BLAST, round: 5 },
  ...extra,
];
const endingAudio = (over = {}) =>
  createExportAudio({
    matchId: 'm',
    tickRate: TR,
    cueInputs: { landmarkRows: bombRows() },
    settings: {},
    bank: endingBank(),
    rand: seeded(1),
    ...over,
  });

test('the C4 ending: the whine starts 2 s before the blast, the warning 1 s before, at the bus gains', async () => {
  const planes = await endingAudio().render(block(0, BLAST + 100, BLAST + 100));
  const at = (t) => planes[0][t];
  assert.equal(at(BLAST - 2 * TR - 1), 0, 'silent before the whine');
  assert.ok(Math.abs(at(BLAST - 2 * TR) - C4_OUT * 1.0) < 1e-6, 'whine at full event volume');
  assert.ok(Math.abs(at(BLAST - TR - 1) - C4_OUT * 1.0) < 1e-6, 'whine only, before the warning');
  assert.ok(Math.abs(at(BLAST - TR) - C4_OUT * (1.0 + 0.8)) < 1e-6, 'warning joins at 0.8 of the whine');
  assert.ok(Math.abs(planes[1][BLAST - TR] - C4_OUT * (1.0 + 0.8)) < 1e-6, 'both channels');
});

test('the C4 ending: a defuse before the window opens plays nothing', async () => {
  const audio = endingAudio({
    cueInputs: { landmarkRows: bombRows([{ kind: 'bomb_defuse', bucket: 'defuse', tick: 1000 + 5 * TR, round: 5 }]) },
  });
  const planes = await audio.render(block(0, BLAST + 100, BLAST + 100));
  assert.ok(planes[0].every((v) => v === 0));
});

test('the C4 ending: a defuse inside the whine cuts it at the defuse tick', async () => {
  const cut = BLAST - TR - 20; // after the whine starts, before the warning
  const audio = endingAudio({
    cueInputs: { landmarkRows: bombRows([{ kind: 'bomb_defuse', bucket: 'defuse', tick: cut, round: 5 }]) },
  });
  const planes = await audio.render(block(0, BLAST + 100, BLAST + 100));
  assert.ok(Math.abs(planes[0][cut - 1] - C4_OUT) < 1e-6, 'whine plays up to the defuse');
  assert.equal(planes[0][cut + 5], 0, 'and stops there');
});

test('the C4 ending: a muted C4 bus or a missing file is silent, never an error', async () => {
  const muted = await endingAudio({ settings: { mutes: { c4: true } } }).render(block(0, BLAST + 100, BLAST + 100));
  assert.ok(muted[0].every((v) => v === 0));
  const missing = await endingAudio({ bank: bankOf({}) }).render(block(0, BLAST + 100, BLAST + 100));
  assert.ok(missing[0].every((v) => v === 0));
});

test('the C4 ending: a span split in blocks renders the same audio as one block', async () => {
  const whole = await endingAudio().render(block(0, BLAST + 100, BLAST + 100));
  const split = endingAudio();
  const a = await split.render(block(0, BLAST - 300, BLAST - 300));
  const b = await split.render(block(BLAST - 300, BLAST + 100, 400));
  const joined = Float32Array.from([...a[0], ...b[0]]);
  assert.equal(joined.length, whole[0].length);
  for (let i = 0; i < joined.length; i++) {
    if (Math.abs(joined[i] - whole[0][i]) > 1e-6) assert.fail(`sample ${i}: ${joined[i]} vs ${whole[0][i]}`);
  }
});

// The normal beeps alone: a one-sample tone, so every non-zero sample is a
// beep (no whine or warning in this bank). The export must leave the ending
// window (the whine's 2 s before the blast) free of beeps, the bomb_explode
// row's blast and the 40 s fallback alike.
test('the C4 beeps stop before the ending window, the bomb_explode row and the 40 s fallback', async () => {
  const ONE = Float32Array.of(1);
  const beepBank = () => bankOf({ 'C4 beep A': [ONE] });
  const fallbackRows = [{ kind: 'bomb_plant', bucket: 'plant', tick: 1000, round: 5, site: 'A', c4TimerS: 40 }];
  const cases = [
    { name: 'bomb_explode row', rows: bombRows(), blast: BLAST },
    { name: '40 s fallback', rows: fallbackRows, blast: 1000 + 40 * TR },
  ];
  for (const { name, rows, blast } of cases) {
    const audio = createExportAudio({
      matchId: 'm',
      tickRate: TR,
      cueInputs: { landmarkRows: rows },
      settings: {},
      bank: beepBank(),
      rand: seeded(1),
    });
    const planes = await audio.render(block(0, blast + 100, blast + 100));
    const end = blast - 2 * TR; // the whine's first tick
    const hits = [];
    for (let t = 0; t < planes[0].length; t++) if (planes[0][t] !== 0) hits.push(t);
    assert.ok(hits.length > 0, `${name}: beeps were rendered`);
    assert.ok(
      hits.every((t) => t < end),
      `${name}: a beep at ${hits.find((t) => t >= end)} sits inside the ending window (${end})`,
    );
    assert.ok(Math.max(...hits) >= end - 2 * TR, `${name}: the beeps run up to the ending`);
  }
});

test('C4_GAIN_SCALE pins the bus the ending sounds ride', () => {
  assert.equal(C4_OUT, AUDIO_VOL_DEFAULT * C4_GAIN_SCALE);
});


// --- the sound pulse's audibility in the export (heard) -------------------
// The same predicate the live engine answers (soundpulse.js soundHeard):
// the export's own bus (level and mute), the group's file in the bank.
test('heard: a group the export would play is heard; a muted bus, volume 0 or a missing file is not', () => {
  const bank = bankOf({ 'AK-47': [CLICK] });
  const make = (settings) =>
    createExportAudio({ matchId: 'm', tickRate: TR, cueInputs: {}, settings, bank, rand: seeded(1) });
  assert.equal(make({}).heard('guns', 'AK-47', null), true);
  assert.equal(make({ mutes: { guns: true } }).heard('guns', 'AK-47', null), false, 'muted');
  assert.equal(make({ levels: { guns: 0 } }).heard('guns', 'AK-47', null), false, 'volume 0');
  assert.equal(make({}).heard('guns', 'Desert Eagle', null), false, 'no file in the bank');
});

test('heard: a footstep bus that ships muted is not heard until unmuted', () => {
  const bank = bankOf({ 'player/footsteps/concrete': [CLICK] });
  const make = (settings) =>
    createExportAudio({ matchId: 'm', tickRate: TR, cueInputs: {}, settings, bank, rand: seeded(1) });
  assert.equal(make({ mutes: { footsteps: true } }).heard('footsteps', 'player/footsteps/concrete', null), false);
  assert.equal(make({ mutes: { footsteps: false } }).heard('footsteps', 'player/footsteps/concrete', null), true);
});
