<script>
  // UtilityThrowReplay: one pinned throw, looped in isolation (the utility library's detail popup,
  // Replay tab). It drives the SAME engine and renderer the Replay view drives (createEngine,
  // createRenderer, pushWorldToRenderer) over the match's replay stages, read-only: Replay.svelte
  // is not touched. The window is LOOP_SECS before the throw to LOOP_SECS after detonation
  // (utilitywindow.js); the renderer's own presence gate draws only the thrower, and the world is
  // narrowed to this throw's rows, so the rest of the match stays hidden.
  import { onMount } from 'svelte';
  import * as S from '../strings/index.js';
  import { replayStages } from '../replay/preload.js';
  import { createEngine } from '../replay/engine.js';
  import { createRenderer } from '../replay/renderer.js';
  import { pushWorldToRenderer } from '../replay/world.js';
  import { utilityThrowWindow, isolateWorld } from '../replay/utilitywindow.js';
  import { normTickRate } from '../fmt.js';
  import { errText } from '../services.js';

  let { matchId, throwTick, detTick, thrower } = $props();

  let canvasEl = $state(null);
  let stageEl = $state(null);
  // loading | ready | empty | error
  let status = $state('loading');
  let errorText = $state('');
  let playing = $state(false);

  let engine = null;
  let renderer = null;
  let offChange = null;
  let ro = null;
  let live = true;

  onMount(() => {
    start();
    return () => {
      live = false;
      teardown();
    };
  });

  function teardown() {
    if (offChange) offChange();
    offChange = null;
    if (ro) ro.disconnect();
    ro = null;
    if (renderer) renderer.destroy();
    renderer = null;
    if (engine) engine.destroy();
    engine = null;
  }

  async function start() {
    try {
      const stages = replayStages(matchId, { force: true });
      if (!stages) {
        status = 'empty';
        return;
      }
      const [meta, data, pack, world] = await Promise.all([stages.meta, stages.positions, stages.pack, stages.world]);
      if (!live) return;
      if (!meta || !meta.hasSidecar || !data || !data.frames) {
        status = 'empty';
        return;
      }
      const tr = normTickRate(meta.tickRate);
      const win = utilityThrowWindow(throwTick, detTick, tr);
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
      renderer.setPack(pack ? pack.pack : null, pack ? pack.img : null, pack ? pack.transform : null, pack ? pack.layerImgs : null);
      renderer.setSlotPresence((s) => s === slot);
      renderer.setCameraPresence((s) => s === slot);
      renderer.setCameraMode('smart');
      pushWorldToRenderer(renderer, isolateWorld(world, { from: win.from, to: win.to, thrower: String(thrower) }), null);
      offChange = engine.onChange((st) => {
        playing = st.playing;
        renderer.requestDraw();
      });
      if (stageEl) {
        ro = new ResizeObserver(() => renderer && renderer.resizeIfChanged());
        ro.observe(stageEl);
      }
      renderer.resize();
      status = 'ready';
      engine.play();
    } catch (e) {
      if (!live) return;
      errorText = errText(e);
      status = 'error';
    }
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

<div class="utility-replay" class:hidden={status !== 'ready'} bind:this={stageEl}>
  <canvas bind:this={canvasEl} aria-label={S.utility.popReplayCanvas}></canvas>
  {#if status === 'ready'}
    <div class="utility-replay-bar">
      <button type="button" class="btn small" onclick={toggle}>
        {playing ? S.utility.popReplayPause : S.utility.popReplayPlay}
      </button>
      <span class="muted">{S.utility.popReplayWindow}</span>
    </div>
  {/if}
</div>

<style>
  .utility-replay {
    position: relative;
    width: 100%;
    aspect-ratio: 1 / 1;
    max-height: 60vh;
  }
  .utility-replay.hidden {
    display: none;
  }
  .utility-replay canvas {
    width: 100%;
    height: 100%;
    display: block;
  }
  .utility-replay-bar {
    display: flex;
    gap: 0.75rem;
    align-items: center;
    margin-top: 0.5rem;
  }
</style>
