// M2 replay renderer: layered Canvas 2D draw over the engine's typed arrays.
//
// Layers, bottom → top: radar (or world grid) → movement trails → grenade
// landmarks (lingering smoke/fire areas → utility flight with the
// extracted icon → per-type detonation pops) → death markers (the victim's
// team-color X, until the next round starts) → bomb (pulse ring + the extracted
// C4 icon — the dropped/planted C4 renders ABOVE the death markers, so an
// X can never overlap it) → tracers (the bullet tracer — a short
// side-colored DASH sliding from where it was fired out r+MUZZLE_REACH,
// fading as it travels — and the hit-shot tracer (the same dash from
// shooter to victim, held at full alpha until it arrives), both over
// their ~0.1 s travel — UNDER the dots, so they read as coming out of
// the shooter's dot and never cover a name; both moved OUT of the
// players layer with the tracer rework) → players (elevation indicator T/⊥
// UNDER the dot → white talking bloom UNDER the dot →
// view chevron, body, player-color rim, flash-white overlay, damage
// flash, follow ring, name — and the carried-C4 badge, which is
// COLLECTED in the slot loop and painted in a SECOND pass after it so
// it sits above every dot, label and ring of the frame — see
// drawPlayers) → HUD +
// kill feed (top-right) + in-game chat (bottom-left).
//
// Multi-floor packs (meta.layers — e.g. Nuke's upper + lower radars)
// draw their layer maps SIDE BY SIDE inside this one canvas: every
// world-positioned element projects through the panel of ITS OWN layer
// (layerIndexForZ over the layer's world-Z band; see lib/replay/layers.js),
// so players, C4, grenades, trails, tracers, landmarks and death markers
// all land on the correct floor's panel. A pack without `layers` builds
// exactly one panel at offset 0 — the pre-layers geometry, unchanged.
// Each panel draws its layer's map from the layer's tile set when the map has one
// (setPack's layerTiles; radartiles.js, the same reader the zones and heatmaps use).
// A layer without tiles has no picture: its frame is a plain backdrop (no grid). The map is one
// picture per level (radartiles.js) drawn at the panel's exact camera rect, with no rounding, so
// the map and the entities share one frame. A video export calls prepareFrame(tick) first: the
// camera of the frame is stamped once, and the frame draws only the level its tilesReady wait
// assembled (radarTilesExact).
// Elevation indicators (CS2's ⊥/T marks) draw behind their entity when
// the pack's learned floors (elevation.js elevationAt, fed by setElevation)
// say the entity stands at the top or bottom of a stacked spot. No data,
// or no stacked floors at the XY, means no mark.
//
// The camera is a pan/zoom view over the radar's image-pixel space (for
// layered packs: the COMBINED side-by-side extent) with
// two modes: 'smart' (the default — eased
// fit that keeps every alive player + the active bomb on screen; see
// smartCamTarget/stepSmart below) and 'free' (manual pan/zoom); world→image
// uses the map pack's transform — the canonical pack→transform reader is
// makeTransform (lib/components/mapxform.js, shared with HeatmapLayer):
// px=(wx-pos_x)/scale, py=(pos_y-wy)/scale (Z-up world, inverted Y).
// With no transform (missing pack) one is derived from sample extents so
// a blank coordinate grid still frames the players.
import { makeTransform } from '../components/mapxform.js';
import { onTilesChanged, isCurrentSet, reloadTileSet, drawTiles, exactTilesReady, viewSharp } from '../components/radartiles.js';
import { camPanBounds, clampCamCenter } from '../radarview.js';
import { tileView, fillNoPicture } from '../components/radarsurface.js';
// (bucketing/classification lives in ./landmarks.js — rows arrive
// pre-bucketed from normalizeEvent; see setLandmarks.)
import { detonationStyleOf, sameUtilityWeapon } from './landmarks.js';
import { isDisconnectSelfKill } from './selfkill.js';
// Layer assignment + the T/⊥ elevation rules (pure — node-tested in
// src/lib/layers.test.js).
import { layerIndexForZ } from './layers.js';
import { elevationAt } from './elevation.js';
// Door leaves: the pure pose math (document parse, identity match, the
// yaw step function and the hull rotation — node-tested in
// src/lib/replay/doors.test.js).
import {
  composeDoorDraws,
  doorDamagedAt,
  doorDestroyedAt,
  doorLeafPoints,
  doorLeafSegment,
  doorYawAt,
} from './doors.js';
import { slotStateAt } from './state.js';
// The additive frame-time probe (frameprobe.js — what it measures and
// how to dump it is documented at the top of that module). Draw timing
// lives at the BOTTOM of draw(); nothing here changes what is painted.
import { frameProbe } from './frameprobe.js';
import { bombEndTick, bombEvidenceAt, hasBombPos, actionDurationTicks, actionProgressAt } from './bomb.js';
// The ONE round-boundary cleanup rule (ROUND_POLICY + entityEndTick) —
// setLandmarks precomputes its cutoffs beside killEnds/dropWins so no
// draw loop ever re-scans the round rows — plus the two boundary SCANS
// killEndTick delegates to (roundCutTick).
import { ROUND_POLICY, entityEndTick, prevRoundStartTick, roundCutTick } from './roundcut.js';
import { LIFETIME_OVERLAY_ALPHA, remainingLifetimeFraction } from './lifetime.js';
// The inferno CELL stream's read model (firecells.js): parsed by
// world.js loadFireCells, pushed through setFireCells, queried per
// playhead tick in drawGrenades — cellsAt answers which cells burn NOW.
import { cellsAt, fireCellKey } from './firecells.js';
import { journalCellsAt, journalExtentU, smokeVoxKey, VOX_CELL_U, VOX_CENTER } from './smokevoxels.js';
// fmt.js chatTag — the ONE chat display rule's tag spelling (drawChat).
// The renderer owns no clock text: the DOM control group (Replay.svelte
// .rp-ctrl-list) formats times through fmt.js itself.
import { chatTag } from '../fmt.js';
import { chartToken, onChartThemeChange } from '../chartcolors.js';
import { teamNames, teamIdentityRole } from '../teams.js';
import { SMOKE_RADIUS } from '../thresholds.generated.js';
import { expOn } from './expflags.js';
import { KILL_FEED_LH, KILL_FEED_PITCH, KILL_FEED_EDGE, feedRowBudget, chatRowBudget } from './killfeed.js';
import { HIDDEN_TEAM_RED } from './playercolor.js';
import { buildPulseIndex, pulsesFromIndex, teamMakerHidden } from './soundpulse.js';
import { questionMarkAt } from './questionmark.js';
import { outlineStroke, outlineBands, isLightTone, HV_INNER, HV_OUTER } from './outline.js';
import { panelLayout, projectOnPanel, screenToWorld as screenToWorldView } from '../annotations/geometry.js';
import { drawMarks, drawMark, DRAFT_ALPHA } from '../annotations/draw.js';

// The canvas paints its own dark ground in BOTH themes, so every tone it draws reads the STAGE
// tokens (style.css :root, redefined for colorblind mode in style-m3b.css), never the theme's
// --ct/--t/--team-*/--success/--danger, which are tuned for the light surface too. The tokens are
// read once per (data-theme, data-colorblind) pair and kept; a change to either redraws via
// onChartThemeChange (chartcolors.js) and the next read picks up the new values.
// Dev-only experiment gates (expflags.js; every one is false in a normal
// session, so the draw is unchanged): a canvas shadow's blur radius, and
// the skipped layers of the jank hunt. Read once at module load.
const SHADOW_BLUR = expOn('noshadow') ? 0 : 3;
const EXP_NOSMOKE = expOn('nosmoke');
const EXP_NOFIRE = expOn('nofire');
const EXP_NOFX = expOn('nofx');
const EXP_NOFEED = expOn('nofeed');

const STAGE_TOKEN = {
  ct: '--stage-ct',
  t: '--stage-t',
  teamA: '--stage-team-a',
  teamB: '--stage-team-b',
  success: '--stage-success',
  danger: '--stage-danger',
};
const STAGE_FALLBACK = {
  ct: '#5aa9e6',
  t: '#e6a35a',
  teamA: '#94cd2b',
  teamB: '#ef3cb3',
  success: '#4caf7d',
  danger: '#e05b5b',
};
let stage = null;
let stageKey = null;
// R4 pinned theme: a renderer created with a `theme` snapshot sets this for the duration of its
// own paint (draw()). Null = today's reads from documentElement.
let themeScope = null;
const pinnedStage = new WeakMap(); // snapshot → resolved stage tones (built once per snapshot)
function buildStage(source) {
  const out = {};
  for (const k of Object.keys(STAGE_TOKEN)) {
    const v = source ? source[k] : chartToken(STAGE_TOKEN[k], '');
    out[k] = /^#[0-9a-f]{6}$/i.test(v) ? v : STAGE_FALLBACK[k];
  }
  return out;
}
function stageTones() {
  const snap = themeScope;
  if (snap) {
    let s = pinnedStage.get(snap);
    if (!s) {
      s = buildStage(snap.stage);
      pinnedStage.set(snap, s);
    }
    return s;
  }
  const el = typeof document === 'undefined' ? null : document.documentElement;
  const key = `${el?.getAttribute?.('data-theme') || ''}|${el?.getAttribute?.('data-colorblind') || ''}`;
  if (!stage || key !== stageKey) {
    stage = buildStage(null);
    stageKey = key;
  }
  return stage;
}
// Colorblind mode (data-colorblind="on", lib/colorblind.js) adds NON-COLOUR cues: T shapes and
// dash patterns. draw() reads the attribute once per frame into cbMode; with the mode off every
// path issues the same canvas calls as before.
let cbMode = false;
// High vis replay (lib/highvis.js): data-highvis="on" adds the two-tone outline (replay/outline.js)
// around every mark. Read once per frame into hvMode from the same place as cbMode, so an export
// keeps the value its theme snapshot pinned at start. Off: no outline call runs.
let hvMode = false;
function readHighVisMode() {
  if (themeScope) return themeScope.dataHighVis === 'on';
  const el = typeof document === 'undefined' ? null : document.documentElement;
  return el?.getAttribute?.('data-highvis') === 'on';
}
function readColorblindMode() {
  if (themeScope) return themeScope.dataColorblind === 'on';
  const el = typeof document === 'undefined' ? null : document.documentElement;
  return el?.getAttribute?.('data-colorblind') === 'on';
}
// Side colours (CT, T) are SIDE data (R5): the side at that moment.
function sideTone() {
  const s = stageTones();
  return { ct: s.ct, t: s.t };
}
// Team identity colours (owner ruling R5): team-a (the team that finished on CT) and team-b.
function teamTone() {
  const s = stageTones();
  return { a: s.teamA, b: s.teamB };
}
// hexRgbList('#df1c1b') → '223, 28, 27': the 'r, g, b' triplet of a #rrggbb colour (the
// rgba base the smoke paints with).
function hexRgbList(hex) {
  const n = parseInt(hex.slice(1), 16);
  return `${(n >> 16) & 255}, ${(n >> 8) & 255}, ${n & 255}`;
}
// rgbaOf('#e05b5b', 0.9) → 'rgba(224, 91, 91, 0.9)': a stage tone at a tint's alpha.
function rgbaOf(hex, alpha) {
  const n = parseInt(hex.slice(1), 16);
  return `rgba(${(n >> 16) & 255}, ${(n >> 8) & 255}, ${n & 255}, ${alpha})`;
}
const OTHER_COLOR = '#9aa4b5';
// SECONDARY_TEXT — the canvas's neutral secondary-text tone: every HUD
// line after the first (hudBox), the kill feed's arrow fallback and the
// chat's message text all draw it — one spelling for the same color.
const SECONDARY_TEXT = '#8b94a7';
const TRAIL_FRAMES = 192; // ~3 s at 64 Hz
// Trail continuity: a trail segment is only drawn between two ADJACENT
// frames that are continuous — a bounded tick gap AND a bounded step —
// and only while the player actually MOVED fast enough (the
// TRAIL_MIN_SPEED gate below: slow/walking history draws no trail).
// Round resets and death→respawns teleport a player across the map
// between two otherwise-alive frames; without this rule the polyline
// connects through the teleport and draws one long streaking line from
// the old position back to spawn. The sidecar samples 1:1 with demo
// frames, so a normal gap is ~1 tick and a normal step is a few units.
const TRAIL_MAX_TICK_GAP = 8; // ticks — anything larger is a discontinuity
const TRAIL_MAX_STEP2 = 256 * 256; // world units² — human movement is ~8/frame
// Speed gate: a segment draws only when the player traversed it at
// ≥ TRAIL_MIN_SPEED horizontal units/sec. Slow/walking movement and
// standing jitter leave NO trail — history covered below the threshold
// contributes nothing (the polyline simply restarts once speed picks up
// again). It is a LOWER bound on the step (the teleport guard above is
// the upper one): at 64 Hz, gap 1, a drawn step is 2.11…256 units.
// Compared SQUARED (step² ≥ (v·gap/tickRate)²) so the predicate stays
// sqrt-free.
export const TRAIL_MIN_SPEED = 135; // units/sec — below this no trail is drawn
// Trail alpha BANDS — the approved batching tradeoff: the age-fade
// (1 − age) · 0.5 is quantized into TRAIL_BANDS steps and every segment
// of one band strokes on ONE path (one beginPath/stroke per band instead
// of one per segment — a late-match frame was up to ~1,900 strokes).
// The visual direction is unchanged: the fade still runs oldest → newest
// in the player's team color, at the band's CENTER alpha (always strictly
// below 0.5, so every "trails draw at ≤ 0.5" filter downstream keeps
// holding). Pure — head-tested in src/lib/renderer.test.js.
export const TRAIL_BANDS = 8;
const TRAIL_ALPHA_MAX = 0.5;
// trailBandIndex — a segment's age (0 = newest, 1 = the window's oldest)
// → its band: 0 is the oldest/faintest, TRAIL_BANDS − 1 the newest.
export function trailBandIndex(age) {
  return Math.max(0, Math.min(TRAIL_BANDS - 1, Math.floor((1 - age) * TRAIL_BANDS)));
}
// trailBandAlpha — a band's representative alpha (its CENTER).
export function trailBandAlpha(band) {
  const b = Math.max(0, Math.min(TRAIL_BANDS - 1, Math.floor(band)));
  return ((b + 0.5) / TRAIL_BANDS) * TRAIL_ALPHA_MAX;
}
const ZOOM_MIN = 0.5;
const ZOOM_MAX = 8;
// HUD box metrics (the score/timer box, drawn by drawHUD inside the renderer
// closure). Module-scope so hudTopBandPx below stays pure.
const HUD_LH = 15; // px per HUD line
const HUD_PAD = 8; // px inside/around a HUD box — ALSO the region table's
//                  // top/left anchor (see the region map above)
// --- Smart camera (the DEFAULT mode) -----------------------------------------
// Keeps every alive player + the active bomb on screen at all times,
// easing toward a fitted target each frame (never snapping).
const SMART_MARGIN = 56; // CSS px of breathing room around the entities —
//                        // the FULL-SIZE value (the ceiling of the
//                        // size-aware smartMarginFor below; identical
//                        // framing at every canvas ≥ the reference)
const SMART_MARGIN_REF = 480; // px short side at/above which the margin is exactly SMART_MARGIN
const SMART_MARGIN_MIN = 10; // px floor — even a tiny canvas keeps some padding
const SMART_TAU_CENTER = 0.18; // s — center ease time constant
const SMART_TAU_ZOOM = 0.26; // s — zoom ease (slower = calmer)
const SMART_DT_CLAMP = 0.033; // s — max eased step per draw: after a
//                             stall/seek the first frame glides (~17%)
//                             instead of lurching toward the target
const SMART_ZOOM_MIN = 0.08; // floor — a full-map spread must still fit;
//                            // deliberately BELOW ZOOM_MIN (the manual
//                            // zoom floor): on-screen beats tight here
const SMART_ZOOM_MAX = 4; // fallback cap — used only when the world limit cannot be
//                          // computed (smartZoomCap); the live limit is world-space
// SMART_MIN_WORLD_H — the smart camera never shows less than this many world
// units of map height (the limit is world-space, so the same moment frames the
// same at every canvas size and every export resolution). Tune here.
export const SMART_MIN_WORLD_H = 1500;
// Minimum-movement threshold (deadband) for the smart camera. The error is
// always measured against the CURRENT target, every frame; the thresholds
// only decide when the displayed camera starts or stops easing toward it.
// Idle until the error exceeds RELEASE; then ease until it is within STOP;
// then hold. Position is in device px (max axis error at the target scale);
// zoom is in device px at the canvas edge (|dlog scale| × half-diagonal).
const SMART_MOVE_POS_PX = 1; // device px — position error that starts an ease
const SMART_STOP_POS_PX = 0.5; // device px — position error that ends an ease
const SMART_MOVE_ZOOM_PX = 0.5; // device px at the canvas edge — zoom release
const SMART_STOP_ZOOM_PX = 0.25; // device px at the canvas edge — zoom stop
// --- Lingering-area OWN ends (smoke / fire) ----------------------------------
// The demo's recorded end WINS per entity: world.js pairs the generic
// smokegrenade_expired / inferno_expire rows with their start rows
// (entityid + round) and stamps `areaEndTick` onto the typed smoke/fire
// row, and stamps a fire's flame-out (`fireOutTick`, fires.json `o`) —
// the earlier of the two recorded ends is the own end, see
// areaOwnEndTick. A row with that stamp draws to it (roundcut.js
// entityEndTick's `endTick`, still MIN'd with the round cut). The
// constants below are the FALLBACK for a row with NO recorded end — an
// unpaired start (a failed side channel, a cross-round pair that could
// not honestly match, an import without the expiry rows). They are
// DISPLAY ESTIMATES over stored rows, not stored facts (presentation,
// owner ruling 2026-12-14): stamping them producer-side would invent an
// end the demo never recorded, and the recorded ends from the generic
// stream (areaEndTick) remain THE facts wherever they exist — expressed
// in TICKS because that is the domain every measurement was made in (CS2.md
// "Smoke ⇄ fire interactions", re-verified 2026-11-12):
//   smoke 1412 — smokegrenade_detonate → smokegrenade_expired is EXACTLY
//       1412 ticks = 22.06 s @64 tick, the modal value of all 7 pool
//       demos' det→expired histograms (707 round-scoped pairs). The old
//       fixed 18 s (1152 ticks) killed drawn smoke ~4.4 s early.
//   fire 352 (Incendiary Grenade) / 450 (Molotov) — the modal natural
//       startburn→expire lifetimes: 137×352 = 5.500 s (Incendiary) and
//       Molotov 449 (119×) / 450 (12×) = 7.02–7.03 s, the owner-set
//       fallback 450 (2026-11-12). SPELLING CAVEAT (measured): a burn
//       row always says 'Incendiary Grenade' — demoinfocs hardcodes
//       common.EqIncendiary in infernoStartBurn (game_events.go), and
//       the dev library is 111/111 Incendiary-typed burns for 59
//       Molotov + 54 Incendiary throws — so an UNPAIRED fire takes 352
//       here even when it was a Molotov; the Molotov key is defensive.
//       The recorded-end path above is exact for both, and it is the
//       normal one (111/111 fires in the library have their
//       inferno_expire). An EXTINGUISHED fire's true end is its
//       recorded early inferno_expire (`areaEndTick`), never this
//       window — the old fixed 7 s over-drew Incendiaries ~1.5 s and
//       every smoke-out until the fixed end or the round cut.
// DATA-BOUNDARY-EXCEPTION-10 — Replay's smoke/fire fallback durations are display estimates over stored rows, single-copy beside the renderer, deliberately unregistered in the threshold catalog; declared in PRODUCT.md data-boundary exceptions list (threshold catalog).
const SMOKE_AREA_FALLBACK_TICKS = 1412;
const FIRE_AREA_FALLBACK_TICKS = {
  'Incendiary Grenade': 352,
  Molotov: 450,
};
// The defensive default for a fire row spelling neither weapon: NOT
// reachable today (drawBucket buckets only Molotov / Incendiary Grenade
// into 'fire'), and deliberately the LONGER measured natural lifetime —
// an odd row may overdraw a little, never die early on a guess.
const FIRE_AREA_FALLBACK_UNKNOWN_TICKS = 450;
// areaOwnEndTick — ONE smoke/fire area's OWN end, the `endTick` input of
// roundcut.js entityEndTick. Three sources, in order of authority —
// both DEMO-RECORDED ends first, the measured guess last:
//   · `fireOutTick` (world.js stampFireOut over fires.json's `o`: the
//     tick the fire's LAST cell died, events.InfernoFireOut) — when a
//     row carries it, the own end is the EARLIER of the two recorded
//     ends, or the flame-out alone when no expire pair was stamped;
//     the natural-lifetime guess below is then never consulted (the
//     demo told us when this fire died — golden: the paired
//     inferno_expire and the flame-out land on the SAME tick, so this
//     only changes fires whose expire pair is missing);
//   · `areaEndTick` (world.js stampAreaEnd: the paired
//     smokegrenade_expired / inferno_expire) — exactly today's rule for
//     a row with no flame-out stamp;
//   · the measured natural-lifetime fallback above — only when NEITHER
//     recorded end exists (unknown is an absent field, never a guess
//     that pretends to be recorded).
// Pure and tick-domain — the ROUND half is NOT applied here;
// entityEndTick MINs this with the round cut (the one canonical
// composition). A non-finite row tick yields NaN, which entityEndTick
// turns into its 0 convention (never draws) at the row check.
export function areaOwnEndTick(l) {
  if (Number.isFinite(l.fireOutTick)) {
    return Number.isFinite(l.areaEndTick) ? Math.min(l.areaEndTick, l.fireOutTick) : l.fireOutTick;
  }
  if (Number.isFinite(l.areaEndTick)) return l.areaEndTick;
  const fb =
    l.bucket === 'smoke'
      ? SMOKE_AREA_FALLBACK_TICKS
      : FIRE_AREA_FALLBACK_TICKS[l.weapon] ?? FIRE_AREA_FALLBACK_UNKNOWN_TICKS;
  return l.tick + fb;
}
// Lingering-area radii, WORLD UNITS. Both are the CS:GO-documented
// values (smoke 144 u, fire 130 u) used for CS2 WITHOUT measurement:
// CS2's own radius values are unpublished, so these are an inherited
// approximation, not a measured fact (CS2.md entry 2e8bbb3c). They
// change nothing but the drawn circle's size — comment only, the values
// stand until someone measures CS2's.
const FIRE_RADIUS = 130; // world units
// ONE fire cell's drawn radius — half the area circle's, so a full
// ~16-cell grid's union approximates the same footprint the 130 u
// circle covers. Like FIRE_RADIUS above, this is a drawn-size
// APPROXIMATION (CS2's cell radius is unpublished and the recorded
// stream carries no radius at all — only positions); the cells'
// POSITIONS are measured truth (the networked firegrid the sidecar
// records), the radius only decides how fat each drawn blob is.
// Every burning cell's circle goes on ONE path filled once (the union,
// flat alpha — never per-cell fills, which stacked to solid red in
// dense fire) and outlined by unionArcs below (the union's silhouette,
// so the blob shows no interior arcs).
const FIRE_CELL_RADIUS = FIRE_RADIUS / 2; // world units (65)
// Detonated-smoke TINT — the lingering area AND its detonation bloom ring
// read the THROWER's side (smokeColorRGB below) instead of neutral gray:
// the team color blended 50/50 with the existing smoke gray, so a known
// side is clearly CT/T while still reading as smoke (desaturated blue-gray
// / warm gray-orange), at the SAME alphas as before. Concrete blends:
//   CT  (90,169,230) #5aa9e6 ⊕ (180,190,205) → (135,180,218)
//   T   (230,163,90) #e6a35a ⊕ (180,190,205) → (205,177,148)
// An UNRESOLVABLE thrower keeps SMOKE_GRAY exactly — a side is never
// guessed (the repo's no-guessed-fallback rule).
const SMOKE_GRAY = '180, 190, 205'; // rgba base — the neutral/unknown tint
// Nominally above the fire's 0.3/0.55: the pale smoke tint reads fainter over
// the radar than the saturated fire red at equal alpha (owner, 2026-12-07).
const SMOKE_FILL_A = 0.45;
const SMOKE_STROKE_A = 0.7;
const SMOKE_CT = '135, 180, 218'; // 50% CT color + 50% smoke gray
const SMOKE_T = '205, 177, 148'; // 50% T color + 50% smoke gray
// --- World-layer effect windows (all TICK-derived — seek-correct) -----------
const TRAVEL_S = 0.1; // tracer TRAVEL — demo seconds for the dash to slide
//                     // origin → destination. Chosen "very quick" (the
//                     // spec's 0.08–0.15 s band): 6.4 ticks at 64 Hz ≈
//                     // 6 demo frames — reads as a shot streak, every
//                     // frame shows a distinct head position (no
//                     // teleport, no slow crawl), and it is the tracer's
//                     // WHOLE lifetime: a miss fades to 0 exactly at
//                     // arrival, a hit stops drawing at progress ≥ 1.
const TRACER_DASH_PX = 14; // px — the dash's LENGTH along its path: inside
//                         // the 10–16 px "short dash" band, ~1/6 of the
//                         // 85 px bullet reach, so the head/tail motion
//                         // reads as movement rather than a stub.
const TRACER_UNKNOWN = '#ffffff'; // stroke when the shooter's side is
//                                 // unresolvable — WHITE, a side is
//                                 // NEVER guessed (the old neutral
//                                 // tracer color)
const DAMAGE_FLASH_S = 0.35; // victim-hit flash window after a damage event
// Bullet TRACER: a SHORT dash (TRACER_DASH_PX) riding the shot's PATH
// from the FIRE POSITION (dark 4 px underlay + side-color 2 px top,
// strokeTracer): its head slides origin → r + MUZZLE_REACH along that
// frame's yaw over TRAVEL_S of demo time — pure tick math, so the
// travel is seek-correct and frozen while paused like every other world
// effect. A MISS fades out on the way to the end point (linear
// 1 − progress: exactly 0 at arrival); the stroke is the SHOOTER's side
// color at row.frame (CT blue / T amber via teamColor; an unresolvable
// side is white — never guessed). WHICH bullets animate: ALL of them —
// gun-only and freeze-time filtering happen in bullets.js; the renderer
// re-derives or re-gates none of it.
const MUZZLE_REACH = 76; // px from the tracer's ORIGIN (the fire position) —
//                        // the reach was doubled twice over its history
//                        // (was 38, before that 20; the original ray
//                        // stopped at r+14)
const DOT_R = 9; // px — the player dot's radius: drawPlayers paints the
//                // dot at it and the bullet tracer measures its reach
//                // r + MUZZLE_REACH from the fire position with it
// The zoomed-in floor of that radius: a CS2 player is 32 world units
// wide, so the dot never draws smaller than that diameter on the map.
// playerDotRadius grows the dot from DOT_R with the zoom and holds it at
// DOT_R wherever that is the larger size (zoomed out, or no pack).
const PLAYER_DIAMETER_U = 32; // world units — a CS2 player's width
// Talking bloom (voiceBloom): a white ring expanding OUTWARD FROM THE
// DOT'S CENTER and fading, looping while the player speaks — the
// flashbang-detonation style, anchored at the dot. All tick-derived.
// It is painted FIRST in drawPlayers — BENEATH the chevron, fill and
// rim — so the dot sits on top of its own bloom.
const VOICE_BLOOM_PERIOD_S = 0.85; // s — one bloom loop (pure tick math)
const VOICE_BLOOM_MIN_R = 3; // px — the ring's start radius (inside the dot)
const VOICE_BLOOM_MAX_R = 10; // px — growth past the dot edge (→ r + 10)
const VOICE_BLOOM_MAX_A = 0.9; // the bloom's start alpha (fades to 0)
const BLIND_SOLID_FRACTION = 0.25; // share of a blind's window the overlay
//                                  HOLDS at its peak before it fades
//                                  back to the team color
const BLIND_PEAK_ALPHA = 0.6; // the flash overlay's PEAK alpha: the dot
//                              gets LIGHTER (the team color still shows
//                              through) — never a solid white disc
const DEATH_X_HALF = 7; // px — half-diagonal of a death marker
// The death X's outline (a dark halo under the team-colour stroke). The last-seen question mark
// takes the same outline and stroke width, so the question mark matches the dead marker.
const DEATH_OUTLINE = 'rgba(0,0,0,0.55)';
const DEATH_OUTLINE_W = 5; // px — the dark outline under the stroke
const DEATH_STROKE_W = 2.5; // px — the team-colour stroke
// The death X's visible colour run: its stroke plus the round caps at the two ends of the X.
const DEATH_X_VISIBLE = 2 * DEATH_X_HALF + DEATH_STROKE_W; // px
// The shared death-marker geometry (the death X and the last-seen question mark): exported so the
// renderer test pins the question mark to the X's size and outline.
export const DEATH_MARK = Object.freeze({
  half: DEATH_X_HALF,
  outline: DEATH_OUTLINE,
  outlineWidth: DEATH_OUTLINE_W,
  strokeWidth: DEATH_STROKE_W,
  visible: DEATH_X_VISIBLE,
});
// The question mark's ink reaches this far from its anchor on every side: the hook's top and the
// dot's bottom sit DEATH_X_HALF from the anchor, and the dark outline adds half its width. The
// canvas clips anything past its edge, so the anchor is pinned this far inside it.
const QUESTION_DOT_R = 0.5; // px — the dot's path radius; the stroke width fills it
const QUESTION_INK_HALF = DEATH_X_HALF + DEATH_OUTLINE_W / 2 + QUESTION_DOT_R;
// pinMarkInside(v, size) — the anchor coordinate v moved into [QUESTION_INK_HALF, size − QUESTION_INK_HALF],
// so the whole question mark is on the canvas. A position already inside is returned unchanged.
// The mark stays at the edge when its last-seen spot is off the canvas, so the dot is never cut.
export function pinMarkInside(v, size) {
  if (!(size > 2 * QUESTION_INK_HALF)) return size / 2;
  return Math.min(Math.max(v, QUESTION_INK_HALF), size - QUESTION_INK_HALF);
}

// Plant/defuse PROGRESS ring (drawPlayers, after the follow ring): a
// partial arc around the arming planter / defusing CT. The color names
// the ACTION, never the player's side: RED while planting, GREEN while
// defusing (the defuse green is the --stage-success tone).
const ACTION_RING_GAP = 4; // px — the progress ring: dot r + this (inside the follow ring's r+5)
const ACTION_RING_W = 3; // px — stroke width (round caps)
const ACTION_RING_PLANT = '#ff4d4d';
const BOMB_ICON_PX = 12; // px — the extracted C4 icon's screen size
const DOT_C4_ICON_PX = 10; // px — the carried-C4 badge on a player dot
const NADE_ICON_PX = 16; // px — the extracted utility icon's screen size
// Drop-layer marker sizes (drawDrops) — the same fixed-screen-size,
// aspect-preserving convention as BOMB_ICON_PX/NADE_ICON_PX: guns sit
// slightly under a nade so a cluster of dropped guns stays readable,
// and a dropped util IS a grenade icon (NADE_ICON_PX — the same art
// drawGrenades paints), never side-tinted.
const DROP_GUN_ICON_PX = 14;
const DROP_UTIL_ICON_PX = NADE_ICON_PX;
// DROP_KIT_ICON_PX — the dropped DEFUSE KIT's marker size: the drop
// family's gun size (a kit is a body-sized ground item, not a
// grenade), never the nade's. Its VISUAL language is the owner's kit
// rule — a plain white icon + the elevation indicator behind it, the
// same neutral treatment the dropped C4 gets MINUS its ring/pulse/dash
// (see drawDrops: the throbber stays C4's alone).
const DROP_KIT_ICON_PX = 14;
const DROP_AMMO_GAP = 11; // px — gun icon's bottom edge → the ammo baseline
const DROP_AMMO_ELEV = 5; // px — extra baseline drop when an elevation bar
//                            sits below the marker (the name-label's
//                            ELEV_NAME_DROP trick, same clearance rule)
// --- Radar layers (multi-floor packs — meta.layers) ---------------------------
// LAYER_GAP (geometry.js, the one layout rule): the image px between side-by-side layer panels.
// The camera space spans the combined extent, so the gutter scales with zoom like the panels do.
// --- Doors (the leaf's midline over its floor's panel) ------------------------
// Map furniture, not a gameplay layer: ONE plain solid black line per
// door along the leaf's long axis (doorLeafSegment — doors.js). No
// fill, no halo, no state colors: the ROTATION is the open/closed read
// (owner rule). A screen-constant 2 px line, so it reads at every zoom.
const DOOR_LINE = '#000';
// A damaged door (its model is not the one it was created with) strokes yellow. Its own literal:
// it is a state marker, not a team colour, so it does not follow --team-a and is not colourblind-swapped.
const DOOR_DAMAGED_LINE = '#e8b923';
const DOOR_LINE_W = 2; // px — the line itself
// --- Elevation indicators (T / ⊥ — CS2.md "Radar elevation indicators") -------
// Fixed CSS-px geometry: the marks never scale with zoom, so they stay
// legible at every camera level. Orientation is the SETTLED CS2 rule:
// entity ABOVE the level → ⊥ (bar at the bottom, stem up) drawn BELOW
// the marker; entity BELOW → T (bar on top, stem down) drawn ABOVE it —
// the flat bar reads as the LEVEL relative to the entity (the game's own
// .PI_Above y:8px / .PI_Below y:−8px placement), scaled up for our
// fixed-size dots.
// Geometry (user-defined 2026-11-08): the mark is drawn BY HAND on the
// canvas — the extracted Valve glyph (map_bomb_above/below) looked poor
// and the ⊥/T text glyphs are font-dependent — as two monoline strokes:
// a STEM from the entity's CENTER outward ELEV_IND_STEM px, terminated
// by the flat BAR. The caller paints this BEFORE the entity, so the dot
// covers the stem's first DOT_R px (a lower canvas level than the entity
// it belongs to). Size (user-tuned 2026-11-08): roughly HALF the first
// iteration — a 13 px bar on a 2 px monoline. Vertical extent halved the
// same day (ELEV_IND_STEM 27 → 13.5, user request): the ⊥ bar now lands
// ~cy+12.5..14.5 — tucked between the dot's edge (cy+9) and the name
// baseline (cy+r+13 ≈ cy+22), so the name text (painted after, over the
// stem in drawPlayers) would draw across the bar's top — drawPlayers now
// drops that label ELEV_NAME_DROP when a mark is drawn — and the T bar
// lands ~cy−14.5..−12.5, clear above the dot. The BAR WIDTH stays 13:
// only the stem (the up/down extent that distinguishes ⊥ from T) was
// halved.
const ELEV_IND_STEM = 13.5; // px — entity CENTER → the bar's centre line
//                        // (HALVED from 27 on 2026-11-08 — see above)
// A PLAYER's mark starts at its dot's edge, not at the fixed stem above: its bar sits this far
// past the dot radius (ELEV_IND_STEM − DOT_R at the standing radius, so 13.5 at r = 9 as before),
// and the bar stays clear of the dot as the dot grows with the zoom.
const ELEV_IND_DOT_GAP = ELEV_IND_STEM - DOT_R; // px — bar centre line past the dot's r
const ELEV_IND_BAR_W = 13; // px — the flat BAR's width (the "level" line)
const ELEV_IND_BAR_T = 2; // px — monoline weight: the bar's thickness AND
//                        // the stem's width (the dark halo is +2 on both)
const ELEV_NAME_DROP = 5; // px — drawPlayers drops the player name label
//                        // by this much ONLY when the slot's elevation
//                        // mark is drawn (either direction — the rule is
//                        // "a mark is present"). Derived from the ⊥ bar:
//                        // its body bottom is cy + ELEV_IND_STEM +
//                        // ELEV_IND_BAR_T/2 = cy+14.5 (the dark halo
//                        // reaches cy+15.5), while the 11 px label's top
//                        // ≈ baseline − 11 sits at cy+11 at the plain
//                        // baseline cy+r+13 (DOT_R 9 → cy+22); +5 moves
//                        // it to ≈ cy+16 — ~1.5 px of air below the bar
//                        // (and clear of the halo). No mark → no drop.
const ELEV_IND_TINT = '#d0d6e0'; // neutral light body (the game's #CCC) —
//                                // never a team color; the dark halo pass
//                                // gives it contrast on radar + light theme
// --- Kill feed (drawKillFeed — the top-right overlay) ------------------------
const KILL_FEED_INSET = 6; // px of padding inside an entry
const KILL_FEED_GAP = 12; // px of breathing room between EVERY pair of cells
//                        on a row (name ↔ glyph ↔ name). An image cell
//                        reserves its PAINTED width (KILL_FEED_ICON ·
//                        iconAspect + the 1 px halo drawIcon adds each
//                        side — iconAspect/drawIcon), so a wide sprite
//                        (AWP, aspect 3.4) gets the same 12 px margin on
//                        BOTH sides instead of punching through into the
//                        names; 8 px still read as the mark hugging the
//                        names, so the mark got its own beat on both sides
const KILL_FEED_ICON = 14; // px — a feed image's HEIGHT on a line (the
//                          weapon/indicator art); its width follows
//                          iconAspect, never a 1:1 squash
const KILL_FEED_R = 4; // px — entry corner radius (hudBox uses 6)
// KILL_FEED_FONT — the feed AND chat entry font: both overlays read
// identically (killFeedLayout's measure pass sets it, both paint passes
// set it again), so there is one spelling of the entry text style.
const KILL_FEED_FONT = '11px "Noto Sans Mono", monospace';
// The four scoped sniper rifles: the noscope indicator only applies to
// them. The game's noscope flag may already be gated this way, but the
// spec names exactly these four — belt and braces, one list here.
const NOSCOPE_WEAPONS = new Set(['AWP', 'SSG 08', 'SCAR-20', 'G3SG1']);
// --- Chat (drawChat — the bottom-left overlay) --------------------------------
// The chat REUSES the kill feed's entry geometry (LH/PITCH/EDGE/INSET/R):
// it must look exactly like the feed — same box height, pitch, inset,
// corner radius, dark fill and hairline border — only the anchoring
// differs (the stage's BOTTOM-left corner, the NEWEST message at the
// bottom, growing upward). Like the feed it has no message cap: the room
// alone sets the count (chatRowBudget, against the chat floor).
// message text draws SECONDARY_TEXT (the HUD's neutral secondary tone —
// the kill feed's fallback arrow already uses it on this same background)
const CHAT_MAX_W = 0.4; // share of cssW one entry may span before the
//                        message text is cut with an ellipsis

function teamColor(side) {
  if (side === 'ct') return sideTone().ct;
  if (side === 't') return sideTone().t;
  return OTHER_COLOR;
}

// sideTag — colorblind mode (cbMode) prefixes a feed name with its side ("CT " / "T ") so the
// side reads without hue. The tag is part of the cell text, so the measurement pass sizes it.
function sideTag(side, name) {
  if (!cbMode || (side !== 'ct' && side !== 't')) return name;
  return `${side === 'ct' ? 'CT' : 'T'} ${name}`;
}

// sideFromFlags — THE canonical per-frame side rule: the q16 side bits (flags
// bits 2-3: 1 = t, 2 = ct), '' for a frame whose bits are 0 (a dead player's frame,
// or an unassigned team). The frame carries no side then; the caller reads the
// STORED side of the round instead (createRenderer's sideAtFrame through
// lib/replay/sides.js), never a walk-back and never the roster's final side.
// Exported so Replay's player-card columns decode the SAME bits.
export function sideFromFlags(flagsByte) {
  const b = (flagsByte >> 2) & 3;
  return b === 1 ? 't' : b === 2 ? 'ct' : '';
}

// aliveCountsBySide — THE per-side alive tally behind the score box's
// flank counts. `entries` is one {alive, side} per slot at the playhead
// (side = sideAtFrame, the canonical rule). A dead slot, or one whose
// side resolves to neither 'ct' nor 't', counts for neither side: no
// side is ever guessed. Pure; exported for the headless test in
// src/lib/renderer.test.js.
export function aliveCountsBySide(entries) {
  const n = { ct: 0, t: 0 };
  for (const e of entries) {
    if (e && e.alive && (e.side === 'ct' || e.side === 't')) n[e.side] += 1;
  }
  return n;
}

function hasPos(l) {
  return l && Number.isFinite(l.x) && Number.isFinite(l.y);
}

// trailConnects — the pure continuity + speed rule drawTrails applies
// per segment: does the trail draw between frame f and f+1 of one slot?
// `ticks` is the store's tick array, `pos` that slot's interleaved
// Float32Array [x, y, z, yaw] per frame, `tickRate` the engine's ticks
// per second (REQUIRED — it converts the gap into seconds for the
// TRAIL_MIN_SPEED gate; there is deliberately no default, so a stale
// call can never draw un-gated trails: a missing/invalid rate fails
// closed). False breaks the polyline here (teleport / stalled sampling /
// movement slower than TRAIL_MIN_SPEED); the chain restarts at the next
// segment, so trails across a round reset or a death→respawn never
// connect — the first post-respawn segments start fresh at spawn — and
// history covered slow/walking (or standing still) contributes no trail
// at all. Pure, no side effects. Exported for the headless test in
// src/lib/renderer.test.js.
export function trailConnects(ticks, pos, f, tickRate) {
  if (f < 0 || f + 1 >= ticks.length) return false;
  const gap = ticks[f + 1] - ticks[f];
  if (gap <= 0 || gap > TRAIL_MAX_TICK_GAP) return false;
  if (!(tickRate > 0)) return false; // fail closed — never an ungated trail
  const b = f * 4;
  const pb = (f + 1) * 4;
  const dx = pos[b] - pos[pb];
  const dy = pos[b + 1] - pos[pb + 1];
  const step2 = dx * dx + dy * dy;
  // Speed gate (BOUNDARY IS ≥): horizontal speed over the segment is
  // step / (gap / tickRate), so drawing requires
  //   step ≥ TRAIL_MIN_SPEED · gap / tickRate
  // squared to stay sqrt-free: step2 ≥ (TRAIL_MIN_SPEED·gap/tickRate)².
  const minStep = (TRAIL_MIN_SPEED * gap) / tickRate;
  if (step2 < minStep * minStep) return false; // too slow — no trail here
  return step2 <= TRAIL_MAX_STEP2; // …and no streaking across a teleport
}

// smartMarginFor — the smart camera's SIZE-AWARE breathing room (pure;
// head-tested in renderer.test.js beside smartCamTarget's pins): derived
// from the canvas dimensions ALONE — the renderer never needs to know
// it is a dock.
// The fixed 56 px framed full-size stages perfectly but ate a
// proportionally huge slice of the mini-player dock's ~320×190 frame
// (56 px per side left only 78 of 190 px vertically — the radar sat
// needlessly zoomed out). Formula:
//   margin = clamp(SMART_MARGIN * shortSide / SMART_MARGIN_REF,
//                  SMART_MARGIN_MIN, SMART_MARGIN)
// — a linear scale over the canvas's SHORT side that converges to
// EXACTLY today's 56 px at the 480 px reference and above (full-size
// behavior is bit-identical — the existing large-size pins stay green),
// tightens below it (~22 px at the dock's 190 px short side, lifting
// the dock's vertical room from 78 to ≈146 px), and never drops under
// the 10 px floor. Stateless by construction: same canvas → same
// margin, wherever that canvas lives.
export function smartMarginFor(cssW, cssH) {
  const short = Math.max(1, Math.min(cssW, cssH));
  if (!Number.isFinite(short)) return SMART_MARGIN; // degenerate input → the full-size value
  return Math.max(
    SMART_MARGIN_MIN,
    Math.min(SMART_MARGIN, (SMART_MARGIN * short) / SMART_MARGIN_REF),
  );
}

// tintedIconPx(aspect, size, dpr) — the pixel size of a tinted icon's offscreen
// bitmap (pure; head-tested in renderer.test.js): size · dpr device px high and
// size · dpr · aspect wide, each rounded to a whole px and at least 1. dpr 1 is
// Math.round(size) × Math.round(size · aspect), the bitmap as it has always been.
export function tintedIconPx(aspect, size, dpr) {
  const density = dpr > 0 ? dpr : 1;
  return {
    w: Math.max(1, Math.round(size * density * aspect)),
    h: Math.max(1, Math.round(size * density)),
    density,
  };
}

// smartZoomCap(cssH, worldPerPx, fitScale) — the smart camera's largest on-screen
// scale (screen px per image px), a WORLD-space limit (pure; head-tested in
// renderer.test.js). A canvas cssH px high showing an image px that is
// worldPerPx world units wide spans cssH · worldPerPx / s world units of map
// height at scale s; the limit keeps that at least SMART_MIN_WORLD_H:
//   cap = cssH · worldPerPx / SMART_MIN_WORLD_H
// Bad input (non-finite or <= 0 height or scale) falls back to SMART_ZOOM_MAX.
// The result is never below the whole-map fit (fitScale) nor below SMART_ZOOM_MIN.
export function smartZoomCap(cssH, worldPerPx, fitScale) {
  const cap =
    Number.isFinite(cssH) && cssH > 0 && Number.isFinite(worldPerPx) && worldPerPx > 0
      ? (cssH * worldPerPx) / SMART_MIN_WORLD_H
      : SMART_ZOOM_MAX;
  const fit = Number.isFinite(fitScale) && fitScale > 0 ? fitScale : 0;
  return Math.max(SMART_ZOOM_MIN, fit, cap);
}

// hudLineCount(payload) — the score/timer HUD's line count, exactly the
// lines drawHUD stacks: the score line (when payload.score) and the round
// clock line (when payload.round, which always yields a line). 0 = no box.
export function hudLineCount(payload) {
  if (!payload) return 0;
  return (payload.score ? 1 : 0) + (payload.round ? 1 : 0);
}

// hudTopBandPx(lineCount, hudOn) — the CSS px the score/timer box covers
// from the stage's TOP edge: hudBox is drawn at y = HUD_PAD with height
// lineCount·HUD_LH + 2·HUD_PAD − 3 (hudBoxHeight), so its bottom edge is
// the value returned. Depends on the line count only, never the stage
// width (the box is centred, its width does not move the bottom). 0 when
// the HUD layer is off (hudOn false) or nothing is drawn.
export function hudTopBandPx(lineCount, hudOn) {
  if (!hudOn || !(lineCount > 0)) return 0;
  return HUD_PAD + lineCount * HUD_LH + HUD_PAD * 2 - 3;
}

// smartCamTarget — the smart camera's FIT algorithm (pure; head-tested
// in renderer.test.js). `box` is the entity bounding box in IMAGE px,
// cssW/cssH the canvas size, cfg { margin, minZoom, maxZoom, extW, extH,
// sideL, sideR }. sideL/sideR (CSS px, default 0) are the opaque bands
// the host paints over the stage's left and right edges (theater mode's
// floating player-card columns): the fit runs in the band between them
// and the view centres the framed box in that band, so nothing the camera
// frames sits under a card. Zero insets reproduce the plain fit exactly.
// cfg.topInset (CSS px, default 0) is the vertical twin: the opaque band the
// score/timer HUD paints from the top edge (hudTopBandPx). The fit runs
// below it and the centre moves so the framed box sits in [topInset, cssH].
// Returns the target camera state { cx, cy, s } where s is the ABSOLUTE
// scale (screen px per image px = cam.fit * cam.zoom): the box is padded
// by `margin` on every side (cfg override; the default is the
// size-aware smartMarginFor above) and scaled to fit the canvas
// (clamped to the smart zoom band), then the center is clamped so a
// view that FITS INSIDE the image extent never shows void outside it —
// a view wider than the image centers on the image instead (the
// entities are inside the image either way, so they stay on screen).
export function smartCamTarget(box, cssW, cssH, cfg = {}) {
  const margin = cfg.margin ?? smartMarginFor(cssW, cssH);
  const minS = cfg.minZoom ?? SMART_ZOOM_MIN;
  const maxS = cfg.maxZoom ?? SMART_ZOOM_MAX;
  const sideL = cfg.sideL ?? 0;
  const sideR = cfg.sideR ?? 0;
  const topIn = cfg.topInset ?? 0;
  const w = Math.max(1e-6, box.maxX - box.minX);
  const h = Math.max(1e-6, box.maxY - box.minY);
  const availW = Math.max(1, cssW - 2 * margin - sideL - sideR);
  const availH = Math.max(1, cssH - 2 * margin - topIn);
  const s = Math.min(maxS, Math.max(minS, Math.min(availW / w, availH / h)));
  let cx = (box.minX + box.maxX) / 2;
  let cy = (box.minY + box.maxY) / 2;
  // The screen maps sx = cssW/2 + (ix - cx) * s, so moving cx by
  // -(sideL - sideR) / (2s) puts the box centre at the middle of the band
  // the insets leave open (the centre of [sideL, cssW - sideR]).
  cx -= (sideL - sideR) / (2 * s);
  // The same for the HUD band: screen y = cssH/2 + (iy − cy)·s, so moving
  // cy by −topIn/(2s) puts the box centre at the middle of [topIn, cssH].
  cy -= topIn / (2 * s);
  const halfW = cssW / (2 * s);
  const halfH = cssH / (2 * s);
  if (Number.isFinite(cfg.extW)) {
    cx = 2 * halfW <= cfg.extW ? Math.min(Math.max(cx, halfW), cfg.extW - halfW) : cfg.extW / 2;
  }
  if (Number.isFinite(cfg.extH)) {
    cy = 2 * halfH <= cfg.extH ? Math.min(Math.max(cy, halfH), cfg.extH - halfH) : cfg.extH / 2;
  }
  return { cx, cy, s };
}

// radarDeviceRect — a radar panel's drawn rectangle in DEVICE pixels, as
// [left, top, right, bottom] integers. geo = { cssW, cssH, cx, cy, s, dpr }
// (s = the css scale, fit·zoom). Each edge is rounded ONCE from its exact
// position — css x = cssW/2 + (offsetX − cx)·s, css y = cssH/2 − cy·s, × dpr
// — and the size is the rounded far edge minus the rounded near edge. Two
// panels that share a world edge therefore get the SAME rounded device edge:
// no gap, no overlap, at every scale and fraction (the layered pack's
// seams). The top edge is common to every panel (the radar layers share one
// row), so it rounds identically for all of them.
// round = false (the export's probe knob roundRect, renderer.js createRenderer
// radarRound) returns the unrounded device edges: the sub-pixel control.
export function radarDeviceRect(p, { cssW, cssH, cx, cy, s, dpr, round = true }) {
  const q = round ? Math.round : (v) => v;
  const y = cssH / 2 - cy * s;
  const l = q((cssW / 2 + (p.offsetX - cx) * s) * dpr);
  const r = q((cssW / 2 + (p.offsetX + p.width - cx) * s) * dpr);
  const t = q(y * dpr);
  const b = q((y + p.height * s) * dpr);
  return [l, t, r, b];
}

// easeValue — one exponential-approach step toward target: the smoothing
// that keeps smart pan/zoom from ever snapping (the caller clamps dt).
export function easeValue(cur, target, dt, tau) {
  if (!(dt > 0) || !(tau > 0)) return cur;
  const k = 1 - Math.exp(-dt / tau);
  return cur + (target - cur) * k;
}

// camErrPx — the camera's error against a target, in device px: { pos, zoom }.
// pos = max(|dcx|, |dcy|) at the target's screen scale × dpr; zoom =
// |dlog scale| × the canvas half-diagonal in device px (edge displacement).
// geo = { cssW, cssH, dpr }.
export function camErrPx(cur, target, geo) {
  const dpr = geo.dpr > 0 ? geo.dpr : 1;
  const halfDiagDev = (Math.hypot(geo.cssW, geo.cssH) / 2) * dpr;
  const pos = Math.max(Math.abs(cur.cx - target.cx), Math.abs(cur.cy - target.cy)) * target.s * dpr;
  const zoom =
    Math.abs(Math.log(Math.max(cur.s, 1e-9)) - Math.log(Math.max(target.s, 1e-9))) * halfDiagDev;
  return { pos, zoom };
}

// camConverged — is the camera settled at its target, i.e. within the STOP
// band on both position and zoom? The convergence flag the renderer keeps.
export function camConverged(cur, target, geo) {
  const e = camErrPx(cur, target, geo);
  return e.pos <= SMART_STOP_POS_PX && e.zoom <= SMART_STOP_ZOOM_PX;
}

// flightSplits — where a grenade THROW→DETONATE flight changes radar
// LAYERS, as [{t0, t1, layer}] spans over the flight parameter t ∈ [0,1]
// (t0/t1 inclusive ends, ascending; spans tile the whole flight). A nade
// CAN cross floors — a player at Nuke's bottom ramp throws to top ramp —
// and one dashed line drawn panel-to-panel would cross the gutter and lie
// about where the nade is, so the renderer draws ONE segment per span,
// each on the floor it belongs to (a same-floor flight is a single span
// = exactly the old one-segment line).
//
// The math: z interpolates linearly (the same zFlight the flight icon
// rides) and the bands are intervals, so the layer can only change at a
// band edge — solve z(t)=edge for every panel edge, keep the interior
// solutions, then merge consecutive spans whose midpoint-evaluated layer
// agrees. A release exactly ON an edge is an instant crossing: the
// origin dot keeps the entity's own layer (its z), the flight spans start
// on the side the flight travels to. Unknown z on either end → ONE span
// on the known end's layer (default when both are unknown) — the same
// rule the flight icon uses, never a guessed split. Pure — node-tested.
export function flightSplits(z0, z1, panels) {
  const list = Array.isArray(panels) && panels.length ? panels : [null];
  const both = Number.isFinite(z0) && Number.isFinite(z1);
  if (!both) {
    const layer = layerIndexForZ(Number.isFinite(z0) ? z0 : z1, list);
    return [{ t0: 0, t1: 1, layer }];
  }
  const bounds = [0];
  if (z0 !== z1) {
    for (const p of list) {
      if (!p) continue;
      for (const edge of [p.zMin, p.zMax]) {
        if (!Number.isFinite(edge)) continue;
        const t = (edge - z0) / (z1 - z0);
        if (t > 0 && t < 1) bounds.push(t);
      }
    }
    bounds.sort((a, b) => a - b);
  }
  bounds.push(1);
  const spans = [];
  let start = 0;
  let startLayer = layerIndexForZ(z0, list); // the throw's own layer — the dot's panel
  for (let i = 0; i < bounds.length - 1; i++) {
    const tm = (bounds[i] + bounds[i + 1]) / 2;
    const layer = layerIndexForZ(z0 + (z1 - z0) * tm, list);
    if (layer !== startLayer) {
      spans.push({ t0: bounds[start], t1: bounds[i], layer: startLayer });
      start = i;
      startLayer = layer;
    }
  }
  spans.push({ t0: bounds[start], t1: bounds[bounds.length - 1], layer: startLayer });
  return spans;
}

// rowEntity — the projectile entity id a grenade row carries (extract
// stamps it into detail_json for grenade_throw / grenade / grenade_bounce
// rows; the view hydrates it onto the row as `entity`). 0 = unknown —
// never a guess. Pure.
function rowEntity(r) {
  const e = Number(r && r.entity);
  return Number.isFinite(e) && e > 0 ? e : 0;
}

// joinBounceVerts — THE throw → bounces → detonation vertex join for one
// flight (pure; setLandmarks calls it once per paired throw). Returns the
// vertex list [throw, bounce₁…bounceₙ, det] in tick order — drawGrenades
// then walks it segment by segment (per-segment constant speed, one
// flightSplits pass per segment).
//
// JOIN RULE, in order:
//  1. ENTITY (preferred): the projectile entity id all three row kinds
//     carry in detail_json (extract's grenadeThrown / grenadeBlast /
//     grenadeBounced — the SAME id on every side, measured 979/979 on
//     golden). A bounce joins only when BOTH sides carry an id and they
//     AGREE — a mismatch is a different projectile and never joins.
//  2. FALLBACK (entity missing on either side): the EXISTING pairing
//     rule — same round + same weapon (sameUtilityWeapon — Molotov ≡
//     Incendiary) inside the [throw, det] tick window. Bounce rows carry
//     NO thrower (extract stores none — agg.grenadeBounced stamps no
//     attacker), so the thrower half of that rule is unavailable by
//     construction; the same-round window is what keeps the fallback
//     from wandering (never guess wildly — same-round only).
// Rows outside the window or in another round never join. `to` may be
// null (an unpaired throw) — the list then ends at the last bounce and
// the draw side still draws no flight (its `to` gate), exactly as
// before. Pure — unit-tested by src/lib/renderer.test.js.
export function joinBounceVerts(from, to, bounces) {
  if (!from || !Number.isFinite(from.tick)) return [];
  const verts = [from];
  const chain = rowEntity(from) || rowEntity(to);
  const round = Number.isFinite(from.round) ? from.round : null;
  const hi = to && Number.isFinite(to.tick) ? to.tick : Infinity;
  const cands = [];
  for (const b of bounces || []) {
    if (!b || !Number.isFinite(b.tick)) continue;
    if (b.tick < from.tick || b.tick > hi) continue;
    if (round != null && Number.isFinite(b.round) && b.round !== round) continue;
    cands.push(b);
  }
  cands.sort((a, b) => a.tick - b.tick);
  for (const b of cands) {
    const e = rowEntity(b);
    if (chain > 0 && e > 0) {
      if (e !== chain) continue; // another projectile's bounce
    } else if (!sameUtilityWeapon(from.weapon, b.weapon)) {
      continue; // the fallback rule (see above)
    }
    verts.push(b);
  }
  if (to) verts.push(to);
  return verts;
}

// trackVerts — the TRUE flight path for one paired throw when the demo's
// per-tick projectile samples exist (world.js loadGrenadeTracks → the
// sidecar tracks.json, extracted per frame in internal/extract/
// grenadepath.go). Returns the vertex list [throw, sample…, det] in tick
// order, or NULL when no usable track exists — the caller then falls back
// to joinBounceVerts' stored-endpoint chord (the track stream is missing,
// or a projectile the sampler never saw: the chord is what the replay
// draws, never an error and never a guessed path).
//
// Samples strictly INSIDE the [throw, det] window join: the throw row's
// own origin opens the path (it IS the stored throw position) and the
// paired detonation/landing closes it — the window is also what keeps a
// RECYCLED entity id's later flight (the demo recycles indices across
// rounds) out of this one: a projectile's id is live only while it flies,
// so every sample inside the window belongs to this flight. The samples
// carry real z, so each hop feeds flightSplits the true floor-crossing
// answer instead of the chord's straight-line guess. Pure — unit-tested
// by src/lib/renderer.test.js.
export function trackVerts(from, to, tracks) {
  if (!tracks || !from || !to) return null;
  if (!Number.isFinite(from.tick) || !Number.isFinite(to.tick) || to.tick <= from.tick) return null;
  const fromId = rowEntity(from);
  const toId = rowEntity(to);
  // A throw and a detonation carrying DIFFERENT projectile ids were
  // mispaired (the same rule as joinBounceVerts' bounce filter): the
  // track would be one projectile's path closed at another's position —
  // never join it.
  if (fromId && toId && fromId !== toId) return null;
  const id = fromId || toId;
  if (!id) return null;
  const samples = tracks.get(id);
  if (!samples || samples.length < 2) return null;
  const verts = [from];
  let interior = 0;
  for (const p of samples) {
    if (!(p.tick > from.tick) || !(p.tick < to.tick)) continue;
    verts.push(p);
    interior++;
  }
  if (!interior) return null; // nothing observed inside the flight → the chord
  verts.push(to);
  return verts;
}

// flightPointAt — the flight icon's world position at `tick` over a
// vertex list (pure; the renderer draws the icon here and the tests pin
// the geometry through it). The segment CONTAINING the playhead is
// interpolated at a PER-SEGMENT constant speed (progress is pure tick
// math inside that segment), so the icon arrives EXACTLY at each
// recorded bounce tick — the bounce sound and the icon land together. A
// segment whose ends share a tick (or has no usable end) snaps to its
// START vertex — a division by zero never happens and nothing is
// invented. Past the last vertex the point HOLDS at that vertex: after
// the last bounce the path to the detonation has ≈0 length, so the icon
// rests until the detonation pops. Returns {x, y, z} or null (no usable
// vertex — the caller falls back to the origin dot).
export function flightPointAt(verts, tick) {
  if (!Array.isArray(verts) || !verts.length || !Number.isFinite(tick)) return null;
  let i = 0;
  for (let k = 0; k + 1 < verts.length; k++) {
    const a = verts[k];
    if (a && Number.isFinite(a.tick) && tick >= a.tick) i = k;
  }
  const v0 = verts[i];
  if (!v0 || !Number.isFinite(v0.x) || !Number.isFinite(v0.y)) return null;
  const v1 = verts[i + 1];
  const usable =
    v1 &&
    Number.isFinite(v1.x) &&
    Number.isFinite(v1.y) &&
    Number.isFinite(v0.tick) &&
    Number.isFinite(v1.tick) &&
    v1.tick > v0.tick;
  if (!usable) return { x: v0.x, y: v0.y, z: v0.z }; // hold at the vertex
  const p = Math.max(0, Math.min(1, (tick - v0.tick) / (v1.tick - v0.tick)));
  const z =
    Number.isFinite(v0.z) && Number.isFinite(v1.z)
      ? v0.z + (v1.z - v0.z) * p
      : Number.isFinite(v0.z)
        ? v0.z
        : v1.z; // unknown z on one end keeps the known one (never a guess)
  return { x: v0.x + (v1.x - v0.x) * p, y: v0.y + (v1.y - v0.y) * p, z };
}

// chevronPath — the view-direction CHEVRON (spec 27): an open ">" of
// two arms meeting at the apex pointing along `angleRad` (screen
// radians — the engine yaw convention, -yaw), from the dot's center
// outward — NO shaft, unlike the old filled arrowPath it replaces.
// `size` is the apex distance from (cx, cy) in SCREEN px (callers scale
// it with the dot radius so it stays legible at any camera zoom).
// Returns 3 [x, y] points, apex in the middle: arm-end-left → APEX →
// arm-end-right — stroked (never filled) by drawPlayers. Pure — head-
// tested in src/lib/renderer.test.js; drawn by drawPlayers.
// `out` (optional) is a 3-slot point array to fill instead of allocating
// one per dot per frame (drawPlayers' chevScratch); omit it for an owned
// value — the pre-scratch contract every test uses.
export function chevronPath(cx, cy, angleRad, size, out) {
  const s = Math.max(0, Number(size) || 0);
  const back = s * 0.4; // how far the arm ends sit back from the apex
  const spread = s * 0.5; // their perpendicular half-spread
  const cos = Math.cos(angleRad);
  const sin = Math.sin(angleRad);
  const pts = out && out.length >= 3 ? out : [[0, 0], [0, 0], [0, 0]];
  // The three local-frame points (arm-end-left, APEX, arm-end-right:
  // +x along the look direction, +y to its right) written straight into
  // `pts` — no intermediate arrays, so the hot path allocates nothing.
  let lx = s - back;
  let ly = -spread;
  pts[0][0] = cx + lx * cos - ly * sin;
  pts[0][1] = cy + lx * sin + ly * cos;
  lx = s;
  ly = 0;
  pts[1][0] = cx + lx * cos - ly * sin;
  pts[1][1] = cy + lx * sin + ly * cos;
  lx = s - back;
  ly = spread;
  pts[2][0] = cx + lx * cos - ly * sin;
  pts[2][1] = cy + lx * sin + ly * cos;
  return pts;
}

// crossPath — a death marker's X (spec 28): two segments of half-length
// `half` (screen px) crossing at (cx, cy), drawn in the victim's team
// color by drawDeaths. Pure — head-tested in src/lib/renderer.test.js.
export function crossPath(cx, cy, half) {
  const h = Math.max(0, Number(half) || 0);
  return [
    [cx - h, cy - h, cx + h, cy + h],
    [cx - h, cy + h, cx + h, cy - h],
  ];
}

// muzzleRays — the tracer geometry: `count` short radial ticks fanned
// ±`spreadRad` around the look direction, each from `inner` to `outer`
// screen px out from the ORIGIN point (outer > inner; a degenerate size
// yields no rays). Returns count [x1, y1, x2, y2] segments. Pure —
// head-tested in src/lib/renderer.test.js; the bullet tracer builds its
// PATH with count=1, spread=0 — from the fire position out
// r+MUZZLE_REACH along the shot's yaw (drawBulletTracers) — and the
// traveling dash (strokeTracer) rides that path.
export function muzzleRays(cx, cy, angleRad, inner, outer, count = 5, spreadRad = 0.7) {
  const n = Math.max(0, Math.floor(count));
  const out = [];
  if (!(outer > inner) || n === 0) return out;
  for (let i = 0; i < n; i++) {
    const t = n === 1 ? 0.5 : i / (n - 1);
    const a = angleRad + (t * 2 - 1) * spreadRad;
    const ca = Math.cos(a);
    const sa = Math.sin(a);
    out.push([cx + inner * ca, cy + inner * sa, cx + outer * ca, cy + outer * sa]);
  }
  return out;
}

// unionArcs — the SILHOUETTE of a set of screen-space discs: every arc
// of every circle's circumference that is NOT inside another circle,
// i.e. exactly the boundary of the discs' union (outer contour and any
// hole contour alike — an arc borders empty space on one side, so it is
// on the silhouette no matter which contour it belongs to). Used by the
// fire cell draw: the discs are all filled on ONE path (the union, one
// flat alpha — never per-cell fills, which stacked into a solid-red
// blob), and these arcs are the ONLY things stroked, so the outline
// traces the blob's edge with NO interior arc ever showing through
// (stroking the shared path itself would paint every circle's full
// circumference inside the blob).
//
// Input: [{x, y, r}] in one space (the fire draw passes SCREEN px).
// Returns {i, x, y, r, a0, a1} per surviving arc — `i` is the disc's
// index, angles in radians with a1 > a0 (a full 0..2π circle when the
// disc has no neighbour covering any of it). Pure, no canvas, no state
// — head-tested in src/lib/renderer.test.js (geometry pins + cost).
//
// Method: for each disc, the part of its circumference covered by
// neighbour j is the angular span whose points satisfy |X(θ) − p_j| <
// r_j — a single contiguous span [α − φ, α + φ] (α = direction to p_j,
// φ from the law of cosines; only for circles that properly INTERSECT —
// disjoint and one-inside-the-other cases cover nothing, and a disc
// fully inside another is dropped whole). Subtract the merged covered
// spans from [0, 2π); what remains is that disc's silhouette arc. Cost
// is O(n²) trig — n ≤ ~16 burning cells (CS2.md inferno), a few
// microseconds a frame; no offscreen pass, no raster contour trace.
export function unionArcs(discs) {
  const TAU = Math.PI * 2;
  const out = [];
  const n = discs ? discs.length : 0;
  for (let i = 0; i < n; i++) {
    const a = discs[i];
    if (!a || !(a.r > 0) || !Number.isFinite(a.x) || !Number.isFinite(a.y)) continue;
    const cut = [];
    let hidden = false;
    for (let j = 0; j < n && !hidden; j++) {
      if (j === i) continue;
      const b = discs[j];
      if (!b || !(b.r > 0)) continue;
      const dx = b.x - a.x;
      const dy = b.y - a.y;
      const d = Math.hypot(dx, dy);
      // coincident centres: a's rim is interior iff b's disc covers it —
      // a strictly fatter twin always, an EQUAL twin only the lower-index
      // one claims, so a set of identical coincident discs still leaves
      // exactly ONE silhouette (never none — that would outline nothing).
      if (d === 0) {
        if (b.r > a.r || (b.r === a.r && j < i)) hidden = true;
        continue;
      }
      if (d + a.r <= b.r) {
        hidden = true; // a sits entirely inside b — no silhouette of its own
        break;
      }
      if (d >= a.r + b.r) continue; // disjoint — covers nothing
      if (d + b.r <= a.r) continue; // b inside a — b's disc can't touch a's rim
      // proper intersection: the span of a's rim facing b
      let cos = (d * d + a.r * a.r - b.r * b.r) / (2 * d * a.r);
      if (cos < -1) cos = -1;
      else if (cos > 1) cos = 1;
      const phi = Math.acos(cos);
      const alpha = Math.atan2(dy, dx);
      const norm = (t) => ((t % TAU) + TAU) % TAU;
      const s = norm(alpha - phi);
      const e = norm(alpha + phi);
      if (s <= e) cut.push([s, e]);
      else {
        cut.push([s, TAU]);
        cut.push([0, e]);
      }
    }
    if (hidden) continue;
    if (!cut.length) {
      out.push({ i, x: a.x, y: a.y, r: a.r, a0: 0, a1: TAU });
      continue;
    }
    cut.sort((p, q) => p[0] - q[0]);
    const merged = [];
    for (const iv of cut) {
      const last = merged[merged.length - 1];
      if (last && iv[0] <= last[1]) {
        if (iv[1] > last[1]) last[1] = iv[1];
      } else merged.push([iv[0], iv[1]]);
    }
    let cursor = 0;
    for (const iv of merged) {
      if (iv[0] > cursor + 1e-9) out.push({ i, x: a.x, y: a.y, r: a.r, a0: cursor, a1: iv[0] });
      if (iv[1] > cursor) cursor = iv[1];
    }
    if (cursor < TAU - 1e-9) out.push({ i, x: a.x, y: a.y, r: a.r, a0: cursor, a1: TAU });
  }
  return out;
}

// windowAlpha — THE tick-window envelope for the map's momentary
// effects (e.g. the damage flash): 1 at the event's tick, linear
// decay to 0 at `durS` seconds of DEMO time, 0 outside the window
// (before the event — a scrub past it — and after it). Pure, tick-only:
// seek-correct by construction and self-clearing (nothing to reset).
// `tickRate <= 0` or a non-finite start yields 0 (never a stuck flash).
export function windowAlpha(tick, startTick, tickRate, durS) {
  if (!Number.isFinite(tick) || !Number.isFinite(startTick)) return 0;
  if (!(tickRate > 0) || !(durS > 0)) return 0;
  const age = (tick - startTick) / tickRate;
  if (age < 0 || age >= durS) return 0;
  return 1 - age / durS;
}

// blindAlpha — THE flash-overlay envelope for a blinded player's dot:
// the overlay reaches BLIND_PEAK_ALPHA (0.6 — the dot gets LIGHTER, the
// team color still reads through, never a solid white disc) and HOLDS
// there for the first BLIND_SOLID_FRACTION of the blind's `ms` window,
// then fades linearly back to the normal color until the window closes.
// Pure and tick-derived exactly like windowAlpha — seek-correct in both
// directions (scrubbing backwards into the window re-renders the same
// overlay, nothing is sticky). Returns an alpha in
// [0, BLIND_PEAK_ALPHA]; `tickRate <= 0`, a non-finite start or a
// non-positive ms → 0.
export function blindAlpha(tick, startTick, tickRate, ms) {
  if (!Number.isFinite(tick) || !Number.isFinite(startTick)) return 0;
  if (!(tickRate > 0) || !(ms > 0)) return 0;
  const ageMs = ((tick - startTick) / tickRate) * 1000;
  if (ageMs < 0 || ageMs >= ms) return 0;
  const k = ageMs / ms;
  if (k <= BLIND_SOLID_FRACTION) return BLIND_PEAK_ALPHA;
  return BLIND_PEAK_ALPHA * (1 - (k - BLIND_SOLID_FRACTION) / (1 - BLIND_SOLID_FRACTION));
}

// playerDotRadius — the player dot's radius in css px: DOT_R, or half the
// PLAYER_DIAMETER_U player width at this zoom when that is larger.
// screenPerUnit is css px per world unit at the entity's panel (cam.fit ·
// cam.zoom / that panel's transform scale). Missing or unusable input
// (no pack, non-finite scale) keeps DOT_R. Pure — head-tested in
// src/lib/renderer.test.js.
export function playerDotRadius(screenPerUnit, dotR = DOT_R) {
  if (!Number.isFinite(screenPerUnit) || !(screenPerUnit > 0)) return dotR;
  return Math.max(dotR, (PLAYER_DIAMETER_U / 2) * screenPerUnit);
}

// voiceBloom — THE talking indicator: a WHITE bloom expanding outward
// FROM THE DOT'S CENTER and fading, looping for as long as the player
// speaks — the flashbang-detonation style (drawGrenades' expanding
// stroked ring + fading core) anchored at the dot. Pure tick math, like
// the voicePulseAlpha sine it replaces: phase = ((tick/tr) mod P)/P, so
// a scrub lands on the same expansion and nothing depends on wall-clock
// time. Returns { k, radius, alpha } — k the loop progress in [0, 1)
// (the caller shrinks the stroke with it), radius in screen px growing
// VOICE_BLOOM_MIN_R → dotR + VOICE_BLOOM_MAX_R, alpha fading
// VOICE_BLOOM_MAX_A → 0 — or null on bad input (a broken clock never
// draws). Pure — head-tested in src/lib/renderer.test.js; drawn by
// drawPlayers BENEATH the dot (it paints the bloom first, before the
// chevron/fill/rim — the dot sits on top of its bloom).
export function voiceBloom(tick, tickRate, dotR) {
  if (!Number.isFinite(tick) || !(tickRate > 0)) return null;
  if (!Number.isFinite(dotR) || !(dotR > 0)) return null;
  const period = VOICE_BLOOM_PERIOD_S;
  const secs = tick / tickRate;
  const raw = secs % period; // in (-P, P)
  const phase = raw < 0 ? raw + period : raw; // in [0, P)
  const k = phase / period;
  return {
    k,
    radius: VOICE_BLOOM_MIN_R + k * (dotR + VOICE_BLOOM_MAX_R - VOICE_BLOOM_MIN_R),
    alpha: VOICE_BLOOM_MAX_A * (1 - k),
  };
}

// shotBloom — the EVENT-ANCHORED twin of voiceBloom (exported next to
// it on purpose): the SAME white-bloom recipe — identical
// VOICE_BLOOM_* constants, identical { k, radius, alpha } shape — but
// the phase runs from an EVENT tick (age = (tick − shotTick)/tr) instead
// of the clock-global loop, and it is SINGLE-CYCLE: one bloom per sound,
// returning null before the shot and once VOICE_BLOOM_PERIOD_S of demo
// time has passed (nothing loops after the sound, nothing is sticky
// across a scrub — a scrub into the window re-renders the same phase).
// `anchorR` is the anchor's radius (the dot's r for a player, half the
// decoy icon for a fake gunshot — the decoy plan draws these). Pure —
// head-tested in src/lib/renderer.test.js; drawn by drawGrenades.
export function shotBloom(tick, startTick, tickRate, anchorR) {
  if (!Number.isFinite(tick) || !Number.isFinite(startTick) || !(tickRate > 0)) return null;
  if (!Number.isFinite(anchorR) || !(anchorR > 0)) return null;
  const age = tick - startTick;
  if (age < 0) return null; // before the sound — nothing to bloom
  const period = VOICE_BLOOM_PERIOD_S;
  const secs = age / tickRate;
  if (secs >= period) return null; // the one cycle is over
  const k = secs / period;
  return {
    k,
    radius: VOICE_BLOOM_MIN_R + k * (anchorR + VOICE_BLOOM_MAX_R - VOICE_BLOOM_MIN_R),
    alpha: VOICE_BLOOM_MAX_A * (1 - k),
  };
}

// heRingRadius — the HE blast ring's radius in css px at loop progress k
// (age / its duration, in [0, 1]). It grows from the old 4 px start to the
// blast's own size on screen: the larger of the old 24 px maximum and
// reachU world units at this zoom (screenPerUnit: css px per world unit at
// the blast's panel, the playerDotRadius basis). So the ring never shrinks
// below today's size, and zoomed in it reaches the real reach. reachU is the
// extracted HE blast reach (game_settings weapon_hegrenade.m_flRange); the
// caller draws no HE circle when it is unknown. A null or non-positive
// screenPerUnit keeps the fixed 24 px (no pack transform). Pure — head-tested
// in src/lib/replay/renderer.test.js.
export const HE_RING_START_PX = 4;
export const HE_RING_MIN_MAX_PX = 24;
export function heRingRadius(k, screenPerUnit, reachU) {
  const kk = Math.max(0, Math.min(1, Number.isFinite(k) ? k : 0));
  const reachPx =
    Number.isFinite(screenPerUnit) && screenPerUnit > 0 && Number.isFinite(reachU) && reachU > 0
      ? reachU * screenPerUnit
      : 0;
  const maxPx = Math.max(HE_RING_MIN_MAX_PX, reachPx);
  return HE_RING_START_PX + kk * (maxPx - HE_RING_START_PX);
}

// Tracers come from bullets.js's pre-derived rows, which are seek-correct by
// construction (nothing to re-seed across a scrub). Shot derivation and its
// continuity rules are pinned by src/lib/bullets.test.js.

// killEndTick — the death-marker lifetime (spec 28): an X drawn for a kill
// in round N stays while the playhead is inside round N and clears at the
// NEXT round's first round_start after the kill (a pure function of tick,
// so scrubbing backwards shows it again). The round's win is an event
// inside the round, not its end, so a kill after the win stays until the
// next freeze time begins. The last round of a match has no following
// start: no cut, the X runs to the last tick. Pure — head-tested in
// src/lib/renderer.test.js; drawn by drawDeaths.
export function killEndTick(row, rounds) {
  if (!row || !Number.isFinite(row.tick)) return 0;
  return roundCutTick(row, rounds) ?? Infinity;
}

// --- Top-box HUD layout (pure) -----------------------------------------------
//
// The top-center box's SCORE line is laid out around the SCORE segment,
// not around the block: with unequal team names the old block centering
// pushed '‹ct› – ‹t›' off the box's center. The score segment sits
// dead-center of the box, the longer-name side defines the box's extent
// on its side, and the shorter side absorbs the slack as padding — the
// names stay ADJACENT to the score (never stretched apart). Pure with
// injected widths — the test harness's measureText is a flat 40 px, so
// the unequal-name case is pinned here (renderer.test.js). The clock
// line keeps the plain block centering (hudBox's default).

// scoreLineWidth — the score line's CONTENT width for the box: twice the
// longer name (both sides must reach from the centered score to the box
// edge with the shorter side padding) plus the score segment. Equal to
// the plain sum only when the names match; wider otherwise, which is the
// point — the box grows toward the longer name instead of letting the
// score drift.
export function scoreLineWidth(leftW, scoreW, rightW) {
  return 2 * Math.max(leftW, rightW) + scoreW;
}

// scoreLineLayout — the score line's segment x positions in a box whose
// center is at boxCenterX: the score starts at center − scoreW/2 (its
// midpoint lands exactly on the center) and each name hugs the score.
export function scoreLineLayout(leftW, scoreW, rightW, boxCenterX) {
  const scoreX = boxCenterX - scoreW / 2;
  return { leftX: scoreX - leftW, scoreX, rightX: scoreX + scoreW };
}

// ellipsize — THE string cut rule: trim `text` to at most `maxW` pixels
// (measured by `measure`), appending '…' when anything was cut, one
// measurement per candidate. Two callers share it: drawChat's message
// body (with its ': ' head — the cut never widens the entry past
// CHAT_MAX_W) and drawHUD's team names (C1 — the score box's gap clamp
// above). Returns '' when not even the ellipsis fits, so no caller can
// paint past its budget; the degenerate tail is the one behavior the
// chat's inline loop shared differently (it kept ': …' over budget) —
// nothing that wide is reachable at any supported stage width.
function ellipsize(text, maxW, measure) {
  if (!(maxW > 0)) return '';
  if (measure(text) <= maxW) return text;
  for (let k = text.length - 1; k >= 0; k--) {
    const out = text.slice(0, k) + '…';
    if (measure(out) <= maxW) return out;
  }
  return '';
}

// hudTeamNames — the setHud teamNames PAIRING (exported for tests; the
// only caller is Replay's hudFor — the dom harness stubs setHud and never
// reaches it). getTeamNames returns the teams keyed by their FINAL side
// (the extract's end-of-demo snapshot; teams.name is keyed by final side
// — see lib/teams.js), but the HUD colors its slots by the side each team
// is on AT THE PLAYHEAD, which flips at halftime. Given the two card
// columns' current sides (Replay's columnSideAt at uiFrame: the left
// column is the team that FINISHED ct), return {ct, t} with the team
// currently on CT in the ct slot — so the renderer's per-slot CT/T colors
// are trivially correct. Unknown sides ('') keep the stored pairing: no
// side information, no guessed swap. Empty names stay empty (drawHUD
// falls back to the bare CT / T).
export function hudTeamNames(names, leftSide, rightSide) {
  const left = (names && names.ct) || '';
  const right = (names && names.t) || '';
  // the finished-ct team is on T now when its own column says so, or when
  // only the OTHER column carries a side (two teams: right ct ⇒ left t)
  const leftOnT = leftSide === 't' || rightSide === 'ct';
  return leftOnT ? { ct: right, t: left } : { ct: left, t: right };
}

// inkOn — the count's ink on a '#rrggbb' fill: near-black on a light
// fill, white on a dark one (relative luminance, WCAG-style threshold).
export function inkOn(hex) {
  const n = parseInt(String(hex).slice(1), 16);
  const lin = (c) => {
    const v = c / 255;
    return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  };
  const L = 0.2126 * lin((n >> 16) & 255) + 0.7152 * lin((n >> 8) & 255) + 0.0722 * lin(n & 255);
  return L > 0.35 ? '#0e1116' : '#ffffff';
}

// hudTeamSlots — which TEAM each HUD slot holds at the playhead, by team identity: 'a' is the
// team that finished on CT (team-a), 'b' the one that finished on T (team-b). Same pairing as
// hudTeamNames (the left column is the team that finished CT), so a slot's name and its team
// colour always belong to the same team. The HUD colours the names by this, never by the side.
export function hudTeamSlots(leftSide, rightSide) {
  const leftOnT = leftSide === 't' || rightSide === 'ct';
  const ct = leftOnT ? 'b' : 'a';
  return { ct, t: ct === 'a' ? 'b' : 'a' };
}

// hudSideOfTeam — the side ('ct' | 't') a team holds at the playhead, read from hudTeamSlots'
// map. The score line's LEFT block is always team 'a' (the left card column) and its RIGHT block
// always team 'b', so the score line, the flanks and the name colours are keyed by the team and
// look its side up here; they never follow the side's screen slot, so nothing swaps at halftime.
export function hudSideOfTeam(slots, team) {
  const s = slots || { ct: 'a', t: 'b' };
  return s.ct === team ? 'ct' : 't';
}

// tileParamsForRect(p, rect, bw, bh, holder) — the tileView input (radartiles.js
// view in backing px, radarsurface.js) of a tile panel p drawn at the device rect
// [l, t, r, b] in a backing store bw x bh. p = { width, height, scale } is the layer's
// image size and world units per image px: the tile frame is the layer's own image
// space, so the rect's scale is the frame's device px per image px.
export function tileParamsForRect(p, [l, t, r, b], bw, bh, holder) {
  return {
    kx: (r - l) / p.width,
    ky: (b - t) / p.height,
    dx: l,
    dy: t,
    bw,
    bh,
    W: p.width,
    H: p.height,
    scale: p.scale,
    holder,
  };
}

// fitTileParams(packTf, cssW, cssH, dpr, holder) — the tile views of every layer at the
// FIT camera (the whole map on the canvas, centred: what fit() sets), one per layer of
// packTf in order: { id, params } with params a tileView input (tileParamsForRect). The
// layer layout is buildPanels' (side by side, LAYER_GAP apart). The shared way for the
// pack stage to know which tiles the first view shows, before any renderer exists.
export function fitTileParams(packTf, cssW, cssH, dpr, holder) {
  const lay = panelLayout(packTf);
  const layers = lay.panels.map((p) => ({ id: p.id, offsetX: p.offsetX, width: p.width, height: p.height, scale: p.tf.scale }));
  const extW = lay.extW;
  const extH = lay.extH;
  const fit = Math.min(cssW / extW, cssH / extH);
  const s = Number.isFinite(fit) && fit > 0 ? fit : 1;
  const cx = extW / 2;
  const cy = extH / 2;
  const bw = Math.max(1, Math.round(cssW * dpr));
  const bh = Math.max(1, Math.round(cssH * dpr));
  return layers.map((p) => ({
    id: p.id,
    params: tileParamsForRect(
      p,
      radarDeviceRect(p, { cssW, cssH, cx, cy, s, dpr, round: false }),
      bw,
      bh,
      holder,
    ),
  }));
}

// defaultPanel — one radar PANEL (see the panels state in
// createRenderer): the default layer with no Z band (indicators come
// from the learned elevation data only — a panel never carries thresholds) and
// offset 0. Used for the pre-layers initial state, the
// single-panel pack, and the no-pack grid fallback; reproject() rebuilds
// richer panels from packTf.layers when the pack has them.
function defaultPanel(offsetX, width, height, tf, tiles) {
  return {
    id: 'default',
    name: null,
    zMin: null,
    zMax: null,
    tiles: tiles || null, // the layer's tile set (radartiles.js), or null: no picture (plain backdrop)
    tf: tf || { pos_x: 0, pos_y: 0, scale: 1 },
    offsetX,
    width,
    height,
  };
}

// Optional seams (export, R1-R4); each default is today's behaviour:
//   viewport: () => ({ width, height, dpr? }) | null — an explicit CSS size (dpr defaults to 1)
//             instead of the canvas client size and window.devicePixelRatio; null/unset = today's reads.
//   clock:    () => ms — the time source draw() reads; unset = performance.now().
//   theme:    { dataTheme, dataColorblind, stage? } — a pinned theme snapshot the paint reads
//             instead of documentElement; unset = today's reads.
export function createRenderer(
  canvas,
  {
    engine,
    data,
    players,
    onUserCamera = null,
    viewport = null,
    clock = null,
    theme: themeSnapshot = null,
    radarBackdrop = null,
    radarRound = true,
    radarResample = null,
    radarTilesExact = false,
  },
) {
  const ctx = canvas.getContext('2d');
  // Export-only radar knobs (exportHost.js exportRendererKnobOptions), all off
  // by default: an opaque colour under the radar (radarBackdrop), unrounded
  // device edges (radarRound), forced 'high' resampling (radarResample), and exact
  // tile draws (radarTilesExact: a frame draws only the level it waited for, see radartiles.js).
  let dpr = 1;
  let cssW = 0;
  let cssH = 0;

  let store = data; // parsed positions
  // The stored round sides (lib/replay/sides.js sideIndex: meta.roundSides and the
  // analysis teams rows), pushed by setSideIndex. Null until the view pushes it.
  let sides = null;
  let slotNames = (players || []).map((p) => p.name || '');
  let pack = null; // map pack meta.json or null
  let packTf = null; // makeTransform(meta) output — the canonical
  //                    pack→{posX,posY,scale,width,height,layers,…} derivation
  let layerTiles = []; // per-layer tile sets parallel to packTf.layers (null = no
  //                    // tiles for that layer: no picture, the plain backdrop draws)
  // The tile arrivals (onTilesChanged) count here: the layer cache key reads it, so a
  // tile that arrives repaints the layer even though no other input changed.
  let tilesTick = 0;
  const tileHolder = {}; // this renderer's pins in the tile sets (radartiles.js view.holder)
  let destroyed = false;
  const offTiles = onTilesChanged(() => {
    tilesTick++;
    refreshTiles();
    // An export paints only in renderFrame: a repaint of its own between two frames would
    // step the smart camera once more, and two runs of one clip would differ.
    if (!radarTilesExact) requestDraw();
  });
  // refreshTiles — an extraction rewrote the pack while this replay is open: every stale
  // set is read again and the panels take the new one (null: the layer's image, if any).
  // Resolves when all have answered; a draw before that shows the grid.
  function refreshTiles() {
    const waits = [];
    layerTiles.forEach((set, i) => {
      if (!set || isCurrentSet(set)) return;
      waits.push(
        reloadTileSet(set).then((next) => {
          if (destroyed || layerTiles[i] !== set) return;
          layerTiles[i] = next;
          if (panels[i]) panels[i].tiles = next;
          tilesTick++;
          if (!radarTilesExact) requestDraw();
        }, () => {}),
      );
    });
    return waits.length ? Promise.all(waits) : null;
  }
  // Radar PANELS — one per layer, laid side by side inside this one
  // canvas (multi-floor packs), rebuilt by reproject() from packTf.
  // Single-layer packs build exactly ONE panel at offsetX 0, so every
  // combined-space number below equals the pre-layers geometry.
  // Shape: {id, name, zMin, zMax, img, tf:{pos_x,pos_y,scale},
  //         offsetX, width, height}.
  let panels = [
    defaultPanel(0, 1024, 1024),
  ];
  let elevIndex = null; // the pack's learned elevation index (elevation.js
  //                      // buildElevation, pushed by setElevation); null = no marks
  let landmarks = [];
  let polylines = []; // grenade throw→…→detonate flights ({from, to, verts})
  let dets = []; // grenade detonations
  let lands = []; // grenade LANDINGS (bucket 'land' — the decoy's rest
  //                // activation row; a throw pairing candidate, NEVER a
  //                // detonation: it feeds no visual of its own)
  let smokes = [];
  let fires = [];
  let plants = [];
  let explodes = [];
  let defuses = [];
  // The defuse length the demo carried for each defuse attempt, keyed by its
  // start tick and actor (rows.json defuseS on bomb_defuse_start). The ring's
  // denominator reads it; an attempt with no entry has no ring.
  let defuseStartS = new Map();
  let drops = []; // bomb_drop evidence rows (carrier position — bomb.js)
  let pickups = []; // bomb_pickup evidence rows
  // round_start rows (bucket 'start') — the death-X NEXT-round
  // terminator killEndTick reads (never drawn as a world marker).
  let roundStarts = []; // round_start events: the round STARTS (prevRoundStartTick)
  // The stored rounds (rounds.round_end_tick as roundEndTick): where each
  // round stops — every round-scoped cut reads these (roundcut.js roundCutTick).
  let roundRows = [];
  // The dropped-C4 evidence bundle consumed by bomb.js bombEvidenceAt
  // (the smart camera's bomb point and drawBomb's dropped marker).
  // roundStarts rides along: bombEvidenceAt's round scope is the
  // canonical roundcut.js roundCutTick (the next round_start).
  let bombEv = { drops: [], pickups: [], plants: [], rounds: [] };
  // The death-drop evidence (the map's drop layer) — weapon_drop rows in
  // their OWN 'wdrop' bucket, never mixed with the C4 lists above; the
  // pickup rows that terminate them are STORED as each drop's window
  // (analysis stream `drops`, winFrom/winTo), so the renderer collects
  // no pickup list. roundStarts is shared with the bomb bundle (one
  // boundary row serves every consumer; roundcut.js is the one
  // terminator home).
  let wdrops = [];
  // Derived INDICES over the match-static rows (both rebuilt in
  // setLandmarks, both pure lookups at draw time):
    //   dropWins — each drop row → its STORED visibility window (the
    //              analysis stream's drops block, producer rule
    //              analytics.DropWindows), so drawDrops is one Map read
    //              per row per frame and the renderer runs no window
    //              rule at all (an absent win = never visible, the
    //              position-less drop's answer);
  //   killEnds — each kill row → its death-X cutoff (killEndTick), so
  //              drawDeaths is a Map read per kill instead of the
  //              O(rounds) terminator scan per kill per frame.
  let dropWins = new Map();
  let killEnds = new Map();
  // roundCuts — the unified round-boundary cutoffs (roundcut.js
  // ROUND_POLICY + entityEndTick), precomputed beside dropWins/killEnds
  // so no draw loop ever re-scans the round rows per frame:
  //   areaCuts  — 'area' policy rows (P1): min(own end, round cut);
  //   popCuts   — 'pop' policy rows (P2): the next round_start only;
  //   decoyCuts — the decoy PLAN entries (the 'land' bucket's only draw
  //               site — the plan carries landTick, not a bucketed row).
  // Rebuilt by rebuildRoundCuts() from BOTH setLandmarks (rows and round
  // boundaries changed) and setDecoyPlan (the plan changed), so either
  // setter arriving last leaves all three consistent.
  let areaCuts = new Map();
  let popCuts = new Map();
  let decoyCuts = new Map();
  // The layer toggle: which drop categories draw at all (the toolbar's
  // Guns/Utility/Kits popover → setDropLayers; ALL OFF by default = the
  // feature is opt-in, matching the pref's unset state).
  let dropLayers = { guns: false, util: false, kits: false };
  // kitWins — the DEFUSE-KIT evidence windows (lib/replay/kits.js
  // buildKitEvidence: Map<kit drop row, {from, to}> — the nearest-death
  // back-propagation + buytime rule, precomputed once per push). Kit
  // rows deliberately do NOT read dropWins above: drops.js's
  // best-evidence rule hides a drop at ANY later same-name pickup,
  // which would let a mid-round kit BUY terminate a dropped kit. Empty
  // until setKitEvidence pushes the view's build — no evidence → no
  // kit marker, never a guessed window.
  let kitWins = new Map();
  // --- setIcons / setVoices / setStateIndex inputs (all optional) -----------
  // icons: canonical equipment name ('C4', 'Smoke Grenade', …) → a
  // preloaded HTMLImageElement (or null when the pipeline has none for
  // that name). Absent/null ALWAYS falls back to the text/vector drawing —
  // never an error, never a fetch (the icon pipeline owns loading).
  let icons = Object.create(null);
  // voiceColors: slot → the assigned voice color ('' / null = none: the
  // dot keeps its plain white rim). voiceSpeaking: (slot, tick) =>
  // boolean|null — null when the match has no voice. Both come from
  // setVoices; both are read as pure functions of tick (seek-safe).
  let voiceColors = [];
  let voiceSpeaking = null;
  // slotPresence: (slot, tick) => boolean — THE marker-presence gate,
  // pushed by the view as the SAME predicate the player cards render
  // with (Replay's playerConnected → playercard.js presentAt — owner
  // ruling 2026-11-17: the covering bot's dot appears and disappears in
  // exactly its card's window, and at takeover the identity hands off to
  // the controlling human with continuous positions). null = no gate
  // pushed (every slot visible — the default for hosts/tests that never
  // push one; Replay always pushes).
  let slotPresence = null;
  // cameraPresence: (slot, tick) => boolean — the smart camera's framing
  // gate: the card presence rule ALONE. A radar hide (slotPresence) never
  // changes what the camera frames: a hidden team still pulls the frame
  // exactly as if nothing were hidden. null = every slot counts.
  let cameraPresence = null;
  // Telestration marks (setAnnotations / setAnnotationDraft, below): the saved list and the draft.
  let annMarks = [];
  let annDraft = null;
  // teamTintOf: (slot) => 'hidden' | 'shown' | null — the team tint (composer.js teamTintFor).
  // null while no team is hidden: every side-coloured draw keeps its side colour. While one is,
  // the hidden team's draws are HIDDEN_TEAM_RED and the shown team's take the player colour.
  let teamTintOf = null;
  // enemyRangesOf: (slot, tick) => the slot's enemy-visibility ranges for the current round
  // (encounterwindows.rangesForPlayer). Read by drawQuestionMarks for the hidden team only.
  let enemyRangesOf = null;
  // opponentDeadOf: (slot, tick) => boolean — the reveal: true while the opposing team is all dead
  // (teamhide.js opponentsAllDead), which force-shows a hidden team on the radar. drawQuestionMarks
  // draws no mark for a slot while this is true (no mark is created during the reveal either).
  let opponentDeadOf = null;
  // sideInsets: CSS px the host paints over the stage's left/right edges
  // (theater mode's floating card columns; setSideInsets). The smart fit
  // runs in the band between them. 0/0 = the full canvas, the default.
  const sideInsets = { left: 0, right: 0 };
  // postPaint: an optional (ctx, info) hook run at the end of every paint, after
  // the stage and its overlays (the export's canvas player cards, exportCards.js).
  // info = { frame, tick, cssW, cssH, dpr }. Null (the live view) = no hook.
  let postPaint = null;
  // stateIndex: lib/replay/state.js buildStateIndex output (or null — no
  // state stream: the carried-C4 badge degrades to nothing). Consumed through slotStateAt in drawPlayers (the badge);
  // tracers do NOT read it — they come from setBullets (bullets.js is
  // the one filter).
  let stateIndex = null;
  // Deaths (bucket 'kill') and damage ticks grouped by VICTIM slot —
  // both rebuilt by setLandmarks, both rendered as pure functions of
  // tick (see drawDeaths / drawPlayers' hit flash).
  let kills = [];
  let damages = []; // damages[slot] = [tick, …]
  // Disconnect rows (bucket 'disconnect') — the kill feed's glyph+name
  // line only (see killFeedLayout's disconnect branch): kept SEPARATE
  // from kills so they can never reach drawDeaths' death-X markers, and
  // rebuilt by setLandmarks like the rest.
  let disconnects = [];
  // Plant/defuse ATTEMPT intervals grouped by the ACTOR's slot —
  // rebuilt by setBombActions from the PRODUCER'S pairing (the analysis
  // stream `bomb`, analytics.ActionIntervals — bomb.js actionIntervals
  // is the reference it was ported from), rendered as a pure function of
  // tick by drawPlayers' progress ring (see drawActionRing; the arc's
  // FRACTION is elapsed over bomb.js actionDurationTicks' fixed game
  // duration, kit resolved at draw from setKitEvidence's hasKitAt). An
  // actor we cannot resolve to a slot has no dot to ring — skipped,
  // never guessed.
  let actionBySlot = new Map();
  // The stored alive-count rows (setAliveCounts — the analysis stream
  // `alive`): the HUD flank's block, scanned for the last row at or
  // before the playhead of the current round.
  let aliveRows = [];
  // Decoy plan (setDecoyPlan — lib/replay/decoy.js buildDecoyPlan): the
  // rest-to-explosion rows ({landTick, detTick, x, y, side, weapon,
  // shots}) stored verbatim like `bullets` — pure data, redraw on set;
  // drawGrenades renders the rest icon + one white noise pulse per shot
  // as pure functions of tick (seek-correct, nothing sticky).
  let decoyPlan = [];
  // Hit-shot tracers (bucket 'damage'): the rows that can show a
  // shooter→victim segment — {tick, attacker, victim, x, y} with x/y the
  // row's stored VICTIM hit position (the shooter's position is read
  // from the stream at draw time, see drawHitTracers). Deduped on
  // (tick, attacker, victim) when built: a shotgun's pellet rows to the
  // SAME victim at the SAME tick are one line, a second victim gets her
  // own. Rebuilt by setLandmarks, rendered as a pure function of tick.
  let hitTracers = [];
  // Flash-white overlay (setBlinds): blinds[slot] = [{tick, ms}] — the
  // blind windows bucketed per victim slot, like `damages`. Rebuilt by
  // setBlinds, rendered as a pure function of tick (drawPlayers' white
  // overlay via blindAlpha), so any scrub is correct.
  let blinds = [];
  // In-game text chat (setChat): the RAW ChatRow rows ({tick, round,
  // steamId, name, text} — MatchService.GetChat with round -1 = all
  // rounds), stored verbatim like `blinds` (pure data, redraw on set):
  // drawChat scopes them to the round containing the playhead and
  // resolves each speaker's side itself at the message tick.
  let chats = [];
  // chatFitCache — the cut message + measured widths per chat row,
  // keyed `id|cssW` (see drawChat): invalidated wherever those inputs
  // change — setChat (new rows), resize (the stage width), setData (the
  // speaker's side feeds the head, and the head compare re-checks it).
  let chatFitCache = new Map();
  // steamId → slot, from the sidecar slot table (meta.players, slot
  // order) — resolves a kill/damage row's victim to the dot it marks.
  const slotOfSteam = new Map();
  (players || []).forEach((p, i) => {
    if (p && p.steamId) slotOfSteam.set(String(p.steamId), i);
  });
  // bullets: the tracer rows from setBullets ({tick, frame, slot,
  // weapon} — lib/replay/bullets.js deriveBullets output, stored
  // verbatim like `hitTracers`: pre-filtered (gun-only, freeze-time),
  // EVERY row rendered as a traveling dash in drawBulletTracers).
  // Cleared by setData (frame indices belong to the old dataset,
  // exactly like the landmark rows' assumptions about `store`).
  let bullets = [];
  // Offscreen tint cache for the equipment icons (draw → 'source-in'
  // fill), keyed color|size|source — a handful of entries, rebuilt only
  // when the icon map changes, never per frame.
  const tintCache = new Map();

  // --- radar layer cache (the frame-time study's top-ranked candidate) ------
  // drawRadar re-samples the map tiles at imageSmoothingQuality
  // 'high' on EVERY frame — including the common cases where nothing about
  // the layer changed (free-camera playback, paused redraws, scrub bursts).
  // The cache keeps ONE offscreen canvas holding the last-rendered radar
  // LAYER (the clearRect + panels/label pixels — nothing painted above it)
  // plus the context residue drawRadar left, keyed by everything those
  // pixels depend on (radarLayerKey below, by drawRadar's home). In draw()
  // the key is built AFTER the follow re-centre, so a follow move misses
  // (and repaints) on the frame it happens, not one frame late. A key
  // match BLITS the cached raster instead of re-running the path; any key
  // change re-emits the full path byte-for-byte as before — the cache only
  // ever SKIPS redundant work, never changes what is drawn. The visible
  // canvas is what toBlob/captureStream read, and the blit writes it
  // directly, so snapshot consumers stay correct by construction.
  // ONE canvas, resized in place when the backing store changes — never
  // accumulated. Grid frames (no pack transform — drawRadar draws nothing) are
  // NOT cached: the grid is a few dozen strokes with no resample to save.
  // prevKey — the previous draw's key (every draw, hit or miss): a miss is
  // snapshotted only when the key held still since the frame before it.
  // TWO slots, most-recently-used first: the stage at its expanded size and at its docked size
  // each keep their layer, so a dock flip back to a size the cache holds is a blit, not a radar
  // pass. A miss writes into the cold slot and that slot becomes hot; a hit on the cold slot swaps
  // the two. Each slot's canvas is resized in place, and the cache is key-checked, so a slot never
  // paints a layer for another size.
  const radarSlot = () => ({ key: null, canvas: null, ctx: null, residue: null });
  const radarCache = { prevKey: null, dead: false, hot: radarSlot(), cold: radarSlot() };
  // packEpoch — bumped by reproject() (THE panel rebuild: setPack, resize
  // and setData all funnel through fit() → reproject), the cache's
  // "which pack / images / panel geometry" identity component.
  let packEpoch = 0;
  // panelsValid — reproject() has built the panels for the current pack and store (setPack and
  // setData both call fit(), which sets it). resize() refits the camera alone while it holds.
  let panelsValid = false;

  // Camera: center of view in image-pixel space + zoom multiplier over the
  // fit scale (which is recomputed on resize).
  const cam = { cx: 0, cy: 0, zoom: 1, fit: 1 };
  // Follow camera: last ALIVE world position of the followed slot (the
  // camera holds it while they are dead — see draw(), which re-centres
  // it BEFORE the radar pass so one draw paints radar and entities from
  // ONE camera).
  let followFor = -1;
  let followX = null;
  let followY = null;
  let followZ = null; // their Z at that position — the panel the camera
  //                    // centers on for a multi-floor pack
  // Camera mode: 'smart' (the default — eases the view to keep every
  // alive player + the active bomb framed) or 'free' (manual pan/zoom).
  // Follow overrides both (explicit user intent) and smart resumes when
  // follow releases. Panning/zooming while smart takes over to free and
  // notifies the caller (onUserCamera) so its selector follows — the
  // pref keeps whatever the user picked there explicitly. The wheel
  // ZOOM is exempt while follow is engaged: it changes only the scale,
  // anchored on the followed player (see zoomAt).
  let camMode = 'free';
  // Optional point follow (setFollowPoint): a provider (tick) → {x,y,z} world point, or null for
  // "no point at this tick" (the camera then runs its normal framing). Used only while no slot is
  // followed; a slot follow always wins. The utility library's replay uses it to follow a flight.
  let followPoint = null;
  let easeRaf = 0; // the smart settle loop's pending frame (0 = idle)
  let lastEaseT = 0; // last eased draw, for the dt of the next step
  // An injected export clock (the export's virtual frame clock) makes the camera clock-driven:
  // the settle rAF loop is never armed, and the smart ease advances only inside renderFrame.
  // Without it (the live replay) nothing here changes.
  const clocked = !!clock;
  // R3: true only while renderFrame() paints — draw() then never arms the settle rAF loop.
  let syncFrame = false;
  // True between prepareFrame and the renderFrame that paints its frame (see prepareFrame).
  let preparedCamera = false;
  let paintedTick = null; // the tick the last paint showed (settleSnapshot)
  let paintedSharp = false; // the last paint had every visible tile of its frame decoded (or failed)
  const paintWaiters = []; // settleSnapshot resolvers, run by the next paint that is sharp
  // The deadband's hysteresis state: each group eases while true (from RELEASE until STOP) and
  // holds while false. smartMoving = either group is easing, and it is what arms the settle loop.
  let posEasing = false;
  let zoomEasing = false;
  let smartMoving = false;
  // The camera as of the LAST radar draw — drawRadar's motion signal for
  // the smoothing-quality policy (see drawRadar); null until the first
  // radar draw records it.
  const camSeen = { cx: null, cy: null, zoom: null };
  // Effective world→image transform + image extent, rebuilt by reproject()
  // from packTf (makeTransform's canonical derivation) or sample bounds.
  // `tf` is the SHARED map transform (the grid fallback's, and the value
  // every panel inherits unless a pack overrides one layer's transform);
  // extW/extH are the CAMERA'S extent — for a layered pack the COMBINED
  // side-by-side span (panels own their offsets). The numeric fields —
  // not an allocating toImage() call — keep the per-frame paths
  // (drawTrails) allocation-free.
  const tf = { pos_x: 0, pos_y: 0, scale: 1 };
  let extW = 1024;
  let extH = 1024;

  const tmp = {};

  // chevScratch — chevronPath's `out` for drawPlayers: the 3 chevron
  // points are read straight back within the same slot iteration, so one
  // per renderer replaces the per-dot allocation.
  const chevScratch = [[0, 0], [0, 0], [0, 0]];

  // panelForZ — the panel an entity at world Z belongs to (layers.js
  // layerIndexForZ: half-open bands, default layer for unknown Z). z
  // omitted/unknown → panels[0] — for a single-layer pack that is THE
  // panel, so every pre-layers call site behaves exactly as before.
  function panelForZ(z) {
    return panels[layerIndexForZ(z, panels)] || panels[0];
  }

  // scaleForZ — world units per image px on the entity's panel (the
  // smoke/fire area radii): the shared transform unless a pack overrides
  // that layer's transform.
  function scaleForZ(z) {
    return panelForZ(z).tf.scale;
  }

  // dotRadiusAt — the player dot's radius (css px) for an entity at world Z: its own
  // panel's scale at the current on-screen scale (fit·zoom), through playerDotRadius.
  // With no pack transform (the blank grid fallback) the dot keeps DOT_R. Same
  // presence test as reproject(), so the two agree on when a pack exists.
  function dotRadiusAt(z) {
    if (!packTf || !Number.isFinite(packTf.posX)) return DOT_R;
    return playerDotRadius((cam.fit * cam.zoom) / scaleForZ(z));
  }

  // worldToImage — world → the camera's COMBINED image space: the point
  // projects through ITS OWN layer's panel (per-layer transform when the
  // pack overrides one, else the shared map transform) plus that panel's
  // side-by-side offsetX. Optional `z` picks the panel; without it (or
  // with an unknown Z) the default panel claims the point.
  function worldToImage(wx, wy, out, z) {
    const p = panelForZ(z);
    out.x = (wx - p.tf.pos_x) / p.tf.scale + p.offsetX;
    out.y = (p.tf.pos_y - wy) / p.tf.scale;
    return out;
  }

  const imgPt = { x: 0, y: 0 };
  // Screen-space SCRATCH for the hot projection paths — the `tmp`
  // precedent above: worldToScreen/panelToScreen take an optional `out`
  // and write into it instead of allocating a {x, y} per call (50–200 of
  // them per frame). Callers that need TWO projected points AT ONCE must
  // pass two different scratches (scr1/scr2/scr3 below); a caller that
  // reads its point before the next projection may share one. Tests (and
  // any caller wanting an owned value) omit `out` → a fresh object, the
  // pre-scratch contract.
  const scr1 = { x: 0, y: 0 };
  const scr2 = { x: 0, y: 0 };
  const scr3 = { x: 0, y: 0 };
  const scr4 = { x: 0, y: 0 }; // the fire-cell loop projects up to 16
  // points while scr1 still holds the fire row's own centre (below)
  // panelToScreen — one panel's projection of a world point into screen
  // space: THE canonical world→screen step, shared by worldToScreen and
  // the per-panel flight segments (never a second copy of the formula).
  function panelToScreen(p, wx, wy, out) {
    return projectOnPanel(p, cam, cssW, cssH, wx, wy, out);
  }

  function worldToScreen(wx, wy, z, out) {
    return panelToScreen(panelForZ(z), wx, wy, out);
  }

  // screenToWorld(x, y) → { panel, id, x, y } for a CSS px on the current camera (geometry.js
  // screenToWorld, the inverse of worldToScreen), or null in the gap between two panels.
  function screenToWorld(x, y) {
    return screenToWorldView({ layout: { panels }, cam, cssW, cssH }, x, y);
  }

  // Telestration marks (lib/annotations): the saved marks and the one draft, drawn by the overlay
  // pass in paintFrame. Additive like setHud: each call repaints; an empty list and no draft cost
  // nothing per frame. The marks are read as given (the caller passes validated marks).
  function setAnnotations(marks) {
    annMarks = Array.isArray(marks) ? marks : [];
    requestDraw();
  }
  function setAnnotationDraft(mark) {
    annDraft = mark || null;
    requestDraw();
  }

  // stepPosAt(cue) — where a footstep cue happened: the maker's sampled
  // position at the cue's own frame (null when the maker has no sample then).
  function stepPosAt(cue) {
    const slot = slotOfSteam.get(String(cue.steamId || ''));
    if (slot == null || !store || !engine || !engine.frameForTick) return null;
    const frame = engine.frameForTick(Math.max(engine.firstTick, cue.tick));
    return playerPosAt(slot, frame);
  }

  // playerPosAt — a slot's sampled world position at a frame, read-only (the
  // spatial-audio gunshot position; the same sample the tracers read). null when
  // there is no sample (dead or absent slot, frame out of range).
  function playerPosAt(slot, frame) {
    if (!store || !store.slots || !store.slots[slot]) return null;
    if (!Number.isInteger(frame) || frame < 0 || frame >= store.frames) return null;
    if (!(store.masks[frame] & (1 << slot))) return null;
    const ppos = store.slots[slot].pos;
    const o = frame * 4;
    return { x: ppos[o], y: ppos[o + 1], z: ppos[o + 2] };
  }

  function screenToImage(sx, sy) {
    const s = cam.fit * cam.zoom;
    imgPt.x = cam.cx + (sx - cssW / 2) / s;
    imgPt.y = cam.cy + (sy - cssH / 2) / s;
    return imgPt;
  }

  // reproject derives the effective transform + extent from whatever we have:
  // the pack transform (via makeTransform — packTf) ± radar size, else
  // sample bounds (the no-pack fallback stays renderer-only). It also
  // rebuilds the PANELS — the side-by-side layout offsets, per-panel
  // transforms and images (buildPanels).
  function reproject() {
    packEpoch++; // the PANELS are about to be rebuilt (both branches
    //               below) — every cached radar layer keyed on the old
    //               ones is stale: the radar cache invalidates here.
    panelsValid = true;
    const b = store ? store.bounds : { minX: 0, maxX: 1024, minY: 0, maxY: 1024 };
    const spanX = Math.max(1, b.maxX - b.minX);
    const spanY = Math.max(1, b.maxY - b.minY);
    if (packTf && Number.isFinite(packTf.posX)) {
      tf.pos_x = packTf.posX;
      tf.pos_y = packTf.posY;
      // makeTransform copies scale verbatim; keep the renderer's
      // degenerate-scale guard (0/negative would divide to NaN/infinity).
      tf.scale = packTf.scale > 0 ? packTf.scale : 1;
      buildPanels();
    } else {
      // Blank coordinate grid: invent an image space from sample extents.
      const scale = Math.max(spanX, spanY) / 900;
      tf.pos_x = b.minX - spanX * 0.05;
      tf.pos_y = b.maxY + spanY * 0.05;
      tf.scale = scale > 0 ? scale : 1;
      extW = Math.max(64, (spanX * 1.1) / tf.scale);
      extH = Math.max(64, (spanY * 1.1) / tf.scale);
      // No pack → no layers: one default panel over the invented space
      // (a copy of tf, so panel math and tf stay identical here).
      panels = [
        defaultPanel(0, extW, extH, { pos_x: tf.pos_x, pos_y: tf.pos_y, scale: tf.scale }),
      ];
    }
  }

  // buildPanels — one panel per packTf.layers entry (default first — the
  // extractor's sortSections order), laid out LEFT→RIGHT with LAYER_GAP
  // between them; extW/extH become the COMBINED extent the camera pans/
  // fits over. A pack WITHOUT layers builds the single default panel —
  // offset 0, the radar's own size — so single-layer geometry is
  // byte-identical to the pre-layers code. Tile sets come from setPack's
  // layerTiles; a layer without one still gets its panel (entities place
  // correctly; drawRadar paints its plain backdrop).
  function buildPanels() {
    // The layout is geometry.js panelLayout (the one rule, shared with the marks' projection).
    const lay = panelLayout(packTf);
    // (No per-panel thresholds: elevation marks come from the pack-wide
    // elevation index and apply across every panel.)
    panels = lay.panels.map((q, i) => {
      const p = defaultPanel(q.offsetX, q.width, q.height, q.tf, layerTiles[i] || null);
      p.id = q.id;
      p.zMin = q.zMin; // makeTransform already normalized to number|null
      p.zMax = q.zMax;
      return p;
    });
    extW = lay.extW;
    extH = lay.extH;
  }

  function fit() {
    reproject();
    fitCamera();
  }

  // fitCamera — the camera half of fit(): the whole map centred at 1x. It reads the panels'
  // extent and the stage size only, so a size-only change (resize) runs it without a panel rebuild.
  function fitCamera() {
    cam.zoom = 1;
    cam.cx = extW / 2;
    cam.cy = extH / 2;
    // cam.fit is the canvas→image scale, i.e. what "1× zoom" MEANS:
    // the largest scale at which the whole image still fits the canvas.
    // Without it, 1× was one screen px per image px — on a stage smaller
    // than the 1024 px radar (the player-card columns now take that
    // space) free mode opened on a centre crop and the off-screen cull
    // dropped every player outside the slice, so the map looked empty.
    // Guarded: fit() also runs before the first resize (canvas not sized
    // yet) and after a degenerate transform — fall back to raw pixels.
    const s = Math.min(cssW / extW, cssH / extH);
    cam.fit = Number.isFinite(s) && s > 0 ? s : 1;
  }

  // resize() refits the camera only on a real CSS-size change (or the first
  // sizing): fit() puts the smart camera back on the whole map, so a
  // spurious resize with an unchanged stage must not zoom out. The repaint
  // still runs every time. The backing store is reallocated ONLY when its
  // pixel size actually changes (assigning canvas.width/height clears and
  // reallocates even at the same value); the chat-fit cache is keyed on the
  // stage width, so it is dropped only on a CSS-size change.
  // R1: the viewport the renderer lays out against — the explicit provider when set, else the
  // canvas client box and the window DPR (today's reads).
  function viewportSize() {
    const vp = viewport ? viewport() : null;
    if (vp) return { cssW: vp.width, cssH: vp.height, dpr: vp.dpr || 1 };
    return {
      cssW: canvas.clientWidth,
      cssH: canvas.clientHeight,
      dpr: window.devicePixelRatio || 1,
    };
  }

  function resize() {
    const prevDpr = dpr;
    const vp = viewportSize();
    dpr = vp.dpr;
    const prevW = cssW;
    const prevH = cssH;
    cssW = vp.cssW;
    cssH = vp.cssH;
    const sizeChanged = !prevW || !prevH || cssW !== prevW || cssH !== prevH;
    // A zero box is the replay hidden under the dock (display:none): nothing paints, so keep the
    // backing store and skip the draw. The stage size is recorded as 0 so the next real size
    // reads as a change and refits the camera, as before.
    if (!(cssW > 0 && cssH > 0)) return;
    const bw = Math.max(1, Math.round(cssW * dpr));
    const bh = Math.max(1, Math.round(cssH * dpr));
    if (bw !== canvas.width || bh !== canvas.height || dpr !== prevDpr) {
      canvas.width = bw;
      canvas.height = bh;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    }
    if (sizeChanged) chatFitCache.clear(); // the stage width is half of every cache key
    if (sizeChanged) {
      // The panels depend on the pack and the sample store, not on the stage size: refit the
      // camera alone once they exist, so a resize does not rebuild the panels or the radar.
      if (panelsValid) fitCamera();
      else fit();
    }
    draw();
  }

  // resizeIfChanged(): the ResizeObserver entry point. RO fires after a
  // layout change the caller may already have laid out (the keep-alive
  // dock flip resizes synchronously, then RO reports the same box): only
  // a box or DPR that differs from the last layout pays for a resize.
  function resizeIfChanged() {
    const vp = viewportSize();
    if (vp.dpr === dpr && vp.cssW === cssW && vp.cssH === cssH) return;
    resize();
  }

  // setPack(meta, transform, layerTiles): transform is the
  // makeTransform() output loadMapPack already built (Replay passes it
  // through); a caller handing us a bare meta gets it derived here —
  // either way makeTransform is the single pack→transform reader.
  // layerTiles: the per-layer tile sets (radartiles.js loadTileSet) parallel to
  // meta.layers, null where a layer has none. A layer without one has no picture
  // (drawRadar paints the plain backdrop in its frame).
  function setPack(newPack, transform, layerTileSets) {
    pack = newPack || null;
    packTf = transform || (pack ? makeTransform(pack) : null);
    layerTiles = Array.isArray(layerTileSets) ? layerTileSets.slice() : [];
    // A set read before the last invalidation (a memoized bundle outlives the high-res switch) is
    // read again now: a stale set draws nothing, and no tile change may come to repaint it.
    refreshTiles();
    fit();
  }

  // setRounds(rs) — the stored rounds (GetRounds rows: startTick, roundEndTick),
  // the round-boundary cut of every round-scoped entity. Pushed before the
  // landmarks; a late arrival re-runs setLandmarks over the held rows so every
  // precomputed cut is rebuilt from the stored ends.
  function setRounds(rs) {
    roundRows = Array.isArray(rs) ? rs : [];
    setLandmarks(landmarks);
  }

  function setLandmarks(list) {
    // Rows arrive PRE-BUCKLETED (lib/replay/landmarks.js normalizeEvent
    // stamps `bucket`) — no classification happens in the render path.
    // Two passes: bucket everything, then pair throws against the
    // COMPLETE pairing pool (a single pass would scan a half-populated
    // raw list and re-classify every row per throw).
    landmarks = list || [];
    polylines = [];
    dets = [];
    lands = [];
    smokes = [];
    fires = [];
    plants = [];
    explodes = [];
    defuses = [];
    defuseStartS = new Map();
    drops = [];
    pickups = [];
    wdrops = [];
    roundStarts = [];
    kills = [];
    disconnects = [];
    damages = [];
    hitTracers = [];
    const hitSeen = new Set();
    const throws = [];
    // Bounce vertices of the grenade flights (bucket 'bounce') — a
    // throw's path is [throw, bounce₁…bounceₙ, det], so the rows are
    // collected here and joined AFTER the throw→det pairing pool is
    // complete (joinBounceVerts).
    const bounces = [];
    // Disconnect self-kill artifact suppression (selfkill.js — THE
    // criterion, reading the STORED kill_credit.is_leaver_self_kill flag
    // the analysis overlay stamps on each kill row — owner ruling
    // 2026-11-18, the narrow dated exception to "event surfaces record
    // what happened": a kill row that IS a disconnect's World self-kill
    // is not a death that happened — it never renders, while the
    // disconnect line does; "happens for the bot too", so the flag is
    // per-kill and whoever's disconnect it is, human or bot, reads it).
    // A kill row whose flag is null (analysis pending) renders: an
    // unanswered question is never read as the artifact. One gate over
    // kills[] covers BOTH kill renders — the kill ticker
    // (killFeedLayout) and the death-X marker (drawDeaths) — that
    // array's only consumers.
    for (const l of landmarks) {
      switch (l.bucket) {
        case 'throw':
          throws.push(l);
          break;
        case 'kill':
          // The artifact row renders NOTHING (no ticker line, no death
          // X): the record stays in events and in the exports untouched.
          if (isDisconnectSelfKill(l)) break;
          // Death markers (spec 28): the victim's steamId resolves to the
          // slot whose dot the X replaces; x/y are the kill row's stored
          // VICTIM position (normalizeEvent aliases posX/posY).
          kills.push(l);
          break;
        case 'disconnect':
          // The kill feed's glyph+name line ONLY — never a death marker
          // (there is no body to mark) and never a `kills[]` row (that
          // bucket feeds drawDeaths' X). killFeedLayout merges them in.
          disconnects.push(l);
          break;
        case 'damage':
          // Victim-hit flash (spec 25): grouped by victim slot — only the
          // tick matters, the dot supplies the position. A victim we
          // cannot resolve to a slot has no dot to flash (skip).
          {
            const vs = slotOfSteam.get(String(l.victim || ''));
            if (vs != null && Number.isFinite(l.tick)) {
              (damages[vs] || (damages[vs] = [])).push(l.tick);
            }
            // …and the hit-SHOT tracer (the shooter→victim segment): the
            // row carries the victim's hit position (extract stamps
            // PlayerHurt's victim position → normalizeEvent x/y) but NO
            // attacker position (events.apos_* is kill-only —
            // models/dto.go + store/queries.go), so the shooter's side
            // is resolved from the position stream at draw time. No
            // attacker key (world/fall/self damage — extract's
            // keyStr(0) = '') or no stored hit position → no line, never
            // a guessed one. Dedupe on (tick, attacker, victim): pellet
            // rows of one shot at one victim are ONE line.
            if (
              l.attacker &&
              Number.isFinite(l.tick) &&
              Number.isFinite(l.x) &&
              Number.isFinite(l.y)
            ) {
              const key = `${l.tick}|${l.attacker}|${l.victim || ''}`;
              if (!hitSeen.has(key)) {
                hitSeen.add(key);
                hitTracers.push({
                  tick: l.tick,
                  attacker: l.attacker,
                  victim: l.victim || '',
                  x: l.x,
                  y: l.y,
                  z: l.z, // the victim's hit-position Z — their panel
                });
              }
            }
          }
          break;
        case 'detonation':
        case 'flash':
        case 'he':
          dets.push(l);
          break;
        case 'land':
          // A grenade coming to REST (the decoy's activation — bucket
          // 'land', NOT in DETONATION_BUCKETS): it draws nothing itself
          // (the rest icon + noise pulses come from the decoy PLAN), it
          // only joins the throw-pairing pool below so a decoy's arc
          // ends at the rest position instead of at the explosion.
          lands.push(l);
          break;
        case 'bounce':
          // A projectile BOUNCE (models.EventGrenadeBounce): it draws no
          // marker of its own — it is a VERTEX of the flight path the
          // throw pairing below builds (joinBounceVerts), so it only
          // joins the collection pool here.
          bounces.push(l);
          break;
        case 'smoke':
          // Typed detonations land in their OWN bucket (drawBucket routes
          // grenade rows by weapon), so a smoke both blooms and fills the
          // lingering-area array its OWN-end model reads (areaOwnEndTick).
          smokes.push(l);
          dets.push(l);
          break;
        case 'fire':
          fires.push(l);
          dets.push(l);
          break;
        case 'plant':
          plants.push(l);
          break;
        case 'explode':
          explodes.push(l);
          break;
        case 'defuse':
          defuses.push(l);
          break;
        case 'defuse_start':
          if (Number.isFinite(l.defuseS) && l.defuseS > 0) defuseStartS.set(`${l.tick}|${l.steamId}`, l.defuseS);
          break;
        case 'drop':
          drops.push(l);
          break;
        case 'pickup':
          pickups.push(l);
          break;
        case 'wdrop':
          // A death-drop row (the map's drop layer). The gun|util
          // classification and the gun's ammo were JOINED onto this row
          // by the analysis stream (analysisoverlay dropRow — extract
          // stamps cat on detail_json from models.IsUtilityWeapon; the
          // renderer never re-derives the util rule), and its stored
          // visibility window rides the row as `win` (the producer's
          // rule). A row without the join (failed / skipped side
          // channel) keeps dropCat '' → drawDrops draws nothing — an
          // unknown category is never guessed.
          wdrops.push(l);
          break;
        case 'wpickup':
          // A stored item_pickup row: its terminators were folded into
          // each drop's stored window at analysis time (the producer's
          // pairing), so the renderer collects no pickup list — the row
          // itself is never drawn.
          break;
        case 'round':
          break; // round_end: the win is an event inside the round, never a cut
        case 'start':
          // Stored ONLY for the next-round cutoffs — killEndTick (death
          // X) and bombEndTick (planted C4) — a round_start row is never
          // drawn as a world marker and never becomes a scrubber marker
          // (landmarks.scrubberMarkerClass).
          roundStarts.push(l);
          break;
      }
    }
    // The plant/defuse ATTEMPT intervals are the PRODUCER'S pairing
    // (analysis stream `bomb`, analytics.ActionIntervals): they arrive
    // through setBombActions and are grouped by the ACTOR's slot for the
    // per-dot progress ring there — setLandmarks pairs nothing.
    // The bomb evidence bundle for bomb.js (dropped reconstruction +
    // planted round-end cleanup). One rebuild per setLandmarks call —
    // the per-frame paths only scan these small arrays. roundStarts
    // rides along for bombEvidenceAt's round scope (roundcut.js
    // roundCutTick — the next round_start, none for the last round).
    bombEv = { drops, pickups, plants, rounds: roundRows };
    // Derived lookups for the per-frame paths (all over match-static
    // rows — pure functions of these buckets, rebuilt whenever they are):
    //   dropWins — each drop row → its STORED visibility window (the
    //              analysis stream's drops block, producer rule
    //              analytics.DropWindows), so drawDrops is one Map read
    //              per row per frame and the renderer runs no window
    //              rule at all (an absent win = never visible, the
    //              position-less drop's answer);
    //   killEnds — killEndTick per kill row: the death-X cutoff, so
    //              drawDeaths is a Map read per kill (it used to rescan
    //              the round_start rows per kill per frame);
    //   roundCuts — roundcut.js ROUND_POLICY + entityEndTick per
    //              policy row: the P1 area cutoffs (min(own end —
    //              areaOwnEndTick, the recorded areaEndTick or the
    //              measured fallback — and the round cut)) and the P2 pop
    //              cutoffs (the next round_start), plus the decoy plan's
    //              window cut — so drawGrenades/drawBomb gate on one Map
    //              read per row.
    dropWins = new Map();
    for (const d of wdrops) {
      if (d && d.win) dropWins.set(d, d.win);
    }
    killEnds = new Map();
    for (const k of kills) {
      killEnds.set(k, killEndTick(k, roundRows));
    }
    rebuildRoundCuts();
    // Pairing pool: detonations AND landings. A landing row's weapon is
    // "Decoy Grenade", so sameUtilityWeapon only ever pairs it with a
    // DECOY throw (every other grenade's nearest candidate stays its own
    // detonation — unchanged); the decoy's arc then ends at the REST
    // position while the explosion still animates from the UNPAIRED
    // detonation row (the HE-style ring at decoy_detonate).
    const pairPool = lands.length ? dets.concat(lands) : dets;
    // Kept for rebuildPolylines: the pairing inputs survive setLandmarks
    // so a later setGrenadeTracks (the track stream arriving after the
    // rows) can rebuild the flights without re-bucketing the world.
    pairBasis = { throws, pairPool, bounces };
    rebuildPolylines();
  }

  // pairBasis — the inputs rebuildPolylines needs ({throws, pairPool,
  // bounces}), set by setLandmarks. Null until the first setLandmarks.
  let pairBasis = null;
  // grenadeTracks — the per-match projectile flight tracks
  // (setGrenadeTracks: world.js loadGrenadeTracks → sidecar tracks.json);
  // null = no stream (the stored-endpoint chords joinBounceVerts builds).
  let grenadeTracks = null;
  // fireCells — the per-match inferno cell streams (setFireCells:
  // world.js loadFireCells → sidecar fires.json): a Map
  // `${round}:${infernoEntity}` → cells, or null/absent for no stream
  // (the fixed-radius fire circle — today's draw, the chord equivalent).
  let fireCells = null;

  // setFireCells(cells) — the inferno cell streams. Additive like the
  // other world setters; no rebuild (the lookup is per row per frame).
  function setFireCells(cells) {
    fireCells = cells || null;
  }

  // smokeVoxels — the per-match smoke cell streams (setSmokeVoxels:
  // world.js → the analysis stream's smokes, smokevoxels.js): a Map
  // `${round}:${projectileEntity}` → the smoke's resolved cloud steps,
  // or null/absent for no cells (pending included) (the fixed-radius smoke circle —
  // today's draw, the chord equivalent).
  let smokeVoxels = null;

  // setSmokeVoxels(journals) — the smoke voxel journals. Additive like
  // the other world setters; no rebuild (the lookup is per row per frame).
  function setSmokeVoxels(journals) {
    smokeVoxels = journals || null;
  }

  // Door geometry + timeline → the door draw list. The two arrive on
  // different channels — the MAP geometry with the radar pack
  // (setDoorGeom: preload.js loadPackStage → GET /api/doorgeom/<map>)
  // and the MATCH timeline with the world side channels (setDoorRuns:
  // world.js loadDoors → GET /api/sidecar/<id>/doors) — so either may
  // land first and every assignment recomposes the list from whatever
  // both sides currently hold (composeDoorDraws keeps both inputs).
  // Geometry null (a map without door artifacts) → empty list: there is
  // no honest leaf to draw, timeline or not. Timeline null (the common
  // case: a demo without door entities) → every door at its closed lump
  // pose.
  let doorGeom = null;
  let doorRuns = null;
  let doorDraws = [];
  function setDoorGeom(list) {
    doorGeom = list || null;
    doorDraws = composeDoorDraws(doorGeom, doorRuns);
  }
  // setElevation (preload.js startElevation via replayStages → the analysis
  // stream's `floors` block, built by elevation.js) — the learned floors
  // the elevation marks read. Read fresh on every replay open (the floor
  // scan announces nothing) — see startElevation's header.
  // Null (no data, 404, malformed) → no marks anywhere.
  function setElevation(index) {
    elevIndex = index || null;
  }
  function setDoorRuns(list) {
    doorRuns = list || null;
    doorDraws = composeDoorDraws(doorGeom, doorRuns);
  }

  // rebuildPolylines — THE throw→det pairing pass (was setLandmarks'
  // tail): one polyline per throw, its vertices from the TRUE per-tick
  // track when the projectile's samples cover the flight (trackVerts),
  // else from the stored endpoints (joinBounceVerts — throw → bounces →
  // detonation, today's chord). Called from setLandmarks (rows changed)
  // and from setGrenadeTracks (tracks changed after the rows).
  function rebuildPolylines() {
    polylines = [];
    if (!pairBasis) return;
    const { throws, pairPool, bounces } = pairBasis;
    for (const l of throws) {
      // pair with the nearest detonation/landing of same
      // round+thrower+weapon (weapon equality is sameUtilityWeapon —
      // Molotov ≡ Incendiary, see landmarks.js)
      let best = null;
      let bestDelta = Infinity;
      for (const d of pairPool) {
        if (d.round !== l.round) continue;
        if (l.steamId && d.steamId !== l.steamId) continue;
        if (!sameUtilityWeapon(l.weapon, d.weapon)) continue;
        if (d.tick < l.tick) continue;
        const delta = d.tick - l.tick;
        if (delta < bestDelta) {
          bestDelta = delta;
          best = d;
        }
      }
      const verts = trackVerts(l, best, grenadeTracks) ?? joinBounceVerts(l, best, bounces);
      polylines.push({ from: l, to: best, verts });
    }
  }

  // setGrenadeTracks(tracks) — the per-tick projectile flight tracks
  // (a Map entityId → [{tick,x,y,z}…], or null/absent for no stream).
  // Additive like the other world setters; if the rows were already
  // pushed the flights are rebuilt from the new tracks (the draw order
  // pushes tracks first, so normally rebuildPolylines simply sees them).
  function setGrenadeTracks(tracks) {
    grenadeTracks = tracks || null;
    rebuildPolylines();
  }

  // rebuildRoundCuts — the unified round-boundary cutoffs (roundcut.js:
  // ROUND_POLICY picks the rule per pre-bucketed row, entityEndTick
  // applies min(own end, cut)). Precomputed exactly like killEnds /
  // dropWins so every gated draw loop is ONE Map read per row per frame,
  // never an O(rounds) terminator scan. Called from BOTH setLandmarks
  // (rows / round boundaries changed) and setDecoyPlan (the plan is the
  // 'land' bucket's only draw site) — Replay.svelte arrives in either
  // order, so whichever setter runs last rebuilds all three maps from the
  // inputs it then has.
  function rebuildRoundCuts() {
    const tr = engine ? engine.tickRate : 0;
    areaCuts = new Map();
    popCuts = new Map();
    for (const l of landmarks) {
      const rules = ROUND_POLICY[l.bucket]; // rows arrive bucketed — no
      if (!rules) continue; //                    runtime classification
      if (rules.includes('area')) {
        areaCuts.set(
          l,
          entityEndTick(
            l,
            { policy: 'area', endTick: areaOwnEndTick(l), tickRate: tr },
            roundRows,
          ),
        );
      }
      if (rules.includes('pop')) {
        popCuts.set(l, entityEndTick(l, { policy: 'pop' }, roundRows));
      }
    }
    decoyCuts = new Map();
    for (const p of decoyPlan) {
      // ROUND_POLICY 'land' → 'pop' (the P2 rule): the plan carries the
      // rest tick, not a bucketed row, so the cut is computed from
      // landTick with the same helper — the decoy's rest/noise window
      // never survives the next round_start either.
      decoyCuts.set(p, entityEndTick({ tick: p.landTick }, { policy: 'pop' }, roundRows));
    }
  }

  // areaEnd / popEnd — the precomputed roundCuts read for ONE row, with
  // the canonical roundcut rule as the fallback for any row a map somehow
  // misses (the killEnds fallback pattern: both are built together in
  // rebuildRoundCuts, so the fallback never actually runs). The area's
  // OWN end comes from areaOwnEndTick (recorded `areaEndTick` else the
  // measured fallback), never a caller-supplied lifetime.
  function areaEnd(l) {
    return (
      areaCuts.get(l) ??
      entityEndTick(
        l,
        { policy: 'area', endTick: areaOwnEndTick(l), tickRate: engine ? engine.tickRate : 0 },
        roundRows,
      )
    );
  }

  function popEnd(l) {
    return popCuts.get(l) ?? entityEndTick(l, { policy: 'pop' }, roundRows);
  }

  function setData(newData) {
    store = newData;
    // New frames/ticks: bullet rows carry frame indices into the OLD
    // dataset — clear them (the view re-pushes via setBullets), exactly
    // like the edge-state re-seed this replaced.
    bullets = [];
    chatFitCache.clear(); // the speaker's side (→ head) comes from the store
    fit();
  }

  // setIcons(map): the preloaded equipment icons — { [canonical name]:
  // HTMLImageElement | null }, built by the icon pipeline (another
  // agent's). Call before the first draw (or after it: every setter
  // redraws when the canvas is already sized). Absent/null entries fall
  // back to the text/vector drawing; this never fetches anything.
  function setIcons(map) {
    const t0 = probeStart(); // frameprobe: includes the synchronous draw()
    icons = map || Object.create(null);
    tintCache.clear();
    draw();
    probeEnd('icons.setIcons', t0);
  }

  // setVoices({ colors, speaking }): the voice assignment — colors is
  // indexed by SLOT (null/'' = no assigned color: the dot keeps its
  // plain rim), speaking is (slot, tick) => boolean|null (null when the
  // match has no voice). Both are read as pure functions of tick every
  // draw, so a scrub is always correct.
  function setVoices(v) {
    voiceColors = (v && v.colors) || [];
    voiceSpeaking = (v && v.speaking) || null;
    draw();
  }

  // setSlotPresence(fn): the marker-presence gate (see the slotPresence
  // declaration) — fn is (slot, tick) => boolean. The view pushes THE
  // same predicate its cards render through (playerConnected →
  // playercard.js presentAt), so a dot can never be visible while its
  // card is hidden or vice versa. null/absent clears the gate (every
  // slot visible).
  function setSlotPresence(fn) {
    slotPresence = typeof fn === 'function' ? fn : null;
    draw();
  }

  // setCameraPresence(fn): the smart camera's framing gate (see the
  // cameraPresence declaration) — fn is (slot, tick) => boolean, the card
  // presence rule only (the view pushes playerConnected). Set apart from
  // setSlotPresence so a radar hide never reaches the camera. null/absent
  // clears it (every slot counts).
  function setCameraPresence(fn) {
    cameraPresence = typeof fn === 'function' ? fn : null;
    draw();
  }

  // setTeamTint(fn): the team tint (see the teamTintOf declaration) — fn is (slot) => 'hidden' |
  // 'shown' | null. Read every draw, so a hide toggle is seen on the redraw it triggers.
  function setTeamTint(fn) {
    teamTintOf = typeof fn === 'function' ? fn : null;
    draw();
  }

  // setSoundPulseGate(fn, keyFn): the sound pulse's audibility test — fn(bucket,
  // group, pos) → true when the replay would PLAY that sound now (soundpulse.js
  // soundHeard; the live engine and the export each supply their own). No
  // gate (null) means no pulse: a pulse only ever shows a sound that plays.
  // keyFn() → a string of what the gate reads besides a cue's position (the
  // live engine's pulseKey: bus volumes, mutes, the attenuation view). It is
  // read on each pulse index build, so a fader or mute change rebuilds the
  // index; absent, the gate is taken as constant.
  let soundPulseGate = null;
  // The extracted HE blast reach (setHeBlastReach); null until known.
  let heBlastReachU = null;
  let soundPulseKeyOf = null;
  // setHeBlastReach(u): the extracted HE blast reach in world units (game_settings
  // weapon_hegrenade.m_flRange), or null while unknown. An unknown reach draws no HE blast circle.
  function setHeBlastReach(u) {
    heBlastReachU = Number.isFinite(u) && u > 0 ? u : null;
    draw();
  }
  function setSoundPulseGate(fn, keyFn) {
    soundPulseGate = typeof fn === 'function' ? fn : null;
    soundPulseKeyOf = typeof keyFn === 'function' ? keyFn : null;
    draw();
  }
  // setPlayerSoundCues(fn): fn() → the maker cues the playback reads (sfx.js
  // playerSoundCues: footsteps, detonations, throws, plant and defuse). The same
  // array until the playback's lists change, so the index is keyed on identity.
  let playerSoundCuesOf = null;
  function setPlayerSoundCues(fn) {
    playerSoundCuesOf = typeof fn === 'function' ? fn : null;
    draw();
  }

  // The pulse index (soundpulse.js buildPulseIndex): built once per change of
  // the shot list, the maker cues, the team tint, the gate or its key, and
  // kept until one changes. A draw then only reads the window of the index that
  // its bloom covers (pulsesFromIndex), never the whole match.
  let pulseCache = null;
  // soundCueAt(c) — where a maker cue happened: its own position, or the
  // maker's sampled position at the cue's frame (a footstep carries none).
  function soundCueAt(c) {
    return c.pos || stepPosAt(c);
  }
  function pulseIndexes() {
    const cues = playerSoundCuesOf ? playerSoundCuesOf() || [] : [];
    const gateKey = soundPulseKeyOf ? soundPulseKeyOf() : '';
    // The team tint per slot: a hide/show change moves the hidden team, and the
    // tint function itself is the same closure, so the signature is read here.
    const tint = (players || []).map((_, i) => teamTintOfSlot(i)).join(',');
    const c = pulseCache;
    if (c && c.bullets === bullets && c.cues === cues && c.tint === tint
        && c.gate === soundPulseGate && c.gateKey === gateKey) return c;
    const tr = engine.tickRate;
    const cycleTicks = VOICE_BLOOM_PERIOD_S * tr;
    // A team maker (plant, defuse) is on the hidden team at the cue's own tick
    // (teamMakerHidden): sides swap at half-time and in overtime.
    const sideAtTick = (slot, tick) => {
      const f = engine.frameForTick(Math.max(engine.firstTick, tick));
      return Number.isFinite(f) ? sideAtFrame(slot, f) : '';
    };
    const shots = buildPulseIndex(bullets, {
      plan: (b) => (Number.isInteger(b.slot) && teamTintOfSlot(b.slot) === 'hidden'
        ? { chain: `g${b.slot}`, thin: true } : null),
      heard: (b) => {
        const p = playerPosAt(b.slot, b.frame);
        return !!p && soundPulseGate('guns', b.weapon, p);
      },
      cycleTicks,
    });
    const sounds = buildPulseIndex(cues, {
      plan: (c) => {
        if (c.maker) {
          const hidden = teamMakerHidden({ maker: c.maker, tick: c.tick, slots: store.slots.length, tintOf: teamTintOfSlot, sideAt: sideAtTick });
          return hidden ? { chain: null, thin: false } : null;
        }
        const slot = slotOfSteam.get(String(c.steamId || ''));
        if (slot == null || teamTintOfSlot(slot) !== 'hidden') return null;
        // Footsteps (and landings, a footstep-bucket cue) are one stream per
        // maker: thinned. Throws, detonations and the rest are each a pulse.
        if (c.bucket === 'footsteps') return { chain: `s${slot}|footsteps`, thin: true };
        return { chain: null, thin: false };
      },
      heard: (c) => {
        const p = soundCueAt(c);
        return !!p && soundPulseGate(c.bucket || 'utility', c.name, p);
      },
      cycleTicks,
    });
    pulseCache = { bullets, cues, tint, gate: soundPulseGate, gateKey, shots, sounds };
    return pulseCache;
  }

  // drawSoundPulses(tick) — the red SOUND PULSE: one bloom per sound a hidden
  // team made that the replay would play (see pulseIndexes; gunfire and footsteps
  // are one bloom per burst cycle, everything else is one bloom each). Pinned to
  // the sound's own point (a shot: the shooter's frame; a team's plant or defuse:
  // the bomb), never moving with the player. The look is the talking bloom's
  // (same size and duration, in the hidden team's red) with a dark outline so it
  // reads on sand and dark maps as well as the white talking bloom does, and a
  // slightly slower fade. Nothing while no team is hidden.
  // heardByShownAt(slot, tick) — a hidden player is visible to the shown team at this tick. The same
  // source as the last-seen question mark (drawQuestionMarks): the player's enemy-visibility ranges
  // (enemyRangesOf), and a force-revealed player (opponentDeadOf) who is on the radar. With no
  // visibility data for the match (enemyRangesOf unset) nothing is visible, so the cue draws as before.
  function heardByShownAt(slot, tick) {
    if (opponentDeadOf && opponentDeadOf(slot, tick) === true) return true;
    const ranges = enemyRangesOf ? enemyRangesOf(slot, tick) : null;
    if (!ranges) return false;
    for (const r of ranges) if (tick >= r.start_tick && tick <= r.end_tick) return true;
    return false;
  }
  function drawSoundPulses(tick) {
    if (!teamTintOf || !soundPulseGate || !store) return;
    const idx = pulseIndexes();
    const tr = engine.tickRate;
    const hits = pulsesFromIndex(idx.shots, tick, tr, VOICE_BLOOM_PERIOD_S)
      .map(({ row }) => ({ row, shot: true }))
      .concat(pulsesFromIndex(idx.sounds, tick, tr, VOICE_BLOOM_PERIOD_S).map(({ row }) => ({ row, shot: false })));
    for (const h of hits) {
      const row = h.row;
      // A hidden player's sound is a visual cue only while no shown-team player sees them.
      // A team maker (a plant, a defuse) has no player to test: it always draws.
      const slot = h.shot ? row.slot : slotOfSteam.get(String(row.steamId || ''));
      if (slot != null && heardByShownAt(slot, tick)) continue;
      const p = h.shot ? playerPosAt(row.slot, row.frame) : soundCueAt(row);
      if (!p) continue;
      const bloom = shotBloom(tick, row.tick, tr, dotRadiusAt(p.z));
      if (!bloom) continue;
      // A slower fade than the talking bloom's linear one: the same peak alpha
      // holds longer, so the red stays visible as the ring grows.
      const alpha = VOICE_BLOOM_MAX_A * (1 - bloom.k * bloom.k);
      // One px heavier than the talking bloom's stroke: red carries less light than white.
      const w = 2.5 * (1 - bloom.k) + 2;
      const c = worldToScreen(p.x, p.y, p.z, scr1);
      // The dark outline under the red stroke: the contrast the talking bloom gets
      // from white, so the red reads on a light map too.
      if (hvMode) {
        ctx.globalAlpha = alpha;
        hvRing(c.x, c.y, bloom.radius, w);
        ctx.globalAlpha = 1;
      } else {
        ctx.strokeStyle = `rgba(0,0,0,${(0.55 * alpha).toFixed(3)})`;
        ctx.lineWidth = w + 2;
        ctx.beginPath();
        ctx.arc(c.x, c.y, bloom.radius, 0, Math.PI * 2);
        ctx.stroke();
      }
      ctx.strokeStyle = rgbaOf(HIDDEN_TEAM_RED, alpha);
      ctx.lineWidth = w;
      ctx.beginPath();
      ctx.arc(c.x, c.y, bloom.radius, 0, Math.PI * 2);
      ctx.stroke();
      ctx.fillStyle = rgbaOf(HIDDEN_TEAM_RED, 0.7 * (1 - bloom.k));
      ctx.beginPath();
      ctx.arc(c.x, c.y, 3 * (1 - bloom.k) + 1, 0, Math.PI * 2);
      ctx.fill();
    }
  }

  // setEnemyRanges(fn): the enemy-visibility ranges per slot (see the enemyRangesOf declaration).
  function setEnemyRanges(fn) {
    enemyRangesOf = typeof fn === 'function' ? fn : null;
    draw();
  }

  // setOpponentDead(fn): the reveal input (see the opponentDeadOf declaration) — fn is (slot, tick) => boolean.
  function setOpponentDead(fn) {
    opponentDeadOf = typeof fn === 'function' ? fn : null;
    draw();
  }

  // setSideInsets(left, right): the CSS px the host covers at the stage's
  // left and right edges (theater mode's floating player-card columns). The
  // smart camera fits and centres in the band they leave open, so a framed
  // player is never hidden under a card. Non-finite or negative values count
  // as 0; 0/0 restores the full-canvas fit. A change re-eases smart mode.
  function setSideInsets(left, right) {
    const l = Number.isFinite(left) && left > 0 ? left : 0;
    const r = Number.isFinite(right) && right > 0 ? right : 0;
    if (l === sideInsets.left && r === sideInsets.right) return;
    sideInsets.left = l;
    sideInsets.right = r;
    draw();
  }

  // setFeedFloor(v): the stage y below which the kill feed may not draw. v is a
  // number (a measured floor, live theater) or a function (frame, tick, cssH) →
  // number|null (the export, whose card column moves with the frame). null, or
  // a non-finite number, is no floor: the stage height stands in for it, so the
  // feed fills the stage. The budget rule is killfeed.js feedRowBudget.
  let feedFloor = null;
  function setFeedFloor(v) {
    const next = typeof v === 'function' ? v : Number.isFinite(v) ? v : null;
    // A measured number that did not move paints nothing new; a function floor may change per frame.
    if (typeof next !== 'function' && next === feedFloor) return;
    feedFloor = next;
    draw();
  }

  // setChatFloor(v): the stage y the chat's top row may not rise above — the
  // top row must start at or below v. v is a number (live theater: the left card
  // column's bottom edge) or a function (frame, tick, cssH) → number|null (the
  // export). null, or a non-finite number, is no floor: the chat fills the stage
  // upward. Separate from the feed floor. The budget rule is killfeed.js chatRowBudget.
  let chatFloor = null;
  function setChatFloor(v) {
    const next = typeof v === 'function' ? v : Number.isFinite(v) ? v : null;
    if (typeof next !== 'function' && next === chatFloor) return;
    chatFloor = next;
    draw();
  }

  // setPostPaint(fn): the paint hook above. fn(ctx, info); null/absent clears it.
  function setPostPaint(fn) {
    postPaint = typeof fn === 'function' ? fn : null;
  }

  // setBlinds(rows): the flash-white overlay input — [{slot, tick, ms}]
  // rows (the view joined the blind events with the narrow flash-duration
  // read by seq and resolved each victim to its slot). Bucketed per slot
  // exactly like `damages` in setLandmarks; a row without a usable slot,
  // tick or positive duration is dropped here too (defensive — the view
  // already filters). Absent/null clears the overlay.
  function setBlinds(rows) {
    blinds = [];
    for (const b of rows || []) {
      if (!b || !Number.isFinite(b.tick) || !(b.ms > 0)) continue;
      if (!Number.isInteger(b.slot) || b.slot < 0) continue;
      (blinds[b.slot] || (blinds[b.slot] = [])).push({ tick: b.tick, ms: b.ms });
    }
    draw();
  }

  // setChat(rows): the in-game chat input — raw ChatRow rows (the view
  // fetched ALL rounds with round -1; the renderer scopes them to the
  // round containing the playhead, the same clearing/scrub rule the kill
  // feed uses). Pure data like setBlinds/setLandmarks: stored verbatim —
  // no side, no normalization, no filtering happens here (drawChat
  // resolves each speaker's side at the message tick and composes the
  // row's channel tag — [ALL]/[T]/[CT] — from the row's own `channel`)
  // and redraws.
  function setChat(rows) {
    chats = rows || [];
    chatFitCache.clear(); // new rows → new cuts (the key space changes)
    draw();
  }

  // setBullets(rows): the tracer rows — {tick, frame, slot, weapon},
  // globally tick-sorted, gun-only and freeze-filtered by lib/replay/
  // bullets.js deriveBullets (the ONE filter: magAmmo step = a bullet —
  // see bullets.js's header; the sfx engine gets the SAME rows, so a
  // tracer and its gunshot can never disagree). Every row animates a
  // tracer. Stored
  // verbatim like setLandmarks: pure data, redraw on set; the renderer
  // re-derives NOTHING here — it only travels and paints what arrives.
  // Absent/null clears the tracers.
  function setBullets(rows) {
    bullets = rows || [];
    draw();
  }

  // setDecoyPlan(plan): the decoy rest/noise rows from lib/replay/decoy.js
  // buildDecoyPlan ({landTick, detTick, x, y, side, weapon, shots} — world
  // coords, one entry per decoy that came to rest AND whose explosion the
  // demo recorded). Stored verbatim like setBullets (pure data, redraw on
  // set): the renderer re-derives NOTHING — drawGrenades windows the rows
  // by tick (rest icon while landTick ≤ tick < detTick, one white
  // shotBloom per shot; plus the roundcut P2 cut at the next round_start,
  // so the window never survives into the next round) and the sfx engine
  // plays the SAME shots (the bullets.js one-plan-two-consumers pattern).
  // Absent/null clears.
  function setDecoyPlan(plan) {
    decoyPlan = plan || [];
    rebuildRoundCuts(); // the plan is the 'land' bucket's only draw site
    draw();
  }

  // setStateIndex(index): lib/replay/state.js buildStateIndex output (or
  // null — no state stream). Only the carried-C4 badge
  // reads it now (slotStateAt in drawPlayers); tracers are NOT armed
  // from the state stream — they arrive pre-derived via setBullets.
  function setStateIndex(index) {
    stateIndex = index || null;
    draw();
  }

  // setSideIndex(index): lib/replay/sides.js sideIndex over the match's stored
  // rounds, round sides and teams rows. The dead-frame side and the thrower and
  // smoke tints read it; a pending analysis pushes an index with no teams rows.
  function setSideIndex(index) {
    sides = index || null;
    draw();
  }

  function panBy(dx, dy) {
    if (camMode === 'smart') takeOver(); // manual drag → free camera
    const s = cam.fit * cam.zoom;
    const ox = cam.cx;
    const oy = cam.cy;
    cam.cx -= dx / s;
    cam.cy -= dy / s;
    boundCamera(ox, oy);
  }

  // boundCamera: the free camera's centre stays within the pan bound (radarview.js camPanBounds,
  // the clampPan rule on the visible band), and a centre the view already has outside it may
  // only come nearer (clampCamCenter). The smart camera and follow never come here.
  function boundCamera(oldX, oldY) {
    const s = cam.fit * cam.zoom;
    const bx = camPanBounds({ ext: extW, s, stage: cssW, lead: sideInsets.left, trail: sideInsets.right });
    const by = camPanBounds({ ext: extH, s, stage: cssH });
    cam.cx = clampCamCenter(cam.cx, bx, oldX);
    cam.cy = clampCamCenter(cam.cy, by, oldY);
  }

  function zoomAt(factor, sx, sy) {
    // FOLLOW keeps the camera: the wheel changes ONLY the scale — it
    // never takeOver()s to free (that would release follow through
    // onUserCamera) and never anchors on the cursor. draw() re-centers
    // on the followed player every frame, so the zoom reads as scaling
    // around THEM. Free (and the non-following smart takeover below)
    // keep the cursor-anchored behavior exactly.
    const following = engine.state.followSlot != null;
    if (!following && camMode === 'smart') takeOver(); // manual wheel → free camera
    let bx = 0;
    let by = 0;
    if (!following) {
      screenToImage(sx, sy);
      bx = imgPt.x;
      by = imgPt.y;
    }
    // Clamp the on-screen scale (fit-relative zoom × fit), not the raw
    // ratio: ZOOM_MIN/MAX are about how much map is visible, so they
    // must mean the same thing whatever the canvas/image size is.
    const eff = Math.max(ZOOM_MIN, Math.min(ZOOM_MAX, cam.fit * cam.zoom * factor));
    const ox = cam.cx;
    const oy = cam.cy;
    cam.zoom = eff / cam.fit;
    if (following) return; // the center belongs to the followed player
    const s = cam.fit * cam.zoom;
    cam.cx = bx - (sx - cssW / 2) / s;
    cam.cy = by - (sy - cssH / 2) / s;
    boundCamera(ox, oy);
  }

  // --- smart camera ---------------------------------------------------------

  // takeOver: user panned/zoomed while smart — drop to free for the
  // session and tell the caller (Replay updates its selector; the pref
  // keeps the explicit choice, so the next entry starts smart again).
  function takeOver() {
    camMode = 'free';
    cancelEase();
    if (onUserCamera) onUserCamera();
  }

  function cancelEase() {
    if (easeRaf) cancelAnimationFrame(easeRaf);
    easeRaf = 0;
  }

  // setDropLayers({guns, util, kits}) — the drop layer's visibility
  // toggle (the FIRST layer toggle in this file: everything else draws
  // whatever rows arrive, but drops are opt-in per category — the
  // toolbar popover's three checkboxes, ALL OFF by default / unset pref).
  // Only gates WHICH categories drawDrops paints; the rows themselves
  // keep arriving via setLandmarks either way, so flipping a box is a
  // pure visibility change — redraw now, and every later draw re-derives
  // from tick alone (scrub-safe like every layer).
  function setDropLayers(layers) {
    dropLayers = {
      guns: !!(layers && layers.guns),
      util: !!(layers && layers.util),
      kits: !!(layers && layers.kits),
    };
    draw();
  }

  // setKitEvidence(ev) — the defuse-kit evidence bundle (the view
  // builds it ONCE with lib/replay/kits.js buildKitEvidence and pushes
  // it beside setLandmarks). ev.drops is Map<kit drop row, {from, to}>;
  // anything else (absent / malformed / a match with no kit rows) reads
  // as an EMPTY map, so drawDrops draws no kit marker — fail-soft to
  // nothing, never a guessed window. The defuse ring's length no longer
  // reads the kit probe: it is the demo's defuseS for the attempt
  // (setLandmarks defuseStartS).
  function setKitEvidence(ev) {
    kitWins = ev && ev.drops instanceof Map ? ev.drops : new Map();
    draw();
  }

  // setBombActions — the producer's plant/defuse ATTEMPT pairing (the
  // analysis stream `bomb`, analytics.ActionIntervals), grouped by the
  // ACTOR's slot for the per-dot progress ring. setLandmarks pairs
  // nothing: the interval rule lives producer-side and Replay reads the
  // stored pairs (the throw-snapshot precedent). An empty list (a
  // pending stream) clears every ring — no attempt, never a guessed one.
  // Pure data, redraw on set (the setKitEvidence additive-setter
  // contract); the ring's FRACTION still reads actionDurationTicks' fixed
  // game duration at draw, never the interval's own span.
  function setBombActions(intervals) {
    actionBySlot = new Map();
    for (const iv of intervals || []) {
      const slot = slotOfSteam.get(String(iv.steamId || ''));
      if (slot == null) continue; // an actor outside the roster has no dot to ring
      const arr = actionBySlot.get(slot);
      if (arr) arr.push(iv);
      else actionBySlot.set(slot, [iv]);
    }
    draw();
  }

  // setAliveCounts — the AliveCounts derivation's stored rows (the
  // analysis stream `alive`), behind the HUD's per-side alive flank.
  // The rule: the last row at or before the playhead OF THE CURRENT
  // ROUND answers (hudAliveCounts); a playhead before the round's first
  // counting kill — or a round the derivation has no rows for — has no
  // stored answer, and the flank keeps its frame-state read there (the
  // state stream's own alive flags), never a guessed count. Empty while
  // the analysis is pending.
  function setAliveCounts(rows) {
    aliveRows = rows || [];
    draw();
  }

  // setFollowPoint(fn | null): the optional point follow. fn(tick) returns the world point {x,y,z}
  // the camera centres on, or null to fall back to normal framing; null clears it (the loop reset
  // and the view's unmount). Ignored while a slot is followed (engine.setFollow wins).
  function setFollowPoint(fn) {
    followPoint = typeof fn === 'function' ? fn : null;
    requestDraw();
  }

  // setCameraMode: 'smart' | 'free' (anything else reads as free).
  // Switching to smart re-arms the ease from wherever the camera is —
  // the target is computed on the next draw, never snapped to.
  function setCameraMode(mode) {
    const next = mode === 'smart' ? 'smart' : 'free';
    if (next === camMode) return;
    camMode = next;
    lastEaseT = 0;
    if (next === 'smart') {
      posEasing = false;
      zoomEasing = false;
    }
    else cancelEase();
    draw();
  }

  // setFreeScreenScale(s): a fixed free-mode view at screen scale s (canvas px per image px, i.e.
  // fit * zoom). The smart camera's band (SMART_ZOOM_MIN..ZOOM_MAX) clamps only the smart ease, so
  // a caller that sets a fixed view owns the number. resize() refits the camera (fit() resets the
  // zoom), so a caller re-applies this after a size change.
  function setFreeScreenScale(s) {
    setCameraMode('free');
    if (!(s > 0) || !(cam.fit > 0)) return;
    cam.zoom = s / cam.fit;
    draw();
  }

  // smartTarget: the bounding box of everything that must stay on
  // screen — ALIVE players (the store only samples alive slots; a dead
  // player has no current position and their last spot would pin the
  // view to a ghost) plus the ACTIVE bomb: planted (the bombEndTick
  // window) or dropped (bomb.js evidence). A carried bomb needs no
  // point of its own — its carrier is an alive player. Returns null
  // when there is nobody to frame (hold the current view).
  function smartTarget() {
    let minX = Infinity;
    let minY = Infinity;
    let maxX = -Infinity;
    let maxY = -Infinity;
    const img = { x: 0, y: 0 };
    const add = (wx, wy, z) => {
      worldToImage(wx, wy, img, z); // the entity's OWN panel (multi-floor)
      if (img.x < minX) minX = img.x;
      if (img.x > maxX) maxX = img.x;
      if (img.y < minY) minY = img.y;
      if (img.y > maxY) maxY = img.y;
    };
    const tick = engine.state.tick;
    for (let slot = 0; slot < store.slots.length; slot++) {
      // A slot outside its card presence window is not on screen — it must
      // not pull the camera either. The camera reads the card rule only
      // (cameraPresence), never the radar hide: a hidden team frames as
      // if nothing were hidden.
      if (cameraPresence && !cameraPresence(slot, tick)) continue;
      engine.lerpAt(slot, tmp);
      if (tmp.alive && Number.isFinite(tmp.x)) add(tmp.x, tmp.y, tmp.z);
    }
    const tr = engine.tickRate;
    for (const l of plants) {
      if (!hasPos(l)) continue;
      // INCLUSIVE of the cutoff tick, deliberately: at the cutoff (the
      // explosion, or the round's end) the bomb is still the thing the
      // frame must frame — the blast is what the viewer needs to see —
      // and one tick later the next round's players own the view. No
      // boundary-stuck risk here (unlike drawBomb): easing a camera
      // point is not a painted marker, so the death-X `>=` rule does not
      // apply — see drawBomb for the drawing boundary.
      if (tick >= l.tick && tick <= bombEndTick(l, tr, explodes, defuses, roundRows)) {
        add(l.x, l.y, l.z);
      }
    }
    const ev = bombEvidenceAt(bombEv, tick);
    if (ev && ev.state === 'dropped' && hasBombPos(ev)) add(ev.x, ev.y, ev.z);
    if (!(minX <= maxX)) return null;
    return smartCamTarget({ minX, minY, maxX, maxY }, cssW, cssH, {
      extW,
      extH,
      sideL: sideInsets.left,
      sideR: sideInsets.right,
      topInset: smartHudTop(),
      maxZoom: smartZoomLimit(),
    });
  }

  // smartZoomLimit — the smart camera's world-space zoom cap for the current
  // canvas and map (smartZoomCap). The largest panel scale is the one that
  // stays on screen for every layer; an unset scale falls back inside smartZoomCap.
  function smartZoomLimit() {
    // Without a real map transform (the blank coordinate grid) the world units are
    // invented from the sample extents (reproject), so there is no map height to
    // measure: the fixed ceiling holds, exactly as before the world limit.
    if (!(packTf && Number.isFinite(packTf.posX))) return SMART_ZOOM_MAX;
    let worldPerPx = 0;
    for (const p of panels) if (p.tf && p.tf.scale > worldPerPx) worldPerPx = p.tf.scale;
    return smartZoomCap(cssH, worldPerPx, cam.fit);
  }

  // smartHudTop — the score/timer band the smart framing keeps clear. The
  // same inputs drawHUD paints from (the hud payload's lines, the hud layer,
  // and the master overlay gate), so the margin is off whenever no box is drawn.
  function smartHudTop() {
    return hudTopBandPx(hudLineCount(hud), overlaysVisible && overlayLayers.hud);
  }

  // stepSmart eases cam one step toward the fitted target (log-space
  // zoom so in/out feel symmetric) and records convergence.
  function stepSmart(now) {
    const target = smartTarget();
    if (!target) {
      restSmart(); // nothing to frame — hold the view
      lastEaseT = now;
      return;
    }
    // lastEaseT 0 (a fresh mode switch, or an export clock still at 0) takes the clamped first
    // step on both the live and the export path; the clamp is a pure function of the step count.
    let dt = lastEaseT ? (now - lastEaseT) / 1000 : SMART_DT_CLAMP;
    lastEaseT = now;
    dt = Math.max(0, Math.min(SMART_DT_CLAMP, dt));
    const geo = { cssW, cssH, dpr };
    // The deadband decides only whether to ease this frame. The error is taken against the
    // CURRENT target, so a group that holds still keeps tracking the target; nothing is banked.
    const before = camErrPx({ cx: cam.cx, cy: cam.cy, s: cam.fit * cam.zoom }, target, geo);
    if (!posEasing && before.pos > SMART_MOVE_POS_PX) posEasing = true;
    if (!zoomEasing && before.zoom > SMART_MOVE_ZOOM_PX) zoomEasing = true;
    if (posEasing) {
      cam.cx = easeValue(cam.cx, target.cx, dt, SMART_TAU_CENTER);
      cam.cy = easeValue(cam.cy, target.cy, dt, SMART_TAU_CENTER);
    }
    if (zoomEasing) {
      // Ease in SCREEN scale — that is what target.s is — and clamp there
      // too: the smart bounds (and the manual zoom band) are about how much
      // map fits the CANVAS, not about the fit-relative zoom ratio. Storing
      // s/fit keeps every consumer (wheel, pan, smoke radii) on one scale.
      const s = Math.max(
        SMART_ZOOM_MIN,
        Math.min(
          Math.max(ZOOM_MAX, smartZoomLimit()),
          Math.exp(easeValue(Math.log(cam.fit * cam.zoom), Math.log(target.s), dt, SMART_TAU_ZOOM)),
        ),
      );
      cam.zoom = s / cam.fit;
    }
    const after = camErrPx({ cx: cam.cx, cy: cam.cy, s: cam.fit * cam.zoom }, target, geo);
    if (posEasing && after.pos <= SMART_STOP_POS_PX) posEasing = false;
    if (zoomEasing && after.zoom <= SMART_STOP_ZOOM_PX) zoomEasing = false;
    smartMoving = posEasing || zoomEasing;
  }

  // restSmart — the smart camera has no target to ease toward (or a point/follow owns it): both
  // groups go idle, so the next target starts from the hysteresis band, not from a stale ease.
  function restSmart() {
    posEasing = false;
    zoomEasing = false;
    smartMoving = false;
  }

  // The settle loop: draw() arms it while the smart camera has not
  // converged (a paused seek, a mode switch — anywhere nothing else
  // redraws). While the engine is PLAYING its own per-frame draw() has
  // already eased, so the loop just stays armed instead of double-
  // drawing. It stops on convergence, on 'free', or on follow.
  function easeTick() {
    easeRaf = 0;
    if (camMode !== 'smart') return;
    const st = engine.state;
    if (st.followSlot != null) return; // follow owns the camera
    if (st.playing) {
      if (smartMoving) easeRaf = requestAnimationFrame(easeTick);
      return;
    }
    draw();
  }

  // A theme or colorblind switch repaints a paused replay: the stage tones are re-read on the
  // next draw, and nothing else in the canvas redraws on its own.
  const offChartTheme = onChartThemeChange(() => requestDraw());

  function destroy() {
    offChartTheme();
    destroyed = true;
    offTiles();
    cancelEase();
    if (drawRaf) {
      cancelAnimationFrame(drawRaf);
      drawRaf = 0;
    }
    drawDirty = false;
  }

  // --- layers ----------------------------------------------------------------

  function drawGrid() {
    ctx.fillStyle = '#0a0d12';
    ctx.fillRect(0, 0, cssW, cssH);
    const s = cam.fit * cam.zoom;
    ctx.strokeStyle = 'rgba(215, 221, 232, 0.06)';
    ctx.lineWidth = 1;
    ctx.beginPath();
    const step = 64; // image px (= 64 * scale world units)
    const gx0 = Math.floor(screenToImage(0, 0).x / step) * step;
    const gy0 = Math.floor(screenToImage(0, 0).y / step) * step;
    const brX = screenToImage(cssW, cssH).x;
    const brY = screenToImage(cssW, cssH).y;
    for (let gx = gx0; gx <= brX; gx += step) {
      // vertical grid line at image x = gx
      const sx = cssW / 2 + (gx - cam.cx) * s;
      ctx.moveTo(sx, 0);
      ctx.lineTo(sx, cssH);
    }
    for (let gy = gy0; gy <= brY; gy += step) {
      const sy = cssH / 2 + (gy - cam.cy) * s;
      ctx.moveTo(0, sy);
      ctx.lineTo(cssW, sy);
    }
    ctx.stroke();
    // extent border — ONE per panel (a layered pack outlines each radar;
    // a single panel draws exactly the old rect).
    ctx.strokeStyle = 'rgba(58, 67, 86, 0.9)';
    ctx.lineWidth = 2;
    const oy = cssH / 2 - cam.cy * s;
    for (const p of panels) {
      const ox = cssW / 2 + (p.offsetX - cam.cx) * s;
      ctx.strokeRect(ox, oy, p.width * s, p.height * s);
    }
  }

  // radarMoving — drawRadar's resample-quality motion signal: whether the
  // camera moved beyond the STOP band (SMART_STOP_*, device px) since the
  // PREVIOUS radar draw. READ-ONLY — drawRadar records camSeen itself
  // after painting — so the radar-cache key can ask the SAME question
  // before deciding hit/miss without changing the answer: one predicate,
  // two call sites (radarLayerKey + drawRadar), never a divergence.
  // camSeen starts unset: the FIRST radar draw records without reacting
  // (null → not moving → paints at 'high', the one-frame-stale
  // initialisation the policy has always had).
  function radarMoving() {
    if (camSeen.cx == null) return false;
    const s = cam.fit * cam.zoom;
    const e = camErrPx(
      { cx: cam.cx, cy: cam.cy, s },
      { cx: camSeen.cx, cy: camSeen.cy, s: cam.fit * camSeen.zoom },
      { cssW, cssH, dpr },
    );
    return e.pos > SMART_STOP_POS_PX || e.zoom > SMART_STOP_ZOOM_PX;
  }

  // radarLayerKey — the radar cache's key: every input the radar layer's
  // pixels read (see the cache block by tintCache for the design).
  //   size     — CSS size AND the device-pixel backing store (a dpr change
  //              resizes canvas.width even when the CSS size holds)
  //   rects    — each panel's DEVICE-pixel rect (radarPanelRect, tileRect for a
  //              tile panel): the quantized geometry drawRadar paints. The raw
  //              camera floats are NOT in the key: a sub-pixel drift that moves
  //              no device edge leaves the drawn layer identical, so it must hit.
  //   epoch    — packEpoch: the panels' identity (tile sets, offsets,
  //              extents — bumped by every reproject)
  //   quality  — radarMoving()'s 'h'/'m', the smoothing policy drawRadar applies
  //              to the tiles; '-' when no panel draws tiles (the backdrop does not
  //              depend on the motion).
  //   tiles    — tilesTick: a tile that arrives is a new key.
  function radarLayerKey() {
    let rects = '';
    const s = cam.fit * cam.zoom;
    let tiled = false;
    for (const p of panels) {
      if (p.tiles) {
        tiled = true;
        rects += `${tileRect(p, s).join(',')};`;
      } else {
        rects += `${radarPanelRect(p, s).join(',')};`;
      }
    }
    return (
      `${cssW}x${cssH}#${canvas.width}x${canvas.height}#dpr${dpr}` +
      `#${rects}` +
      `#${packEpoch}#${tiled ? (radarMoving() ? 'm' : 'h') : '-'}` +
      (tiled ? `#tiles${tilesTick}` : '')
    );
  }

  // radarPanelRect — panel p's drawn rectangle at the current camera (see
  // radarDeviceRect, the pure rounding rule).
  const radarPanelRect = (p, s) => radarDeviceRect(p, { cssW, cssH, cx: cam.cx, cy: cam.cy, s, dpr, round: radarRound });

  // blitRadarCache — the cache HIT: clear the visible canvas and paint
  // the cached layer back 1:1. The identity transform matters: the cache
  // is stored in DEVICE pixels (round(cssW·dpr) wide) while ctx runs
  // under the dpr transform, so drawing it in user space would resample
  // by the sub-pixel rounding remainder and blur the copy. save/restore
  // scopes the transform swap to exactly this blit.
  function blitRadarCache(slot) {
    ctx.save();
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.clearRect(0, 0, slot.canvas.width, slot.canvas.height);
    ctx.drawImage(slot.canvas, 0, 0);
    ctx.restore();
    // …then replay the context residue the skipped path would have left —
    // drawRadar's smoothing state plus any context state a radar pass
    // writes, captured VERBATIM at snapshot time (whatever it actually
    // left, culling included — no re-derived list to drift): the layers
    // above must see EXACTLY the state a miss would leave — a trail
    // stroke records the fillStyle in force, hudBox captures ctx.font as
    // its baseFont — or a hit would paint differently from a miss. The
    // blit runs FIRST: today's radar drawImage happens before any dynamic
    // layer paints anything, and a replayed shadowBlur could otherwise
    // shadow it.
    const r = slot.residue;
    ctx.imageSmoothingEnabled = r.imageSmoothingEnabled;
    ctx.imageSmoothingQuality = r.imageSmoothingQuality;
    ctx.font = r.font;
    ctx.textAlign = r.textAlign;
    ctx.textBaseline = r.textBaseline;
    ctx.fillStyle = r.fillStyle;
    ctx.shadowColor = r.shadowColor;
    ctx.shadowBlur = r.shadowBlur;
  }

  // snapshotRadarCache — the cache MISS store: copy the JUST-drawn radar
  // layer into the one offscreen canvas and remember the key. draw()
  // calls this immediately after clearRect + drawRadar, BEFORE any dynamic
  // layer paints, so the visible canvas holds exactly the layer. The copy
  // is device-pixel 1:1 (the cache ctx is never transformed) and starts
  // from a full clearRect — without it, transparent layer regions would
  // leak the previous entry's pixels through the source-over blit. The
  // cache canvas is resized in place whenever the backing store changed —
  // one canvas total, never accumulated. The residue capture is the
  // complete set the radar pass can write (the smoothing state, plus the
  // font/align/baseline/fill/shadow the pass leaves in force — today only
  // the smoothing fields are written here, but a miss must still hand the
  // layers above exactly the state a miss has always handed them): if the radar pass
  // grows a new state write, add it here — a missed field means a hit
  // would diverge from a miss.
  function snapshotRadarCache(key) {
    if (radarCache.dead) return; // disarmed below: every draw misses (today's path)
    const slot = radarCache.cold; // the least recently used slot gives way
    if (!slot.ctx) {
      try {
        const cv = document.createElement('canvas');
        slot.ctx = cv.getContext('2d');
        if (slot.ctx) slot.canvas = cv;
      } catch {
        // no document / factory here (exotic host) — fall through to disarm
      }
      if (!slot.ctx) {
        // Fail SOFT like tintedIcon: without an offscreen the cache simply
        // never stores — every draw takes the miss path (byte-for-byte
        // today's behavior) instead of throwing mid-frame.
        radarCache.dead = true;
        return;
      }
    }
    if (slot.canvas.width !== canvas.width || slot.canvas.height !== canvas.height) {
      slot.canvas.width = canvas.width; // assigning a size CLEARS it
      slot.canvas.height = canvas.height;
    }
    slot.ctx.clearRect(0, 0, canvas.width, canvas.height);
    slot.ctx.drawImage(canvas, 0, 0);
    slot.residue = {
      imageSmoothingEnabled: ctx.imageSmoothingEnabled,
      imageSmoothingQuality: ctx.imageSmoothingQuality,
      font: ctx.font,
      textAlign: ctx.textAlign,
      textBaseline: ctx.textBaseline,
      fillStyle: ctx.fillStyle,
      shadowColor: ctx.shadowColor,
      shadowBlur: ctx.shadowBlur,
    };
    slot.key = key;
    radarCache.cold = radarCache.hot;
    radarCache.hot = slot;
  }

  // radarSlotFor(key) — the slot holding the layer for this key (a hit), or null. A hit on the
  // cold slot makes it hot.
  function radarSlotFor(key) {
    if (radarCache.hot.key === key) return radarCache.hot;
    if (radarCache.cold.key === key) {
      const slot = radarCache.cold;
      radarCache.cold = radarCache.hot;
      radarCache.hot = slot;
      return slot;
    }
    return null;
  }

  // drawRadar — every panel's map at its side-by-side offset. Returns whether
  // the layer was drawn (false only without a pack transform: the caller draws the
  // plain grid instead). A tile panel draws its tiles; a panel without tiles (a layer
  // with no picture) gets the plain backdrop in its frame. No panel LABELS draw: the
  // owner ruled them off the radar (2026-12-07) — the floor an entity is on is the
  // panel it lands on, and the name over the image only restated it.
  // (The radar LAYER cache lives in draw(): this function only runs on a
  // cache miss, so its cost — the full-canvas resample — is paid only
  // when something about the layer actually changed.)
  function drawRadar() {
    if (!packTf || !panels.length) return false;
    const s = cam.fit * cam.zoom;
    ctx.imageSmoothingEnabled = true;
    // RESAMPLE QUALITY POLICY (approved): 'high' while the camera is
    // settled, 'medium' while it eases/moves (smart ease, follow, a
    // manual pan/zoom) — the browser's best filter is the expensive
    // resample, so a moving view pays for it only while it is actually
    // moving. The signal is radarMoving() — the camera's own delta since
    // the previous radar draw, held to the SAME stop band the deadband
    // settles into (SMART_STOP_*), so a held smart camera — and
    // every paused frame — keeps 'high' exactly as before.
    const moving = radarMoving();
    camSeen.cx = cam.cx;
    camSeen.cy = cam.cy;
    camSeen.zoom = cam.zoom;
    const policy = radarResample || (moving ? 'medium' : 'high');
    ctx.imageSmoothingQuality = policy; // the state a radar pass leaves when no panel draws
    for (const p of panels) {
      if (p.tiles && isCurrentSet(p.tiles)) {
        // A tile panel draws its level picture in DEVICE px at the exact rect (tileRect, unrounded),
        // so the context's dpr transform is dropped for the pass. A level still loading shows the
        // best complete level, or nothing; an exact draw (a video export frame) draws only the
        // level it waited for.
        const view = tileView(panelTileParams(p, tileRect(p, s)));
        if (!view) continue;
        ctx.save();
        ctx.setTransform(1, 0, 0, 1, 0, 0);
        ctx.imageSmoothingEnabled = true;
        ctx.imageSmoothingQuality = radarResample || policy;
        drawTiles(ctx, p.tiles, { ...view, exact: radarTilesExact });
        ctx.restore();
        continue;
      }
      // No picture for this layer: the backdrop in the panel's frame, quantized to
      // the device-pixel grid like the tiles' rect (ctx carries the dpr transform).
      const [l, t, r, b] = radarPanelRect(p, s);
      fillNoPicture(ctx, l / dpr, t / dpr, (r - l) / dpr, (b - t) / dpr);
    }
    return true;
  }

  // tileRect — tile panel p's EXACT device rect at scale s (unrounded: the picture is drawn
  // at its fractional place, so the map and the entities share one camera).
  function tileRect(p, s) {
    return radarDeviceRect(p, { cssW, cssH, cx: cam.cx, cy: cam.cy, s, dpr, round: false });
  }

  // panelTileParams — the tileView input of tile panel p drawn at the device rect
  // [l, t, r, b] (radarPanelRect), in this canvas's backing store.
  function panelTileParams(p, rect) {
    return tileParamsForRect({ width: p.width, height: p.height, scale: p.tf.scale }, rect, canvas.width, canvas.height, tileHolder);
  }

  // sideAtFrame resolves a slot's side at frame f: the per-frame side bits
  // (module-level sideFromFlags, q16 — sides flip at halftime) when the frame
  // carries them, else the player's STORED side in the frame's round
  // (round_player_sides through sides.js). A dead frame carries no bits, and
  // its round's stored side is the side the player held; the roster's final
  // side is never used (it is the wrong side after a halftime switch).
  function sideAtFrame(slot, f) {
    const bits = sideFromFlags(store.slots[slot].flags[f]);
    if (bits) return bits;
    if (!sides || !store.ticks || !(f >= 0 && f < store.ticks.length)) return '';
    const p = players ? players[slot] : null;
    return sides.playerSide(p && p.steamId != null ? String(p.steamId) : '', sides.roundOfTick(store.ticks[f]));
  }

  // throwerSideAt — the util-flight tint source: the THROWER's side at
  // the throw tick, resolved through the SAME machinery the death X and
  // the kill feed use (slotOfSteam → sideAtFrame at the row's tick).
  // Returns '' when the attacker is missing, unresolvable or the tick is
  // unusable — the caller then keeps the neutral trail color; a side is
  // NEVER guessed for a thrower we cannot place. Pure.
  function throwerSideAt(steamId, tick) {
    if (!steamId || !Number.isFinite(tick)) return '';
    const slot = slotOfSteam.get(String(steamId));
    if (slot == null || slot >= store.slots.length) return '';
    const frame = engine.frameForTick(Math.max(engine.firstTick, tick));
    return sideAtFrame(slot, frame);
  }

  // smokeColorRGB — the tint of ONE detonated smoke (its lingering area
  // AND its detonation bloom ring — same row, same visual): the THROWER's
  // side at the smoke's tick through throwerSideAt, blended 50/50 with the
  // neutral smoke gray (SMOKE_CT / SMOKE_T constants above). Always the side
  // colour, also while a team is hidden (the hidden-team tint never applies
  // to smoke). Unknown or unresolvable thrower → SMOKE_GRAY verbatim (the
  // pre-tint color): a side is NEVER guessed. Pure — unit-tested by renderer.test.js.
  function smokeColorRGB(l) {
    const side = throwerSideAt(l.attacker, l.tick);
    if (side === 'ct') return SMOKE_CT;
    if (side === 't') return SMOKE_T;
    return SMOKE_GRAY;
  }

  // smokeLetter — the colorblind mode's side mark for a voxel smoke: 'CT' or 'T' at the centre.
  function smokeLetter(x, y, side) {
    ctx.save();
    ctx.font = 'bold 10px "Noto Sans", sans-serif';
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.shadowColor = 'rgba(0,0,0,0.9)';
    ctx.shadowBlur = SHADOW_BLUR;
    ctx.fillStyle = 'rgba(240, 242, 246, 0.95)';
    ctx.fillText(side === 'ct' ? 'CT' : 'T', x, y);
    ctx.restore();
  }

  function drawTrails(frame) {
    const from = Math.max(0, frame - TRAIL_FRAMES);
    const s = cam.fit * cam.zoom;
    const tick = engine.state.tick;
    for (let slot = 0; slot < store.slots.length; slot++) {
      // Marker presence (W40's ONE gate): a slot outside its window
      // draws NOTHING of itself — the dot/label are already gated in
      // drawPlayers, and a trail with no dot at its head is the
      // "spontaneously appearing bot" leak (owner report 2026-11-17).
      if (slotPresence && !slotPresence(slot, tick)) continue;
      const p = store.slots[slot].pos;
      const color = sideDrawColor(sideAtFrame(slot, frame), slot);
      // Previous point as SCALARS (the old prev = [x, y] allocated one
      // array per step — ~1,400 per frame): read straight into moveTo.
      let hasPrev = false;
      let prevX = 0;
      let prevY = 0;
      let prevPanel = null;
      // Alpha-band batching: the open path carries ONE band; a band
      // change strokes the previous one (styles differ) and starts a
      // new path. Walk order is unchanged — newest → oldest — so the
      // paint order over the other layers is exactly what it was.
      let band = -1;
      let open = false;
      for (let f = frame; f >= from; f--) {
        if (!(store.masks[f] & (1 << slot))) {
          hasPrev = false;
          prevPanel = null;
          continue;
        }
        const b = f * 4;
        // Layer-aware: each frame's Z picks ITS panel (multi-floor), so
        // a trail follows its owner across floors instead of pinning to
        // the default radar. Single-layer packs resolve to the one panel
        // — the exact pre-layers arithmetic.
        const panel = panelForZ(p[b + 2]);
        const ix = (p[b] - panel.tf.pos_x) / panel.tf.scale + panel.offsetX;
        const iy = (panel.tf.pos_y - p[b + 1]) / panel.tf.scale;
        const sx = cssW / 2 + (ix - cam.cx) * s;
        const sy = cssH / 2 + (iy - cam.cy) * s;
        // prev is frame f+1 (the loop is contiguous and only alive frames
        // set it); trailConnects breaks the chain across a round reset /
        // respawn teleport instead of drawing the streaking line — and it
        // gates on SPEED per segment: only travel at ≥ TRAIL_MIN_SPEED
        // (135 u/s) strokes, so slow/walking history leaves no trail
        // (tickRate comes from the engine, like every other tick math
        // here). A PANEL change (floor transition) breaks it too: the two
        // points live in different panels and a line across the gutter
        // would be a lie. A chain break simply leaves the current band's
        // path open — a later segment starts a new SUBPATH in it, which
        // strokes identically (no join is shared across subpaths).
        if (hasPrev && prevPanel === panel && trailConnects(store.ticks, p, f, engine.tickRate)) {
          const bIdx = trailBandIndex((frame - f) / TRAIL_FRAMES);
          if (bIdx !== band) {
            if (open) {
              hvOutline(hvKeepPath, 2);
              ctx.stroke();
            }
            band = bIdx;
            ctx.strokeStyle = color;
            ctx.globalAlpha = trailBandAlpha(band);
            ctx.lineWidth = 2;
            ctx.beginPath();
            open = true;
          }
          ctx.moveTo(prevX, prevY);
          ctx.lineTo(sx, sy);
        }
        prevX = sx;
        prevY = sy;
        hasPrev = true;
        prevPanel = panel;
      }
      if (open) {
        hvOutline(hvKeepPath, 2);
        ctx.stroke();
      }
    }
    ctx.globalAlpha = 1;
  }

  // iconFor — the preloaded icon for a canonical weapon name, or null
  // (absent / explicitly null / not decoded yet → the caller's text or
  // vector fallback; this module never fetches anything).
  function iconFor(weapon) {
    const img = weapon ? icons[weapon] : null;
    return img && typeof img === 'object' && (img.width || img.height) ? img : null;
  }

  // lifetimeFullU — the FIXED full-size radius (world u) of a smoke/fire
  // lifetime timer: the larger of the nominal radius and the far edge of
  // the area's whole stream (extentOf(stream, origin), cached per stream
  // object — one area's stream never changes, so the timer only ever
  // shrinks, even while a fire is still spreading).
  const lifetimeExtentCache = new WeakMap();
  function lifetimeFullU(stream, nominalU, extentOf, origin) {
    let e = lifetimeExtentCache.get(stream);
    if (e === undefined) {
      e = extentOf(stream, origin);
      lifetimeExtentCache.set(stream, e);
    }
    return Math.max(nominalU, e);
  }
  // fireExtentU — the far edge (world u) of a fire's cell stream from the
  // origin: each cell is a disc of FIRE_CELL_RADIUS at its recorded spot
  // (the position rides on the cell's events — firecells.js cellsAt).
  function fireExtentU(cells, origin) {
    let max = 0;
    for (const c of cells) {
      const ev = c.events && c.events[0];
      if (!ev) continue;
      const d = Math.hypot(ev[1] - origin.x, ev[2] - origin.y);
      if (d > max) max = d;
    }
    return max ? max + FIRE_CELL_RADIUS : 0;
  }

  // drawLifetimeTimer — the remaining-time timer over ONE smoke/fire
  // shape, seen THROUGH the shape: a filled circle centred on the effect
  // (x, y), radius fullR × frac, clipped to the shape. It is called right
  // after the shape's fill, while the shape's path is still the current
  // path (fill() leaves the path in place), so the clip is exactly the
  // filled blob. frac comes from remainingLifetimeFraction on the same end
  // (areaEnd) and playhead tick the draw loop gates on: it starts at the
  // full radius and reaches 0 at the effect's end. frac 0 draws nothing.
  // save/restore scopes the clip and the fill style.
  function drawLifetimeTimer(x, y, fullR, frac) {
    if (!(frac > 0)) return;
    ctx.save();
    ctx.clip();
    ctx.fillStyle = `rgba(255, 255, 255, ${LIFETIME_OVERLAY_ALPHA})`;
    ctx.beginPath();
    ctx.arc(x, y, fullR * frac, 0, Math.PI * 2);
    ctx.fill();
    ctx.restore();
  }

  // smokeCellGrid + voxKey — the DRAW-SPACE identity of one smoke cell's
  // rect, as one Map key for the silhouette stroke below. The coordinate
  // math that makes this exact (read before changing the key):
  //
  //   screen x = cssW/2 + ((wx − pos_x)/scale + offsetX − cam.cx)·s,
  //   screen y = cssH/2 + ((pos_y − wy)/scale − cam.cy)·s,  s = fit·zoom,
  //   half     = (10/scale(z))·s            (VOX_CELL_U/2 over scaleForZ)
  //
  // so inside ONE panel the rect is a pure function of (x, y): cells
  // 20 u apart in world x/y land exactly 2·half apart on screen (edges
  // meet), and z enters ONLY through panelForZ. Two consequences:
  //
  //   1. z must COLLAPSE to the panel: cells at different z in the same
  //      panel with the same (x, y) draw the IDENTICAL rect, and cells
  //      at (x±1, y) at any z are screen-adjacent — an (x, y, z) key
  //      would stroke the edge between them (an interior line, the very
  //      artifact this stroke exists to kill).
  //   2. the panel index must STAY in the key: buildPanels lays panels
  //      LEFT→RIGHT (LAYER_GAP apart), so cells in different z bands
  //      project to DISJOINT screen regions — band A's cell must not
  //      suppress band B's boundary edge for the same (x, y).
  //
  // gx/gy are re-derived as the exact INTEGER grid indices (the fill
  // keys off the same det anchor: cell = det + (i − VOX_CENTER)·20), so
  // adjacency never depends on float-equal screen coordinates (a 1-ulp
  // edge mismatch would re-open an interior line). Same treatment
  // philosophy as the fire blob's unionArcs (flat fill + outline only);
  // unionArcs is disc-specific (law of cosines over angular spans), so
  // the squares take this local cell-space rule instead — fire blobs
  // stay organic, smoke stays voxel-honest and stepped. `out` is the
  // one reused scratch (no per-frame allocation beyond the footprint
  // Map).
  const voxGrid = { layer: 0, gx: 0, gy: 0 };
  function smokeCellGrid(det, cell, out) {
    out.gx = Math.round((cell.x - det.x) / VOX_CELL_U + VOX_CENTER);
    out.gy = Math.round((cell.y - det.y) / VOX_CELL_U + VOX_CENTER);
    out.layer = layerIndexForZ(cell.z, panels);
    return out;
  }
  function voxKey(layer, gx, gy) {
    return `${layer}|${gx}|${gy}`;
  }

  // drawGrenades — the utility layer: lingering smoke/fire areas first,
  // then each grenade's flight (the extracted icon interpolated linearly
  // between the pair's ticks — progress is pure tick math, so a scrub
  // lands on the right spot; the line and the icon carry the THROWER's
  // team color, see throwerSideAt — a decoy's arc ENDS at its REST
  // position, paired to the decoy_activated row), then the decoy PLAN's
  // rest icon + one white noise pulse per fake gunshot (setDecoyPlan —
  // the same shots the sfx engine plays), then ONE distinct detonation
  // visual per type (detonationStyleOf): HE expanding ring (the type a
  // decoy explosion also renders as — BaseGrenade.Explode), flash white
  // pop, team-tinted smoke bloom (the same thrower tint as the lingering
  // smoke area it hands off to), fire ring.
  // voxFootprint — the deduped footprint of a voxel smoke: one entry per drawn cell position
  // (key → any cell that drew it), so a vertical stack collapses to one footprint.
  function voxFootprint(voxCells, det) {
    const footprint = new Map();
    for (const cell of voxCells) {
      const g = smokeCellGrid(det, cell, voxGrid);
      footprint.set(voxKey(g.layer, g.gx, g.gy), cell);
    }
    return footprint;
  }
  // voxSilhouetteEdges — the union's rim: four axis-aligned edges per cell, emitted only where the
  // far-side cell is missing (holes included). Appends to the CURRENT path; the caller strokes it.
  function voxSilhouetteEdges(footprint, det) {
    for (const cell of footprint.values()) {
      const cc = worldToScreen(cell.x, cell.y, cell.z, scr4);
      const half = ((VOX_CELL_U / 2) / scaleForZ(cell.z)) * cam.fit * cam.zoom;
      const g = smokeCellGrid(det, cell, voxGrid);
      const left = cc.x - half;
      const right = cc.x + half;
      const top = cc.y - half;
      const bottom = cc.y + half;
      if (!footprint.has(voxKey(g.layer, g.gx - 1, g.gy))) {
        ctx.moveTo(left, top);
        ctx.lineTo(left, bottom);
      }
      if (!footprint.has(voxKey(g.layer, g.gx + 1, g.gy))) {
        ctx.moveTo(right, top);
        ctx.lineTo(right, bottom);
      }
      // The y sides are FLIPPED on screen: worldToScreen maps
      // world +y to screen −y, so the gy+1 neighbour draws ABOVE
      // this cell (sharing its TOP edge) and gy−1 below it.
      if (!footprint.has(voxKey(g.layer, g.gx, g.gy - 1))) {
        ctx.moveTo(left, bottom);
        ctx.lineTo(right, bottom);
      }
      if (!footprint.has(voxKey(g.layer, g.gx, g.gy + 1))) {
        ctx.moveTo(left, top);
        ctx.lineTo(right, top);
      }
    }
  }

  function drawGrenades(tick) {
    const tr = engine.tickRate;
    // smoke / fire areas first (under the lines)
    for (const l of EXP_NOSMOKE ? [] : smokes) {
      if (!hasPos(l)) continue;
      const age = (tick - l.tick) / tr;
      if (age < 0) continue;
      // P1 round-end cleanup (roundcut.js): the area dies at the EARLIER
      // of its OWN end (the demo-recorded areaEndTick when world.js
      // paired one — smokegrenade_expired — else the 1412-tick natural
      // fallback, see SMOKE_AREA_FALLBACK_TICKS) and the round cut
      // (the next round_start; none in the last round) — gone AT the cutoff, its
      // own tick always draws, so a paused seek to the boundary clears it
      // and a backwards scrub re-derives it (nothing sticky).
      const end = areaEnd(l);
      if (tick >= end && tick !== l.tick) continue;
      const c = worldToScreen(l.x, l.y, l.z, scr1);
      const r = (SMOKE_RADIUS / scaleForZ(l.z)) * cam.fit * cam.zoom;
      // The 2 s fade runs over the LAST 2 s of the area's own END
      // (recorded or fallback), not of a fixed age: a recorded 22.06 s
      // smoke holds full alpha the whole way, and a round-cut death keeps
      // its abrupt end (the cut sits before the own end, so this fade has
      // not started there).
      const ownLeft = (areaOwnEndTick(l) - tick) / tr;
      const fade = ownLeft < 2 ? Math.max(0, ownLeft / 2) : 1;
      // team-tinted (the thrower's side, 50/50 with the smoke gray — see
      // SMOKE_CT/SMOKE_T) at SMOKE_FILL_A/SMOKE_STROKE_A, as the neutral;
      // an unresolvable thrower keeps that neutral gray verbatim.
      const rgb = smokeColorRGB(l);
      // Colorblind mode: a T smoke's outline is dashed; CT stays solid, unknown as before. A voxel
      // cloud's edges are too short for a dash to read, so it carries a CT/T letter at its centre.
      const smokeSide = throwerSideAt(l.attacker, l.tick);
      const smokeDash = cbMode && smokeSide === 't';
      // The SMOKE cell stream (analysis.json `smokes`, world.js → smokevoxels.js,
      // keyed by round + the detonate row's `entityid` stamp): the cloud the
      // producer resolved (pairing, reconstruction, HE carve), one 20 u cell
      // per filled voxel, z through the same scaleForZ
      // path. The cells share ONE path, so overlapping fills composite
      // uniformly; the stroke that follows is the union's SILHOUETTE
      // only (boundary edges — see smokeCellGrid/voxKey and the loop
      // below), never every cell's border. A row
      // the stream cannot identify (no `smokeEntity` stamp, no cell
      // stream for it) falls through to the fixed-radius
      // circle below — absence is ordinary, never a guess.
      const vox =
        smokeVoxels && Number.isFinite(l.smokeEntity)
          ? smokeVoxels.get(smokeVoxKey(l.round, l.smokeEntity))
          : null;
      const voxCells = vox ? journalCellsAt(vox, tick) : null;
      // A record the stream cannot identify (no `smokeEntity` stamp, no
      // cell stream for it) falls through to the fixed-
      // radius circle below — absence is ordinary, never a guess. Before
      // the first growth step the cloud has not formed yet: the circle
      // (the same sphere fallback visibility uses for that sliver). A
      // record that IS present draws its cells even when they are EMPTY
      // after formation: an HE-carved-open cloud is clear (the same truth
      // visibility stamped), and the circle would draw smoke where there
      // is none.
      if (vox && vox.steps.length && tick >= vox.steps[0].tick) {
        if (voxCells && voxCells.length) {
          // ONE flat fill over the whole set (the union — rect() starts
          // its own subpath, so the nonzero fill can never cancel into a
          // hole), then the SILHOUETTE stroke (owner ruling 2026-12-06,
          // the fire blob's treatment applied to the voxel cloud): an
          // edge is stroked only when the neighbouring cell is ABSENT,
          // so the outer outline and every interior hole rim draw and
          // NO interior voxel segment line survives. A carved-open cell
          // is simply not in the set — its rim's far side is empty, so
          // the carve reads as an opening, exactly like visibility
          // stamped it.
          ctx.fillStyle = `rgba(${rgb}, ${SMOKE_FILL_A * fade})`;
          ctx.strokeStyle = `rgba(${rgb}, ${SMOKE_STROKE_A * fade})`;
          ctx.lineWidth = 1;
          ctx.beginPath();
          // One entry per DRAWN RECT (key → any cell that drew it): a
          // vertical stack of cells collapses to one footprint (same
          // panel, same (x, y) → the identical rect), so every boundary
          // edge below is emitted EXACTLY once — stroking the same
          // segment twice would double the outline alpha.
          const footprint = voxFootprint(voxCells, vox.det);
          // High vis: the silhouette's outline under the fill (the same edges as the rim below).
          hvOutline(() => {
            ctx.beginPath();
            voxSilhouetteEdges(footprint, vox.det);
          });
          ctx.beginPath();
          for (const cell of voxCells) {
            const cc = worldToScreen(cell.x, cell.y, cell.z, scr4);
            const half = ((VOX_CELL_U / 2) / scaleForZ(cell.z)) * cam.fit * cam.zoom;
            ctx.rect(cc.x - half, cc.y - half, half * 2, half * 2);
          }
          ctx.fill();
          drawLifetimeTimer(
            c.x,
            c.y,
            (lifetimeFullU(vox, SMOKE_RADIUS, journalExtentU, l) / scaleForZ(l.z)) * cam.fit * cam.zoom,
            remainingLifetimeFraction(l.tick, end, tick),
          );
          // Boundary-edge extraction: one pass over the deduped
          // footprint, four axis-aligned edges each, stroked only where
          // the far-side cell is missing (O(4n), the Map is the only
          // per-frame allocation) — the union's rim traced once,
          // stepped and voxel-honest, no smoothing.
          ctx.beginPath();
          voxSilhouetteEdges(footprint, vox.det);
          ctx.stroke();
          if (cbMode && (smokeSide === 'ct' || smokeSide === 't')) smokeLetter(c.x, c.y, smokeSide);
        }
        continue;
      }
      hvDisc(c.x, c.y, r);
      ctx.fillStyle = `rgba(${rgb}, ${SMOKE_FILL_A * fade})`;
      ctx.strokeStyle = `rgba(${rgb}, ${SMOKE_STROKE_A * fade})`;
      ctx.lineWidth = 1.5;
      ctx.beginPath();
      ctx.arc(c.x, c.y, r, 0, Math.PI * 2);
      ctx.fill();
      if (smokeDash) ctx.setLineDash([4, 3]);
      ctx.stroke();
      if (smokeDash) ctx.setLineDash([]);
      // the circle is the shape: its full radius is r. stroke() leaves
      // the circle path in place, so the timer clips to it.
      drawLifetimeTimer(c.x, c.y, r, remainingLifetimeFraction(l.tick, end, tick));
    }
    for (const l of EXP_NOFIRE ? [] : fires) {
      if (!hasPos(l)) continue;
      const age = (tick - l.tick) / tr;
      if (age < 0) continue;
      // same P1 rule as the smoke area above, with the fire's OWN end:
      // the EARLIER of the two recorded ends when the row carries a
      // flame-out stamp (fireOutTick — the paired early inferno_expire
      // vs fires.json's `o`; golden: the same tick), the recorded early
      // inferno_expire when paired alone (an extinguished fire dies
      // there), else the measured natural lifetime for the weapon
      // (352 Incendiary / 450 Molotov — FIRE_AREA_FALLBACK_TICKS)
      const end = areaEnd(l);
      if (tick >= end && tick !== l.tick) continue;
      const c = worldToScreen(l.x, l.y, l.z, scr1);
      const r = (FIRE_RADIUS / scaleForZ(l.z)) * cam.fit * cam.zoom;
      // The inferno CELL stream (sidecar fires.json — loadFireCells,
      // keyed by round + the startburn row's inferno entity id): the
      // TRUE firegrid. Each burning cell draws as a CIRCLE at its
      // recorded position (z through the same scaleForZ path) — the
      // owner's ruled primitive — all cells on ONE shared path filled
      // once: the union, a flat alpha, so overlapping cells can never
      // stack into a solid-red blob (the original sin this whole rework
      // exists to kill). A cell past its recorded death simply stops
      // drawing — that IS the partial extinguish, a smoke chewing holes
      // in the area the old single circle always painted whole. A fire
      // row the stream cannot identify (no `fireEntity` stamp, no entry
      // for it) falls through to today's fixed-radius circle — absence
      // is ordinary, never a guess.
      const cells =
        fireCells && Number.isFinite(l.fireEntity)
          ? fireCells.get(fireCellKey(l.round, l.fireEntity))
          : null;
      // Fires are always the danger red, whichever side threw them (owner, 2026-12-28).
      const fireFill = 'rgba(235, 70, 55, 0.3)';
      const fireEdge = 'rgba(245, 90, 70, 0.55)';
      if (cells) {
        // Molotov/incendiary areas are the danger red — the SAME fill/stroke
        // as the circle below.
        // Drawn as ONE BLOB (owner ruling 2026-12-06, after the squares
        // rework was rejected): every burning cell is a circle of
        // FIRE_CELL_RADIUS on a single compound path — circles at the
        // recorded radius overlap heavily (65 u on a ~48 u grid), so the
        // union is CONNECTED and gap-free, organic rather than a lattice
        // of squares — filled EXACTLY ONCE (one flat union alpha; the
        // fill paints the whole set at 0.3, never once per cell), then
        // outlined ONCE from unionArcs: only the arcs on the union's
        // boundary are stroked, so the silhouette shows no interior arc
        // (stroking the shared path would draw every circle's full
        // circumference through the middle of the blob).
        const burning = cellsAt(cells, tick) || [];
        if (burning.length) {
          const discs = burning.map((cell) => {
            const cc = worldToScreen(cell.x, cell.y, cell.z, scr4);
            return {
              x: cc.x,
              y: cc.y,
              r: (FIRE_CELL_RADIUS / scaleForZ(cell.z)) * cam.fit * cam.zoom,
            };
          });
          const edgeArcs = unionArcs(discs);
          const edge = () => {
            ctx.beginPath();
            for (const s of edgeArcs) {
              ctx.moveTo(s.x + s.r * Math.cos(s.a0), s.y + s.r * Math.sin(s.a0));
              ctx.arc(s.x, s.y, s.r, s.a0, s.a1);
            }
          };
          hvOutline(edge, 0);
          ctx.fillStyle = fireFill;
          ctx.beginPath();
          for (const d of discs) {
            // Each disc starts its OWN subpath at the arc's start point.
            // This moveTo is load-bearing: canvas's arc() JOINS the last
            // point of the current subpath to the arc's start with a
            // straight line (WHATWG ellipse steps) whenever the path
            // already has a subpath. Without it the circles fuse into ONE
            // subpath — circle₁—chord—circle₂—…—circleₙ, closed back to
            // circle₁ — and the chords form a connector polygon whose
            // winding can run AGAINST the circles'. Where the nonzero rule
            // cancels (winding 0) the fill paints NOTHING: a hole inside
            // the union, a splotch of the blob. The polygon follows the
            // disc ORDER, so a hole appears/shifts the moment a new cell
            // joins the set (the reported artifact). The stroke below has
            // always done this (its moveTo before each rim arc) — the fill
            // now matches it. The smoke's voxel rects need no equivalent:
            // rect() starts a new subpath by itself.
            ctx.moveTo(d.x + d.r, d.y);
            ctx.arc(d.x, d.y, d.r, 0, Math.PI * 2);
          }
          ctx.fill();
          // The lifetime timer clips to the blob just filled (its path is
          // still current). Drawn only while a cell draws — a fire that has
          // burned out cell-wise but whose recorded end has not landed yet
          // shows no timer.
          drawLifetimeTimer(
            c.x,
            c.y,
            (lifetimeFullU(cells, FIRE_RADIUS, fireExtentU, l) / scaleForZ(l.z)) * cam.fit * cam.zoom,
            remainingLifetimeFraction(l.tick, end, tick),
          );
          ctx.strokeStyle = fireEdge;
          ctx.lineWidth = 1;
          edge();
          ctx.stroke();
        }
        continue;
      }
      // No cell stream for this fire: the fixed-radius circle exactly as
      // it has always drawn (the fallback, never removed — R2's CS:GO
      // radius comments above stand for it too).
      hvDisc(c.x, c.y, r);
      ctx.fillStyle = fireFill;
      ctx.strokeStyle = fireEdge;
      ctx.lineWidth = 1;
      ctx.beginPath();
      ctx.arc(c.x, c.y, r, 0, Math.PI * 2);
      ctx.fill();
      ctx.stroke();
      drawLifetimeTimer(c.x, c.y, r, remainingLifetimeFraction(l.tick, end, tick));
    }
    // throw→detonate: the grenade's flight, visible while it is "in the
    // air" (from throw tick to detonation tick) — a MULTI-SEGMENT path
    // over [throw, bounce₁…bounceₙ, det] (joinBounceVerts): one hop per
    // recorded bounce, each traversed at its OWN constant speed so the
    // icon lands EXACTLY on the bounce tick (the bounce sound and the
    // icon stay in sync), then the final ≈0-length hop to the detonation
    // where the icon rests at the last bounce position. A flight with no
    // bounces is exactly the old two-vertex segment; equal/unknown pair
    // ticks keep the origin dot only.
    // The trail (and the icon riding it) is tinted by the THROWER's side
    // at the throw tick (throwerSideAt — slotOfSteam + sideAtFrame, the
    // canonical rule): CT blue / T orange, and the NEUTRAL orange line
    // with the untinted icon when the thrower cannot be resolved — a
    // side is never guessed. Lingering FIRE areas and the fire/HE
    // detonation visuals stay type-colored (drawn above); the lingering
    // SMOKE area and its bloom take the thrower's tint too (the SAME
    // rule — smokeColorRGB), neutral gray when the side is unknown.
    for (const pl of polylines) {
      if (!hasPos(pl.from)) continue;
      if (tick < pl.from.tick) continue;
      if (pl.to && tick > pl.to.tick) continue;
      // P2 (roundcut.js): an arc that outlives its round is cut at the
      // NEXT round_start only — the round's win never terminates a
      // pop/arc, and the last round of a match has no cut at all.
      const cut = popEnd(pl.from);
      if (cut != null && tick >= cut && tick !== pl.from.tick) continue;
      const a = worldToScreen(pl.from.x, pl.from.y, pl.from.z, scr1);
      const flight =
        pl.to &&
        hasPos(pl.to) &&
        Number.isFinite(pl.from.tick) &&
        Number.isFinite(pl.to.tick) &&
        pl.to.tick > pl.from.tick;
      if (flight) {
        // The vertex list the pairing built (joinBounceVerts); a polyline
        // without one (defensive — every setter path supplies it) falls
        // back to the plain throw→det pair, i.e. the pre-bounce behavior.
        const verts =
          Array.isArray(pl.verts) && pl.verts.length >= 2 ? pl.verts : [pl.from, pl.to];
        const side = throwerSideAt(pl.from.steamId, pl.from.tick);
        const team = tintOfSteam(pl.from.steamId) ?? (side === 'ct' || side === 't' ? teamColor(side) : null);
        // Unknown thrower: amber reads as T, so the colorblind mode uses OTHER_COLOR grey.
        ctx.strokeStyle = team || unknownOrigin(0.4);
        if (team) ctx.globalAlpha = 0.55; // same subtlety as the movement trails
        ctx.lineWidth = 1.5;
        // Flight lines are all dashed, so the mode separates the sides by dash length: CT long
        // dashes, T short dots (unknown keeps the 4/4 dash).
        ctx.setLineDash(cbMode && side === 'ct' ? [12, 4] : cbMode && side === 't' ? [2, 3] : [4, 4]);
        ctx.beginPath();
        // Per-SEGMENT, per-LAYER spans: every consecutive vertex pair is
        // its own flight, so flightSplits runs with THAT hop's z ends (a
        // floor crossing is resolved hop by hop; a same-floor hop is ONE
        // span — and a bounce-free flight is exactly the old single
        // segment). A nade CAN cross floors — bottom ramp → top ramp on
        // Nuke — and one line drawn from one panel to the other would
        // cross the gutter and lie about where the nade is, so each span
        // draws on its own floor's panel.
        for (let i = 0; i + 1 < verts.length; i++) {
          const v0 = verts[i];
          const v1 = verts[i + 1];
          if (!hasPos(v0) || !hasPos(v1)) continue;
          for (const seg of flightSplits(v0.z, v1.z, panels)) {
            const pa = panels[seg.layer] || panels[0];
            // One scratch for both ends: moveTo copies the numbers into
            // the path before s1 reuses the object, so nothing aliases.
            const s0 = panelToScreen(
              pa,
              v0.x + (v1.x - v0.x) * seg.t0,
              v0.y + (v1.y - v0.y) * seg.t0,
              scr3,
            );
            ctx.moveTo(s0.x, s0.y);
            const s1 = panelToScreen(
              pa,
              v0.x + (v1.x - v0.x) * seg.t1,
              v0.y + (v1.y - v0.y) * seg.t1,
              scr3,
            );
            ctx.lineTo(s1.x, s1.y);
          }
        }
        hvOutline(hvKeepPath, 1.5);
        ctx.stroke();
        ctx.setLineDash([]);
        if (team) ctx.globalAlpha = 1;
        // The icon rides the CONTAINING hop at that hop's constant speed
        // (flightPointAt — arrival exactly at each recorded bounce tick,
        // hold at rest past the last vertex, never a divide-by-zero). Its
        // Z lerps with the same progress when both hop ends know it
        // (a floor-crossing hop), else the one that does — unknown → the
        // default panel, never a guess.
        const at = flightPointAt(verts, tick);
        const img = iconFor(pl.from.weapon) || iconFor(pl.to.weapon);
        let drawn = false;
        if (img && at) {
          const c = worldToScreen(at.x, at.y, at.z, scr2); // `a` (scr1) stays live for the fallback dot below
          drawn = drawIcon(img, c.x, c.y, NADE_ICON_PX, team);
        }
        if (!drawn) {
          // no icon for this weapon (or no drawable vertex) — today's
          // vector drawing (the orange origin dot), never an error.
          hvDisc(a.x, a.y, 3, 0.8);
          ctx.fillStyle = originTone(0.8, side);
          ctx.beginPath();
          ctx.arc(a.x, a.y, 3, 0, Math.PI * 2);
          ctx.fill();
        }
      } else {
        // unpaired throw / unknown ticks: today's origin dot, no motion.
        hvDisc(a.x, a.y, 3, 0.8);
        ctx.fillStyle = originTone(0.8, throwerSideAt(pl.from.steamId, pl.from.tick));
        ctx.beginPath();
        ctx.arc(a.x, a.y, 3, 0, Math.PI * 2);
        ctx.fill();
      }
    }
    // Decoy plan (setDecoyPlan — lib/replay/decoy.js): the REST icon
    // while landTick ≤ tick < detTick, tinted by the thrower's side
    // through the SAME rule as the flight line above (teamColor for
    // 'ct'/'t', the amber thrower-side tint as the unresolvable-side
    // fallback — a side is never guessed), plus ONE white mic-talk bloom
    // per scheduled fake gunshot (shotBloom — the event-anchored
    // voiceBloom recipe, exactly one cycle per sound). Drawn INSIDE
    // drawGrenades, BEFORE the detonation loop below (the HE-style
    // explosion at detTick paints over the icon's last frame) and
    // therefore beneath the dots (draw() calls drawGrenades before
    // drawPlayers). A position-less plan row draws nothing (hasPos —
    // never a guessed spot); the icon falls back to the same amber origin
    // dot the flight path uses when the icon pipeline has no art.
    for (const p of decoyPlan) {
      if (!Number.isFinite(p.landTick) || !Number.isFinite(p.detTick)) continue;
      if (tick < p.landTick || tick >= p.detTick) continue;
      // P2 (roundcut.js ROUND_POLICY 'land'): the rest/noise window is
      // cut at the next round_start, never at round_end — same rule as
      // every other pop/arc, read from the precomputed decoyCuts map.
      const cut =
        decoyCuts.get(p) ??
        entityEndTick({ tick: p.landTick }, { policy: 'pop' }, roundRows);
      if (cut != null && tick >= cut && tick !== p.landTick) continue;
      if (!Number.isFinite(p.x) || !Number.isFinite(p.y)) continue;
      const c = worldToScreen(p.x, p.y, p.z, scr1); // p.z → its radar layer
      // Elevation indicator for the LANDED decoy — this loop is the REST
      // window (landTick ≤ tick < detTick); the in-flight arc/icon above
      // draws no mark, so util is only ever marked at rest. Same rules
      // as the dots/bomb: behind the icon, learned floors only
      // (elevationAt — a decoy with unknown z or an XY with no stacked
      // floors draws nothing).
      const elev = elevationAt(elevIndex, p.x, p.y, p.z);
      if (elev) drawElevationIndicator(c.x, c.y, elev);
      const team = tintedColor(p.slot) ?? (p.side === 'ct' || p.side === 't' ? teamColor(p.side) : null);
      const img = iconFor('Decoy Grenade');
      const drawn = img ? drawIcon(img, c.x, c.y, NADE_ICON_PX, team || originTone(0.85, p.side)) : false;
      if (!drawn) {
        hvDisc(c.x, c.y, 3, 0.8);
        ctx.fillStyle = originTone(0.8, p.side);
        ctx.beginPath();
        ctx.arc(c.x, c.y, 3, 0, Math.PI * 2);
        ctx.fill();
      }
      for (const s of p.shots || []) {
        const bloom = shotBloom(tick, s.tick, tr, NADE_ICON_PX / 2);
        if (!bloom) continue; // outside this sound's single cycle
        hvRing(c.x, c.y, bloom.radius, 2.5 * (1 - bloom.k) + 1, bloom.alpha, true);
        ctx.strokeStyle = '#ffffff';
        ctx.globalAlpha = bloom.alpha;
        ctx.lineWidth = 2.5 * (1 - bloom.k) + 1; // shrinks as it expands
        ctx.beginPath();
        ctx.arc(c.x, c.y, bloom.radius, 0, Math.PI * 2);
        ctx.stroke();
        ctx.fillStyle = '#ffffff';
        ctx.globalAlpha = 0.7 * (1 - bloom.k);
        ctx.beginPath();
        ctx.arc(c.x, c.y, 3 * (1 - bloom.k) + 1, 0, Math.PI * 2);
        ctx.fill();
        ctx.globalAlpha = 1;
      }
    }
    // Detonations — one visual per type (smoke/fire also linger above;
    // their bloom hands the area off to it). Every branch is a function
    // of the event tick: scrubbing replays it, nothing is sticky.
    // P2 (roundcut.js): a pop that outlives its round dies at the NEXT
    // round_start — never at the win (a post-round detonation gets its
    // freezetime grace).
    for (const l of EXP_NOFX ? [] : dets) {
      if (!hasPos(l)) continue;
      const cut = popEnd(l);
      if (cut != null && tick >= cut && tick !== l.tick) continue;
      const age = (tick - l.tick) / tr;
      if (age < 0) continue;
      const c = worldToScreen(l.x, l.y, l.z, scr1);
      const style = detonationStyleOf(l);
      if (style === 'smoke') {
        const dur = 0.9; // s — the bloom racing out to the smoke radius
        if (age > dur) continue;
        const k = age / dur;
        const r = 6 + k * (SMOKE_RADIUS / scaleForZ(l.z)) * cam.fit * cam.zoom;
        // the same thrower-team tint as the lingering area it hands off
        // to (neutral gray when the side is unknown — never guessed)
        hvRing(c.x, c.y, r, 3 * (1 - k) + 1, 1 - k);
        ctx.strokeStyle = `rgba(${smokeColorRGB(l)}, ${0.8 * (1 - k)})`;
        ctx.lineWidth = 3 * (1 - k) + 1;
        ctx.beginPath();
        ctx.arc(c.x, c.y, r, 0, Math.PI * 2);
        ctx.stroke();
      } else if (style === 'fire') {
        const dur = 0.6; // s — molotov/incendiary spread
        if (age > dur) continue;
        const k = age / dur;
        const r = 6 + k * (FIRE_RADIUS / scaleForZ(l.z)) * cam.fit * cam.zoom;
        // The danger red, the same as the lingering area it hands off to.
        hvRing(c.x, c.y, r, 3 * (1 - k) + 1, 1 - k);
        ctx.strokeStyle = `rgba(240, 75, 60, ${0.92 * (1 - k)})`;
        ctx.lineWidth = 3 * (1 - k) + 1;
        ctx.beginPath();
        ctx.arc(c.x, c.y, r, 0, Math.PI * 2);
        ctx.stroke();
        hvDisc(c.x, c.y, 7 * (1 - k) + 2, 0.6 * (1 - k));
        ctx.fillStyle = `rgba(255, 110, 90, ${0.6 * (1 - k)})`;
        ctx.beginPath();
        ctx.arc(c.x, c.y, 7 * (1 - k) + 2, 0, Math.PI * 2);
        ctx.fill();
      } else if (style === 'flash') {
        const dur = 0.5; // s — the bang: white pop + core (slightly
        //                 faster than the old 0.7 s)
        if (age > dur) continue;
        const k = age / dur;
        ctx.strokeStyle = `rgba(255, 255, 255, ${0.95 * (1 - k)})`;
        ctx.lineWidth = 2.5 * (1 - k) + 1;
        hvRing(c.x, c.y, 4 + k * 26, 2.5 * (1 - k) + 1, 1 - k, true);
        ctx.beginPath();
        ctx.arc(c.x, c.y, 4 + k * 26, 0, Math.PI * 2);
        ctx.stroke();
        hvDisc(c.x, c.y, 6 * (1 - k) + 1.5, 0.7 * (1 - k), true);
        ctx.fillStyle = `rgba(255, 255, 255, ${0.7 * (1 - k)})`;
        ctx.beginPath();
        ctx.arc(c.x, c.y, 6 * (1 - k) + 1.5, 0, Math.PI * 2);
        ctx.fill();
      } else {
        // HE (and any unknown weapon — INCLUDING a decoy detonation:
        // detonationStyle('Decoy Grenade') = 'he', the game plays
        // BaseGrenade.Explode): the classic expanding ring —
        // ~1.3 s total (slightly faster than the old ~2 s), growth
        // scaled so the ring still reaches the same maximum radius.
        const dur = 1.3;
        if (age > dur) continue;
        // The blast's own size on screen (heRingRadius): an HE grows to its
        // real reach at this zoom, a decoy keeps the fixed 24 px pop (it is
        // a 'he' style too, but its pop is not the grenade's blast).
        const heBlast = style === 'he' && l.weapon !== 'Decoy Grenade';
        // No extracted reach: an HE blast draws no circle (never a guessed size).
        if (heBlast && heBlastReachU === null) continue;
        const spu = heBlast ? (cam.fit * cam.zoom) / scaleForZ(l.z) : 0;
        // The ring fades to nothing over its animation: the reach is the damage range, and the
        // fade shows the damage falling off with distance, not a blast that stops at the edge.
        const fade = 1 - age / dur;
        const alpha = (0.9 - age * 0.4) * fade;
        const r = heRingRadius(age / dur, spu, heBlastReachU);
        hvRing(c.x, c.y, r, 2, alpha);
        ctx.strokeStyle = rgbaOf(stageTones().danger, alpha);
        ctx.lineWidth = 2;
        ctx.beginPath();
        ctx.arc(c.x, c.y, r, 0, Math.PI * 2);
        ctx.stroke();
      }
    }
  }

  // iconAspect — an icon's natural width per unit height (img.width /
  // img.height): every icon draw keeps the HEIGHT at `size` and derives
  // the width from it, so the extracted utility/bomb art renders in its
  // ORIGINAL aspect ratio instead of being squashed to 1:1. A missing
  // or degenerate image falls back to 1 (square — the old behavior).
  function iconAspect(img) {
    const h = img && Number(img.height);
    const w = img && Number(img.width);
    return h > 0 && w > 0 ? w / h : 1;
  }

  // tintedIcon — the C4 silhouette recolored for its state through an
  // offscreen canvas (draw the image, then a 'source-in' fill with the
  // target color — drawImage alone cannot recolor an SVG silhouette).
  // The canvas is (size · aspect) × size — the icon's own proportions
  // (iconAspect), never a 1:1 squash. Cached per color|size|source
  // (setIcons clears it), so the per-frame path is one Map lookup; never
  // rebuilt per frame. Returns null when no canvas context is available —
  // the caller falls back to the text label rather than throwing.
  // The bitmap is rasterised at the device density (size · dpr), so a dpr 2 or
  // dpr 4 export is not blurry; drawIcon still draws it at the CSS size, so the
  // framing is the same at every density. The density is in the cache key.
  function tintedIcon(img, color, size) {
    const { w, h, density } = tintedIconPx(iconAspect(img), size, dpr);
    const key = `${color}|${density}|${w}x${h}|${img.src || img.width + 'x' + img.height}`;
    const hit = tintCache.get(key);
    if (hit) {
      frameProbe.mark('icons.tintHit'); // count-only: a cached tint
      return hit;
    }
    const tintT0 = probeStart(); // frameprobe: a BUILD (cache miss) is timed
    let cv = null;
    try {
      if (typeof document !== 'undefined' && document.createElement) {
        cv = document.createElement('canvas');
      } else if (typeof OffscreenCanvas === 'function') {
        cv = new OffscreenCanvas(w, h);
      }
      if (!cv) return null;
      cv.width = w;
      cv.height = h;
      const c2 = cv.getContext('2d');
      if (!c2) return null;
      c2.drawImage(img, 0, 0, w, h);
      c2.globalCompositeOperation = 'source-in';
      c2.fillStyle = color;
      c2.fillRect(0, 0, w, h);
      c2.globalCompositeOperation = 'source-over';
    } catch {
      return null;
    }
    tintCache.set(key, cv);
    probeEnd('icons.tint', tintT0);
    return cv;
  }

  // drawIcon — one equipment icon at (cx, cy) in its ORIGINAL aspect
  // ratio (height = size, width = size · iconAspect — the util/bomb art
  // keeps its proportions), optionally recolored (`tint` via the
  // tintedIcon cache) and always over a thin dark silhouette (also
  // cached, drawn 1 px larger on every side for a uniform outline) so it
  // stays legible on the LIGHT theme as well as the dark radar. Returns
  // false when nothing could be drawn — the caller falls back to its
  // text/vector mark, never an error.
  const hvIconCache = new WeakMap(); // black silhouette canvas → { light: ring canvas, two: ring canvas }
  function hvIconRing(black, white, light) {
    const { inner, outer } = outlineBands(light);
    const pad = Math.ceil(2 * outer * dpr);
    const W = black.width + 2 * pad;
    const H = black.height + 2 * pad;
    let cv = null;
    if (typeof document !== 'undefined' && document.createElement) cv = document.createElement('canvas');
    else if (typeof OffscreenCanvas === 'function') cv = new OffscreenCanvas(W, H);
    if (!cv) return null;
    cv.width = W;
    cv.height = H;
    const c2 = cv.getContext('2d');
    if (!c2) return null;
    // Dilate the silhouette: a black band out to `outer`, a white band out to `inner` on top.
    const stamp = (src, radius) => {
      for (let i = 0; i < 16; i++) {
        const a = (i / 16) * Math.PI * 2;
        c2.drawImage(src, pad + Math.round(radius * Math.cos(a)), pad + Math.round(radius * Math.sin(a)));
      }
      c2.drawImage(src, pad, pad);
    };
    stamp(black, outer * dpr);
    if (inner > 0) stamp(white, inner * dpr);
    // The ring is OUTSIDE the silhouette only: the icon's own shape (and its inner holes) is cut
    // out, so the icon drawn on top is unchanged and nothing is filled inside it.
    c2.globalCompositeOperation = 'destination-out';
    c2.drawImage(black, pad, pad);
    c2.globalCompositeOperation = 'source-over';
    return { canvas: cv, pad };
  }
  // hvIconOutline — the high vis outline of an icon (the one rule in outline.js): the outer
  // silhouette's edge gets a white band and a black band outside it; a light icon (light = true)
  // gets the black band alone. Rings are cached per tinted silhouette (WeakMap on the cached canvas).
  function hvIconOutline(img, size, cx, cy, light) {
    const black = tintedIcon(img, HV_OUTER, size);
    const white = light ? null : tintedIcon(img, HV_INNER, size);
    if (!black || (!light && !white)) return;
    let byKind = hvIconCache.get(black);
    if (!byKind) {
      byKind = {};
      hvIconCache.set(black, byKind);
    }
    const kind = light ? 'light' : 'two';
    if (!byKind[kind] || byKind[kind].white !== white) {
      const ring = hvIconRing(black, white, light);
      if (!ring) return;
      byKind[kind] = { ...ring, white };
    }
    const ol = byKind[kind];
    const w = black.width / dpr;
    const h = black.height / dpr;
    const padCss = ol.pad / dpr;
    ctx.drawImage(ol.canvas, cx - w / 2 - padCss, cy - h / 2 - padCss, w + 2 * padCss, h + 2 * padCss);
  }
  function drawIcon(img, cx, cy, size, tint = null) {
    const w = size * iconAspect(img);
    if (hvMode) hvIconOutline(img, size, cx, cy, tint == null || isLightTone(tint));
    else {
      const halo = tintedIcon(img, 'rgba(8, 10, 14, 0.85)', size);
      if (halo) ctx.drawImage(halo, cx - w / 2 - 1, cy - size / 2 - 1, w + 2, size + 2);
    }

    const body = tint ? tintedIcon(img, tint, size) : img;
    if (!body) return false;
    ctx.drawImage(body, cx - w / 2, cy - size / 2, w, size);
    return true;
  }

  // drawBombIcon — the extracted C4 image in place of the 'C4' text
  // (spec 29): WHITE when the bomb is dropped, RED when it is planted.
  // The planted marker prefers a dedicated 'planted_c4' entry when the
  // icon pipeline exposes one, else the shared 'C4' image. No image (or
  // no tintable canvas) → the text label, exactly as before.
  function drawBombIcon(c, planted) {
    const src = (planted && iconFor('planted_c4')) || iconFor('C4');
    if (src && drawIcon(src, c.x, c.y, BOMB_ICON_PX, planted ? '#ff4d4d' : '#ffffff')) return;
    ctx.fillStyle = '#fbac18';
    ctx.font = 'bold 10px "Noto Sans Mono", monospace';
    ctx.textAlign = 'center';
    if (hvMode) hvText('C4', c.x, c.y + 3);
    else ctx.fillText('C4', c.x, c.y + 3);
  }

  // drawCarrierBadge — the carried-C4 marker on a player's DOT: the
  // small white C4 image (same 'C4' lookup + text fallback as
  // drawBombIcon) anchored by its TOP-RIGHT corner at the dot bounding
  // box's top-right + 1 px — (c.x + r + 1, c.y − r − 1) — and growing
  // left/down from there, ~10 px, so it hugs the dot's shoulder outside
  // the circle. Purely presentational: the CALLER decides from the state
  // stream's inventory whether this slot carries the bomb (drawPlayers),
  // which is also why a dropped/planted bomb — nobody's inventory has
  // 'C4' — shows no badge while drawBomb renders the world bomb.
  function drawCarrierBadge(c, r) {
    const size = DOT_C4_ICON_PX;
    const right = c.x + r + 1;
    const top = c.y - r - 1;
    const src = iconFor('C4');
    if (src) {
      const w = size * iconAspect(src);
      // drawIcon centers on (cx, cy) — derive the center from the anchor
      if (drawIcon(src, right - w / 2, top + size / 2, size, '#ffffff')) return;
    }
    // no image (or no tintable canvas) → a tiny 'C4' label in the same
    // box, exactly drawBombIcon's fallback convention.
    ctx.fillStyle = '#fbac18';
    ctx.font = 'bold 8px "Noto Sans Mono", monospace';
    ctx.textAlign = 'center';
    if (hvMode) hvText('C4', right - size / 2, top + 8);
    else ctx.fillText('C4', right - size / 2, top + 8);
  }

  // drawElevationIndicator — CS2's radar elevation marks (T / ⊥ — CS2.md
  // "Radar elevation indicators") painted BEHIND the entity it belongs
  // to (the caller draws this first — the marker covers the stem's first
  // r px, the dot's radius, so the mark sits on a lower canvas level than the entity).
  // The stem runs from the entity's CENTER (cx, cy) outward
  // ELEV_IND_STEM px into the flat bar — drawn entirely from canvas
  // paths (see the constants block: no extracted image, no text glyph),
  // at half the first iteration's visual weight — the bar lands clear of
  // the marker: for players just under the dot, behind the top of the
  // name label (⊥, stem halved 27 → 13.5 on 2026-11-08), well above the
  // dot (T).
  // The FLAT BAR reads as the LEVEL relative to the entity — the SETTLED
  // orientation (2026-11-08): entity ABOVE the level → ⊥ (bar at the
  // bottom, stem rising) drawn BELOW the marker; entity BELOW → T (bar
  // on top, stem descending) drawn ABOVE it — matching the game's own
  // .PI_Above (y: 8px, below) / .PI_Below (y: −8px, above) placement.
  // Size is FIXED in CSS px — never scaled by zoom, so it stays legible
  // at every camera level. Callers gate on elevationAt (no learned floor
  // at the XY → no draw).
  function drawElevationIndicator(cx, cy, dir, stem = ELEV_IND_STEM) {
    const above = dir === 'above';
    // The bar's centre line `stem` px from the entity's centre (ELEV_IND_STEM
    // unless the caller passes a player's dot-relative stem): the stem
    // ORIGINATES at (cx, cy), as specified — never a detached mark floating
    // by the name label.
    const barY = above ? cy + stem : cy - stem;
    // Two strokes make the whole glyph — no image, no text:
    //   STEM  (cx, cy) → (cx, barY)      grows out of the entity;
    //   BAR   (cx ± W/2, barY)           the flat "level" line.
    // The first pass is the dark halo (+2 on the monoline weight, +1px
    // past each bar end — the same contrast convention drawIcon uses, so
    // it reads on the dark radar and the light theme); the second is the
    // tinted body. Both in one path per pass: the stem/bar junction
    // composites as a single op — no double-blended seam.
    const markPath = (pad) => {
      ctx.beginPath();
      ctx.moveTo(cx, cy);
      ctx.lineTo(cx, barY);
      ctx.moveTo(cx - ELEV_IND_BAR_W / 2 - pad, barY);
      ctx.lineTo(cx + ELEV_IND_BAR_W / 2 + pad, barY);
    };
    if (hvMode) hvOutline(() => markPath(0), ELEV_IND_BAR_T, isLightTone(ELEV_IND_TINT));
    else {
      ctx.strokeStyle = 'rgba(8, 10, 14, 0.85)'; // halo
      ctx.lineWidth = ELEV_IND_BAR_T + 2;
      markPath(1);
      ctx.stroke();
    }
    ctx.strokeStyle = ELEV_IND_TINT; // body
    ctx.lineWidth = ELEV_IND_BAR_T;
    markPath(0);
    ctx.stroke();
  }

  function drawBomb(tick, now) {
    const tr = engine.tickRate;
    for (const l of plants) {
      if (!hasPos(l)) continue;
      // Visible from plant until the first terminator — detonation or
      // defuse — capped by the next round's start. The round's win is no
      // terminator: a C4 still ticking after the win stays on the map
      // until it explodes. bomb.js bombEndTick owns the rule; the 40 s C4
      // timer is its no-terminator fallback.
      const endTick = bombEndTick(l, tr, explodes, defuses, roundRows);
      // The boundary is the DEATH-X fix's (drawDeaths, commit 5dc0f93):
      // gone AT the cutoff, not one tick after it — a paused seek to the
      // ribbon's next-round startTick must clear the marker, and the
      // plant's OWN tick always draws even when the cutoff lands on it
      // (a plant stamped on its bomb_explode tick still marks
      // the spot for that one tick; `tick !== l.tick` also keeps a
      // NaN-tick row — bombEndTick → 0 — from ever drawing).
      if (tick < l.tick || (tick >= endTick && tick !== l.tick)) continue;
      const c = worldToScreen(l.x, l.y, l.z, scr1);
      // Elevation indicator BEHIND the bomb (drawn before its ring/icon
      // — same behind-the-entity rule as the player dots); only when a
      // region box claims the XY (never a guessed Z — see layers.js).
      const elev = elevationAt(elevIndex, l.x, l.y, l.z);
      if (elev) drawElevationIndicator(c.x, c.y, elev);
      const pulse = 10 + 4 * Math.sin(now / 200);
      hvOutline(() => {
        ctx.beginPath();
        ctx.arc(c.x, c.y, pulse, 0, Math.PI * 2);
      }, 2);
      ctx.strokeStyle = 'rgba(251, 172, 24, 0.95)';
      ctx.fillStyle = 'rgba(251, 172, 24, 0.25)';
      ctx.lineWidth = 2;
      ctx.beginPath();
      ctx.arc(c.x, c.y, pulse, 0, Math.PI * 2);
      ctx.fill();
      ctx.stroke();
      drawBombIcon(c, true); // planted → RED C4 icon (text fallback)
    }
    // Dropped C4 — drawn only while the reconstruction says it is ON
    // THE GROUND (bomb.js bombEvidenceAt state 'dropped'; the position
    // is the carrier's evidence position from bomb_drop). A picked-up
    // bomb follows its carrier's player row and a planted one is the
    // loop above — neither draws here. Dashed ring = not armed.
    const ev = bombEvidenceAt(bombEv, tick);
    if (ev && ev.state === 'dropped' && hasBombPos(ev)) {
      const c = worldToScreen(ev.x, ev.y, ev.z, scr1);
      const elev = elevationAt(elevIndex, ev.x, ev.y, ev.z);
      if (elev) drawElevationIndicator(c.x, c.y, elev);
      const pulse = 9 + 3 * Math.sin(now / 240);
      hvOutline(() => {
        ctx.beginPath();
        ctx.arc(c.x, c.y, pulse, 0, Math.PI * 2);
      }, 2);
      ctx.strokeStyle = 'rgba(251, 172, 24, 0.9)';
      ctx.fillStyle = 'rgba(251, 172, 24, 0.16)';
      ctx.lineWidth = 2;
      ctx.setLineDash([4, 3]);
      ctx.beginPath();
      ctx.arc(c.x, c.y, pulse, 0, Math.PI * 2);
      ctx.fill();
      ctx.stroke();
      ctx.setLineDash([]);
      drawBombIcon(c, false); // dropped → WHITE C4 icon (text fallback)
    }
    // The blast ring and the defuse pop are POPS (roundcut.js P2): the
    // 3 s / 2 s windows are their own, and a round that ends while they
    // play only cuts them at the NEXT round_start, never at the win.
    for (const l of explodes) {
      if (!hasPos(l)) continue;
      const cut = popEnd(l);
      if (cut != null && tick >= cut && tick !== l.tick) continue;
      const age = (tick - l.tick) / tr;
      if (age < 0 || age > 3) continue;
      const c = worldToScreen(l.x, l.y, l.z, scr1);
      const r = 12 + age * 28;
      hvOutline(() => {
        ctx.beginPath();
        ctx.arc(c.x, c.y, r, 0, Math.PI * 2);
      }, 3);
      ctx.strokeStyle = rgbaOf(stageTones().danger, 0.9 - age * 0.3);
      ctx.lineWidth = 3;
      ctx.beginPath();
      ctx.arc(c.x, c.y, r, 0, Math.PI * 2);
      ctx.stroke();
    }
    for (const l of defuses) {
      if (!hasPos(l)) continue;
      const cut = popEnd(l);
      if (cut != null && tick >= cut && tick !== l.tick) continue;
      const age = (tick - l.tick) / tr;
      if (age < 0 || age > 2) continue;
      const c = worldToScreen(l.x, l.y, l.z, scr1);
      hvOutline(() => {
        ctx.beginPath();
        ctx.arc(c.x, c.y, 6, 0, Math.PI * 2);
      });
      ctx.fillStyle = rgbaOf(stageTones().ct, 0.8 - age * 0.4);
      ctx.beginPath();
      ctx.arc(c.x, c.y, 6, 0, Math.PI * 2);
      ctx.fill();
    }
  }

  // drawDrops — the map's optional drop layer: every inferred death drop
  // still on the ground at `tick` (drops.js: the row's visibility
  // WINDOW was precomputed in setLandmarks — dropWindow, the SAME rule
  // dropEvidenceAt answers for a one-row bundle — so this loop is an O(1)
  // window test per row instead of a rescanning query per row per
  // frame; each dropped item is still its own marker, pickup-terminated
  // and round-end cleaned up per row, pure function of tick).
  // Drawn like the dropped-C4 marker (bombEvidenceAt's 'dropped' branch)
  // minus the throbber: NO ring, NO pulse, NO dash — a static white,
  // NEVER side-tinted item icon (iconFor + drawIcon's neutral
  // '#ffffff' tint, aspect-preserving at DROP_GUN/DROP_UTIL/DROP_KIT_ICON_PX)
  // with the elevation indicator behind it exactly like the dropped C4
  // (elevationAt + drawElevationIndicator — "basically the same as
  // dropped C4 except without the extra throbber" includes the floor
  // mark). Per-category gate first (setDropLayers): a gun needs
  // {guns}, a util needs {util}, a KIT needs {kits}, and a row whose
  // STORED cat the view never joined (dropCat '') draws nothing — the
  // classification is never re-derived here.
  // Guns additionally label their ammo state at death (detail_json
  // mag/reserve, joined as row.dropAmmo) — small, neutral, shadowed
  // like the player-name micro-label (the renderer's one label
  // convention; there is no zoom-gated label pattern to follow), and
  // clear of a below-marker elevation bar via DROP_AMMO_ELEV.
  //
  // DEFUSE KITS (cat 'kit') take the same draw call but their OWN
  // window and their OWN look: kitWins (lib/replay/kits.js — the
  // nearest-death back-propagation, never drops.js's best-evidence
  // window, which a mid-round kit BUY would terminate), and a plain
  // WHITE ICON + the elevation indicator behind it — NO ring, NO pulse,
  // NO dash (the owner's kit rule: the dashed-pulse throbber stays the
  // dropped C4's alone; a CT dot holding a kit gets NO dot indicator —
  // the kit badge lives on the player CARD only).
  function drawDrops(tick) {
    if (!dropLayers.guns && !dropLayers.util && !dropLayers.kits) return;
    for (const d of wdrops) {
      const row = d;
      const cat = row.dropCat;
      const isKit = cat === 'kit';
      // The precomputed window IS the reconstruction answer for this
      // row: [from, to) — absent (never visible: no position / no usable
      // tick / no kit evidence) or out of scope now → not on the ground.
      const win = isKit ? kitWins.get(row) : dropWins.get(row);
      if (!win || tick < win.from || tick >= win.to) continue;
      const want = isKit
        ? dropLayers.kits
        : cat === 'gun'
          ? dropLayers.guns
          : cat === 'util'
            ? dropLayers.util
            : false;
      if (!want) continue;
      const z = row.z ?? null; // dropEvidenceAt's own z spelling (null when absent)
      const c = worldToScreen(row.x, row.y, z, scr1);
      const elev = elevationAt(elevIndex, row.x, row.y, z);
      // Elevation indicator BEHIND the icon (the behind-the-entity rule).
      if (elev) drawElevationIndicator(c.x, c.y, elev);
      const size = isKit ? DROP_KIT_ICON_PX : cat === 'gun' ? DROP_GUN_ICON_PX : DROP_UTIL_ICON_PX;
      const img = iconFor(row.weapon);
      if (!img || !drawIcon(img, c.x, c.y, size, '#ffffff')) {
        // No extracted icon → the neutral name label (the drawBombIcon
        // text-fallback convention, kept NEUTRAL — never a side color).
        ctx.font = 'bold 8px "Noto Sans Mono", monospace';
        ctx.textAlign = 'center';
        if (!hvMode) {
          ctx.shadowColor = 'rgba(0,0,0,0.9)';
          ctx.shadowBlur = SHADOW_BLUR;
        }
        ctx.fillStyle = '#d7dde8';
        if (hvMode) hvText(String(row.weapon || '?'), c.x, c.y + 3);
        else ctx.fillText(String(row.weapon || '?'), c.x, c.y + 3);
        ctx.shadowBlur = 0;
        continue; // the ammo baseline would sit under text of unknown extent
      }
      if (cat === 'gun' && row.dropAmmo && Number.isFinite(row.dropAmmo.mag)) {
        ctx.font = '9px "Noto Sans Mono", monospace';
        ctx.textAlign = 'center';
        if (!hvMode) {
          ctx.shadowColor = 'rgba(0,0,0,0.9)';
          ctx.shadowBlur = SHADOW_BLUR;
        }
        ctx.fillStyle = '#d7dde8'; // neutral — ammo belongs to no side
        const ammoText = `${row.dropAmmo.mag}/${row.dropAmmo.reserve}`;
        const ammoY = c.y + size / 2 + DROP_AMMO_GAP + (elev ? DROP_AMMO_ELEV : 0);
        if (hvMode) hvText(ammoText, c.x, ammoY);
        else ctx.fillText(ammoText, c.x, ammoY);
        ctx.shadowBlur = 0;
      }
    }
  }

  // Tracers come pre-derived from setBullets (lib/replay/bullets.js — the
  // ONE shot filter, tested in src/lib/bullets.test.js), so there is no
  // edge state to re-seed across a seek and no per-draw detector.

  // hvOutline — THE high vis outline call (replay/outline.js): the two-tone 1 px line around the
  // mark pathFn builds, drawn under the mark's fill or stroke. strokeWidth is the mark's own stroke
  // width (0 for a fill). A no-op with the mode off, so off issues exactly the calls it did before.
  function hvOutline(pathFn, strokeWidth = 0, light = false) {
    if (hvMode) outlineStroke(ctx, pathFn, strokeWidth, light);
  }
  // hvRing / hvDisc — the same outline for a circle: a ring of stroke width w, or a filled disc.
  function hvRing(x, y, r, w, a = 1, light = false) {
    if (!hvMode) return;
    const pa = ctx.globalAlpha;
    ctx.globalAlpha = pa * a;
    hvOutline(() => {
      ctx.beginPath();
      ctx.arc(x, y, r, 0, Math.PI * 2);
    }, w, light);
    ctx.globalAlpha = pa;
  }
  function hvDisc(x, y, r, a = 1, light = false) {
    hvRing(x, y, r, 0, a, light);
  }
  // hvKeepPath — for a path already built that the caller strokes again (a line set after its
  // build, a trail band): the outline strokes the current path, so this keeps it as it is.
  const hvKeepPath = () => {};

  // hvText — a glyph run with its outline (the bands of outline.js, so light text gets the black
  // line alone), then the fill on top. Replaces the shadow halo.
  function hvText(text, x, y) {
    const { inner, outer } = outlineBands(isLightTone(ctx.fillStyle));
    ctx.shadowBlur = 0;
    ctx.lineJoin = 'round';
    ctx.strokeStyle = HV_OUTER;
    ctx.lineWidth = 2 * outer;
    ctx.strokeText(text, x, y);
    if (inner > 0) {
      ctx.strokeStyle = HV_INNER;
      ctx.lineWidth = 2 * inner;
      ctx.strokeText(text, x, y);
    }
    ctx.lineJoin = 'miter';
    ctx.fillText(text, x, y);
  }
  // haloRing — a colored ring with a thin dark halo underneath so it
  // reads on BOTH the dark radar and the light theme (the assigned
  // voice colors include near-white yellows).
  function haloRing(x, y, radius, color, width) {
    if (!hvMode) {
      ctx.strokeStyle = 'rgba(0,0,0,0.5)';
      ctx.lineWidth = width + 2;
      ctx.beginPath();
      ctx.arc(x, y, radius, 0, Math.PI * 2);
      ctx.stroke();
    }
    ctx.strokeStyle = color;
    ctx.lineWidth = width;
    ctx.beginPath();
    ctx.arc(x, y, radius, 0, Math.PI * 2);
    ctx.stroke();
  }

  // Colorblind shape cue (cbMode only): a T player is a DIAMOND, a square rotated 45 degrees,
  // of the same area as the circle (half-diagonal r * sqrt(pi / 2)). CT and unknown sides stay
  // circles. bodyPath leaves a path open for the caller to fill or stroke.
  const DIAMOND_K = Math.sqrt(Math.PI / 2);
  function bodyPath(x, y, r, side) {
    ctx.beginPath();
    if (!cbMode || side !== 't') {
      ctx.arc(x, y, r, 0, Math.PI * 2);
      return;
    }
    const d = r * DIAMOND_K;
    ctx.moveTo(x, y - d);
    ctx.lineTo(x + d, y);
    ctx.lineTo(x, y + d);
    ctx.lineTo(x - d, y);
    ctx.closePath();
  }
  // unknownOrigin — the amber origin/fallback tone (an unresolvable side reads as T in amber);
  // colorblind mode swaps it for OTHER_COLOR grey.
  function unknownOrigin(alpha) {
    return cbMode ? `rgba(154, 164, 181, ${alpha})` : `rgba(251, 172, 24, ${alpha})`;
  }
  // originTone — the origin dot and icon tone: amber as today for a known thrower; only an UNKNOWN
  // thrower (no ct/t side) turns grey (OTHER_COLOR) in colorblind mode, since amber reads as T.
  function originTone(alpha, side) {
    return cbMode && side !== 'ct' && side !== 't' ? unknownOrigin(alpha) : `rgba(251, 172, 24, ${alpha})`;
  }
  // haloShape — haloRing for the body's outline: the same ring, following the diamond for a T in
  // colorblind mode, so the rim sits on the body it outlines.
  function haloShape(x, y, r, color, width, side) {
    if (!cbMode || side !== 't') {
      haloRing(x, y, r, color, width);
      return;
    }
    if (!hvMode) {
      ctx.strokeStyle = 'rgba(0,0,0,0.5)';
      ctx.lineWidth = width + 2;
      bodyPath(x, y, r, side);
      ctx.stroke();
    }
    ctx.strokeStyle = color;
    ctx.lineWidth = width;
    bodyPath(x, y, r, side);
    ctx.stroke();
  }

  // drawActionRing — the plant/defuse PROGRESS arc around a player dot:
  // a partial arc from 12 o'clock sweeping CLOCKWISE by `progress` of a
  // full turn, ROUND-capped (the first partial-arc stroke in this file —
  // every other arc here is a full circle). `progress` arrives clamped
  // to (0, 1] from bomb.js actionProgressAt (elapsed over the fixed
  // game duration — never past a full turn, so this arc math cannot
  // sweep beyond 2π). The color names the ACTION:
  // RED while planting, GREEN while defusing — never the player's side.
  // No dark track under it: the arc sits at r+4, just inside the follow
  // ring at r+5, and a full-circle underlay would paint over the
  // followed player's amber ring. Pure function of (progress, action) —
  // a scrub re-renders the same arc, nothing is sticky. The caller owns
  // globalAlpha (the arc draws at full alpha).
  function drawActionRing(x, y, radius, action, progress) {
    ctx.lineCap = 'round';
    ctx.lineWidth = ACTION_RING_W;
    ctx.strokeStyle = action === 'defuse' ? stageTones().success : ACTION_RING_PLANT;
    // Colorblind mode: the defuse arc is segmented, so plant and defuse differ without hue.
    const dashed = cbMode && action === 'defuse';
    if (dashed) ctx.setLineDash([4, 4]);
    hvOutline(() => {
      ctx.beginPath();
      ctx.arc(x, y, radius, -Math.PI / 2, -Math.PI / 2 + progress * Math.PI * 2);
    }, ACTION_RING_W);
    ctx.beginPath();
    ctx.arc(x, y, radius, -Math.PI / 2, -Math.PI / 2 + progress * Math.PI * 2);
    ctx.stroke();
    if (dashed) ctx.setLineDash([]);
    ctx.lineCap = 'butt'; // restore the default for everything after it
  }

  // drawDeaths — the death markers (spec 28): an X in the VICTIM's team
  // color where their dot was, drawn from the kill's tick until the next
  // round's first round_start (killEndTick — a pure function of tick + rows,
  // so scrubbing backwards into the round redraws the X and nothing is ever
  // remembered across rounds). The side is read at the tick BEFORE the
  // kill: at the kill tick the victim may already be unalived (no side
  // bits) and the final-side fallback would be wrong across halftime.
  function drawDeaths(tick) {
    const tr = engine.tickRate;
    for (const k of kills) {
      if (!hasPos(k)) continue;
      if (tick < k.tick) continue;
      // The marker is gone AT its cutoff, not one tick after it: the
      // round ribbon seeks to EXACTLY the next round's startTick, and
      // killEndTick returns that very tick for the post-round C4 kill —
      // with the old `tick > end` test the boundary X still drew and,
      // paused, never cleared (the stuck blue X repro). The kill's OWN
      // tick always draws even when the cutoff lands on it: a kill
      // stamped on a round_end tick (golden demo round 1, tick 7626
      // — kill and round_end share the tick) must still mark the spot
      // for that one tick. `tick !== k.tick` also keeps a NaN-tick row
      // (killEndTick → 0) from ever drawing.
      // The cutoff was precomputed in setLandmarks (killEnds — the SAME
      // killEndTick rule, one Map read instead of the O(rounds)
      // terminator scan per kill per frame); the fallback keeps the
      // canonical function as the answer for any row the index somehow
      // does not hold (it never happens — both are built together).
      const end = killEnds.get(k) ?? killEndTick(k, roundRows);
      if (tick >= end && tick !== k.tick) continue;
      const slot = slotOfSteam.get(String(k.victim || ''));
      if (slot == null || slot >= store.slots.length) continue; // no dot to mark
      const c = worldToScreen(k.x, k.y, k.z, scr1);
      if (c.x < -60 || c.y < -60 || c.x > cssW + 60 || c.y > cssH + 60) continue;
      const frame = engine.frameForTick(Math.max(engine.firstTick, k.tick - 1));
      const deadSide = sideAtFrame(slot, frame);
      const color = sideDrawColor(deadSide, slot);
      const segs = crossPath(c.x, c.y, DEATH_X_HALF);
      ctx.lineCap = 'round';
      // Colorblind mode: a T death keeps the X inside a small diamond outline (the T body shape),
      // so the two sides' X markers differ by form as well as colour.
      if (cbMode && deadSide === 't') {
        const d = DEATH_X_HALF + 4;
        const diamond = () => {
          ctx.beginPath();
          ctx.moveTo(c.x, c.y - d);
          ctx.lineTo(c.x + d, c.y);
          ctx.lineTo(c.x, c.y + d);
          ctx.lineTo(c.x - d, c.y);
          ctx.closePath();
        };
        if (hvMode) hvOutline(diamond, 1.5);
        else {
          ctx.strokeStyle = 'rgba(0,0,0,0.55)';
          ctx.lineWidth = 3.5;
          diamond();
          ctx.stroke();
        }
        ctx.strokeStyle = color;
        ctx.lineWidth = 1.5;
        diamond();
        ctx.stroke();
      }
      const crossSegs = () => {
        ctx.beginPath();
        for (const [x1, y1, x2, y2] of segs) {
          ctx.moveTo(x1, y1);
          ctx.lineTo(x2, y2);
        }
      };
      if (hvMode) hvOutline(crossSegs, DEATH_STROKE_W);
      else {
        ctx.strokeStyle = DEATH_OUTLINE;
        ctx.lineWidth = DEATH_OUTLINE_W;
        crossSegs();
        ctx.stroke();
      }
      ctx.strokeStyle = color;
      ctx.lineWidth = DEATH_STROKE_W;
      ctx.beginPath();
      for (const [x1, y1, x2, y2] of segs) {
        ctx.moveTo(x1, y1);
        ctx.lineTo(x2, y2);
      }
      ctx.stroke();
      ctx.lineCap = 'butt';
    }
  }

  // tracerProgress — the SHARED travel math for both tracer kinds:
  // progress = (tick − row.tick) / (TRAVEL_S · tickrate), pure tick math
  // so the dash is seek-correct in both directions and frozen while
  // paused (repo rule). Returns null when the row is not yet live
  // (scrubbed BEFORE its shot/hit — nothing draws before the origin) or
  // the travel is over (progress ≥ 1 — a miss has faded out at the end
  // point, a hit's dash has arrived and is gone); otherwise the
  // progress clamped to [0, 1).
  function tracerProgress(tick, startTick, tr) {
    if (!Number.isFinite(tick) || !Number.isFinite(startTick)) return null;
    if (!(tr > 0)) return null;
    const age = tick - startTick;
    if (age < 0) return null;
    const p = age / (TRAVEL_S * tr);
    return p < 1 ? p : null;
  }

  // teamTintOfSlot(slot) — the team tint of a roster slot ('hidden' | 'shown' | null).
  function teamTintOfSlot(slot) {
    return teamTintOf ? teamTintOf(slot) : null;
  }
  // tintedColor(slot) — the colour a side-coloured draw of this slot takes while a team
  // is hidden, else null (the side colour applies). The hidden team: HIDDEN_TEAM_RED. The
  // shown team: the player's colour (voiceColors[slot]); a shown slot with no assigned
  // colour keeps its side colour.
  function tintedColor(slot) {
    const tint = teamTintOfSlot(slot);
    if (tint === 'hidden') return HIDDEN_TEAM_RED;
    if (tint === 'shown') return voiceColors[slot] || null;
    return null;
  }
  // questionPath(ctx, x, y) — the last-seen '?' as a centreline path, not a font glyph: a hook (radius 4)
  // whose top sits at y − DEATH_X_HALF, a stem, and a dot centred at y + DEATH_X_HALF. With the stroke's
  // round caps the visible run is the death X's (DEATH_X_VISIBLE), centred on (x, y).
  function questionPath(ctx, x, y) {
    const h = DEATH_X_HALF;
    ctx.beginPath();
    ctx.arc(x, y - h + 4, 4, Math.PI, 2 * Math.PI + 0.5);
    ctx.quadraticCurveTo(x, y + 1, x, y + 3.5);
    // A small circle, not a zero-length segment: WebKit drops those, and the dot with them.
    ctx.moveTo(x + QUESTION_DOT_R, y + h);
    ctx.arc(x, y + h, QUESTION_DOT_R, 0, 2 * Math.PI);
  }
  // drawQuestionMarks(tick) — the hidden team's last-seen marks (questionmark.js): a red '?' centred
  // on the player's last sampled position before they left every shown player's sight, fading over
  // QUESTION_MARK_SECONDS of game time (the engine's tick rate). Drawn only for a slot the tint
  // marks hidden, so nothing draws while no team is hidden. A mark is cleared at the round start
  // (prevRoundStartTick) and at the player's death (kills, the same source as the death X). No mark
  // is drawn for a slot while the reveal applies (opponentDeadOf): the mark returns on the normal rules
  // once the reveal stops.
  // The '?' is a path (questionPath) with the death X's outline and stroke recipe, so its visible
  // height is the X's whatever font the canvas has.
  function drawQuestionMarks(tick) {
    if (!teamTintOf || !enemyRangesOf || !store) return;
    const tr = engine.tickRate;
    const roundStart = prevRoundStartTick(tick, roundStarts);
    for (let slot = 0; slot < store.slots.length; slot++) {
      if (teamTintOfSlot(slot) !== 'hidden') continue;
      // A force-revealed hidden player (the opposing team is all dead) shows on the radar, not as a mark.
      if (opponentDeadOf && opponentDeadOf(slot, tick) === true) continue;
      const deathTicks = [];
      for (const k of kills) {
        if (slotOfSteam.get(String(k.victim || '')) === slot) deathTicks.push(k.tick);
      }
      const mark = questionMarkAt(enemyRangesOf(slot, tick), tick, tr, { roundStart, deathTicks });
      if (!mark) continue;
      // The last sampled position at or before the mark's tick (a death lands the window end
      // on a dead frame; walk back to the last alive sample, bounded).
      let pos = null;
      const f0 = engine.frameForTick(Math.max(engine.firstTick, mark.tick));
      for (let f = f0, n = 0; f >= 0 && n < 256 && !pos; f--, n++) pos = playerPosAt(slot, f);
      if (!pos) continue;
      const w = worldToScreen(pos.x, pos.y, pos.z, scr1);
      if (w.x < -60 || w.y < -60 || w.x > cssW + 60 || w.y > cssH + 60) continue;
      // Pinned inside the canvas: a last-seen spot at or past the bottom edge would otherwise
      // cut the dot, the lowest part of the mark, off the canvas.
      const c = { x: pinMarkInside(w.x, cssW), y: pinMarkInside(w.y, cssH) };
      ctx.save();
      ctx.globalAlpha = mark.alpha;
      ctx.lineCap = 'round';
      ctx.lineJoin = 'round';
      questionPath(ctx, c.x, c.y);
      // The death X's recipe: the dark outline under the team-colour stroke.
      if (hvMode) hvOutline(() => questionPath(ctx, c.x, c.y), DEATH_STROKE_W);
      else {
        ctx.strokeStyle = DEATH_OUTLINE;
        ctx.lineWidth = DEATH_OUTLINE_W;
        ctx.stroke();
      }
      ctx.strokeStyle = HIDDEN_TEAM_RED;
      ctx.lineWidth = DEATH_STROKE_W;
      ctx.stroke();
      ctx.restore();
    }
  }

  // tintOfSteam(steamId) — tintedColor for the player with this steamId (null when unresolvable).
  function tintOfSteam(steamId) {
    const slot = slotOfSteam.get(String(steamId || ''));
    return slot == null ? null : tintedColor(slot);
  }
  // sideDrawColor(side, slot) — the colour of a side-coloured draw of the player in slot:
  // the team tint when one applies, else the side's teamColor.
  function sideDrawColor(side, slot) {
    return tintedColor(slot) ?? teamColor(side);
  }

  // tracerColor — the stroke color BOTH tracer kinds share: the shooter's
  // tint while a team is hidden, else the resolved side through the ONE
  // teamColor rule (CT blue / T amber), WHITE when the side is unknown — a
  // side is NEVER guessed (white is the old neutral tracer color, not a
  // stand-in for "probably T").
  function tracerColor(side, slot) {
    const tinted = tintedColor(slot);
    if (tinted) return tinted;
    return side === 'ct' || side === 't' ? teamColor(side) : TRACER_UNKNOWN;
  }

  // strokeTracer — THE tracer paint, shared by BOTH tracer kinds so they
  // can never drift apart: it owns the traveling-DASH geometry. The path
  // runs (ax, ay) → (bx, by); at progress p ∈ [0, 1] the dash is the
  // fixed-length window [head − TRACER_DASH_PX, head] whose head slides
  // from the path START (p = 0: the full dash sits at the origin) to the
  // path END (p → 1: it sits at the destination) — a SEGMENT anchored on
  // the path, never a growing line. The mapping keeps a full-length
  // dash at both ends (butt caps paint a zero-length segment as nothing)
  // and puts the dash's CENTER exactly at the path midpoint at p = 0.5.
  // Passes: the dark 4 px underlay first, then the caller's STROKE COLOR
  // 2 px on top (the shooter's side color — tracerColor). The CALLER
  // owns globalAlpha (the miss-fade / no-fade policy) and resets it; a
  // degenerate path (zero length) paints nothing. No marching dashes —
  // the trailing setLineDash([])/lineDashOffset=0 is a belt-and-braces
  // reset so no consumer (or future canvas state) can leave the NEXT
  // stroke dashed.
  // Colorblind mode: a T tracer's colour stroke is dotted (the same traveling dash, short dots);
  // CT and unknown stay solid. The dots reset with the trailing setLineDash([]) below.
  function strokeTracer(ax, ay, bx, by, progress, color, side) {
    const dx = bx - ax;
    const dy = by - ay;
    const len = Math.hypot(dx, dy);
    if (!(len > 0)) return; // degenerate path — nothing sane to travel
    const p = progress > 0 ? (progress < 1 ? progress : 1) : 0; // defensive clamp
    const d = Math.min(TRACER_DASH_PX, len); // a dash never outgrows a short path
    const head = d + p * (len - d); // head ∈ [d, len]; tail = head − d ≥ 0
    const ux = dx / len;
    const uy = dy / len;
    const x1 = ax + ux * (head - d);
    const y1 = ay + uy * (head - d);
    const x2 = ax + ux * head;
    const y2 = ay + uy * head;
    const seg = () => {
      ctx.beginPath();
      ctx.moveTo(x1, y1);
      ctx.lineTo(x2, y2);
    };
    if (!hvMode) {
      ctx.strokeStyle = 'rgba(0,0,0,0.45)';
      ctx.lineWidth = 4;
      seg();
      ctx.stroke();
    }
    ctx.strokeStyle = color;
    ctx.lineWidth = 2;
    if (cbMode && side === 't') ctx.setLineDash([2, 2]);
    hvOutline(seg, 2);
    seg();
    ctx.stroke();
    ctx.setLineDash([]);
    ctx.lineDashOffset = 0;
  }

  // drawBulletTracers — the bullet tracers: a traveling dash for EVERY
  // row — from where the shot was FIRED (the shooter's sampled position at row.frame) along
  // that frame's yaw to r + MUZZLE_REACH: a trace of the shot's ORIGIN,
  // not of the dot, which has moved on by the time the travel paints.
  // The rows arrive pre-derived from setBullets (lib/replay/bullets.js
  // is the ONE filter: gun-only, freeze-time filtered — the renderer
  // re-derives NOTHING, mirroring the sfx engine that consumes the SAME
  // rows).
  //
  // Positions: row.frame indexes the position stream directly (the row
  // carries its own frame — no frameForTick round-trip). The store only
  // samples ALIVE slots, so a frame with no mask bit for the slot draws
  // NOTHING: no guessed fallback (same rule as drawHitTracers).
  //
  // Timing/alpha: tracerProgress over TRAVEL_S — pure tick math, so the
  // dash is seek-correct and frozen while paused like every other world
  // effect; before the shot tick or once the travel has ended it costs
  // one call and no lookups or transforms. A MISS fades out on its way
  // to the end point — LINEAR 1 − progress (the house envelope style:
  // windowAlpha/blindAlpha are linear too), 1 at the shot tick and
  // exactly 0 at arrival. Stroke = the shooter's side at row.frame
  // (sideAtFrame → tracerColor). Painted WITH drawHitTracers, BEFORE
  // drawPlayers (see draw()): the dots sit on top, so the dash reads as
  // emerging from under the shooter's dot and never covers a name. The
  // caller owns globalAlpha and resets it.
  function drawBulletTracers(tick) {
    const tr = engine.tickRate;
    for (const b of bullets) {
      const p = tracerProgress(tick, b.tick, tr);
      if (p == null) continue; // not shot yet / travel over — the cheap gate
      const slot = b.slot;
      if (!Number.isInteger(slot) || slot < 0 || slot >= store.slots.length) continue;
      // Marker presence at the SHOT tick: the dash reads as emerging
      // from under the shooter's dot — a hidden slot has no dot, so it
      // gets no tracer either (W40's ONE gate; owner report 2026-11-17).
      if (slotPresence && !slotPresence(slot, b.tick)) continue;
      const f = b.frame;
      if (!Number.isInteger(f) || f < 0 || f >= store.frames) continue;
      if (!(store.masks[f] & (1 << slot))) continue; // no sample → no line
      const ppos = store.slots[slot].pos;
      const o = f * 4;
      const a = worldToScreen(ppos[o], ppos[o + 1], ppos[o + 2], scr1);
      const angle = (-ppos[o + 3]) * Math.PI / 180; // engine yaw → screen (drawPlayers' convention)
      // The shooter's dot radius at its zoom and panel: reach = r + MUZZLE_REACH from the origin.
      const r = dotRadiusAt(ppos[o + 2]);
      // The PATH runs from the ORIGIN (inner 0), reach r + MUZZLE_REACH
      // along the frame's aim — the dash rides it (strokeTracer).
      const rays = muzzleRays(a.x, a.y, angle, 0, r + MUZZLE_REACH, 1, 0);
      if (!rays.length) continue;
      ctx.globalAlpha = 1 - p; // MISS fade — 0 exactly at the end point
      const shooterSide = sideAtFrame(slot, f);
      strokeTracer(a.x, a.y, rays[0][2], rays[0][3], p, tracerColor(shooterSide, slot), shooterSide);
      ctx.globalAlpha = 1;
    }
  }

  // drawHitTracers — the hit-shot tracer: a traveling dash from the
  // SHOOTER's sampled position to the VICTIM's stored hit position for
  // every damage row whose travel is live — the bullet tracer's
  // counterpart that shows WHO hit WHOM (the bullet tracer draws at the
  // shot's origin; this is the shot's line to its target, so a hit
  // always draws — there is no per-row selection on either kind anymore).
  //
  // Positions: the row carries the VICTIM's hit position (extract stamps
  // PlayerHurt's victim position → normalizeEvent x/y); the shooter has
  // NO stored apos on damage rows (events.apos_* is kill-only —
  // models/dto.go, store/queries.go), so its position is read from the
  // position stream at the hit's tick — the same authoritative samples
  // the dots draw from. A row with no attacker key (world/fall damage),
  // an attacker outside the roster, no stored victim position, or no
  // stream sample for the shooter at that frame (the store only samples
  // ALIVE slots) draws NOTHING: no guessed fallback.
  //
  // Timing/alpha: tracerProgress over TRAVEL_S — so the dash is
  // seek-correct and frozen while paused; a row outside the travel
  // costs one call and no lookups or transforms. A HIT never fades:
  // full alpha until the head arrives, then nothing (progress ≥ 1 stops
  // drawing — see tracerProgress). Stroke = the attacker's side at the
  // hit's tick (throwerSideAt: steamId → slot → side; unresolvable →
  // white, never guessed). Painted BEFORE drawPlayers (see draw()): the
  // dots and name labels stay on top, so the dash reads as emerging
  // from under the shooter's dot instead of crossing a face. The caller
  // owns globalAlpha and resets it.
  function drawHitTracers(tick) {
    const tr = engine.tickRate;
    for (const h of hitTracers) {
      const p = tracerProgress(tick, h.tick, tr);
      if (p == null) continue; // not hit yet / dash arrived and gone
      const slot = slotOfSteam.get(String(h.attacker));
      if (slot == null || slot >= store.slots.length) continue;
      // Marker presence at the HIT tick — same rule as the bullet
      // tracers (a hidden shooter's line has no dot to emerge from).
      if (slotPresence && !slotPresence(slot, h.tick)) continue;
      const f = engine.frameForTick(Math.max(engine.firstTick, h.tick));
      if (!(store.masks[f] & (1 << slot))) continue; // no sample → no line
      const ppos = store.slots[slot].pos;
      const b = f * 4;
      const a = worldToScreen(ppos[b], ppos[b + 1], ppos[b + 2], scr1);
      const v = worldToScreen(h.x, h.y, h.z, scr2); // both ends live until strokeTracer
      ctx.globalAlpha = 1; // HIT — no fade, full alpha until arrival
      const throwerSide = throwerSideAt(h.attacker, h.tick);
      strokeTracer(a.x, a.y, v.x, v.y, p, tracerColor(throwerSide, slot), throwerSide);
      ctx.globalAlpha = 1;
    }
  }

  function drawPlayers() {
    const st = engine.state;
    const tick = st.tick;
    const tr = engine.tickRate;
    // Carrier badges (the carried-C4 marker) are COLLECTED here and
    // painted AFTER the whole slot loop — the two-pass rule (C2): a
    // badge inside the loop sat under every dot drawn after its own
    // slot, so a neighbour's dot/label could cover the objective
    // marker. The pass paints them above EVERY dot, name label and ring
    // of the frame. `c` is the shared worldToScreen scratch, so the
    // badge records its own x/y copy.
    const badges = [];
    // High vis: the outlines of every dot and view arrow go down first, before any fill, so a
    // neighbour's fill sits over another dot's outline and the dots stay separate in a cluster.
    if (hvMode) {
      for (let slot = 0; slot < store.slots.length; slot++) {
        const present = slotPresence ? slotPresence(slot, tick) : true; // the same radar gate as below
        if (!present) continue;
        engine.lerpAt(slot, tmp);
        if (!tmp.alive) continue;
        const c = worldToScreen(tmp.x, tmp.y, tmp.z, scr1);
        if (c.x < -60 || c.y < -60 || c.x > cssW + 60 || c.y > cssH + 60) continue;
        const r = dotRadiusAt(tmp.z);
        const side = sideAtFrame(slot, st.frame);
        const pts = chevronPath(c.x, c.y, (-tmp.yaw) * Math.PI / 180, r * 1.8, chevScratch);
        hvOutline(() => {
          ctx.beginPath();
          ctx.moveTo(pts[0][0], pts[0][1]);
          ctx.lineTo(pts[1][0], pts[1][1]);
          ctx.lineTo(pts[2][0], pts[2][1]);
        }, 2.75);
        hvOutline(() => bodyPath(c.x, c.y, r, side));
      }
    }

    for (let slot = 0; slot < store.slots.length; slot++) {
      // Marker presence — THE gate the cards render through (view push:
      // playerConnected → playercard.js presentAt): a slot outside its
      // window draws nothing here (the covering bot's dot appears with
      // its card, hands off to the controlling human at the takeover —
      // owner ruling 2026-11-17).
      if (slotPresence && !slotPresence(slot, tick)) continue;
      engine.lerpAt(slot, tmp);
      if (!tmp.alive) continue;
      const c = worldToScreen(tmp.x, tmp.y, tmp.z, scr1);
      if (c.x < -60 || c.y < -60 || c.x > cssW + 60 || c.y > cssH + 60) continue;
      // Elevation indicator (T / ⊥) — the FIRST thing painted for this
      // slot, so every part of the dot (bloom, chevron, fill, rim,
      // overlays, name) draws ON TOP of it: the mark can never obscure
      // the identity/team color. Its stem starts at the dot's CENTER and
      // runs outward (the dot covers the first r px — a lower canvas
      // level than the entity). For ⊥ the bar lands at cy+14.5, inside
      // the name-label band (baseline cy+22), so the label at the bottom
      // of this loop drops ELEV_NAME_DROP whenever `elev` is set — either
      // direction, the rule is "a mark is present", this same result,
      // never re-derived — clearing the bar. Only when a region box
      // claims this entity's XY, and never for an unknown Z (layers.js
      // elevationAt returns null — no guessed indicator).
      // Radius: DOT_R zoomed out, growing with the zoom to the 32-unit
      // player width (dotRadiusAt). It is the same for every player at a
      // zoom, and a crouching player's dot is the same size as a standing
      // one (the duck flag stays on `tmp` for every other consumer — it
      // only ever shrank the dot here). Read first: the mark below hangs
      // off it.
      const r = dotRadiusAt(tmp.z);
      const elev = elevationAt(elevIndex, tmp.x, tmp.y, tmp.z);
      if (elev) drawElevationIndicator(c.x, c.y, elev, r + ELEV_IND_DOT_GAP);
      const side = sideAtFrame(slot, st.frame);
      const color = sideDrawColor(side, slot);
      const angle = (-tmp.yaw) * Math.PI / 180; // engine yaw → screen

      // 26 — talking BLOOM: a WHITE ring expanding OUTWARD FROM THE
      // DOT'S CENTER and fading, looping as long as this slot speaks —
      // the flashbang detonation style anchored at (c.x, c.y), plus a
      // small fading white core. Pure tick math (voiceBloom), so a scrub
      // re-renders the same phase and nothing is sticky; drawn ONLY
      // while voiceSpeaking says this slot talks. This is the FIRST
      // thing painted for the slot: the bloom sits BENEATH the dot —
      // the chevron, fill, rim and every overlay draw on top of it, so
      // only the part outside the dot's edge (up to r + 10) reads as a
      // halo blooming from behind the dot.
      if (voiceSpeaking && voiceSpeaking(slot, tick)) {
        const bloom = voiceBloom(tick, tr, r);
        if (bloom) {
          hvRing(c.x, c.y, bloom.radius, 2.5 * (1 - bloom.k) + 1, bloom.alpha, true);
          ctx.strokeStyle = '#ffffff';
          ctx.globalAlpha = bloom.alpha;
          ctx.lineWidth = 2.5 * (1 - bloom.k) + 1; // shrinks as it expands
          ctx.beginPath();
          ctx.arc(c.x, c.y, bloom.radius, 0, Math.PI * 2);
          ctx.stroke();
          hvDisc(c.x, c.y, 3 * (1 - bloom.k) + 1, 0.7 * (1 - bloom.k), true);
          ctx.fillStyle = '#ffffff';
          ctx.globalAlpha = 0.7 * (1 - bloom.k);
          ctx.beginPath();
          ctx.arc(c.x, c.y, 3 * (1 - bloom.k) + 1, 0, Math.PI * 2);
          ctx.fill();
          ctx.globalAlpha = 1;
        }
      }

      // 27 — view CHEVRON: an open ">" of two arms meeting at the apex
      // pointing along the look direction (no shaft), CENTERED on the
      // dot. Sized at r · 1.8 so the arm ends sit just outside the dot
      // edge (0.6·size along the look ≈ r + 0.7, ±0.5·size across —
      // radius ≈ 0.78·size ≈ 12.6 px at r = 9) instead of floating far
      // away; a 2.75 px stroke at near-opaque team color keeps it
      // clearly visible without competing with the dot itself.
      const pts = chevronPath(c.x, c.y, angle, r * 1.8, chevScratch);
      ctx.globalAlpha = 0.9;
      ctx.lineWidth = 2.75;
      ctx.strokeStyle = color;
      ctx.beginPath();
      ctx.moveTo(pts[0][0], pts[0][1]);
      ctx.lineTo(pts[1][0], pts[1][1]);
      ctx.lineTo(pts[2][0], pts[2][1]);
      ctx.stroke();
      ctx.globalAlpha = 1;

      // body — the team/side fill stays (side must stay readable); the
      // RIM is the assigned voice color when there is one (21), the
      // plain white rim otherwise (no voice / no assigned color). Both
      // are MINIMAL: a 1 px stroke over a thin dark underlay so they
      // read on the dark radar and the light theme alike.
      const voice = voiceColors[slot] || null;
      ctx.fillStyle = color;
      bodyPath(c.x, c.y, r, side);
      ctx.fill();
      // Flash overlay: while a blind window is open a WHITE layer lifts
      // the dot toward white — PEAK alpha 0.6 (BLIND_PEAK_ALPHA: the
      // team color still reads through, the dot gets lighter rather
      // than turning solid), held for the first quarter of the window,
      // then a linear fade back to the team color (blindAlpha — a pure
      // function of tick, so scrubbing backwards re-renders it and
      // nothing is sticky).
      const blindsFor = blinds[slot];
      if (blindsFor) {
        let flash = 0;
        for (let i = 0; i < blindsFor.length; i++) {
          const a = blindAlpha(tick, blindsFor[i].tick, tr, blindsFor[i].ms);
          if (a > flash) flash = a;
        }
        if (flash > 0 && !EXP_NOFX) {
          ctx.globalAlpha = flash;
          ctx.fillStyle = '#ffffff';
          bodyPath(c.x, c.y, r, side);
          ctx.fill();
          ctx.globalAlpha = 1;
        }
      }
      // While a team is hidden the rim is the plain white rim for both teams: the player
      // colour is the body fill (shown) or the hidden team's red has no player-colour ring.
      const ringColor = teamTintOfSlot(slot) != null ? null : voice;
      haloShape(c.x, c.y, r, ringColor || 'rgba(255,255,255,0.85)', 1, side);

      // 25 — damage flash: a white pop over the dot plus a red ring
      // that eases outward, purely from the damage tick window (never
      // wall-clock → a scrub replays it and it self-clears).
      const hits = damages[slot];
      if (hits) {
        let hit = 0;
        for (let i = 0; i < hits.length; i++) {
          const a = windowAlpha(tick, hits[i], tr, DAMAGE_FLASH_S);
          if (a > hit) hit = a;
        }
        if (hit > 0) {
          const hr = r + 2.5 * hit;
          ctx.globalAlpha = 0.75 * hit;
          hvDisc(c.x, c.y, hr, 1, true);
          ctx.fillStyle = '#ffffff';
          ctx.beginPath();
          ctx.arc(c.x, c.y, hr, 0, Math.PI * 2);
          ctx.fill();
          ctx.globalAlpha = 0.9 * hit;
          hvOutline(() => {
            ctx.beginPath();
            ctx.arc(c.x, c.y, hr, 0, Math.PI * 2);
          }, 2);
          ctx.strokeStyle = 'rgba(255,70,70,0.95)';
          ctx.lineWidth = 2;
          ctx.beginPath();
          ctx.arc(c.x, c.y, hr, 0, Math.PI * 2);
          ctx.stroke();
          ctx.globalAlpha = 1;
        }
      }

      // The firing indicator is not drawn on the dot: tracers are bullet rows (setBullets → drawBulletTracers)
      // painted UNDER the dots in draw(), not a per-dot stub armed by
      // an attack edge.

      // follow ring
      if (st.followSlot === slot) {
        hvOutline(() => {
          ctx.beginPath();
          ctx.arc(c.x, c.y, r + 5, 0, Math.PI * 2);
        }, 2);
        ctx.strokeStyle = '#fbac18';
        ctx.lineWidth = 2;
        ctx.beginPath();
        ctx.arc(c.x, c.y, r + 5, 0, Math.PI * 2);
        ctx.stroke();
      }

      // 31 — plant/defuse PROGRESS ring: while this player is arming
      // the C4 (RED) or defusing (GREEN), a round-capped partial arc
      // grows around the dot from 12 o'clock — a pure function of tick
      // (bomb.js actionProgressAt over the setBombActions intervals), so
      // a scrub replays the same phase and nothing is sticky. Outside
      // the attempt's [start, end) there is no arc at all; the interval
      // itself is the PRODUCER'S stored pairing (the analysis stream
      // `bomb`, analytics.ActionIntervals — begin → completion | abort |
      // round end; bomb.js actionIntervals is the pinned reference).
      // Progress is elapsed over the FIXED game duration, not the
      // interval's span (bomb.js actionDurationTicks — the registry's
      // PLANT_DURATION_S plant, the attempt's demo defuseS defuse): the span
      // bounds VISIBILITY only, so
      // a tapped/faked attempt shows a brief sliver instead of racing
      // to full. The defuse length is the demo's defuseS on the attempt's
      // start row (defuseStartS, filled by setLandmarks); no defuseS → no ring.
      // Drawn after the follow ring (r+4 sits inside the follow ring's
      // r+5) and before the carried-C4 badge (which the second pass
      // after the loop paints above everything).
      const actionIvs = actionBySlot.get(slot);
      if (actionIvs) {
        for (const iv of actionIvs) {
          const defuseS =
            iv.action === 'defuse' ? (defuseStartS.get(`${iv.start}|${iv.steamId}`) ?? null) : null;
          const p = actionProgressAt(iv, tick, actionDurationTicks(iv.action, defuseS, tr));
          if (p == null) continue;
          drawActionRing(c.x, c.y, r + ACTION_RING_GAP, iv.action, p);
          break; // at most one live attempt per player
        }
      }

      // 30 — carried-C4 BADGE: this slot's INVENTORY at the playhead
      // (state.js slotStateAt — the per-slot series setStateIndex pushed)
      // still lists 'C4', so this is the bomb carrier. COLLECTED, not
      // painted: the badge is drawn in the second pass after the loop,
      // above every dot/label/ring of the frame (see `badges` above).
      // Dead players never reach here (drawPlayers skips them) and a
      // dropped/planted bomb leaves every inventory, so the badge clears
      // itself; drawBomb owns the world bomb.
      if (stateIndex) {
        const inv = slotStateAt(stateIndex, slot, st.frame).inventory;
        if (Array.isArray(inv) && inv.includes('C4')) badges.push({ x: c.x, y: c.y, r });
      }

      // name label — baseline cy+r+13 (cy+22), dropped ELEV_NAME_DROP
      // (→ cy+27) when THIS slot's elevation mark was drawn (`elev`, the
      // same result that produced the mark above): the 11 px text's top
      // ≈ baseline−11 then sits at ≈ cy+16, ~1.5 px clear of the ⊥ bar's
      // bottom (cy+14.5). No indicator → the label stays at cy+22.
      const name = slotNames[slot] || `#${slot}`;
      ctx.font = '11px "Noto Sans", sans-serif';
      ctx.textAlign = 'center';
      if (!hvMode) {
        ctx.shadowColor = 'rgba(0,0,0,0.9)';
        ctx.shadowBlur = SHADOW_BLUR;
      }
      ctx.fillStyle = '#d7dde8';
      // High vis: the glyph outline replaces the shadow halo (hvText).
      if (hvMode) hvText(name, c.x, c.y + r + 13 + (elev ? ELEV_NAME_DROP : 0));
      else ctx.fillText(name, c.x, c.y + r + 13 + (elev ? ELEV_NAME_DROP : 0));
      ctx.shadowBlur = 0;
    }

    // Second pass — the collected carrier badges (C2): painted after the
    // loop so a C4 badge sits ABOVE every dot, name label and ring of
    // the frame (inside the loop it was covered by any slot drawn after
    // its own). The kit badge is deliberately NOT here — a CT dot with a
    // defuse kit gets no dot indicator (the kit lives on the card).
    for (const b of badges) drawCarrierBadge(b, b.r);
  }

  // --- Stage overlay regions (the ratified region map) ------------------------
  // Every overlay owns ONE region. The independent 8-px anchor literals
  // (HUD_PAD, KILL_FEED_EDGE, the DOM theater-exit's top/left 8, the DOM
  // control group's right/bottom 8, the chat's bottom/left 8) are ONE
  // documented table — no overlay may invent its own edge inset:
  //   top-left      — THEATER-EXIT BUTTON, DOM (Replay.svelte
  //                   .rp-theater-exit): top/left 8 px, rendered only
  //                   while theater mode is on — the stage's only
  //                   control then, never gated by any overlay gate
  //                   (master setOverlaysVisible or per-element
  //                   setOverlayLayers).
  //                   The canvas cannot measure DOM, so drawHUD keeps
  //                   this region clear: TOP_LEFT_RESERVE_PX (the
  //                   button's measured width, see the constant below)
  //                   plus the same 8 px is the score box's LEFT bound —
  //                   a FIXED reservation of the region (the canvas
  //                   measures no DOM either way), sized to this ONE
  //                   occupant: a small icon cell (~36 px, below) that
  //                   exists only while theater mode is on (the region
  //                   is empty otherwise). The control group does not
  //                   reserve a share of cssW: the score box would skew
  //                   rightward whenever the stage narrowed.
  //   top-center    — score + round clock box (drawHUD), HUD_PAD anchors.
  //   top-right     — kill feed (drawKillFeed), KILL_FEED_EDGE anchors —
  //                   the gameplay record: it NEVER ellipsizes, and the
  //                   score box yields to it: the feed's widest row is
  //                   measured FIRST every frame (killFeedLayout) and the
  //                   box lays into [leftBound, feedLeft − SCORE_FEED_GAP].
  //   bottom-left   — in-game chat (drawChat), KILL_FEED_EDGE anchors.
  //                   Follow / loop / skip-freeze / camera / packNote are
  //                   DOM rows of the control group, so snapshots carry
  //                   gameplay only.
  //   bottom-right  — CONTROL GROUP, DOM (Replay.svelte .rp-ctrl-list):
  //                   right/bottom 8 px, max-width 0.28 × stage — at its
  //                   widest its left edge lands at 72% of the stage,
  //                   clear of the chat's 40% cap — one row per
  //                   non-default control state, display-only, while its
  //                   own gate is open (the UI popover's stage-indicator
  //                   flag + rows + active); otherwise intentionally
  //                   empty (the group
  //                   renders no box at all when every row is in its
  //                   default state — documented, no code).
  //   above/below   — DOM chrome (.replay-topbar / .replay-transport),
  //                   unchanged.
  // --- HUD -------------------------------------------------------------------
  // ONE box, a pure function of the engine state + the setHud payload:
  //   top-center   — team score + round clock, CENTERED on the stage
  //                  (x = the centered position clamped into the region
  //                  gap above, HUD_PAD from the top).
  //                  The score line is SCORE-ANCHORED (scoreLineLayout):
  //                  the '‹ct› – ‹t›' segment sits dead-center of the
  //                  box, the longer-name side defines the box's extent
  //                  on its side and the shorter side absorbs the slack
  //                  as padding (names stay adjacent to the score); the
  //                  clock line centers as a block. When the box cannot
  //                  fit the gap, the longer team name(s) are cut with
  //                  an ellipsis (ellipsize over scoreLineWidth's name
  //                  term) — the feed never yields, the score does.
  // setHud payload (view-supplied, plain data): {
  //   score: {ct, t} | null,          // cumulative counted wins at the
  //                                   // playhead (lib/rounds.js scoreThrough)
  //   teamNames: {ct, t},             // the two SIDES' names AT THE
  //                                   // PLAYHEAD — hudFor resolves them
  //                                   // through hudTeamNames (the teams
  //                                   // table is keyed by FINAL side);
  //                                   // an empty name falls back to CT / T
  //   round: {                        // round containing the playhead, or
  //     number, label,                //   null before the first round
  //     startTick, freezeEndTick, endTick, bombSite,
  //     timeLimit                     //   the round_start payload's stored
  //   } | null,                       //   seconds (null/absent → ROUND_TIME_S)
  //   tickRate: number | undefined
  // }
  // Before the first setHud call the renderer draws NO HUD box at all —
  // the other createRenderer callers (node tests, stubs) never supply
  // one.
  let hud = null;

  // CS2 competitive round clock (CS2.md "Competitive round clock"):
  // 115 s of round time (mp_roundtime_defuse 1.92 min) counted from
  // freeze-time end. The clock's budget is the round's STORED timeLimit
  // payload (the round_start row's detail, carried on hud.round); this
  // constant is ONLY the fallback when no payload is loaded — never a
  // value a stored one could contradict. The C4's 40 s belongs to
  // bombEndTick (lib/replay/bomb.js).
  const ROUND_TIME_S = 115;
  const HUD_ICON_PX = 12; // px — an icon's size on an icon+text line
  const HUD_ICON_GAP = 4; // px — icon → text gap on an icon+text line
  // C1 — the score box's gap constraints (region map above): the box
  // yields to BOTH neighbours — the stage's top-left DOM region (the
  // theater-exit button) on the left and the kill feed on the right.
  // TOP_LEFT_RESERVE_PX is that button's MEASURED width: style.css
  // .rp-theater-exit is padding 8+8 px + border 1+1 px + one codicon at
  // font-size 1em (the glyph's advance is exactly 1em — codicon.ttf
  // upem 300, advance 300) = 18 + the root font size = 31/33/35 px
  // across the 13/15/17 px font scale (lib/fontsize.js), so 36 covers
  // the widest. Its old value was 0.28 × cssW — CTRL_GROUP_BUDGET
  // mirroring .rp-ctrl-list's CSS max-width — which dated from
  // 7450c5b, when that control group sat TOP-LEFT; b5d21bf moved the
  // group bottom-right and only the button kept the slot, but the share
  // stayed reserved and skewed the box rightward as the stage narrowed
  // (e.g. the events panel open). The canvas cannot measure DOM, so a
  // fixed constant stays — sized to the occupant, not to the stage.
  // SCORE_FEED_GAP is the 8 px clearance the score box keeps from the
  // feed's LEFT edge (KILL_FEED_EDGE's mirror-image literal, named for
  // the pair it separates).
  const TOP_LEFT_RESERVE_PX = 36; // px — theater-exit button width (region map above)
  const SCORE_FEED_GAP = 8; // px — score box → kill feed clearance
  // Codicon clock for the freeze-time line: the codicon font ships with
  // the app (@vscode/codicons/dist/codicon.css, imported app-wide in
  // main.js) and .codicon-clock:before { content: "\ea82" } — codepoint
  // confirmed in frontend/node_modules/@vscode/codicons/dist/codicon.css
  // line 145. Canvas can only draw the glyph once the font is LOADED,
  // so codiconFont() probes document.fonts.check('16px codicon') and
  // returns null (→ the literal 'freeze 0:10' word) when it cannot.
  const CODICON_CLOCK = '\uea82'; // .codicon-clock glyph
  const CODICON_CLOCK_FONT = '12px codicon'; // draw at the HUD line size

  // codiconFont — the codicon font spec for canvas when the codicon font
  // is loaded, else null (the caller falls back to text). Guards every
  // browser global node's headless test harness lacks: no document, no
  // document.fonts, no FontFaceSet.check.
  function codiconFont() {
    try {
      if (
        typeof document === 'undefined' ||
        !document.fonts ||
        typeof document.fonts.check !== 'function'
      ) {
        return null;
      }
      return document.fonts.check('16px codicon') ? CODICON_CLOCK_FONT : null;
    } catch {
      return null;
    }
  }

  function fmtClock(tick) {
    const sec = Math.max(0, Math.floor(tick / engine.tickRate));
    const m = Math.floor(sec / 60);
    const s2 = sec % 60;
    return `${m}:${String(s2).padStart(2, '0')}`;
  }

  // plantedEndAt — the tick a PLANTED C4's countdown reaches at `tick`,
  // or null when the bomb is not planted: the same plant evidence +
  // bomb.js terminator rule the world layer (drawBomb) and the smart
  // camera already use — never a second bomb rule. INCLUSIVE at the
  // cutoff on purpose: AT the terminator tick the line must still be
  // the C4 countdown reading 0:00 (the blast moment) — the death-X
  // `>=` would drop it a tick early and let the 115 s round clock flash
  // back before detonatedAt takes over.
  function plantedEndAt(tick, tr, roundNumber) {
    for (const l of plants) {
      if (!l || l.round !== roundNumber || !Number.isFinite(l.tick)) continue;
      if (tick < l.tick) continue;
      const end = bombEndTick(l, tr, explodes, defuses, roundRows);
      // An unknown end (no timer in the demo, no terminator) has no countdown.
      if (tick <= end && Number.isFinite(end)) return end;
    }
    return null;
  }

  // detonatedAt — true once a plant of this round has EXPLODED at
  // `tick`: the plant's bombEndTick terminator IS a bomb_explode row
  // (bomb.js owns the terminator rule — its 40 s C4 timer is the
  // fallback for MISSING terminator rows only, never a cap over a
  // present one: the recorded plant → blast interval is 41 s, and a
  // 40 s cap truncated `end` before the explosion so this gate never
  // matched and the 115 s round clock resurrected in the round-over
  // tail — the freeze-clock bug). A defused / round-ended /
  // next-round-start-terminated plant is NOT a detonation and keeps
  // today's behavior — a round_start cutoff can only ever make `end`
  // EARLIER, and the explode-row equality below still gates the flag).
  // Keys off the plant's explode tick — never the round's recorded
  // endTick, which can precede the detonation — so the window between
  // the explosion and the next round's start reads 0:00 instead of the
  // 115 s round clock. Inclusive at `tick === end` like plantedEndAt:
  // the explosion tick itself still counts as the detonation.
  function detonatedAt(tick, tr, roundNumber) {
    for (const l of plants) {
      if (!l || l.round !== roundNumber || !Number.isFinite(l.tick)) continue;
      if (tick < l.tick) continue;
      const end = bombEndTick(l, tr, explodes, defuses, roundRows);
      if (tick <= end) continue; // still ticking — plantedEndAt covers it
      for (const e of explodes) {
        if (e && e.round === l.round && e.tick >= l.tick && e.tick === end) return true;
      }
    }
    return false;
  }

  // roundClockLine — the top-center round clock: the C4 countdown while
  // the bomb is planted (the extracted C4 image leads the line when the
  // icon pipeline has one — 'C4 0:35' text otherwise), else 0:00 once
  // this round's plant has DETONATED and the next round has not started
  // yet (the round is over but its 115 s clock would keep counting down
  // to the next round — there is no countdown left to show), else the
  // freeze-time countdown before freeze end — the codicon CLOCK glyph +
  // time when canvas can use the codicon font, the literal 'freeze …'
  // word otherwise — else the remaining round time (clamped at 0). With
  // no usable freeze end
  // (startTick/freezeEndTick missing) the honest fallback is the time
  // ELAPSED into the round — a countdown we cannot know is never
  // invented. Returns a plain string, or {img, text} / {segs} pairs for
  // the icon/glyph lines.
  function roundClockLine(tick, round, tr) {
    const planted = plantedEndAt(tick, tr, round.number);
    if (planted != null) {
      const text = fmtClock(planted - tick);
      // Same image resolution as drawBombIcon (planted_c4 → the shared
      // C4 image), resolved HERE so hudBox only renders what it is given.
      const img = iconFor('planted_c4') || iconFor('C4');
      return img ? { img, text } : `C4 ${text}`;
    }
    if (detonatedAt(tick, tr, round.number)) return '0:00';
    const fe = round.freezeEndTick;
    if (Number.isFinite(fe) && Number.isFinite(round.startTick) && fe > round.startTick) {
      if (tick < fe) {
        const time = fmtClock(fe - tick);
        // The codicon clock glyph INSTEAD of the word "freeze" when the
        // codicon font is loaded for canvas (codiconFont); hudBox
        // re-measures the glyph so the box centering stays exact. Text
        // fallback keeps today's line character-for-character.
        const font = codiconFont();
        if (font) {
          // gap: the glyph's em alone sits too tight against the digits
          return { segs: [{ text: CODICON_CLOCK, font, gap: HUD_ICON_GAP }, { text: time }] };
        }
        return `freeze ${time}`;
      }
      const budget = Math.round((Number.isFinite(round.timeLimit) ? round.timeLimit : ROUND_TIME_S) * tr);
      return fmtClock(Math.max(0, budget - (tick - fe)));
    }
    return `+${fmtClock(Math.max(0, tick - (round.startTick || 0)))}`;
  }

  function hudBoxHeight(n) {
    return n * HUD_LH + HUD_PAD * 2 - 3;
  }

  // measureHudSeg — one line segment measured in ITS font: a codicon
  // glyph has to be measured in the codicon family so its advance
  // matches what the centered layout actually draws. Restores ctx.font.
  function measureHudSeg(seg) {
    // frameprobe: a count-only tally of the HUD/feed/chat text measures
    // (there is no measure cache here — every call is a real measureText).
    frameProbe.mark('text.measure');
    const prev = ctx.font;
    if (seg.font) ctx.font = seg.font;
    const w = ctx.measureText(seg.text).width;
    ctx.font = prev;
    return w;
  }

  // segWidths — every segment's drawn width (its own font + an optional
  // explicit gap): the ONE measurement measureLine (box width) and hudBox
  // (segment positions) both step by.
  function segWidths(ln) {
    return ln.segs.map((s) => measureHudSeg(s) + (s.gap || 0));
  }

  // measureLine — ONE line's measurement, the single spelling the box
  // width AND hudBox's layout step by: {w} for a plain / icon line,
  // {w, segs} for a {segs} run (the per-segment widths the draw advances
  // `cx` by, so the centered box never re-measures what it already
  // measured). One pass per line per frame: hudBox used to re-measure
  // every centered line — and the score line its segments again — with
  // its own measureText calls after the box width had already measured
  // them.
  function measureLine(ln) {
    if (typeof ln === 'string') return { w: ctx.measureText(ln).width };
    if (ln.segs) {
      const segs = segWidths(ln);
      let w = 0;
      for (const sw of segs) w += sw;
      // The SCORE-ANCHORED line ({segs, scoreAnchor}) measures
      // scoreLineWidth instead of the plain sum: the box has to reach
      // past the LONGER name (see scoreLineWidth), never just hug the
      // block.
      if (ln.scoreAnchor && ln.segs.length === 3) w = scoreLineWidth(segs[0], segs[1], segs[2]);
      return { w, segs };
    }
    // An {img, text} line reserves the icon slot ahead of its text.
    return { w: HUD_ICON_PX + HUD_ICON_GAP + ctx.measureText(ln.text).width };
  }

  // boxWidthOf — the full box width from an ALREADY measured pass
  // (widest line + padding).
  function boxWidthOf(metrics) {
    let w = 0;
    for (const m of metrics) w = Math.max(w, m.w);
    return w + HUD_PAD * 2;
  }

  // hudBox draws one HUD box with its lines (first line amber) at (x, y).
  // A line may be a string, an {img, text} pair drawn as icon + text, or
  // a {segs: [{text, color?, font?, gap?}]} run of colored segments (the
  // score line — a segment without a color takes the line's usual one,
  // `gap` is extra space after the segment, shared by measure + draw).
  // align 'center' centers each line's CONTENT in the box: a plain line
  // centers as a BLOCK, while a {scoreAnchor} line (the score line) lays
  // its segments out around the SCORE segment — scoreLineLayout pins it
  // dead-center of the box so unequal team names pad the shorter side
  // instead of pushing the score off-center; the default 'left' keeps
  // each line's own HUD_PAD inset (every current caller centers; both
  // spellings stay).
  // `metrics` (optional) is the caller's measureLine pass for these
  // lines — pass it whenever the caller already measured (drawHUD's
  // centered box), so a box never measures the same line twice; `w` the
  // caller's box width (defaults to the width of a fresh measure).
  function hudBox(lines, x, y, w, align = 'left', metrics = null) {
    const ms = metrics || lines.map(measureLine);
    const boxW = w != null ? w : boxWidthOf(ms);
    const bh = hudBoxHeight(lines.length);
    ctx.fillStyle = 'rgba(14, 17, 22, 0.78)';
    ctx.strokeStyle = 'rgba(35, 42, 55, 0.9)';
    ctx.lineWidth = 1;
    ctx.beginPath();
    // roundRect is baseline in modern WebKit; fall back for older builds
    if (typeof ctx.roundRect === 'function') {
      ctx.roundRect(x, y, boxW, bh, 6);
      ctx.fill();
      ctx.stroke();
    } else {
      ctx.fillRect(x, y, boxW, bh);
      ctx.strokeRect(x, y, boxW, bh);
    }
    ctx.textAlign = 'left';
    ctx.textBaseline = 'top';
    const baseFont = ctx.font;
    lines.forEach((ln, i) => {
      const y0 = y + HUD_PAD + i * HUD_LH;
      const color = i === 0 ? '#fbac18' : SECONDARY_TEXT;
      ctx.fillStyle = color;
      // content start: the centered box centers every line's measured
      // content (segments then step from here by their own widths); the
      // left box keeps its HUD_PAD inset.
      let cx = x + HUD_PAD;
      if (align === 'center') cx = x + (boxW - ms[i].w) / 2;
      if (typeof ln === 'string') {
        ctx.fillText(ln, cx, y0);
        return;
      }
      if (ln.segs) {
        // score-anchored: absolute positions from the box's center (the
        // score midpoint IS the center); every other segs line keeps the
        // block-centered step from cx.
        let xs = null;
        if (ln.scoreAnchor && ln.segs.length === 3 && align === 'center') {
          const [leftW, scoreW, rightW] = ms[i].segs;
          const lay = scoreLineLayout(leftW, scoreW, rightW, x + boxW / 2);
          xs = [lay.leftX, lay.scoreX, lay.rightX];
        }
        ln.segs.forEach((s, si) => {
          ctx.font = s.font || baseFont;
          ctx.fillStyle = s.color || color;
          const sx = xs ? xs[si] : cx;
          ctx.fillText(s.text, sx, y0);
          if (!xs) {
            // same step the width was measured with (incl. an explicit gap)
            cx += ms[i].segs[si];
          }
        });
        ctx.font = baseFont;
        return;
      }
      // icon + text: the image leads (drawIcon keeps its dark halo so it
      // stays legible on the light theme too), the text follows.
      if (ln.img) drawIcon(ln.img, cx + HUD_ICON_PX / 2, y0 + HUD_LH / 2, HUD_ICON_PX);
      ctx.fillText(ln.text, cx + HUD_ICON_PX + HUD_ICON_GAP, y0);
    });
    ctx.font = baseFont;
    ctx.textBaseline = 'alphabetic';
  }

  // --- deferred draws (the scrub-drag coalescing) ----------------------------
  // requestDraw marks the canvas dirty and schedules ONE rAF draw. Replay's
  // onScrub marks BEFORE the seek, so a drag's whole input burst — each
  // event's synchronous onChange → setHud cascade — costs one draw per
  // display frame instead of one per event. setHud also goes through
  // requestDraw: every engine tick (playing or scrubbing) stores its
  // payload and lands on the shared rAF, so the visible HUD paints at most
  // once per display frame, with the latest state. The engine state itself
  // is still updated per event (seek semantics are untouched: engine.js),
  // and the flush lands on the NEXT frame. The export does not use setHud
  // (its frames go through renderFrame, which paints synchronously).
  // destroy() cancels a pending flush.
  let drawDirty = false;
  let drawRaf = 0;

  function flushDraw() {
    drawRaf = 0;
    drawDirty = false;
    draw();
  }

  function requestDraw() {
    drawDirty = true;
    if (!drawRaf) drawRaf = requestAnimationFrame(flushDraw);
  }

  // setHud(payload): score/round context for the top-center HUD box —
  // additive like the other setters (redraws on set). A null/absent
  // payload clears it: the renderer then draws the playback box (and no
  // kill feed) alone — the state before any view supplied a score line.
  // The paint itself is coalesced: setHud stores the payload and schedules
  // the shared rAF draw (requestDraw), so every engine tick in one display
  // frame costs one HUD paint, and that paint shows the latest state.
  function setHud(payload) {
    hud = payload || null;
    requestDraw();
  }

  // setOverlaysVisible(on): the MASTER overlay gate — pushed by the
  // keep-alive dock rule (collapse → world-only frame, expand → back;
  // boolean `active` in Replay.svelte), never by a single element. While
  // false, draw() skips the whole overlay group (HUD box, kill feed,
  // chat — the DOM control-group rows go with them, gated view-side);
  // the gameplay layers are NEVER gated, and TOP_LEFT_RESERVE_PX stays
  // reserved so the score box's x-position does not jump when the group
  // comes back. BOOLEAN, exactly as before: per-element hiding rides
  // setOverlayLayers BELOW (a boolean `on !== false` contract — callers
  // may keep passing plain booleans). Additive like setHud: payloads
  // keep flowing while hidden (the engine's per-change setHud still
  // stores its payload), so re-enabling repaints the CURRENT state
  // without a re-push. The drawDirty guard mirrors setHud's: the pending
  // frame paints the burst's latest instead of a synchronous draw per
  // event.
  let overlaysVisible = true;
  // paint === false: the caller repaints itself right after (resize() draws
  // once at the new size), so this call skips its own draw — the dock
  // transition paints exactly once instead of once at the stale size.
  function setOverlaysVisible(on, paint = true) {
    overlaysVisible = on !== false;
    if (!paint || drawDirty) return; // the pending frame paints the burst's latest
    draw();
  }

  // Per-layer overlay state — the E3 popover's per-ELEMENT half, UNDER
  // the master gate above (master off ⇒ nothing paints whatever these
  // say). {hud: score box, feed: kill feed, chat} maps the view's
  // {score, feed, chat} flags (Replay's setUiLayer pushes score→hud);
  // the fourth popover element (stage indicators / .rp-ctrl-list) is
  // DOM-only and never reaches the renderer. Defaults ALL ON — the
  // view pushes its current flags beside every master push, exactly like
  // setDropLayers/setHud (a repeat call is additive and harmless).
  // NOTE draw()'s gate still runs killFeedLayout()/chatLayout() even
  // when their layer is hidden: feed.left is the score box's right-hand
  // bound, so hiding the feed must NOT move the score box (the same
  // philosophy as TOP_LEFT_RESERVE_PX's fixed reservation).
  let overlayLayers = { hud: true, feed: true, chat: true };
  function setOverlayLayers(f) {
    if (f) overlayLayers = { ...overlayLayers, ...f }; // spread-merge: one flag, whole triple pushed
    if (drawDirty) return; // the pending frame paints the burst's latest
    draw();
  }

  // setTrails(on): the player-trail layer's toggle. DEFAULT OFF — a fresh
  // renderer draws no trails until the view pushes true (the toolbar's
  // trails switch). Redraws only when the value actually changes.
  let trailsOn = false;
  function setTrails(on) {
    const next = on === true;
    if (next === trailsOn) return;
    trailsOn = next;
    if (drawDirty) return; // the pending frame paints the burst's latest
    draw();
  }

  // ALIVE_GAP — px between the score box and each alive-count flank box.
  // FLANK_R — the flank's corner radius: a count chip, not the 6 px HUD
  // panel (the panel-box readers key on radius 6; the feed/chat on 4).
  const ALIVE_GAP = 4;
  const FLANK_R = 5;
  // line0IsScore — the score line leads `top` only when the payload has a
  // score; the flank counts belong to that line and nothing else.
  function line0IsScore(top) {
    return !!(hud && hud.score) && top.length > 0 && !!top[0].scoreAnchor;
  }
  // hudAliveFlank — the flank boxes' geometry for a box of height bh:
  // {ct, t} the two alive-count strings (CT left, T right), {font} the
  // number's font, {w} one SQUARE box width (= bh, so the group's width
  // is fixed by the score line's height, never by the text). A count is
  // at most two digits: the font is 0.8·bh, so two monospace digits
  // (1.2 em) still fit the square. Counts come from the engine at the
  // playhead (see hudAliveCounts).
  function hudAliveFlank(bh) {
    const counts = hudAliveCounts();
    // The LEFT card column is always team 'a' (the team that finished CT);
    // hudSideOfTeam gives the side it holds now. The left box shows that
    // column's CURRENT side's count and tone; the right box the other.
    const leftSide = hudSideOfTeam(hud.teamSlots, 'a');
    const rightSide = leftSide === 'ct' ? 't' : 'ct';
    const font = `bold ${Math.round(bh * 0.8)}px "Noto Sans Mono", monospace`;
    return {
      leftSide,
      rightSide,
      left: String(counts[leftSide]),
      right: String(counts[rightSide]),
      font,
      w: bh,
    };
  }
  // hudAliveCounts — alive players per side at the playhead. THE rule is
  // the stored block: the last AliveCounts row (analysis stream `alive`)
  // at or before the playhead OF THE CURRENT ROUND answers, so the count
  // follows the derivation's own alive rule (counting deaths and
  // disconnects — analytics aliveRule), never the frame flags. A playhead
  // before the round's first counting kill — or a round the derivation
  // has no rows for — has no stored answer: there the flank keeps the
  // canonical lerpAt + sideAtFrame frame-state read (the same ones
  // drawPlayers uses), which is exactly what was shown before the block
  // existed. An empty block (analysis pending) is always that fallback.
  function hudAliveCounts() {
    const round = hud && hud.round ? hud.round.number : null;
    if (round != null && aliveRows.length > 0) {
      const tick = engine.state.tick;
      // Both sides answer from their own last row at/before the tick —
      // the derivation writes ct and t together at every counted kill
      // tick, so the pair is present together; before the round's first
      // counting kill neither exists and the frame-state read below
      // answers (never a guessed opening count).
      let ctHit = null;
      let tHit = null;
      for (const a of aliveRows) {
        if (a.round !== round || a.tick > tick) continue;
        if (a.side === 'ct' && (!ctHit || a.tick > ctHit.tick)) ctHit = a;
        if (a.side === 't' && (!tHit || a.tick > tHit.tick)) tHit = a;
      }
      if (ctHit && tHit) return { ct: ctHit.alive, t: tHit.alive };
    }
    if (!store || !(store.frames > 0)) return { ct: 0, t: 0 };
    const st = engine.state;
    const entries = [];
    for (let slot = 0; slot < store.slots.length; slot++) {
      if (slotPresence && !slotPresence(slot, st.tick)) continue;
      engine.lerpAt(slot, tmp);
      entries.push({ alive: tmp.alive, side: sideAtFrame(slot, st.frame) });
    }
    return aliveCountsBySide(entries);
  }
  // drawFlankBox — one filled box with its centred count. The ink flips
  // between white and near-black on the fill's luminance so the number
  // reads on every side tone (incl. the colour-blind palette).
  function drawFlankBox(x, y, w, h, fill, text) {
    ctx.fillStyle = fill;
    ctx.strokeStyle = 'rgba(35, 42, 55, 0.9)';
    ctx.lineWidth = 1;
    ctx.beginPath();
    if (typeof ctx.roundRect === 'function') {
      ctx.roundRect(x, y, w, h, FLANK_R);
      ctx.fill();
      ctx.stroke();
    } else {
      ctx.fillRect(x, y, w, h);
      ctx.strokeRect(x, y, w, h);
    }
    ctx.fillStyle = inkOn(fill);
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.fillText(text, x + w / 2, y + h / 2);
  }

  function drawHUD(feed) {
    const st = engine.state;
    const tr = engine.tickRate;
    ctx.font = '12px "Noto Sans Mono", monospace';

    // top-center: team score + round clock, centered on the stage (only
    // once a view supplied the HUD payload — without it there is no
    // score line). The payload's teamNames and score are keyed by the
    // side each team holds at the playhead (hudFor → hudTeamNames), and
    // teamSlots says which side team-a / team-b hold. The score line's
    // LEFT block is team-a (the left card column) and its RIGHT block
    // team-b, whichever side they are on, so the blocks never swap at
    // halftime; the neutral Team 1 / Team 2 is the empty-name fallback
    // (teams.js teamNames), with the score + separator between them in
    // white, SCORE-ANCHORED (scoreAnchor): the score segment sits
    // dead-center of the box and unequal names pad the shorter side, so
    // the score never drifts off the box's center. The clock line keeps
    // the block centering, and carries no round label: the ribbon above
    // the stage owns the round number.
    if (hud) {
      const top = [];
      if (hud.score) {
        const tn = hud.teamNames || {};
        const slots = hud.teamSlots || { ct: 'a', t: 'b' };
        const fallback = teamNames();
        const tone = teamTone();
        // The LEFT block is team 'a' (the left card column) and the RIGHT block team 'b', at every
        // frame, halftime included. Each block's name and score come from the team's current side
        // (hudSideOfTeam); the payload stays keyed by side.
        const leftSide = hudSideOfTeam(slots, 'a');
        const rightSide = hudSideOfTeam(slots, 'b');
        // The hidden-team rule (teams.js teamIdentityRole): while a team is hidden (hud.hiddenFinalSide),
        // the hidden team's name is HIDDEN_TEAM_RED and the shown team's takes the side colour of the
        // side it holds now. Otherwise the team's identity colour.
        const hidden = hud.hiddenFinalSide || '';
        const nameColor = (team) => {
          const role = teamIdentityRole(team === 'a' ? 'ct' : 't', hidden);
          if (role === 'hidden') return HIDDEN_TEAM_RED;
          if (role === 'shown') return sideTone()[hudSideOfTeam(slots, team)];
          return tone[team];
        };
        top.push({
          scoreAnchor: true, // center the SCORE segment, not the block
          segs: [
            { text: tn[leftSide] || fallback.ct, color: nameColor('a') },
            { text: ` ${hud.score[leftSide]} – ${hud.score[rightSide]} `, color: '#ffffff' },
            { text: tn[rightSide] || fallback.t, color: nameColor('b') },
          ],
        });
      }
      if (hud.round) top.push(roundClockLine(st.tick, hud.round, tr));
      if (top.length) {
        // ONE measurement pass for the box: hudBox takes the same
        // metrics for its centering instead of re-measuring each line.
        let ms = top.map(measureLine);
        let w = boxWidthOf(ms);
        // The FLANK boxes (alive counts): one square box either side
        // of the score box, the score line's height. The left box is the
        // LEFT card column's team: its current side's tone and count (see
        // hudAliveFlank); the right box the other side. The score line's
        // own order is untouched.
        // They exist only beside a score line, so they hide with it.
        // Their width (one shared width, so the score box stays centred
        // in a symmetric group) reserves ALIVE_GAP + aliveW on each side
        // of the C1 bounds below: the group never crosses the top-left
        // reserve or the feed's gap.
        const bh = hudBoxHeight(top.length);
        const flank = line0IsScore(top) ? hudAliveFlank(bh) : null;
        const flankInset = flank ? ALIVE_GAP + flank.w : 0;
        // C1 — the box lays into the gap the region map leaves: the
        // top-left DOM region's right bound (TOP_LEFT_RESERVE_PX — the
        // theater-exit button's width) on the left, the kill feed's
        // left edge − SCORE_FEED_GAP on the right. The button's own
        // `left: 8 px` anchor is the SAME 8 px literal as HUD_PAD (the
        // region table's shared anchor), so reserve + pad lands the
        // box's left edge at/after the button's right edge: 36 + 8 = 44
        // ≥ 8 + 35 (the button at the widest font-size setting).
        // `feed` was measured FIRST this frame (killFeedLayout, called
        // by draw() before this); with no feed in scope the stage's own
        // right edge bounds the box.
        const rightBound = (feed ? feed.left : cssW) - SCORE_FEED_GAP - flankInset;
        const leftBound = TOP_LEFT_RESERVE_PX + HUD_PAD + flankInset;
        const line = top[0];
        if (w > rightBound - leftBound && line.scoreAnchor && ms[0].segs) {
          // The gap is too narrow for the line: cut the LONGER team
          // name — scoreLineWidth's name term is 2·max(name) + score —
          // down to the half of the gap the score segment leaves over.
          // Both sides are cut when both exceed it (equal long names),
          // because scoreLineWidth keys off the MAX. The clock line is
          // short enough to shift without a cut; the clamp below keeps
          // its right edge clear regardless.
          const room = (rightBound - leftBound - HUD_PAD * 2 - ms[0].segs[1]) / 2;
          for (const i of [0, 2]) {
            if (ms[0].segs[i] > room) {
              line.segs[i].text = ellipsize(line.segs[i].text, room, (s) => ctx.measureText(s).width);
            }
          }
          ms = top.map(measureLine);
          w = boxWidthOf(ms);
        }
        // The clamp: centered, but never under the top-left DOM region and
        // never over the feed. When the two bounds cross (a feed row
        // wider than the gap) the FEED wins — x then pins the box's
        // RIGHT edge to the bound, which is the invariant the property
        // test pins at every stage width.
        const x = Math.min(Math.max((cssW - w) / 2, leftBound), rightBound - w);
        hudBox(top, x, HUD_PAD, w, 'center', ms);
        if (flank) {
          ctx.font = flank.font;
          drawFlankBox(x - ALIVE_GAP - flank.w, HUD_PAD, flank.w, bh, sideTone()[flank.leftSide], flank.left);
          drawFlankBox(x + w + ALIVE_GAP, HUD_PAD, flank.w, bh, sideTone()[flank.rightSide], flank.right);
          ctx.font = '12px "Noto Sans Mono", monospace';
        }
      }
    }
  }

  // --- Entry boxes (the shared kill-feed / chat surface) ----------------------
  // entryBox — the ONE entry-box painter both dark overlays share: the
  // kill feed and the chat (drawChat) are the SAME surface (dark
  // transparent fill, KILL_FEED_R rounded corners, 1 px hairline border
  // in the caller's color — the killer's / speaker's team color), so
  // the paint lives here once instead of twice. Fill and stroke run on
  // ONE path (roundRect, plain-rect fallback), so they always share the
  // exact outline. Returns nothing; the caller draws its text after.
  function entryBox(x, y, w, h, border) {
    ctx.fillStyle = 'rgba(14,17,22,0.78)';
    ctx.strokeStyle = border;
    ctx.lineWidth = 1;
    ctx.beginPath();
    if (typeof ctx.roundRect === 'function') {
      ctx.roundRect(x, y, w, h, KILL_FEED_R);
    } else {
      ctx.rect(x, y, w, h);
    }
    ctx.fill();
    ctx.stroke();
  }

  // --- Kill feed -------------------------------------------------------------
  // Top-right, canvas-drawn (snapshots capture ONLY
  // the canvas): the kills — and the disconnect lines — of the ROUND
  // CONTAINING the playhead that have
  // already happened — round-scoped AND tick ≤ playhead, so a round
  // change clears the feed and a backwards scrub re-derives it (nothing
  // sticky, nothing remembered). Rows run OLDEST → NEWEST top-anchored on
  // the edge: a fresh kill APPENDS at the BOTTOM and the rows already on
  // screen never move (the room keeps the NEWEST rows that fit — the
  // oldest falls off the top, exactly chatLayout's rule for the chat).
  // One line each, cells left → right:
  //   (blind) attacker (+ assister) (airborne) weapon (noscope)
  //   (through-smoke) (wallbang) (headshot) victim
  // over a dark transparent box (entryBox) outlined in the KILLER's team
  // color (neutral when unknown); names are tinted by their own side AT
  // THE KILL TICK (sideAtFrame — the same rule the death markers use).
  // Three short rows replace the whole line (the disconnect row checked
  // FIRST, then C4, then suicide):
  //   • Disconnect:  the game's disconnect glyph + the LEAVER's name —
  //                 NO killer, assister or victim cell at all (a
  //                 player_disconnect row has no counterpart), outlined
  //                 in the LEAVER's side (mirrors the suicide row — the
  //                 leaver IS this row's attacker; an unresolvable side
  //                 stays neutral, never a guessed color).
  //   • C4 death:   C4 icon + victim — no killer/assister/attacker-side
  //                 flags at all; outlined in T ORANGE (teamColor('t')):
  //                 the bomb always belongs to the T side, this is NOT a
  //                 killer's side (there is none).
  //   • Suicide:    weapon !== 'C4' AND (attacker empty OR attacker ===
  //                 victim) — world/fall ('World'), own utility and plain
  //                 self-kills: (suicide) victim, outlined in the VICTIM's
  //                 side (the killer IS the victim / there is none).
  // The parenthesized indicators are IMAGES from the icon manifest
  // (iconFor('blind_kill') before the killer, iconFor('airborne') after
  // it, then the weapon's glyph, iconFor('noscope'/'throughsmoke'/
  // 'wallbang'/'headshot') after the weapon — internal/mappack/icons.go
  // extracts them from panorama/images/hud/deathnotice/; the C4 row's
  // glyph is the shared 'C4' image, never 'planted_c4' — deliberately
  // not extracted, see its branch; the disconnect row's glyph is
  // iconFor('disconnect'), the equipment-dir symbol — see its branch); a
  // row whose glyph isn't extracted
  // yet draws WITHOUT it — no space reserved, so the other cells never
  // shift (degradation must not move what's on screen).
  // killFeedLayout — the feed's ONE per-frame layout pass: the scope
  // rule (round-scoped, tick ≤ playhead, oldest first, the newest
  // rows that fit kept), every visible row's CELLS (the whole build —
  // colors resolved at the kill tick) and its measured width + left
  // edge at the feed's font. draw() runs it BEFORE drawHUD: the score
  // box's C1 clamp reads `left` (the leftmost edge any row reaches
  // this frame), and drawKillFeed then paints exactly what was measured
  // — one measure pass per row per frame serves both. Returns null on
  // the paint pass's old early-outs (no hud.round / nothing in scope):
  // no feed → no bound, no paint.
  function killFeedLayout() {
    if (!hud || !hud.round || !Number.isFinite(hud.round.number)) return null;
    const st = engine.state;
    const rn = hud.round.number;
    const rows = [];
    for (const k of kills) {
      if (!k || k.round !== rn || !Number.isFinite(k.tick) || k.tick > st.tick) continue;
      rows.push(k);
    }
    // Disconnect rows ride the SAME scope rule (round-scoped, tick ≤
    // playhead) and the SAME room budget as kills — they are feed rows,
    // not world markers, so one leaver line and one kill share the
    // stack. The stable sort keeps the merge order on a tie: a kill and
    // a disconnect at the SAME tick render kill-first (kills are
    // collected first above).
    for (const k of disconnects) {
      if (!k || k.round !== rn || !Number.isFinite(k.tick) || k.tick > st.tick) continue;
      rows.push(k);
    }
    if (!rows.length) return null;
    // oldest first: a new kill appends BELOW the rows already shown
    // (the old newest-first order pushed the whole stack down on every
    // kill), and the budget below drops the oldest — the NEWEST rows stay.
    rows.sort((a, b) => a.tick - b.tick);
    // The row budget: the feed floor (setFeedFloor) decides how many rows fit
    // above the cards; the newest rows are always the ones kept. A budget of 0
    // draws nothing (slice(-0) would keep every row, so it is guarded).
    const floorPx = typeof feedFloor === 'function' ? feedFloor(st.frame, st.tick, cssH) : feedFloor;
    const budget = feedRowBudget(floorPx, cssH);
    const shown = budget > 0 ? rows.slice(-budget) : [];
    // No position store (a caller that never fed data) → no side to
    // resolve: every name/border degrades to the neutral color instead
    // of throwing — sideAtFrame needs the store.
    const nSlots = (store && store.slots && store.slots.length) || 0;

    // Measured at the FEED's font (the paint pass sets the same one),
    // then restored: drawHUD's box measurement must not inherit it.
    const prevFont = ctx.font;
    ctx.font = KILL_FEED_FONT;
    const out = [];
    for (const k of shown) {
      // Side at the kill tick (frame BEFORE the kill — the victim may
      // already be unalived on the kill frame; drawDeaths' reasoning).
      const frame = engine.frameForTick(Math.max(engine.firstTick, k.tick - 1));
      const ks = slotOfSteam.get(String(k.attacker || ''));
      const vs = slotOfSteam.get(String(k.victim || ''));
      const kSide = ks != null && ks < nSlots ? sideAtFrame(ks, frame) : '';
      const vSide = vs != null && vs < nSlots ? sideAtFrame(vs, frame) : '';
      // The row's colours: the team tint while a team is hidden, else the side's teamColor.
      const kColor = (ks != null && ks < nSlots ? tintedColor(ks) : null) ?? teamColor(kSide);
      const vColor = (vs != null && vs < nSlots ? tintedColor(vs) : null) ?? teamColor(vSide);
      const victim = k.victimName || k.victim || '?';
      const img = iconFor(k.weapon); // canonical name → manifest image
      // The indicators: only when the ROW asks for them AND the manifest
      // has them (a pre-re-extraction install lacks the glyphs). A
      // missing image contributes NO cell — not even a gap — so a row
      // without the glyph is pixel-identical to a row that never had the
      // flag (the feed's degradation rule).
      const blindImg = k.attackerBlind ? iconFor('blind_kill') : null;
      const airborneImg = k.attackerInAir ? iconFor('airborne') : null;
      // noscope only on the four scoped snipers (NOSCOPE_WEAPONS — the
      // spec names them; belt and braces against a stray game flag).
      const nsImg =
        k.noscope && NOSCOPE_WEAPONS.has(k.weapon) ? iconFor('noscope') : null;
      const smokeImg = k.throughSmoke ? iconFor('throughsmoke') : null;
      const wbImg = k.wallbang ? iconFor('wallbang') : null;
      const hsImg = k.headshot ? iconFor('headshot') : null;
      // outlineSide: the box's team color — the KILLER's side normally,
      // overridden for the short glyph rows (see the header comment).
      let outlineSide = kSide;
      let outlineColor = kColor;
      let cells;
      if (k.bucket === 'disconnect') {
        // Disconnect: the game's disconnect glyph + the LEAVER's name —
        // NO killer/assister/victim cell (a player_disconnect row has no
        // counterpart), so the row never falls into the suicide or
        // normal branches below (which would render `name → ?`). The
        // side resolution above already resolves the LEAVER (the row's
        // attacker IS the leaver's key — event-shaped reads keep bot
        // names, so a bot's disconnect shows its bot name like any
        // player), so the outline and the name tint both take it;
        // unresolvable → neutral, never a guessed color.
        outlineSide = kSide;
        cells = [];
        const dcImg = iconFor('disconnect');
        if (dcImg) cells.push({ img: dcImg }); // same skip-a-missing-glyph rule
        cells.push({ text: sideTag(kSide, k.attackerName || k.attacker || '?'), fill: kColor });
      } else if (k.weapon === 'C4') {
        // Bomb death: NO killer name, NO assister, NO attacker-side
        // flags. Outlined in T ORANGE — the bomb belongs to the T side
        // (NOT the killer's side: there is none). The row shows the C4
        // WEAPON icon (canonical key 'C4' — never 'planted_c4', which is
        // deliberately not extracted; internal/mappack/icons.go) beside
        // the victim, because that is what CS2's deathnotice binds for a
        // bomb death (CS2.md "Kill-feed indicator glyphs"). The hud
        // 'explosion' blast pip is dropped from this row: its artwork is
        // 48×126 squeezed into a 14 px line → a ~3 px invisible speck
        // that conveys nothing at this geometry (it never made the row
        // read as "C4").
        outlineSide = 't';
        outlineColor = teamColor('t'); // the bomb's T orange: no slot, no tint
        cells = [];
        const c4Img = iconFor('C4');
        if (c4Img) cells.push({ img: c4Img }); // same skip-a-missing-glyph rule
        cells.push({ text: sideTag(vSide, victim), fill: vColor });
      } else if (!k.attacker || k.attacker === k.victim) {
        // Suicide: world/fall (weapon 'World'), own utility, plain
        // self-kills — the killer IS the victim or does not exist, so
        // there is no killer name and the outline takes the VICTIM's
        // side. (C4 above takes precedence.)
        outlineSide = vSide;
        outlineColor = vColor;
        cells = [];
        const suicide = iconFor('suicide');
        if (suicide) cells.push({ img: suicide });
        cells.push({ text: sideTag(vSide, victim), fill: vColor });
      } else {
        const killer = k.attackerName || k.attacker || '?';
        // spec's "killer (+ assister)": the addition FOLLOWS the killer in
        // ONE fillText, so the whole cell keeps the killer-side color.
        const killerCell = k.assisterName ? `${killer} + ${k.assisterName}` : killer;
        cells = [];
        if (blindImg) cells.push({ img: blindImg }); // before the killer's name
        cells.push({ text: sideTag(kSide, killerCell), fill: kColor });
        if (airborneImg) cells.push({ img: airborneImg }); // after the name
        // no image for this weapon — a simple arrow, never an error
        cells.push(img ? { img } : { text: '→', fill: SECONDARY_TEXT });
        if (nsImg) cells.push({ img: nsImg });
        if (smokeImg) cells.push({ img: smokeImg });
        if (wbImg) cells.push({ img: wbImg });
        if (hsImg) cells.push({ img: hsImg }); // after the weapon's flags
        cells.push({ text: sideTag(vSide, victim), fill: vColor });
      }
      // cellWidth — an image cell reserves its ACTUAL painted width
      // (KILL_FEED_ICON · iconAspect + 2: drawIcon paints the body
      // size·aspect wide plus a 1 px halo each side — iconAspect/drawIcon),
      // and a text cell its measured width. The image is then centered in
      // that slot, which is what makes the margin on EACH side exactly
      // KILL_FEED_GAP — the old fixed 14 px slot let wide sprites (AWP,
      // aspect 3.42 → ~48 px) punch through both gaps into the names.
      const cellWidth = (cell) =>
        cell.img ? KILL_FEED_ICON * iconAspect(cell.img) + 2 : ctx.measureText(cell.text).width;
      const widths = cells.map(cellWidth);
      const w =
        KILL_FEED_INSET * 2 +
        widths.reduce((a, b) => a + b, 0) +
        KILL_FEED_GAP * (cells.length - 1);
      out.push({ outlineSide, outlineColor, cells, widths, w, x: cssW - KILL_FEED_EDGE - w });
    }
    ctx.font = prevFont;
    return {
      rows: out,
      // the leftmost edge the feed reaches — drawHUD's right-hand bound
      left: out.reduce((min, r) => Math.min(min, r.x), cssW),
    };
  }

  // drawKillFeed — the PAINT pass over killFeedLayout's measurement
  // (the cells/widths/edges are precomputed there, so this never
  // re-measures): a box + its cells per row, oldest at the top.
  function drawKillFeed(feed) {
    if (!feed) return;
    ctx.font = KILL_FEED_FONT;
    ctx.textAlign = 'left';
    ctx.textBaseline = 'top';
    for (let i = 0; i < feed.rows.length; i++) {
      const { outlineColor, cells, widths, w, x } = feed.rows[i];
      // oldest at the top, entries on the PITCH (box height + gap) so they
      // read as separate lines instead of one touching stack
      const y = KILL_FEED_EDGE + i * KILL_FEED_PITCH;

      // box: the shared dark surface outlined in the row's team color
      entryBox(x, y, w, KILL_FEED_LH, outlineColor);

      let tx = x + KILL_FEED_INSET;
      for (let c = 0; c < cells.length; c++) {
        const cell = cells[c];
        if (cell.img) {
          // centered in the reserved slot: the halo fills [tx, tx+width]
          // exactly, so BOTH gaps come out to KILL_FEED_GAP
          drawIcon(cell.img, tx + widths[c] / 2, y + KILL_FEED_LH / 2, KILL_FEED_ICON);
        } else {
          ctx.fillStyle = cell.fill;
          ctx.fillText(cell.text, tx, y + 4);
        }
        tx += widths[c] + KILL_FEED_GAP;
      }
    }
    ctx.textBaseline = 'alphabetic';
  }

  // --- In-game chat (drawChat — the bottom-left overlay) ----------------------
  // Bottom-left, canvas-drawn exactly like the kill feed (snapshots
  // capture ONLY the canvas): the chat lines of the
  // ROUND CONTAINING the playhead that have already happened —
  // round-scoped AND tick ≤ playhead, the same clearing/scrub rule as
  // drawKillFeed, which is also the "clear chat between rounds" rule
  // (pure tick math: a round change empties the stack, a backwards scrub
  // re-derives it). One entry per message over the feed's dark surface
  // (entryBox — the SHARED painter), outlined in the SPEAKER's team
  // color AT THE MESSAGE TICK (slotOfSteam → sideAtFrame, exactly how
  // the feed resolves the killer; an unresolvable speaker gets the
  // neutral outline — a side is never guessed).

  // chatLayout — the chat's scope + stack geometry, the ONE rule
  // drawChat (painting it) steps by. Rows are sorted chronologically and the
  // room above the chat floor (setChatFloor, chatRowBudget) sets how many are
  // kept, the OLDEST dropped, so the NEWEST message sits at the bottom-left
  // corner (adjacent to the edge) and the stack grows upward on the feed's PITCH. Returns { rows, top } where `top`
  // is the stack's top edge — cssH when nothing is in scope (the empty
  // rows short-circuit drawChat before `top` matters). The bottom-left
  // corner is the CHAT's alone: nothing else reads `top`.
  function chatLayout() {
    if (!hud || !hud.round || !Number.isFinite(hud.round.number)) return { rows: [], top: cssH };
    const st = engine.state;
    const rn = hud.round.number;
    const rows = [];
    for (const c of chats) {
      if (!c || c.round !== rn || !Number.isFinite(c.tick) || c.tick > st.tick) continue;
      rows.push(c);
    }
    rows.sort((a, b) => a.tick - b.tick); // chronological — oldest first
    // The row budget: the chat floor decides how many rows fit above it; the
    // newest rows are kept. A budget of 0 draws nothing (slice(-0) keeps all).
    const ceilPx = typeof chatFloor === 'function' ? chatFloor(st.frame, st.tick, cssH) : chatFloor;
    const budget = chatRowBudget(ceilPx, cssH);
    if (budget <= 0) return { rows: [], top: cssH };
    if (rows.length > budget) rows.splice(0, rows.length - budget); // drop the oldest above
    if (!rows.length) return { rows, top: cssH };
    return {
      rows,
      top: cssH - KILL_FEED_EDGE - KILL_FEED_LH - (rows.length - 1) * KILL_FEED_PITCH,
    };
  }

  function drawChat(chat) {
    const { rows, top } = chat;
    if (!rows.length) return;
    // No position store (a caller that never fed data) → no side to
    // resolve: every name/border degrades to the neutral color instead
    // of throwing — sideAtFrame needs the store (same as the feed).
    const nSlots = (store && store.slots && store.slots.length) || 0;
    const budget = cssW * CHAT_MAX_W;

    ctx.font = KILL_FEED_FONT;
    ctx.textAlign = 'left';
    ctx.textBaseline = 'top';
    for (let i = 0; i < rows.length; i++) {
      const c = rows[i];
      // The speaker's side AT THE MESSAGE TICK — no kill-frame −1 here:
      // nothing dies on a chat line (the feed's −1 exists because the
      // victim may already be unalived on the kill frame).
      const frame = engine.frameForTick(Math.max(engine.firstTick, c.tick));
      const slot = slotOfSteam.get(String(c.steamId || ''));
      const side = slot != null && slot < nSlots ? sideAtFrame(slot, frame) : '';
      const colour = (slot != null && slot < nSlots ? tintedColor(slot) : null) ?? teamColor(side);
      const name = c.name || '?';
      // THE chat display rule on canvas: `name[ tag]: message` — the tag
      // is fmt.chatTag over the row's channel and the ALREADY-resolved
      // live side ('[ALL]' for all chat, the speaker's SIDE '[T]'/'[CT]'
      // for team chat, none when either is unknown — never guessed), so
      // the tag sits in the SAME side color as the name. The name+tag
      // segment measures as ONE head: a long message is cut (with an
      // ellipsis) so one entry never spans more than CHAT_MAX_W of the
      // stage: the stack hugs the corner either way.
      const head = (() => {
        const tag = chatTag(c.channel || '', side);
        return tag ? `${name} ${tag}` : name;
      })();
      // The cut — and both widths — is CACHED per row + stage width
      // (chatFitCache): rows are static per match (setChat) and the head
      // is a pure function of the row + the store's side, so the
      // measureText loop that walks ONE character per measurement runs
      // once per row per width instead of every frame (a long chat used
      // to cost hundreds of measureText calls per frame against a ~27
      // baseline). The head compare is the correctness guard: a changed
      // head (a reloaded position store) recomputes instead of serving
      // a stale cut. A row without an id never joins the cache — no
      // shared key.
      const key = c.id != null ? `${c.id}|${cssW}` : null;
      let fit = key != null ? chatFitCache.get(key) : null;
      if (!fit || fit.head !== head) {
        const headW = ctx.measureText(head).width;
        const msg = c.text == null ? '' : String(c.text);
        // THE cut rule (ellipsize) over the entry's remaining room:
        // whatever CHAT_MAX_W leaves after both insets and the measured
        // name+tag head decides how much of ': '+message survives — one
        // measurement per candidate, exactly as the inline loop cost.
        const body = msg
          ? ellipsize(
              `: ${msg}`,
              budget - KILL_FEED_INSET * 2 - headW,
              (s) => ctx.measureText(s).width,
            )
          : '';
        fit = { head, headW, body, bodyW: ctx.measureText(body).width };
        if (key != null) chatFitCache.set(key, fit);
      }
      const headW = fit.headW;
      const body = fit.body;
      const w = KILL_FEED_INSET * 2 + headW + fit.bodyW;
      const y = top + i * KILL_FEED_PITCH;

      // box: the shared dark surface outlined in the speaker's color
      entryBox(KILL_FEED_EDGE, y, w, KILL_FEED_LH, colour);

      let tx = KILL_FEED_EDGE + KILL_FEED_INSET;
      ctx.fillStyle = colour;
      ctx.fillText(head, tx, y + 4);
      tx += headW;
      if (body) {
        ctx.fillStyle = SECONDARY_TEXT;
        ctx.fillText(body, tx, y + 4);
      }
    }
    ctx.textBaseline = 'alphabetic';
  }

  // drawDoors — every door's LEAF as one midline on its own floor's
  // panel (panelForZ over the door's hinge Z — layers.js), posed by the
  // match timeline at `tick`. A damaged door (doorDamagedAt) strokes
  // yellow; a destroyed one (doorDestroyedAt) is not drawn; both are pure
  // functions of tick. doorYawAt is the occluder's step function
  // (pose at the run's own tick, no interpolation; a tick no run covers
  // — a PVS gap, a demo without doors — reads 0 = the CLOSED LUMP
  // POSE, render_policy.go's unknown default) and doorLeafPoints spins
  // the stored closed-pose hull about the hinge by that delta (Source
  // yaw convention, encounter/doors.go rotateSegment's signs). The
  // posed hull's long-axis midline (doorLeafSegment) is what is drawn;
  // it rotates with the leaf, so the ROTATION is the whole open/closed
  // read — no state colors (owner rule: pose is truth). save/restore
  // keeps the stroke vocabulary out of every layer above.
  function drawDoors(tick) {
    if (!doorDraws.length) return;
    ctx.save();
    ctx.lineCap = 'round';
    ctx.lineWidth = DOOR_LINE_W;
    const pt = { x: 0, y: 0 };
    for (const d of doorDraws) {
      if (doorDestroyedAt(d.gone, tick)) continue; // destroyed: gone until it respawns
      const damaged = doorDamagedAt(d.damaged, tick);
      ctx.strokeStyle = damaged ? DOOR_DAMAGED_LINE : DOOR_LINE;
      // Colorblind mode: the damaged door is dashed (still yellow), so it reads without hue.
      const dashed = cbMode && damaged;
      if (dashed) ctx.setLineDash([5, 3]);
      const seg = doorLeafSegment(doorLeafPoints(d, doorYawAt(d.runs, tick)));
      const panel = panelForZ(d.o[2]);
      const wall = () => {
        ctx.beginPath();
        panelToScreen(panel, seg[0][0], seg[0][1], pt);
        ctx.moveTo(pt.x, pt.y);
        panelToScreen(panel, seg[1][0], seg[1][1], pt);
        ctx.lineTo(pt.x, pt.y);
      };
      hvOutline(wall, DOOR_LINE_W);
      wall();
      ctx.stroke();
      if (dashed) ctx.setLineDash([]);
    }
    ctx.restore();
  }

  // probeStart / probeEnd — the per-section draw timers (frameprobe marks).
  // probeStart returns 0 when the probe is off (no clock read); probeEnd
  // records `name` = now − t0 and returns now, so consecutive sections
  // chain: `t = probeEnd(name, t)`. With the probe off both are no-ops.
  function probeStart() {
    return frameProbe.enabled ? performance.now() : 0;
  }
  function probeEnd(name, t0) {
    if (!(t0 > 0) || !frameProbe.enabled) return 0;
    const t = performance.now();
    frameProbe.mark(name, t - t0);
    return t;
  }

  // draw() paints one frame under the pinned theme when one was given (R4), else reads the
  // document as before. The scope is restored even if a paint throws.
  // holdPaint(fn) — runs fn with synchronous draws deferred, then paints ONCE if any was asked
  // for. A layout transition (the keep-alive flip) calls the setters and resize() in a row; each
  // would paint the whole frame, and each paint at a new size is a radar miss. The held paint
  // shows the same final state.
  let paintHold = 0;
  let paintHeld = false;
  function holdPaint(fn) {
    paintHold++;
    try {
      fn();
    } finally {
      paintHold--;
      if (paintHold === 0 && paintHeld) {
        paintHeld = false;
        draw();
      }
    }
  }

  function draw() {
    if (paintHold > 0) {
      paintHeld = true;
      return false;
    }
    let drew;
    if (!themeSnapshot) drew = paintFrame();
    else {
      const prev = themeScope;
      themeScope = themeSnapshot;
      try {
        drew = paintFrame();
      } finally {
        themeScope = prev;
      }
    }
    // What the paint showed: its tick, and whether its own tiles were all sharp (checked here,
    // at the paint, not before it). A settle resolves only at a sharp paint.
    paintedTick = engine.state.tick;
    paintedSharp = frameSharp();
    if (paintedSharp && paintWaiters.length) for (const fn of paintWaiters.splice(0)) fn(paintedTick);
    return drew;
  }

  // frameSharp — every visible tile of every tile panel, at the camera as it stands, is
  // decoded or has failed for good (its stand-in is what the paint shows).
  function frameSharp() {
    const s = cam.fit * cam.zoom;
    for (const p of panels) {
      if (!p.tiles || !isCurrentSet(p.tiles)) continue;
      const view = tileView(panelTileParams(p, tileRect(p, s)));
      if (view && !viewSharp(p.tiles, view)) return false;
    }
    return true;
  }

  // sharpSnapshot — the canvas as it shows NOW, copied off-screen, with the tick it shows:
  // available when the last paint was sharp and the frame still is (the normal case, at the
  // press). Null otherwise: settleSnapshot waits for the first sharp paint.
  function sharpSnapshot() {
    if (!paintedSharp || !frameSharp()) return null;
    const copy = canvas.ownerDocument.createElement('canvas');
    copy.width = canvas.width;
    copy.height = canvas.height;
    copy.getContext('2d').drawImage(canvas, 0, 0);
    return { canvas: copy, tick: paintedTick };
  }

  // settleSnapshot — resolves to the tick of the first paint whose own tiles are all sharp,
  // checked at that paint. It does not stamp the camera and does not touch playback; the
  // canvas is read in the same turn as the resolution, before the next paint.
  function settleSnapshot() {
    return new Promise((resolve) => {
      paintWaiters.push(resolve);
      requestDraw();
    });
  }

  // stampCamera(now, st) — the frame's camera: the smart ease's one step, the follow
  // re-centre and the follow point. It runs ONCE per frame: paintFrame calls it, unless
  // prepareFrame already stamped this frame (the export waits for the frame's tiles
  // between the two, and the camera must not step twice).
  function stampCamera(now, st) {
    // Smart mode eases toward its fitted target BEFORE the frame renders
    // (an explicit follow overrides it — follow is user intent, smart
    // resumes the moment follow releases).
    const fp = followPoint && st.followSlot == null ? followPoint(st.tick) : null;
    if (camMode === 'smart') {
      if (fp) restSmart(); // the point owns the camera
      else if (st.followSlot == null && store && store.frames > 0) {
        // Under an export clock a draw that is not renderFrame's (a mode switch, a resize, a
        // deferred requestDraw) paints the camera as it stands: the ease steps only per exported
        // frame, so the camera never depends on how many draws ran between frames.
        if (!clocked || syncFrame) stepSmart(now);
      } else restSmart(); // follow owns it / nothing to frame
    }
    // FOLLOW CAMERA — re-centred BEFORE the radar pass, never between the
    // radar and the entity passes: fit() (resize → reproject) teleports
    // the camera to the map centre on ANY size change, so a re-centre
    // that ran after drawRadar painted the radar at that centre and the
    // entities at the followed player — a mismatched frame that NOTHING
    // repaints while PAUSED (the engine's per-frame draw stops and the
    // smart settle loop is disabled while following), which is why one
    // zoom would snap it back (input.js's zoomAt → draw is a second
    // draw whose key reads the follow-recentred camera). With the
    // camera final before ANY layer paints, the radar key, the radar
    // paint and the entities all read ONE camera in one draw — and
    // radarMoving() sees follow motion on the frame it happens instead
    // of one frame late. Design notes cross-referenced here: the
    // last-ALIVE hold rationale lives with the followX/followY/followZ
    // declarations, the cache design (why the key is built before
    // drawRadar) with the radarCache block.
    if (store && store.frames > 0) {
      if (st.followSlot != null) {
        if (st.followSlot !== followFor) {
          followFor = st.followSlot;
          followX = followY = followZ = null;
        }
        engine.lerpAt(st.followSlot, tmp);
        // Hold the last ALIVE position while they are dead (respawn /
        // round transition): lerpAt leaves x/y untouched for dead frames
        // and tmp is shared with drawPlayers, so without this hold the
        // camera would jump to whichever slot drew last.
        if (tmp.alive && Number.isFinite(tmp.x)) {
          followX = tmp.x;
          followY = tmp.y;
          followZ = tmp.z; // their panel — the camera follows the FLOOR too
        }
        if (followX != null) {
          worldToImage(followX, followY, imgPt, followZ);
          cam.cx = imgPt.x;
          cam.cy = imgPt.y;
        }
      } else {
        followFor = -1;
      }
    }
    if (fp) {
      worldToImage(fp.x, fp.y, imgPt, fp.z);
      cam.cx = imgPt.x;
      cam.cy = imgPt.y;
    }
  }

  function paintFrame() {
    if (!cssW || !cssH) return;
    cbMode = readColorblindMode();
    hvMode = readHighVisMode();
    // The probe times on performance.now whatever clock drives the paint (an injected export
    // clock is virtual; subtracting it from performance.now would record nonsense).
    const probeT0 = frameProbe.enabled ? performance.now() : 0;
    const now = clock ? clock() : performance.now();
    const st = engine.state;
    if (!preparedCamera) stampCamera(now, st);
    // RADAR LAYER CACHE: a key match blits the cached raster (the hit
    // branch performs its own full clear in device space as part of the
    // 1:1 blit); any miss runs the exact sequence below — today's
    // clearRect + radar/grid — and, when radar pixels actually drew,
    // snapshots the layer for the next draw. The key is built AFTER the
    // follow re-centre above and BEFORE drawRadar so it reads the same
    // camera/camSeen state drawRadar would paint with.
    const rkey = radarLayerKey();
    // STABLE geometry: this frame's rounded key equals the previous frame's,
    // so the layer has held still for two frames in a row. Only then is it
    // worth copying: a layer whose key changes on the next frame would be
    // a wasted snapshot (every drift frame). Read before drawRadar, and
    // updated on every draw so "previous" is always the prior frame.
    const stable = rkey === radarCache.prevKey;
    radarCache.prevKey = rkey;
    // missMoving: the camera is easing (radarMoving, the same signal the
    // resample policy reads); miss: a settled view changed (or a resize /
    // pack swap). Read before drawRadar, which records camSeen.
    const movingNow = radarMoving();
    let tS = probeStart(); // frameprobe: per-section timers (no-op when off)
    const hitSlot = radarSlotFor(rkey);
    if (hitSlot) {
      frameProbe.mark('radar.hit');
      const tb = probeStart();
      blitRadarCache(hitSlot);
      probeEnd('radar.blit', tb);
    } else {
      frameProbe.mark(movingNow ? 'radar.missMoving' : 'radar.miss');
      ctx.clearRect(0, 0, cssW, cssH);
      if (radarBackdrop) {
        ctx.save();
        ctx.fillStyle = radarBackdrop;
        ctx.fillRect(0, 0, cssW, cssH);
        ctx.restore();
      }
      if (drawRadar()) {
        if (stable) {
          const ts = probeStart();
          snapshotRadarCache(rkey);
          probeEnd('radar.snapshot', ts);
        }
      } else drawGrid();
    }
    tS = probeEnd('draw.radar', tS);
    // Doors — map furniture under every gameplay layer: each leaf at
    // its pose for this tick, drawn OUTSIDE the radar-layer cache (it
    // animates with the playhead, so its pixels must never be captured
    // into the static layer).
    drawDoors(st.tick);
    tS = probeEnd('draw.doors', tS);
    if (store && store.frames > 0) {
      if (trailsOn) drawTrails(st.frame);
      tS = probeEnd('draw.trails', tS);
      drawGrenades(st.tick); // incl. smoke / fire areas
      tS = probeEnd('draw.grenades', tS);
      // Death X UNDER the bomb layer: the dropped/planted C4 icon and
      // its rings must render ABOVE a victim's X (an X overlapping the
      // bomb read as a stray mark on it).
      drawDeaths(st.tick); // the victim's team-color X (spec 28)
      // Drop markers ABOVE the death X (same read as death-X-under-bomb:
      // an item icon over an X reads as the X's stray mark), and drawn
      // BEFORE drawBomb so the C4 markers keep the topmost ground-item
      // slot they've always had over death markers.
      drawDrops(st.tick); // the inferred death drops (opt-in layer)
      drawBomb(st.tick, now);
      tS = probeEnd('draw.misc', tS); // deaths + drops + bomb
      // Bullet tracers UNDER the players, painted WITH the hit-shot
      // tracer: both must read as coming out of the shooter's dot, and
      // a line painted over the dots would cross both faces and their
      // name labels — so the dots paint on top of their endpoints (the
      // tracer moved OUT of drawPlayers with the rework: it is a shot
      // trace from the fire position, not a per-dot stub).
      drawBulletTracers(st.tick);
      drawHitTracers(st.tick);
      drawSoundPulses(st.tick);
      tS = probeEnd('draw.tracers', tS);
      drawPlayers();
      tS = probeEnd('draw.players', tS);
      drawQuestionMarks(st.tick); // over the map and the players, under the HUD
    }
    // Telestration marks: over the map and the players, under the HUD / kill feed / chat. Outside
    // the position-store gate and the master overlay gate: they are map content, drawn with or
    // without position frames. The draft is last, so it sits on top while it is being placed.
    if (annMarks.length || annDraft) {
      drawMarks(ctx, panels, cam, cssW, cssH, annMarks, hvMode);
      if (annDraft) drawMark(ctx, panels, cam, cssW, cssH, annDraft, hvMode, DRAFT_ALPHA);
    }
    // The feed is laid out BEFORE the HUD paints (its leftmost edge is
    // the score box's right-hand bound — drawHUD's C1 clamp) and then
    // painted from exactly that measurement; ONE chatLayout() per frame
    // for the same reason — each scope/geometry computed once instead of
    // once per phase. TWO gates: the MASTER (setOverlaysVisible) skips
    // the whole group (the keep-alive dock rule), then the per-layer
    // flags (setOverlayLayers — the E3 popover's elements) pick WHICH of
    // the three paint. Both layouts still run for a HIDDEN layer
    // whenever the master is on: feed.left is the score box's
    // right-hand bound (hiding the kill feed must not move the score
    // box) and chatLayout is the chat's stack geometry — the same
    // fixed-reservation philosophy as TOP_LEFT_RESERVE_PX. The gameplay
    // layers above are never gated.
    if (overlaysVisible) {
      const feed = killFeedLayout();
      const chat = chatLayout();
      tS = probeEnd('draw.layout', tS);
      if (overlayLayers.hud) drawHUD(feed);
      tS = probeEnd('draw.hud', tS);
      if (overlayLayers.feed && !EXP_NOFEED) drawKillFeed(feed);
      tS = probeEnd('draw.feed', tS);
      if (overlayLayers.chat) drawChat(chat); // in-game chat — the same overlay group as the kill feed
      tS = probeEnd('draw.chat', tS);
    }
    // Arm the settle loop when smart is still short of its target — a
    // paused seek (or a mode switch) has no other redraw driver. draw()
    // is the single arming point and it checks !easeRaf, so the engine's
    // per-frame draws while playing never double up with the loop. An export clock never arms
    // it: its eases come from renderFrame alone (see `clocked`).
    if (!clocked && camMode === 'smart' && st.followSlot == null && smartMoving && !easeRaf && !syncFrame) {
      easeRaf = requestAnimationFrame(easeTick);
    }
    if (postPaint) postPaint(ctx, { frame: st.frame, tick: st.tick, cssW, cssH, dpr });
    // frameprobe — ONE timing read around the whole paint body above:
    // probeT0 (read at entry, probe-gated) is t0, this is t1, and the
    // delta is the synchronous draw-ms (command emit —
    // raster happens after draw() returns). Gated on `enabled` so a
    // disabled probe skips even this timestamp read; recording emits no
    // canvas ops either way. The zero-size early return above draws
    // nothing and is deliberately not sampled.
    if (frameProbe.enabled) frameProbe.recordDraw(performance.now() - probeT0);
    // raster sync-probe — the raster-vs-DOM split (frameprobe.js documents
    // what it measures and why the alternatives are rejected): every
    // rasterEvery-th draw, the FIRST getImageData forces this frame's
    // pending canvas raster to completion (flush + readback) and the
    // SECOND re-reads with nothing pending (the readback-only floor — the
    // probe's own cost), both recorded additively; recordFrame
    // quarantines the ONE frame gap that carries the forced cost so the
    // frame/draw series keep their semantics. Read-only: getImageData
    // emits no canvas ops and changes no context state. Feature-detected:
    // a harness context without it records nothing.
    if (frameProbe.shouldSampleRaster() && typeof ctx.getImageData === 'function') {
      const t0 = performance.now();
      ctx.getImageData(0, 0, 1, 1);
      const t1 = performance.now();
      ctx.getImageData(0, 0, 1, 1);
      frameProbe.recordRaster(t1 - t0, performance.now() - t1);
    }
  }

  // renderFrame(tick): R3 — paint exactly one frame synchronously, with no rAF deferral and no
  // settle-loop arming. An explicit tick first seeks the engine to it (the export owns its own
  // engine). The caller sizes the canvas first (resize()); a zero-size viewport paints nothing.
  // renderFrame(tick, hudPayload?): with a second argument, the HUD payload for
  // this frame is set first (the setHud value, without its own draw). The export
  // passes hudFor(tick) per frame, the view's per-engine-change push; the live
  // view never passes it, so its output is unchanged.
  function renderFrame(tick, hudPayload) {
    if (tick != null && !preparedCamera) engine.seekTick(tick);
    if (arguments.length > 1) hud = hudPayload || null;
    syncFrame = true;
    try {
      draw();
    } finally {
      syncFrame = false;
      preparedCamera = false;
    }
  }

  // prepareFrame(tick): the camera of the NEXT renderFrame, stamped now, with nothing
  // painted. A video export awaits the returned tilesReady (every tile the frame's
  // radar needs is decoded, or failed) before renderFrame(tick) draws the frame, so the
  // frame's camera is known before its tiles are chosen, and the camera steps once.
  // Calls must pair: prepareFrame(tick) then renderFrame(tick).
  function prepareFrame(tick) {
    if (tick != null) engine.seekTick(tick);
    if (cssW && cssH) {
      syncFrame = true;
      try {
        stampCamera(clock ? clock() : performance.now(), engine.state);
      } finally {
        syncFrame = false;
      }
    }
    preparedCamera = true;
    const fresh = refreshTiles();
    return { tilesReady: fresh ? fresh.then(frameTilesReady) : frameTilesReady() };
  }

  // frameTilesReady — resolves once the level every tile panel needs at the camera as it
  // stands is assembled, or has failed for good (exactTilesReady retries a failed tile and
  // draws the next coarser level then). Resolves to { failed }: how many tiles of the frame
  // failed for good, so the export can say its frame has less sharp areas.
  function frameTilesReady() {
    const s = cam.fit * cam.zoom;
    const waits = [];
    for (const p of panels) {
      if (!p.tiles || !isCurrentSet(p.tiles)) continue;
      const view = tileView(panelTileParams(p, tileRect(p, s)));
      if (view) waits.push(exactTilesReady(p.tiles, view));
    }
    return Promise.all(waits).then((counts) => ({ failed: counts.reduce((a, b) => a + b, 0) }));
  }

  return {
    draw,
    holdPaint,
    settleSnapshot,
    sharpSnapshot,
    renderFrame,
    prepareFrame,
    requestDraw,
    resize,
    resizeIfChanged,
    fit,
    setPack,
    setLandmarks,
    setRounds,
    setHud,
    setAnnotations,
    setAnnotationDraft,
    screenToWorld,
    setOverlaysVisible,
    setOverlayLayers,
    setTrails,
    setIcons,
    setVoices,
    setSlotPresence,
    setTeamTint,
    setEnemyRanges,
    setOpponentDead,
    setCameraPresence,
    setSideInsets,
    setFeedFloor,
    setChatFloor,
    setPostPaint,
    setBlinds,
    setChat,
    setBullets,
    setSoundPulseGate,
    setHeBlastReach,
    setPlayerSoundCues,
    setDecoyPlan,
    setGrenadeTracks,
    setFireCells,
    setSmokeVoxels,
    setDoorGeom,
    setDoorRuns,
    setElevation,
    setDropLayers,
    setKitEvidence,
    setBombActions,
    setAliveCounts,
    setStateIndex,
    setSideIndex,
    setData,
    panBy,
    zoomAt,
    setCameraMode,
    setFreeScreenScale,
    setFollowPoint,
    destroy,
    worldToScreen,
    playerPosAt,
    getCam: () => cam,
  };
}
