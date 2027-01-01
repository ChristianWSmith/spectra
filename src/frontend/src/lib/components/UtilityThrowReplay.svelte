<script>
  // UtilityThrowReplay: one pinned throw, looped in isolation (the utility library's detail popup,
  // Replay tab). It drives the SAME engine and renderer the Replay view drives (createEngine,
  // createRenderer, pushWorldToRenderer) over the match's replay stages, read-only: Replay.svelte
  // is not touched. The window is LOOP_SECS before the throw to LOOP_SECS after detonation
  // (utilitywindow.js); the renderer's own presence gate draws only the thrower, and the world is
  // narrowed to this throw's rows, so the rest of the match stays hidden. The camera follows the
  // thrower until the throw tick, then the utility's flight until the loop end (utilityFollowTarget).
  import { onMount, tick } from 'svelte';
  import * as S from '../strings/index.js';
  import { replayStages } from '../replay/preload.js';
  import { createEngine } from '../replay/engine.js';
  import { createRenderer } from '../replay/renderer.js';
  import { pushWorldToRenderer } from '../replay/world.js';
  import { buildDecoyPlan } from '../replay/decoy.js';
  import { createSfxEngine, MUTE_PREFS, prefMute, prefSpatial, prefVolume, SPATIAL_PREF } from '../replay/sfx.js';
  import { loadIconManifest, preloadIcons } from '../replay/icons.js';
  import { utilityThrowWindow, isolateWorld, utilityFlightTrack, utilityFollowTarget, utilityReplayScreenScale } from '../replay/utilitywindow.js';
  import { normTickRate } from '../fmt.js';
  import { errText, getPref, getRounds, onSpatialPrefChanged } from '../services.js';
  import UtilityReplayVolume from './UtilityReplayVolume.svelte';

  // decoyDetTick: a decoy's explosion tick (null for every other kind). The loop ends on the blast,
  // so the decoy's rest-to-explosion noise window is inside the loop; detTick is the rest then.
  let { matchId, throwTick, detTick, decoyDetTick = null, thrower } = $props();

  let canvasEl = $state(null);
  let stageEl = $state(null);
  // loading | ready | empty | error
  let status = $state('loading');
  let errorText = $state('');
  let playing = $state(false);

  let engine = null;
  let renderer = null;
  // The popup's sound: the utility sounds only (sfx.js on the isolated utility rows).
  let sfx = $state.raw(null);
  // The map's world units per image px (the pack transform's scale): the fixed zoom is derived from it.
  let mapScale = 1;
  // The camera's follow state: the thrower's slot until the throw, then the utility's flight (no
  // slot followed, the renderer's point follow). followUtility mirrors which of the two is set;
  // null until the first applyFollow, so the thrower is always followed from the start.
  let follow = null;
  let followUtility = null;
  let offChange = null;
  let ro = null;
  let live = true;
  // The attenuation mode (Settings > Audio & voice). Read at start and re-applied live through
  // onSpatialPrefChanged; the engine takes it when it is built.
  let spatialMode = prefSpatial(null);
  let spatialChanged = false; // a change landed while start() was still reading the saved pref

  onMount(() => {
    start();
    const offSpatial = onSpatialPrefChanged((mode) => {
      spatialChanged = true;
      spatialMode = prefSpatial(mode);
      if (sfx) sfx.setSpatialMode(spatialMode);
    });
    return () => {
      offSpatial();
      live = false;
      teardown();
    };
  });

  function teardown() {
    if (offChange) offChange();
    offChange = null;
    if (ro) ro.disconnect();
    ro = null;
    if (renderer) renderer.setFollowPoint(null);
    if (renderer) renderer.destroy();
    renderer = null;
    follow = null;
    followUtility = null;
    if (sfx) sfx.destroy();
    sfx = null;
    if (engine) engine.destroy();
    engine = null;
  }

  // The equipment icon set (the regular replay's loadIcons): the grenade flights draw their
  // icon through the renderer's icon map, which stays empty until setIcons. Never rejects.
  async function loadIconSet() {
    const m = await loadIconManifest();
    if (!(m.count > 0)) return null;
    return Object.fromEntries(await preloadIcons(Object.keys(m.icons)));
  }

  async function start() {
    try {
      const stages = replayStages(matchId, { force: true });
      if (!stages) {
        status = 'empty';
        return;
      }
      const [meta, data, pack, world, icons, savedVol, savedMute, spatialPref, rounds] = await Promise.all([
        stages.meta,
        stages.positions,
        stages.pack,
        stages.world,
        loadIconSet(),
        getPref('utility_volume').catch(() => null),
        getPref(MUTE_PREFS.utility).catch(() => null),
        getPref(SPATIAL_PREF).catch(() => null),
        getRounds(matchId),
      ]);
      if (!live) return;
      if (!spatialChanged) spatialMode = prefSpatial(spatialPref);
      if (!meta || !meta.hasSidecar || !data || !data.frames) {
        status = 'empty';
        return;
      }
      const tr = normTickRate(meta.tickRate);
      const win = utilityThrowWindow(throwTick, decoyDetTick ?? detTick, tr);
      const players = meta.players || [];
      const slot = players.findIndex((p) => p && String(p.steamId) === String(thrower));
      if (!win || slot < 0) {
        status = 'empty';
        return;
      }
      if (!live || !canvasEl) return;

      engine = createEngine(data, tr);
      engine.setLoopTicks(win.from, win.to);
      engine.setLoopEnabled(true);
      engine.seekTick(win.from);
      renderer = createRenderer(canvasEl, { engine, data, players });
      renderer.setPack(pack ? pack.pack : null, pack ? pack.transform : null, pack ? pack.layerTiles : null);
      if (icons) renderer.setIcons(icons);
      renderer.setSlotPresence((s) => s === slot);
      renderer.setCameraPresence((s) => s === slot);
      // The fixed view: free mode at the two-smoke-diameter width (applyZoom), not the smart camera.
      renderer.setCameraMode('free');
      mapScale = pack && pack.transform && pack.transform.scale > 0 ? pack.transform.scale : 1;
      const iso = isolateWorld(world, { from: win.from, to: win.to, thrower: String(thrower) });
      // The decoy's icon (no shots: the popup plays the utility bus only). buildDecoyPlan yields
      // nothing when the explosion row is absent, so the icon is drawn only with its blast in view.
      const decoyPlan = iso ? buildDecoyPlan(iso.rows, [], { stateIndex: null, resolveFrame: null, sideAt: null, tickRate: tr }) : null;
      // The stored rounds (roundEndTick) bound the throw's round-scoped entities, as in the replay.
      renderer.setRounds(rounds);
      pushWorldToRenderer(renderer, iso, decoyPlan);
      // The sound: the utility bus only. Only the window's utility sound rows reach the engine (no
      // setSoundEvents, setBullets, setTeams or setDecoyPlan), so no gun, footstep, announcer or C4
      // cue can play. The volume and mute are the saved utility prefs, the same ones Settings and the
      // regular replay read; the popup's own control changes them live. The spatial view is the
      // renderer's own projection (the same wiring as the regular replay), so attenuation targets
      // the utility's landmark position and the view's own steps; the mode is the saved spatial pref.
      sfx = createSfxEngine({ engine, matchId, onError: () => {} });
      sfx.setLandmarks(iso ? iso.soundRows : []);
      sfx.setRounds(null);
      sfx.setUtilityVolume(prefVolume(savedVol));
      sfx.setMuted('utility', prefMute(savedMute, 'utility'));
      sfx.setSpatialView({
        project: (p) => (renderer ? renderer.worldToScreen(p.x, p.y, p.z) : null),
        size: () => ({ w: canvasEl ? canvasEl.clientWidth : 0, h: canvasEl ? canvasEl.clientHeight : 0 }),
        playerPos: (slot, frame) => (renderer ? renderer.playerPosAt(slot, frame) : null),
        slotOf: (steamId) => {
          const key = String(steamId || '');
          return key ? players.findIndex((p) => String(p?.steamId || '') === key) : -1;
        },
        frameOf: (tick) => engine.frameForTick(Math.max(engine.firstTick, tick)),
      });
      sfx.setSpatialMode(spatialMode);
      // No flight track for this throw: the thrower stays followed for the whole loop.
      const flight = utilityFlightTrack(iso && iso.tracks, throwTick);
      const loop = { throwTick, to: win.to };
      follow = { slot, flight, loop };
      if (flight) renderer.setFollowPoint((t) => {
        const f = utilityFollowTarget(flight, loop, t);
        return f.kind === 'point' ? f : null;
      });
      applyFollow(win.from);
      offChange = engine.onChange((st) => {
        playing = st.playing;
        applyFollow(st.tick);
        renderer.requestDraw();
      });
      status = 'ready';
      // The stage is display:none until status flips: size the canvas only after the flip lands,
      // or the first resize reads a zero-size stage (the fit and the backing store are wrong).
      await tick();
      if (!live || !renderer) return;
      if (stageEl) {
        ro = new ResizeObserver(() => {
          if (!renderer) return;
          renderer.resizeIfChanged();
          applyZoom();
        });
        ro.observe(stageEl);
      }
      renderer.resize();
      applyZoom();
      engine.play();
    } catch (e) {
      if (!live) return;
      errorText = errText(e);
      status = 'error';
    }
  }

  // applyFollow(tick): the thrower's slot before the throw, the utility's flight from the throw to
  // the loop end. Switches only on a change (engine.setFollow emits, so the flag is set first).
  // The loop wrapping back before the throw hands the camera back to the thrower.
  function applyFollow(tick) {
    if (!engine || !follow) return;
    const want = follow.flight ? utilityFollowTarget(follow.flight, follow.loop, tick).kind === 'point' : false;
    if (want === followUtility) return;
    followUtility = want;
    engine.setFollow(want ? null : follow.slot);
  }

  // applyZoom: the view spans two fallback smoke diameters across the canvas width (the width is the
  // canvas's CSS width; 1920 px gives the exact 1920 / 576 px per world unit). resize() refits the
  // camera, so this runs after every resize too.
  function applyZoom() {
    if (!renderer || !canvasEl) return;
    const s = utilityReplayScreenScale(canvasEl.clientWidth, mapScale);
    if (s) renderer.setFreeScreenScale(s);
  }

  function toggle() {
    if (engine) engine.toggle();
  }
</script>

{#if status === 'loading'}
  <p class="muted" role="status">{S.utility.popReplayLoading}</p>
{:else if status === 'empty'}
  <p class="muted" role="status">{S.utility.popReplayEmpty}</p>
{:else if status === 'error'}
  <p class="error" role="alert">{errorText || S.utility.popReplayError}</p>
{/if}

<div class={["utility-replay", { hidden: status !== 'ready' }]} bind:this={stageEl}>
  <canvas bind:this={canvasEl} aria-label={S.utility.popReplayCanvas}></canvas>
  {#if status === 'ready'}
    <button
      type="button"
      class="btn primary utility-replay-play"
      aria-label={playing ? S.replay.pause : S.replay.play}
      title={playing ? S.replay.pauseSpace : S.replay.playSpace}
      onclick={toggle}><span class="codicon {playing ? 'codicon-debug-pause' : 'codicon-play'}" aria-hidden="true"></span></button>
    <div class="utility-replay-volume">
      <UtilityReplayVolume {sfx} />
    </div>
  {/if}
</div>

<style>
  .utility-replay {
    position: relative;
    flex: 1 1 0;
    min-height: 0;
    width: 100%;
    height: 100%;
    background: #0A0D12;
  }
  .utility-replay.hidden {
    display: none;
  }
  .utility-replay canvas {
    width: 100%;
    height: 100%;
    display: block;
  }
  /* The regular replay's play/pause control, floating bottom-centre over the radar. */
  .utility-replay-play {
    position: absolute;
    bottom: 0.75rem;
    left: 50%;
    transform: translateX(-50%);
  }
  /* The popup's utility volume and mute, bottom-right over the radar (small, out of the play control's way). */
  .utility-replay-volume {
    position: absolute;
    bottom: 0.75rem;
    right: 0.75rem;
  }
</style>
