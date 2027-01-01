// The replay scene: the engine and the renderer, and the one ordered push
// that wires them. The live Replay view and the export host both build their
// scene here, so the two can never drift apart on what the renderer is fed.
//
// Two phases, because the view needs the engine before the renderer exists
// (the probe report and the close/reopen driver read it in between):
//
//   const scene = createReplayScene({ canvas, data, tickRate, players, onUserCamera });
//   ...                      // anything that needs scene.engine
//   const { bullets } = scene.start({ rounds, skipFreeze, pack, ... });
//
// Every input that the view derives from its own state is passed as a value,
// or as a thunk where the original code evaluated it at a specific point in
// the push sequence (decoyPlan, sideInsets, bullets). The push order below is
// the order the live view has always used; the renderer setters are additive,
// but the sequence is still pinned here so a change is a deliberate one.
//
// No DOM access in this module: the canvas and every measurement come in
// through options.

import { createEngine } from './engine.js';
import { createRenderer } from './renderer.js';
import { pushWorldToRenderer } from './world.js';

export function createReplayScene({
  canvas,
  data,
  tickRate,
  players,
  onUserCamera = null,
  // Extra createRenderer options (viewport, clock, theme): the export seams.
  // The live view passes none, so the renderer keeps its live defaults.
  rendererOptions = {},
  // Factories are injectable so the wiring is testable without the real engine
  // or a canvas. The defaults are the production constructors.
  engineFactory = createEngine,
  rendererFactory = createRenderer,
} = {}) {
  const engine = engineFactory(data, tickRate);
  let renderer = null;
  // The sound pulse's audibility gate (renderer.setSoundPulseGate). Held here
  // so it reaches the renderer whenever the renderer is (re)built, and so a
  // gate set before the renderer exists still lands.
  let soundPulseGate = null;
  // The HE blast reach (setHeBlastReach), held so it lands whenever the renderer is built.
  let heBlastReachU = null;
  let soundPulseKeyOf = null;
  let playerSoundCuesOf = null;

  return {
    engine,
    get renderer() {
      return renderer;
    },

    // setHeBlastReach(u) — the extracted HE blast reach (world units), or null while unknown.
    setHeBlastReach(u) {
      heBlastReachU = Number.isFinite(u) && u > 0 ? u : null;
      if (renderer && typeof renderer.setHeBlastReach === 'function') renderer.setHeBlastReach(heBlastReachU);
    },

    // setSoundPulseGate(fn) — the live sfx engine's heardAt, or null (no pulses).
    setSoundPulseGate(fn, keyFn = null) {
      soundPulseGate = typeof fn === 'function' ? fn : null;
      soundPulseKeyOf = typeof keyFn === 'function' ? keyFn : null;
      if (renderer) renderer.setSoundPulseGate(soundPulseGate, soundPulseKeyOf);
    },

    // setPlayerSoundCues(fn) — the live sfx engine's playerSoundCues, or null.
    setPlayerSoundCues(fn) {
      playerSoundCuesOf = typeof fn === 'function' ? fn : null;
      if (renderer) renderer.setPlayerSoundCues(playerSoundCuesOf);
    },

    // Sets the round windows and the skip-freeze choice on the engine, builds
    // the renderer over the canvas, and pushes the full initial state. Returns
    // the renderer and the bullet rows (the sfx engine consumes the same array).
    start(inputs) {
      engine.setRounds(inputs.rounds);
      engine.setSkipFreeze(inputs.skipFreeze);
      renderer = rendererFactory(canvas, {
        engine,
        data,
        players,
        onUserCamera,
        ...rendererOptions,
      });
      if (typeof renderer.setHeBlastReach === 'function') renderer.setHeBlastReach(heBlastReachU);
      renderer.setPack(inputs.pack, inputs.packTf, inputs.layerTiles);
      // The map's door geometry and the learned elevation index (fail-soft null).
      renderer.setDoorGeom(inputs.doorGeom);
      renderer.setElevation(inputs.elevation);
      // The world push (landmarks, kit evidence, decoy plan), ONCE per start.
      // The stored rounds first: the world push rebuilds every round-scoped cut from them.
      renderer.setRounds(inputs.rounds);
      pushWorldToRenderer(renderer, inputs.world, inputs.decoyPlan());
      renderer.setBlinds(inputs.blindRows);
      renderer.setChat(inputs.chatLines);
      renderer.setIcons(inputs.iconObj);
      renderer.setVoices({ colors: inputs.playerColors, speaking: inputs.speaking });
      // Radar dots and the smart camera use different presence predicates; both
      // are the view's functions, so the renderer never decides them itself.
      renderer.setSlotPresence(inputs.radarPresence);
      // The team tint (hidden team red, shown team player colour): the same hide source.
      renderer.setTeamTint(inputs.teamTintOf);
      renderer.setSoundPulseGate(soundPulseGate, soundPulseKeyOf);
      renderer.setPlayerSoundCues(playerSoundCuesOf);
      // The last-seen question marks of the hidden team: the same enemy-visibility ranges the radar gate reads.
      renderer.setEnemyRanges(inputs.enemyRangesOf);
      // The reveal (the radar's opponent-dead override): a force-revealed hidden player has no question mark.
      renderer.setOpponentDead(inputs.opponentDeadOf);
      renderer.setCameraPresence(inputs.playerConnected);
      const [insetL, insetR] = inputs.sideInsets();
      renderer.setSideInsets(insetL, insetR);
      renderer.setStateIndex(inputs.stateIndex);
      renderer.setSideIndex(inputs.sideIndex);
      const bullets = inputs.bullets();
      renderer.setBullets(bullets);
      renderer.resize();
      renderer.setCameraMode(inputs.cameraMode);
      renderer.setDropLayers(inputs.dropLayers);
      renderer.setOverlayLayers(inputs.overlayLayers);
      renderer.setTrails(inputs.trails);
      renderer.setOverlaysVisible(inputs.overlaysVisible);
      return { renderer, bullets };
    },

    // Engine first, then renderer (the renderer cancels its settle loop).
    destroy() {
      engine.destroy();
      if (renderer) renderer.destroy();
      renderer = null;
    },
  };
}
