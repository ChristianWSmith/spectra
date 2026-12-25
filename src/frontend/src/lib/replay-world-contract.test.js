// The world/feed decoupling contract — an fs-scan over the WORLD-side
// modules (the replay map/sfx/cue/stat consumers of the draw dataset):
// nothing on the world path may read the FEED's filter state, its
// enabled-claim stamp or its reveal rule. The two products share one
// event vocabulary (lib/replay/landmarks.js) and nothing else:
//
//   1. no `filter.cats` / `opts.cats`      — the world dataset is loaded
//      once per match and normalized without the category selection
//      (landmarks.normalizeWorld has no claim gate), so a category
//      toggle can neither re-derive nor re-push it;
//   2. no `rowCategory(` / `shouldRevealFeed` — the enabled stamp and
//      the feed-reveal rule are FEED concepts (the scrubber-marker gate
//      asks enabledClaimOf(kind, cats) in the view, never the row);
//   3. renderer.js / sfx.js never reference `.category` at all — the
//      stamp is feed-only by construction (normalizeWorld does not emit
//      the field), so no world consumer can grow a dependency on it;
//   4. the world pushes are wired ONCE each: Replay.svelte calls
//      pushWorldToRenderer / pushWorldToSfx exactly once (the renderer
//      half is pinned behaviorally in replay.dom.mjs section O — one
//      push per load, zero per filter edit; the sfx engine is never
//      constructed in that harness, so its half is pinned here);
//   5. SFX_CUE_KINDS ⊆ DRAW_KINDS — the audio cue kinds are a subset of
//      the world fetch's kind set: a cue kind outside it would be fed
//      rows the fetch never returns (dead silence), and a draw kind
//      dropped from the draw set would silently kill its cue. Nothing
//      else links the two lists.
//
// Run: node --test src/lib/replay-world-contract.test.js (from frontend/;
// the lib test glob src/lib/*.test.js picks it up too).
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';

// Pure imports (no services/bindings in their graph) — safe before the
// hook install below.
import { DRAW_KINDS } from './replay/landmarks.js';
import { ACTION_KINDS } from './replay/bomb.js';

installEsmDirHook();

// sfx.js imports services.js (errText) for its error strings — the real
// bindings talk to a live Wails backend, so redirect them to the test
// stubs before the module graph loads (the sfx.test.js pattern; hooks
// are per-process, this file runs alone).
const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const { SFX_CUE_KINDS } = await import('./replay/sfx.js');

// The world-side module set: every lib/replay consumer of the world rows
// (the view pushes the dataset into renderer/sfx; kits/drops/bomb/decoy/
// livestats/roundcut/playercard DERIVE from it).
const WORLD_MODULES = [
  'world.js',
  'renderer.js',
  'sfx.js',
  'kits.js',
  'drops.js',
  'bomb.js',
  'decoy.js',
  'livestats.js',
  'roundcut.js',
  'playercard.js',
];
const read = (rel) => readFileSync(fileURLToPath(new URL(`./replay/${rel}`, import.meta.url)), 'utf8');

test('world modules never read the feed filter / enabled stamp / reveal rule', () => {
  // `opts.cats` catches normalizeEvent's feed-only option; `filter.cats`
  // catches a view-style filter object; the two named helpers are the
  // stamp and the reveal rule themselves.
  const forbidden = [/filter\.cats/, /opts\.cats/, /rowCategory\(/, /shouldRevealFeed/];
  for (const rel of WORLD_MODULES) {
    const src = read(rel);
    for (const re of forbidden) {
      assert.ok(!re.test(src), `${rel} references ${re} — the world path must not read feed state`);
    }
  }
});

test('renderer.js / sfx.js never reference `.category` (the stamp is feed-only)', () => {
  for (const rel of ['renderer.js', 'sfx.js']) {
    const src = read(rel);
    assert.ok(
      !/\.category\b/.test(src),
      `${rel} reads .category — normalizeWorld does not even emit the field`,
    );
  }
});

test('the world pushes are wired ONCE each in Replay.svelte', () => {
  const view = readFileSync(
    fileURLToPath(new URL('./views/Replay.svelte', import.meta.url)),
    'utf8',
  );
  for (const fn of ['pushWorldToRenderer', 'pushWorldToSfx']) {
    const calls = (view.match(new RegExp(`${fn}\\(`, 'g')) || []).length;
    assert.equal(calls, 1, `${fn} must be called from exactly one site (${calls})`);
  }
});

test('opponent-dead override: unknown or pre-first-frame opponents block it (Replay.svelte opponentDeadAt)', () => {
  const view = readFileSync(
    fileURLToPath(new URL('./views/Replay.svelte', import.meta.url)),
    'utf8',
  );
  // The override's decision is the pure opponentsAllDead (teamhide.test.js pins it).
  // The view owns only the per-tick state: an opponent with no frame yet, or a tick
  // before the first frame, must be 'unknown' (which blocks the override), never 'dead'.
  const body = view.match(/function opponentDeadAt\(slot, tick\) \{[\s\S]*?\n  \}\n/);
  assert.ok(body, 'opponentDeadAt must exist in Replay.svelte');
  assert.ok(/if \(!col\) return false;/.test(body[0]), 'a slot with no column is never overridden');
  assert.ok(
    /opposing = col === 'left' \? cardGroups\.right : cardGroups\.left/.test(body[0]),
    'the opposing column is the other card group',
  );
  assert.ok(
    /if \(!playerConnected\(o, tick\)\) return 'absent';/.test(body[0]),
    'a disconnected opponent is absent (ignored), not dead',
  );
  assert.ok(
    /if \(f < 0 \|\| first < 0 \|\| f < first\) return 'unknown';/.test(body[0]),
    'no frame, no sample, or a tick before the first sampled frame is unknown (blocks the override)',
  );
  assert.ok(
    /return opponentsAllDead\(states\);/.test(body[0]),
    'the decision must be the shared opponentsAllDead',
  );
});

test('marker presence IS the card predicate (setSlotPresence(playerConnected))', () => {
  // Owner ruling 2026-11-17: the covering bot's dot appears and
  // disappears in exactly its card's window, and at takeover the
  // identity hands off with continuous positions. The tie is structural:
  // Replay pushes THE SAME playerConnected call the cards render
  // through (which is presentAt underneath) into the renderer's one
  // presence gate — the draw paths consume it, and nothing else may compose
  // a second window. The smart camera frames by the same card rule through
  // its own gate (setCameraPresence), so a radar hide never reaches it.
  const view = readFileSync(
    fileURLToPath(new URL('./views/Replay.svelte', import.meta.url)),
    'utf8',
  );
  const pushes = view.match(/setSlotPresence\([^)]*\)/g) || [];
  assert.equal(pushes.length, 1, `setSlotPresence must be wired from exactly one site (${pushes.length})`);
  // The pushed gate is radarPresence: playerConnected (the card rule) AND,
  // for a hidden team only, radarShowsSlot over the player's enemy-visibility
  // ranges (lib/replay/teamhide.js). The owner's 2026-12-03 ruling: a hidden
  // team's player is drawn only while an enemy can see them, so the radar
  // marker is no longer the card window for a hidden team. Shown teams (the
  // default) still get exactly the card predicate.
  assert.ok(
    /setSlotPresence\(radarGateFor\(rendererView\(\)\)\)/.test(view),
    `the push must be the shared radar gate radarGateFor over the view, got: ${pushes[0] || 'nothing'}`,
  );
  // The composition moved to composer.js (radarGateFor over radarPresenceFor),
  // the one gate live and export both call. The view supplies only its hide
  // source (teamHiddenOf, the per-column teamHidden state) through the view bag.
  assert.ok(
    /function teamHiddenOf\(slot\) \{\s*const col = columnOfSlot\(slot\);\s*return !!col && teamHidden\[col\];/.test(view) &&
      /\bteamHiddenOf,/.test(view) && /\bplayerConnected,/.test(view) && /opponentDead: opponentDeadAt,/.test(view),
    'the view bag must carry the live hide source (teamHiddenOf), the card rule (playerConnected) and the opponent-dead thunk (opponentDeadAt)',
  );
  const composer = readFileSync(fileURLToPath(new URL('./replay/composer.js', import.meta.url)), 'utf8');
  assert.ok(
    /if \(!playerConnected\(slot, tick\)\) return false;\s*if \(!hiddenOf\(slot\)\) return true;\s*return radarShowsSlot\(true, enemyRanges\(slot, tick\), tick, opponentDead\(slot, tick\) === true\);/.test(composer),
    'radarPresenceFor must compose the card rule with radarShowsSlot (the hidden-team gate, with the opponent-dead override)',
  );
  assert.ok(
    /const started = scene\.start\(composeRendererInputs\(rendererView\(\), \{\}\)\);/.test(view),
    'the live scene push must be the shared composer with no overrides',
  );
  assert.ok(
    /return presentAt\(connIndex, players, slot, tick, sideAtCoverage\)/.test(view),
    'playerConnected must delegate to playercard.js presentAt with the coverage-time side resolver (the ONE card rule)',
  );
  const rsrc = read('renderer.js');
  // FIVE draw paths consume the radar gate — a hidden slot must draw
  // NOTHING of itself (owner report 2026-11-17: the trail leaked past
  // the dot/card): the dots/labels (drawPlayers), the movement trails
  // (drawTrails) and both tracer origins at their row's tick
  // (drawBulletTracers, drawHitTracers), plus the HUD's alive-count
  // flanks (hudAliveFlank: a hidden slot is not counted). Event-derived markers (death X,
  // kill feed, chat, grenades/drops/bomb) are the RECORD of what happened
  // and stay ungated by stance — see the audit in the w44 wave report.
  // The smart camera's framing (smartTarget) is NOT a draw path: it reads
  // its own gate, the card rule alone (cameraPresence, pushed as
  // playerConnected), so a radar hide never changes what the camera frames.
  const gates = rsrc.match(/slotPresence && !slotPresence\(slot, [^)]+\)/g) || [];
  assert.equal(gates.length, 5, `all five draw paths must gate on slotPresence (${gates.length})`);
  const camGates = rsrc.match(/cameraPresence && !cameraPresence\(slot, [^)]+\)/g) || [];
  assert.equal(camGates.length, 1, `the smart camera framing must gate on cameraPresence (${camGates.length})`);
  // The camera gate moved out of Replay.svelte with the shared scene factory
  // (15e7fd76): the view passes playerConnected in the scene inputs, and
  // scene.js (the one place live view and export build the renderer) pushes
  // it as the camera gate.
  assert.ok(
    /\bplayerConnected,/.test(view),
    'the view must hand playerConnected (the card rule) to the scene inputs',
  );
  const scene = read('scene.js');
  assert.ok(
    /renderer\.setCameraPresence\(inputs\.playerConnected\)/.test(scene),
    'the camera gate must be the card rule playerConnected, never radarPresence',
  );
  assert.ok(
    !/setCameraPresence\(\s*radarPresence/.test(scene) && !/setCameraPresence\(\s*radarPresence/.test(view),
    'the camera gate must never be radarPresence',
  );
});

test('SFX_CUE_KINDS ⊆ DRAW_KINDS (the audio half of the draw set)', () => {
  const draw = new Set(DRAW_KINDS);
  assert.ok(SFX_CUE_KINDS.length > 0, 'the cue-kind registry must not be empty');
  for (const k of SFX_CUE_KINDS) assert.ok(draw.has(k), `cue kind outside the draw set: ${k}`);
  // Coverage the other way: every kind the cue builders actually filter
  // on must be REGISTERED (bomb.js' ACTION_KINDS drives the two names
  // maps — bombActionCues / bombAnnouncerCues — and the rest are the
  // literals those builders compare against). A builder gaining a kind
  // without the registry following it would leave the tie unverified.
  const built = [
    'kill', 'damage', 'grenade_throw', 'grenade', 'grenade_bounce',
    'extinguish', 'start_failed', 'fade_out',
    'bomb_explode', 'round_end', 'round_start',
    ACTION_KINDS.plant.begin, ACTION_KINDS.plant.complete,
    ACTION_KINDS.defuse.begin, ACTION_KINDS.defuse.complete,
  ];
  for (const k of built) assert.ok(SFX_CUE_KINDS.includes(k), `cue kind not registered: ${k}`);
});

test('round-boundary terminators live only in roundcut.js (drops/bomb delegate; kits.js is a lookup)', () => {
  // AGENTS one-canonical-way: no module may scan roundEnds itself for a
  // round terminator — every transient entity's round-scoped visibility
  // ends at roundcut.js roundCutTick (the next round_start, none for the
  // last round), MIN'd with the entity's own terminators (pickup /
  // detonation / own lifetime / action completion). A round's win is
  // never its end. The scans below are the hand-rolled round_end-only
  // loops that once let a post-round drop outlive the replay (the
  // golden round-2 deagle).
  for (const rel of ['drops.js']) {
    const src = read(rel);
    assert.ok(
      !/for\s*\([^)]*of\s*[^)]*roundEnds/.test(src),
      `${rel} hand-scans roundEnds — delegate the round terminator to roundCutTick (roundcut.js)`,
    );
    assert.ok(src.includes("from './roundcut.js'"), `${rel} must import the canonical roundcut`);
  }
  // bomb.js keeps TWO sanctioned boundary sites, both commented in place:
  // bombEndTick (its OWN terminators min'd with nextRoundStartTick) and
  // actionIntervals' round fallback + next-begin cap.
  // What is forbidden is bombEvidenceAt's own scan of the bundle rows.
  const bomb = read('bomb.js');
  assert.ok(
    !/for\s*\([^)]*of\s*e\.roundEnds/.test(bomb),
    'bombEvidenceAt hand-scans e.roundEnds — delegate to roundCutTick (roundcut.js)',
  );
  assert.ok(bomb.includes("from './roundcut.js'"), 'bomb.js must import the canonical roundcut');
});
