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
import { noteHoldFrames } from './exportPlan.js';
import { paintNoteCallout } from './exportCallout.js';
import { parseMarks } from '../annotations/marks.js';
import { forgetFailedTiles } from '../components/radartiles.js';
import { createExportClock } from './exportClock.js';
import { createReplayScene } from './scene.js';
import { createExportAudio } from './exportAudio.js';
import {
  exportPixelSize,
  bitrateFor,
  encoderLatencyMode,
  exportExtension,
  isExportDestination,
  validateExportSettings,
  roundIntervalTicks,
  clampSpanToLastTick,
  rosterSteamIds,
  EXPORT_AUDIO_BUCKETS,
  EXPORT_VOLUME_DEFAULT,
  playerVoiceMuted,
  hiddenTeamOf,
} from './exportSettings.js';
import { composeRendererInputs, teamOfSlot, teamOfPlayers } from './composer.js';

// The team/column mapping lives in composer.js; re-exported for the callers that
// import it from here.
export { teamOfSlot, teamOfPlayers };
import { freezeWindows } from '../rounds.js';
import { createExportCardSource, paintCardColumns, cardColumnTop, cardColumnBottom, cardTokens, EXPORT_CARD_COLUMN_INSET } from './exportCards.js';
import { loadIconManifest, preloadIcons } from './icons.js';

export const EXPORT_SAMPLE_RATE = 48000;
export const EXPORT_CHANNELS = 2;
// The stage background drawGrid paints (renderer.js): the colour under the radar.
export const EXPORT_BACKDROP_COLOR = '#0a0d12';

// The export's fixed renderer options (no setting): the radar backdrop is always
// drawn (EXPORT_BACKDROP_COLOR, the stage colour under the map), device edges
// stay rounded (renderer default) and resampling stays at the renderer default.
export function exportRadarOptions() {
  // radarTilesExact: a frame draws only the tiles it awaited (renderer prepareFrame), never a
  // coarser fallback. The backdrop sits under the tiles, which are transparent outside the map.
  return { radarBackdrop: EXPORT_BACKDROP_COLOR, radarTilesExact: true };
}

// The frame height the export lays out at. Every export of this height or taller
// is the same CSS frame drawn at a higher device density (exportLayout), so a
// 1080p, 1440p or 4K export of one moment is framed identically.
export const EXPORT_LAYOUT_HEIGHT = 1080;

// exportLayout(size) → { width, height, dpr }: the CSS frame an export of
// `size` (its backing-store pixels) is laid out and painted in, and the device
// density it is drawn at. dpr = max(1, height / EXPORT_LAYOUT_HEIGHT), so the
// sizes below 1080 (SD, HD) keep dpr 1 and today's layout, and 1080p and larger
// lay out a 1080-px-high frame. width and height are CSS px, rounded to whole
// px (exact for every 16:9 export size in EXPORT_RESOLUTIONS, which the backing
// store round(css · dpr) then restores to `size` exactly).
export function exportLayout(size) {
  const dpr = Math.max(1, size.height / EXPORT_LAYOUT_HEIGHT);
  return {
    width: Math.round(size.width / dpr),
    height: Math.round(size.height / dpr),
    dpr,
  };
}

// The export's own renderer options: the CSS frame and density of exportLayout,
// the virtual clock, a pinned theme, and the fixed radar options (exportRadarOptions).
export function exportRendererOptions({ width, height, clock, theme = null }) {
  const layout = exportLayout({ width, height });
  return {
    viewport: () => ({ width: layout.width, height: layout.height, dpr: layout.dpr }),
    clock: () => clock.now(),
    theme,
    ...exportRadarOptions(),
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

// The export's declared overrides. The export is the live replay (the same
// view values, composed by composer.js composeRendererInputs) with exactly these
// named replacements. Every value here is the export's current behaviour; a
// change to one is a change to the export's output.
//   skipFreeze      settings.skipFreeze (the live freeze-skip toggle)
//   sideInsets      the card band when playerCards is on, else none (a constant:
//                   exportCards.js EXPORT_CARD_COLUMN_INSET, not measured)
//   teamHiddenOf    settings.visibility.teams[team] === false (the live view's
//                   per-column teamHidden is not inherited)
//   cameraMode      'smart' (the export has no camera setting)
//   dropLayers      settings.overlays.drops (exportDropLayers)
//   overlayLayers   settings.overlays.score / feed / chat
//   trails          settings.overlays.trails === true
//   overlaysVisible true (the per-layer flags decide)
//   cardState       the card model's mute / follow / voice inputs: no per-team
//                   or per-player mutes or volumes, the settings' voice mute and
//                   camera follow (exportCards.js)
export const EXPORT_OVERRIDE_KEYS = Object.freeze([
  'skipFreeze',
  'sideInsets',
  'teamHiddenOf',
  'cameraMode',
  'dropLayers',
  'overlayLayers',
  'trails',
  'overlaysVisible',
  'cardState',
]);

// exportSceneOverrides(settings, viewInputs) → the override object for
// composeRendererInputs. Its keys are exactly EXPORT_OVERRIDE_KEYS.
export function exportSceneOverrides(settings, viewInputs) {
  const vi = viewInputs || {};
  const cards = settings.playerCards === true;
  const teamOf = teamOfSlot(vi.cardGroups);
  const hidden = hiddenTeamOf(settings);
  const follow = settings.camera && settings.camera.mode === 'follow' ? settings.camera.followSlot : null;
  return {
    skipFreeze: settings.skipFreeze === true,
    sideInsets: () => (cards ? [EXPORT_CARD_COLUMN_INSET, EXPORT_CARD_COLUMN_INSET] : [0, 0]),
    teamHiddenOf: (slot) => {
      const team = teamOf(slot);
      return !!team && team === hidden;
    },
    cameraMode: 'smart',
    dropLayers: exportDropLayers(settings),
    overlayLayers: {
      hud: settings.overlays.score,
      feed: settings.overlays.feed,
      chat: settings.overlays.chat,
    },
    trails: settings.overlays.trails === true,
    overlaysVisible: true,
    cardState: {
      voiceMutedAll: !!(settings.muted && settings.muted.voice === true),
      teamMuted: {},
      voiceMute: {},
      volumes: {},
      followSlot: follow,
    },
  };
}

// exportSceneInputs(settings, viewInputs) → the renderer inputs for an export:
// the shared composition (composeRendererInputs) with the export's overrides.
export function exportSceneInputs(settings, viewInputs) {
  const vi = viewInputs || {};
  return composeRendererInputs(vi, exportSceneOverrides(settings, vi));
}

// The audio settings createExportAudio takes, from the export settings.
// durationTicks is the match's DurationTicks (the sidecar meta); it becomes
// matchEndTick so no voice window is requested at or past the match end.
//
// Per-team and per-player voice: the mixer's voice level is the bucket level
// times a per-player multiplier (voice.levels), and a muted player is in
// voice.muted. A player's multiplier is their level times their team's level,
// each divided by the default 0.8, so the default (0.8 everywhere) is exactly
// the bucket's own output. teamOf maps a steam id to 'ct' | 't' (the live
// columns); a player with no team takes the player level alone. A team mute
// mutes its players.
export function exportAudioSettings(settings, { rounds, players = [], durationTicks = 0, teamOf = null }) {
  const levels = {};
  const mutes = {};
  for (const b of EXPORT_AUDIO_BUCKETS) {
    if (b === 'voice') continue;
    levels[b] = settings.volume[b];
    mutes[b] = settings.muted[b] === true;
  }
  const voiceLevels = new Map();
  const voiceMuted = new Set();
  const unity = (level) => level / EXPORT_VOLUME_DEFAULT;
  for (const sid of Object.keys(settings.voice.players)) {
    const pl = settings.voice.players[sid];
    const team = teamOf ? teamOf.get(sid) : null;
    const tl = team ? settings.voice.teams[team] : null;
    voiceLevels.set(sid, unity(pl.level) * (tl ? unity(tl.level) : 1));
    if (playerVoiceMuted(settings, sid, team)) voiceMuted.add(sid);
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
      levels: voiceLevels,
      muted: voiceMuted,
    },
    players: rosterSteamIds(players),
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
// so an attenuation gain follows the frame the audio block sits beside. worldToScreen
// returns CSS px, so `size` is the CSS frame (exportLayout), not the backing store.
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

// exportDefaultName(settings, matchId) — the save dialog's suggested file name.
// Shared by the window that shows the dialog and the window that runs the export.
export function exportDefaultName(settings, matchId) {
  const { startRound, endRound } = settings.interval;
  return `spectra-${matchId}-round${startRound}-${endRound}.${exportExtension(settings)}`;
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
//     loadNotes?    () => Promise<records>, the match's notes in order (read only when the
//                   export includes notes; a record: { tick, commentary, marks, images })
//     openNoteImage? (sha256) => Promise<drawable | null>, opens a note's picture
//   }
//   chooseDest    async (defaultName) => string, the native save dialog; ''
//                 means the user cancelled or the dialog refused
//   transport     { start, chunk, finish, cancel } (exportTransport.js)
//   signal?       AbortSignal, aborting cancels the export
//   onProgress?   ({ frame, frameCount, tick }) per frame
//   onSession?    (id) once the session has started
//   tickSpan?     { startTick, endTick } overriding the round interval's span (dev-only probe)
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
  tickSpan = null,
  jobId = '',
}) {
  const errors = validateExportSettings(settings, { rounds: replay.rounds, players: replay.players });
  if (errors.length) throw new RangeError(`export settings are invalid: ${errors.map((e) => e.field).join(', ')}`);
  const dataTicks = replay.data && replay.data.ticks;
  const lastTick = dataTicks && dataTicks.length ? dataTicks[dataTicks.length - 1] : NaN;
  const span = tickSpan || clampSpanToLastTick(roundIntervalTicks(replay.rounds, settings.interval), lastTick);
  if (!span) throw new RangeError('export interval does not map to a span of this match');

  const dest = await chooseDest(exportDefaultName(settings, replay.matchId));
  if (!dest) return { state: 'refused' };
  // Up-front check: a non-.mp4 destination is refused here, before the scene,
  // the canvas, the audio or the session exist. The Go start refuses it too.
  if (!isExportDestination(dest)) throw new RangeError(`export destination must end in .mp4 (got ${dest})`);

  // The driver reads the span as top-level startTick/endTick (game ticks,
  // endTick exclusive), converted above from the round interval.
  // Notes (when the export includes them) are read once, here: each held moment's text, marks and
  // pictures come from these records. The plan holds the replay on each note in the span.
  const notesOn = settings.notes.include === true;
  const notes = notesOn && replay.loadNotes ? await replay.loadNotes() : [];
  const driverSettings = {
    ...settings,
    startTick: span.startTick,
    endTick: span.endTick,
    tickRate: replay.tickRate,
    rounds: replay.rounds,
    callouts: notesOn ? { notes, holdFrames: noteHoldFrames(settings.notes.seconds, settings.fps) } : null,
  };
  const plan = planExport(driverSettings);
  const clock = createExportClock(plan);
  const size = exportPixelSize(settings);
  const layout = exportLayout(size);
  const canvas = createCanvas();
  canvas.width = size.width;
  canvas.height = size.height;
  // The note callout's own canvas: painted once per held note, composited on every frame of its hold.
  const calloutCanvas = notesOn ? createCanvas() : null;
  if (calloutCanvas) {
    calloutCanvas.width = size.width;
    calloutCanvas.height = size.height;
  }
  const calloutCtx = calloutCanvas ? calloutCanvas.getContext('2d') : null;
  const highVis = !!replay.theme && replay.theme.dataHighVis === 'on';
  let calloutNote = null;
  let shownNote = null;
  let marksShown = false;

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
    const sceneInputs = exportSceneInputs(settings, replay.viewInputs);
    const started = scene.start(sceneInputs);
    let paintCards = null;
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
        cardState: sceneInputs.cardState,
        teamTintOf: sceneInputs.teamTintOf,
      });
      const tokens = cardTokens(readCssVar);
      // One layout per (frame, tick): the feed floor (drawn before the paint hook)
      // and the paint hook read the same card layout, so the feed stops exactly
      // where the painted column starts.
      let lastLayout = null;
      const layoutAt = (frame, tick) => {
        if (!lastLayout || lastLayout.frame !== frame || lastLayout.tick !== tick) {
          lastLayout = { frame, tick, layout: source.at(frame, tick) };
        }
        return lastLayout.layout;
      };
      started.renderer.setFeedFloor((frame, tick, cssH) => cardColumnTop(layoutAt(frame, tick), cssH));
      // The chat stacks up from the bottom and stops at the LEFT column's bottom
      // edge (the same layout, so one memoised layout per frame serves both floors).
      started.renderer.setChatFloor((frame, tick, cssH) => cardColumnBottom(layoutAt(frame, tick), cssH));
      paintCards = (c, info) =>
        paintCardColumns(c, layoutAt(info.frame, info.tick), { cssW: info.cssW, cssH: info.cssH }, tokens, { dpr: info.dpr });
    }
    // The post paint: the card columns (when on), then the held note's callout, on top.
    started.renderer.setPostPaint((c, info) => {
      if (paintCards) paintCards(c, info);
      if (shownNote) {
        c.save();
        c.setTransform(1, 0, 0, 1, 0, 0);
        c.drawImage(calloutCanvas, 0, 0);
        c.restore();
      }
    });

    const manifest = await replay.prepareAudio();
    const audio = createExportAudio({
      matchId: replay.matchId,
      tickRate: replay.tickRate,
      cueInputs: { ...replay.cueInputs, rounds: replay.rounds },
      settings: exportAudioSettings(settings, {
        rounds: replay.rounds,
        players: replay.players,
        durationTicks: replay.durationTicks,
        teamOf: teamOfPlayers(replay.players, replay.viewInputs && replay.viewInputs.cardGroups),
      }),
      fetchVoicePCM: replay.fetchVoicePCM,
      bank: bankFromManifest(manifest, replay.getBuffer),
      projection: projectionFor(started.renderer, { width: layout.width, height: layout.height }),
      rand: replay.rand,
    });
    // The sound pulse's gate for the export: the export's own volumes and
    // mutes answer whether a hidden team's shot would sound in the video.
    started.renderer.setSoundPulseGate((bucket, group, pos) => audio.heard(bucket, group, pos));
    started.renderer.setPlayerSoundCues(() => audio.makerSounds);

    const wrapped = {
      start: async () => {
        const id = await transport.start(dest, jobId);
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
      // The frame's camera first (prepareFrame), then its tiles (runExport awaits them), then the paint.
      prepareFrame: (tick) => started.renderer.prepareFrame(tick),
      // A note's callout: its text and pictures are painted onto the callout canvas before the
      // hold's first frame; the renderer draws the note's marks on the map at that frame.
      prepareCallout: async (note) => {
        calloutCtx.clearRect(0, 0, calloutCanvas.width, calloutCanvas.height);
        const { unavailable } = await paintNoteCallout(calloutCtx, {
          width: layout.width,
          height: layout.height,
          dpr: layout.dpr,
          text: note.commentary || '',
          images: note.images || [],
          highVis,
          openImage: replay.openNoteImage || (async () => null),
        });
        if (unavailable.length && typeof console !== 'undefined') {
          console.warn(`export: note pictures unavailable: ${unavailable.join(', ')}`);
        }
        calloutNote = note;
      },
      renderFrame: (tick, note = null) => {
        shownNote = note !== null && note === calloutNote ? note : null;
        if (note || marksShown) {
          started.renderer.setAnnotations(note ? parseMarks(note.marks || '[]') : []);
          marksShown = note !== null;
        }
        if (hudFor) started.renderer.renderFrame(tick, hudFor(tick));
        else started.renderer.renderFrame(tick);
      },
    };
    // A new export may try the tiles that failed for good in an earlier one once more.
    forgetFailedTiles();
    const out = await runExport({
      settings: {
        ...driverSettings,
        width: size.width,
        height: size.height,
        videoBitrate: bitrateFor(settings, size.width, size.height, settings.fps),
        latencyMode: encoderLatencyMode(settings),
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
    return { state: out.state, result: out.result, iconFallbacks, degraded: !!out.degraded };
  } finally {
    if (scene) scene.destroy();
  }
}
