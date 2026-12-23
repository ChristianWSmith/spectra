// exportHost — the job behind "Export video". Takes the export settings and the
// replay's live data, builds the offline pieces (a separate replay scene at the
// export viewport and virtual clock, the offline audio source, the session
// transport), and runs exportDriver.runExport on them.
//
// Order of work, and why:
//   1. The settings are validated, the round interval is converted to game
//      ticks (roundIntervalTicks, from the match's round boundaries), then the
//      destination is chosen with the native save dialog (chooseDest). A
//      refusal or an empty path returns { state: 'refused' } before anything is
//      built or any session opens.
//   2. Scene, audio and clock are built. Nothing touches the Go side yet.
//   3. runExport opens the session (StartExport) before the first frame.
//   4. Any render, encode or transport error cancels the session inside
//      runExport and rejects here. An abort resolves { state: 'cancelled' }.
//
// No Svelte runes and no DOM globals here: the save dialog, the canvas factory,
// the transport and the scene/audio factories are injected, so node --test can
// drive it with fakes. The production wiring (the save dialog, the real
// canvas, the bindings) lives in the callers.

import { runExport, planExport } from './exportDriver.js';
import { createExportClock } from './exportClock.js';
import { createReplayScene } from './scene.js';
import { createExportAudio } from './exportAudio.js';
import { exportPixelSize, validateExportSettings, roundIntervalTicks, EXPORT_AUDIO_BUCKETS } from './exportSettings.js';
import { freezeWindows } from '../rounds.js';
import { createExportCardSource, paintCardColumns, cardTokens, EXPORT_CARD_COLUMN_INSET } from './exportCards.js';
import { loadIconManifest, preloadIcons } from './icons.js';

export const EXPORT_SAMPLE_RATE = 48000;
export const EXPORT_CHANNELS = 2;
// Source px trimmed from each edge of a radar image in the export (drawRadarImage
// in renderer.js). Four clears the semi-transparent edge band the extractor leaves
// (measured on de_nuke: bands 0-2 px deep, clean from 4 px).
export const EXPORT_RADAR_EDGE_INSET = 4;

// The export's own renderer options: a fixed CSS size at dpr 1, the virtual
// clock, a pinned theme, and the radar edge trim. Exported so tests can check the
// seams are set.
export function exportRendererOptions({ width, height, clock, theme = null }) {
  return {
    viewport: () => ({ width, height, dpr: 1 }),
    clock: () => clock.now(),
    theme,
    radarEdgeInset: EXPORT_RADAR_EDGE_INSET,
  };
}

// The drop layers (guns / utility / kits) the export draws, from
// settings.overlays.drops: per-kind booleans. Absent, every layer is on; a key
// that is absent is on, and only an explicit false turns a layer off.
export function exportDropLayers(settings) {
  const drops = settings && settings.overlays ? settings.overlays.drops : null;
  const on = (k) => !drops || typeof drops !== 'object' || drops[k] !== false;
  return { guns: on('guns'), util: on('util'), kits: on('kits') };
}

// loadExportCardIcons() → { icons: Map<name, HTMLImageElement|null>, fallbacks }.
// The export loads the same icon images the live cards use (the manifest's
// icons), and resolves only when every one has decoded or failed, so the first
// frame already shows them. fallbacks lists the manifest names whose image did
// not load (they draw their text label); nothing here swallows an error.
export async function loadExportCardIcons() {
  const manifest = await loadIconManifest();
  const names = Object.keys(manifest.icons || {});
  const icons = names.length ? await preloadIcons(names) : new Map();
  const fallbacks = names.filter((n) => !icons.get(n));
  return { icons, fallbacks };
}

// The renderer inputs for an export. Camera mode, overlays and skip-freeze come
// from the export settings, never from the live view. The side insets reserve
// the card columns' band when playerCards is on (exportCards.js paints them
// there); off, the stage is the full canvas.
export function exportSceneInputs(settings, viewInputs) {
  const camMode = settings.camera.mode === 'follow' ? 'smart' : settings.camera.mode;
  const cards = settings.playerCards === true;
  return {
    ...viewInputs,
    skipFreeze: settings.skipFreeze === true,
    sideInsets: () => (cards ? [EXPORT_CARD_COLUMN_INSET, EXPORT_CARD_COLUMN_INSET] : [0, 0]),
    cameraMode: camMode,
    dropLayers: exportDropLayers(settings),
    overlayLayers: {
      hud: settings.overlays.score,
      feed: settings.overlays.feed,
      chat: settings.overlays.chat,
    },
    trails: settings.overlays.trails === true,
    overlaysVisible: true,
  };
}

// The audio settings createExportAudio takes, from the export settings.
// durationTicks is the match's DurationTicks (the sidecar meta); it becomes
// matchEndTick so no voice window is requested at or past the match end.
export function exportAudioSettings(settings, { rounds, players = [], durationTicks = 0 }) {
  const levels = {};
  const mutes = {};
  for (const b of EXPORT_AUDIO_BUCKETS) {
    if (b === 'voice') continue;
    levels[b] = settings.volume[b];
    mutes[b] = settings.muted[b] === true;
  }
  return {
    speed: settings.speed,
    spatial: settings.spatialAudio,
    skipWindows: settings.skipFreeze ? freezeWindows(rounds) : [],
    levels,
    mutes,
    voice: {
      level: settings.volume.voice,
      mutedAll: settings.muted.voice === true,
    },
    players: players.map((p) => String(p && typeof p === 'object' ? (p.steamId ?? '') : p)),
    ...(Number(durationTicks) > 0 ? { matchEndTick: Number(durationTicks) } : {}),
  };
}

// bankFromManifest(manifest, getBuffer) — the bank exportAudio reads: the
// decoded buffers of one manifest group, in manifest order. getBuffer(url) is
// the replay's sound bank lookup (undefined until decoded).
export function bankFromManifest(manifest, getBuffer) {
  const sounds = (manifest && manifest.sounds) || {};
  return {
    variants(name) {
      const urls = sounds[name];
      if (!Array.isArray(urls)) return null;
      return urls.map((u) => getBuffer(u)).filter(Boolean);
    },
  };
}

// projectionFor(renderer, size) — the spatial-audio projection over the export
// renderer. Positions are projected with the camera the renderer last painted,
// so an attenuation gain follows the frame the audio block sits beside.
export function projectionFor(renderer, size) {
  return {
    project: (pos) => renderer.worldToScreen(pos.x, pos.y, pos.z),
    size: () => ({ w: size.width, h: size.height }),
    playerPos: (slot, frame) => renderer.playerPosAt(slot, frame),
  };
}

// defaultReadCssVar(name) — the live theme token: the document's computed custom
// property. '' outside a document (tests, node).
function defaultReadCssVar(name) {
  if (typeof document === 'undefined' || typeof getComputedStyle !== 'function') return '';
  return getComputedStyle(document.documentElement).getPropertyValue(name);
}

// runVideoExport(opts) → Promise<{ state: 'refused' | 'done' | 'cancelled', result? }>
//   settings      the export settings (lib/replay/exportSettings.js shape);
//                 interval is { startRound, endRound } (round numbers)
//   replay        {
//     matchId, tickRate, data, players, rounds,
//     durationTicks: the sidecar meta's DurationTicks (bounds the voice windows),
//     viewInputs:   the renderer inputs the live view pushes (rounds, pack, world,
//                   blindRows, chatLines, iconObj, … — everything scene.start
//                   takes except the export overrides), as a value,
//     cueInputs:    { landmarkRows, teams, soundEvents, bullets, decoyPlan,
//                     manifestKeys } for createExportAudio,
//     getBuffer:    url -> decoded buffer | undefined (the sound bank),
//     prepareAudio: async () => manifest, loads the sound manifest
//                   ({ sounds: { group: urls[] } }) and decodes its sounds
//                   before the first audio block,
//     fetchVoicePCM, rand?, theme?
//   }
//   chooseDest    async (defaultName) => string, the native save dialog; ''
//                 means the user cancelled or the dialog refused
//   transport     { start, chunk, finish, cancel } (exportTransport.js)
//   signal?       AbortSignal, aborting cancels the export
//   onProgress?   ({ frame, frameCount, tick }) per frame
//   onSession?    (id) once the session has started
//   createCanvas? () => canvas (default: document.createElement)
//   makeScene?    scene factory (default createReplayScene)
//   sinkFactory?  passed to runExport (tests)
//   readCssVar?   (name) => string, the theme token source for the player cards
//                 (default: the document's computed custom properties)
//   loadCardIcons? () => Promise<{ icons, fallbacks }>, loads the card icon images
//                 before the first frame when playerCards is on (default:
//                 loadExportCardIcons). Resolves to { state, result, iconFallbacks }.
//   viewInputs.hudFor?  (tick) => the HUD payload at that tick (the view's hudFor);
//                 pushed with each frame so the HUD, kill feed and chat draw.
export async function runVideoExport({
  settings,
  replay,
  chooseDest,
  transport,
  signal = null,
  onProgress = null,
  onSession = null,
  createCanvas = () => document.createElement('canvas'),
  makeScene = createReplayScene,
  sinkFactory,
  readCssVar = defaultReadCssVar,
  loadCardIcons = loadExportCardIcons,
}) {
  const errors = validateExportSettings(settings, { rounds: replay.rounds });
  if (errors.length) throw new RangeError(`export settings are invalid: ${errors.map((e) => e.field).join(', ')}`);
  const dataTicks = replay.data && replay.data.ticks;
  const lastTick = dataTicks && dataTicks.length ? dataTicks[dataTicks.length - 1] : NaN;
  const span = roundIntervalTicks(replay.rounds, settings.interval, lastTick);
  if (!span) throw new RangeError('export interval does not map to a span of this match');

  const { startRound, endRound } = settings.interval;
  const defaultName = `spectra-${replay.matchId}-round${startRound}-${endRound}.webm`;
  const dest = await chooseDest(defaultName);
  if (!dest) return { state: 'refused' };

  // The driver reads the span as top-level startTick/endTick (game ticks,
  // endTick exclusive), converted above from the round interval.
  const driverSettings = {
    ...settings,
    startTick: span.startTick,
    endTick: span.endTick,
    tickRate: replay.tickRate,
    rounds: replay.rounds,
  };
  const plan = planExport(driverSettings);
  const clock = createExportClock(plan);
  const size = exportPixelSize(settings);
  const canvas = createCanvas();
  canvas.width = size.width;
  canvas.height = size.height;

  // The card icons are loaded before the scene is built, so the first frame
  // already has them. A load that rejects fails the export (nothing is swallowed);
  // icons that load as absent are reported in iconFallbacks, not hidden.
  let cardIcons = null;
  let iconFallbacks = [];
  if (settings.playerCards === true) {
    const loaded = await loadCardIcons();
    cardIcons = loaded.icons;
    iconFallbacks = loaded.fallbacks;
    if (iconFallbacks.length && typeof console !== 'undefined') {
      console.warn(`export: card icons unavailable, text labels used for: ${iconFallbacks.join(', ')}`);
    }
  }

  let scene = null;
  try {
    scene = makeScene({
      canvas,
      data: replay.data,
      tickRate: replay.tickRate,
      players: replay.players,
      rendererOptions: exportRendererOptions({ ...size, clock, theme: replay.theme ?? null }),
    });
    const started = scene.start(exportSceneInputs(settings, replay.viewInputs));
    if (settings.camera.mode === 'follow') scene.engine.setFollow(settings.camera.followSlot);
    if (settings.playerCards === true) {
      // The card columns are painted after each stage paint, at the frame's own
      // tick. The tokens are read once here, so the whole export shares one theme.
      const vi = replay.viewInputs || {};
      const source = createExportCardSource({
        data: replay.data,
        players: replay.players,
        cardGroups: vi.cardGroups,
        teamNames: vi.cardTeamNames,
        sideIndex: vi.sideIndex,
        connected: vi.playerConnected,
        stateIndex: vi.stateIndex,
        world: vi.world,
        analysisStats: vi.analysisStats,
        speakIdx: vi.speakIdx,
        cardIcons,
        settings,
      });
      const tokens = cardTokens(readCssVar);
      started.renderer.setPostPaint((c, info) =>
        paintCardColumns(c, source.at(info.frame, info.tick), { cssW: info.cssW, cssH: info.cssH }, tokens, { dpr: info.dpr }),
      );
    }

    const manifest = await replay.prepareAudio();
    const audio = createExportAudio({
      matchId: replay.matchId,
      tickRate: replay.tickRate,
      cueInputs: { ...replay.cueInputs, rounds: replay.rounds },
      settings: exportAudioSettings(settings, {
        rounds: replay.rounds,
        players: replay.players,
        durationTicks: replay.durationTicks,
      }),
      fetchVoicePCM: replay.fetchVoicePCM,
      bank: bankFromManifest(manifest, replay.getBuffer),
      projection: projectionFor(started.renderer, size),
      rand: replay.rand,
    });

    const wrapped = {
      start: async () => {
        const id = await transport.start();
        if (onSession) onSession(id);
        return id;
      },
      chunk: (id, index, bytes) => transport.chunk(id, index, bytes),
      finish: (id, path) => transport.finish(id, path),
      cancel: (id) => transport.cancel(id),
    };

    // The HUD, kill feed and chat need the view's HUD payload at each frame's
    // tick (the live view pushes setHud(hudFor(tick)) on every engine change; the
    // export had no push, so those layers never drew). The payload rides on the
    // frame's renderFrame call, without a second paint.
    const hudFor = replay.viewInputs && typeof replay.viewInputs.hudFor === 'function' ? replay.viewInputs.hudFor : null;
    const frameRenderer = {
      renderFrame: (tick) => (hudFor ? started.renderer.renderFrame(tick, hudFor(tick)) : started.renderer.renderFrame(tick)),
    };
    const out = await runExport({
      settings: {
        ...driverSettings,
        width: size.width,
        height: size.height,
        audio: true,
        sampleRate: EXPORT_SAMPLE_RATE,
        channels: EXPORT_CHANNELS,
      },
      scene: { renderer: frameRenderer, canvas, clock, audio },
      transport: wrapped,
      dest,
      signal,
      onProgress,
      ...(sinkFactory ? { sinkFactory } : {}),
    });
    return { state: out.state, result: out.result, iconFallbacks };
  } finally {
    if (scene) scene.destroy();
  }
}
