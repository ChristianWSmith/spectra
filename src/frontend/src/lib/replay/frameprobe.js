// frameprobe — the ADDITIVE frame-time measurement probe for the replay
// renderer (instrumentation only: this module never touches the canvas,
// the engine state or the emitted ops — the raster split's readback is
// PERFORMED by renderer.js draw() on this module's instruction,
// read-only — so a session with the probe disabled draws byte-identically
// to one without it).
//
// WHAT IT MEASURES — one session = one page load (`reset()` starts a new
// one without touching the on/off wiring):
//   draw     — the synchronous JS duration of ONE renderer draw() call:
//              the performance.now() delta around the draw body, i.e.
//              canvas COMMAND-EMIT time. Skia raster/compositing happens
//              after draw() returns and is therefore NOT in draw-ms.
//   frame    — rAF-to-rAF gaps from the engine's playback loop
//              (engine.js loop()): real display frame times — draw +
//              raster + Svelte DOM patch + compositor for that frame.
//              Gaps beyond FRAME_GAP_MAX_MS (250 ms — the same
//              tab-switch threshold loop()'s dt clamps) are resume gaps,
//              not frames: they are counted in `gaps`, never recorded.
//   longtask — PerformanceObserver('longtask') durations, feature-
//              detected: unsupported (WebKit support is uncertain) → no
//              observer is installed and the summary says `unsupported`
//              rather than a fake zero. Never throws either way.
//   raster   — the RASTER-vs-DOM split sample: a forced-sync readback of
//              the replay canvas (see RASTER SPLIT below) recorded as two
//              additive series — `flush` (the first getImageData: forces
//              this frame's pending canvas raster to completion, then
//              reads 1 px — an UPPER bound on raster) and `readback` (the
//              second getImageData with nothing pending — the probe's own
//              readback cost, the floor). Best raster estimate = flush −
//              readback; raster ≤ flush either way. Sampled (every
//              rasterEvery-th draw, default 60), and the ONE frame gap
//              that carries a sample's forced cost is quarantined
//              (`raster.quarantined`), never entered into `frames` — so
//              the frame/draw series keep their exact semantics.
//
// RASTER SPLIT — what it answers and why THIS method: the study's
// `frame − draw` residual (~16 ms) mixes canvas raster + Svelte DOM
// patch + compositor + idle; the split says whether the raster path (the
// radar cache) or the DOM is the real lever. The candidates were all
// evaluated and only one is sound in-page here:
//   • PerformanceObserver('paint') — first-paint/first-contentful-paint
//     ONLY: no per-frame paint entries exist. REJECTED.
//   • PerformanceObserver('long-animation-frame') (LoAF) — Chrome-only;
//     the target is WebKitGTK. REJECTED.
//   • timing the engine's rAF callback — still excludes the Svelte DOM
//     flush (a microtask after the callback) and style/layout/paint, so
//     it does not split raster from DOM. REJECTED.
//   • FORCED-SYNC readback (shipped): getImageData on a 2D canvas is
//     specified to complete all pending drawing before returning — on an
//     accelerated canvas it forces a GPU sync+readback, on a software
//     canvas the display-list replay. The delta = raster + readback;
//     pairing it with a no-pending-work readback of the same surface
//     measures the readback component itself (its own cost, so the probe
//     cannot hide behind its overhead). Two honest bounds: raster ≤ flush,
//     and flush − readback is the estimate (if the second read is served
//     from a cache the estimate drifts UP toward flush — still an upper
//     bound, never an over-claim below the truth). It measures the STAGE
//     canvas only — DOM/CSS paint of the overlays is by construction in
//     the residual, which is exactly the split being asked for.
// The probe is one sample per rasterEvery draws (default 60 ≈ 1/s at
// 60 Hz): each sample costs two readbacks (quantified by the readback
// series itself), lands in NO frame/draw series value (the contaminated
// gap is dropped), and can be turned off wholesale with
// `__spectraFrameProbe.rasterEvery = 0` (dense sampling for a short
// session: `= 15`).
//
// READING THE RENDER-PARALLELISM GATE: `frame` p95 vs the 16.7 ms budget,
// and `frame − draw` as the draw-vs-rest split (rest = raster + DOM patch
// + everything else the browser does between two rAF callbacks); with the
// raster series present, `rest − raster(estimate)` isolates the DOM +
// composite + idle remainder.
//
// HOW TO COLLECT NUMBERS (60-second GUI session):
//   1. ACTIVATE THE READOUT: start the app on a route whose query
//      carries `?probe=1` (e.g. #/replay/<id>?probe=1) — the gate is
//      probeEnabled() below (the ROUTER's already-parsed query, never a
//      second parser). The readout is the fixed top-right HUD strip
//      (App.svelte .probe-hud) showing `line()` refreshed once a
//      second — NO devtools needed, which matters because production
//      builds disable the WebKit inspector.
//      • PRODUCTION-BUILD ACTIVATION (no inspector exists to type a
//        hash into) — seed the window's initial hash from the env:
//          SPECTRA_START_HASH='#/?probe=1' ./spectra
//            arm at boot, then navigate normally — or deep-link straight
//            to a match: SPECTRA_START_HASH='#/replay/12?probe=1'
//            ./spectra. ANY #/... hash works — the session will pick
//            either shape (main.go initialURL: the seed must start with
//            "#"; empty/malformed/control bytes fall back to the stock
//            "/", so an unset or bad seed can never change startup).
//          The param rides the HASH query (location.hash → firstRoute),
//          and the LATCH below keeps it across every later navigation.
//          MEASUREMENT-VALIDITY BONUS: the session then runs the
//          PRODUCTION binary — the numbers come from the same minified
//          release JS users run, with no dev-build caveat.
//      • It LATCHES: once a route carries the param the strip stays up
//        for the session (nav.js rebuilds queries on navigation, so a
//        derived-only gate would drop it mid-measurement). Runtime
//        toggle from anywhere: __spectraFrameProbe.showHud = false / true.
//   2. play a replay for ~60 s          — frame samples only arrive while
//      the engine is PLAYING; draw samples also arrive while paused or
//      scrubbing (every draw() funnels through the one probe call site)
//   3. inspector path (devtools builds only): `__spectraFrameProbe.reset()`
//      for a fresh session, then `__spectraFrameProbe.dump()` — logs and
//      returns one line:
//        frame n=3600 p50=16.7 p95=17.0 p99=18.1 max=33.4 | draw n=3600
//        p50=2.1 p95=3.4 p99=5.0 max=12.3 | raster n=60 p50=2.4 p95=3.1
//        p99=3.6 max=4.2 readback p50=0.4 | longtasks n=2 total=140.0ms
//        | gaps=0 | span=60123ms
//      (the `raster` segment appears only once a forced-sync sample has
//      been taken — before that the line is byte-identical to the
//      pre-split format; `summary()` carries both series whole-session.)
//      (`summary()` = the same numbers as an object, `line()` = the
//      string without logging; a series with no samples prints n/a.)
//
// REPORT FILE + SCRIPTED RUN — no human input needed. For an ARMED probe
// (frameProbe.armed, latched by ?probe=1) probereport.js POSTs the report
// (summary, timeline, markEvents, environment) at 10 s and 30 s after play
// start, on exit, on replay close and on beforeunload; the Go sink
// (src/probesink.go) writes <data dir>/probe/latest.json plus a timestamped
// copy and prints the path. From the repo root:
//   make probe-matches                       (recent match ids, read-only)
//   make probe-run MATCH=<id> [SECS=20]      (build, launch, autoplay,
//                                             quit SECS s after play start)
//   then read <dev data dir>/probe/latest.json (make probe-run prints it).
// JANK METRIC — summary().jank: the share of play-timeline frames at or
// above 25 ms after the first 3 s (JANK_AFTER_MS / JANK_MS), with p50/p95.
// DEV EXPERIMENT SWITCHES — `make probe-run MATCH=<id> EXP=a,b` adds
// `&exp=a,b` to the start hash; lib/replay/expflags.js reads it once
// (inert without probe=1). Flags: noshadow, nosmoke, nofire, nofx,
// nodomfx, nocards, nofeed, cardmut (DOM mutations under the side cards,
// counted into `cm.<node>.<attr>` marks). summary().exp lists the active set.
// See AGENTS.md "Commands".

// PERCENTILE BOOKKEEPING — exact over a capped window (no reservoir, no
// buckets): count/min/mean/max are incremental EXACT totals over the
// whole session; p50/p95/p99 are nearest-rank EXACT percentiles over a
// fixed ring of the most recent `cap` samples (default 4096 ≈ 68 s at
// 60 Hz — a 60 s session fits entirely, so every percentile is exact for
// the whole session; only LONGER sessions become "recent-window"
// percentiles, marked `windowed`: no sampling error, the oldest samples
// simply stop counting). Sorting happens only when you read
// (summary()/line()); recording is O(1) with no per-sample allocation.
//
// PLAY-START PHASE BUCKETS — where in a replay session the samples land.
// engine.js play() calls notePlayStart(): the FIRST stamp of the session
// wins. createEngine() calls beginSession(), which clears the buckets and
// the stamp. Each frame and draw sample recorded AFTER the stamp is also
// filed by its time since play start:
//   0-1 = [0, 1 s)   1-3 = [1 s, 3 s)   3-10 = [3 s, 10 s)   10+ = [10 s, …)
// Samples before the stamp (paused scrubbing on open) stay in the
// whole-session series only. summary().phases carries count/p50/p95/max
// per bucket. The line's trailing segment (appended ONLY once some bucket
// holds a sample, so the earlier format is unchanged) reads, e.g.:
//   | ph f95 0-1:45 1-3:30 3-10:18 10+:17 d95 0-1:26 1-3:14 3-10:9 10+:8
// = frame-gap p95 per bucket (f95) and draw-ms p95 per bucket (d95), whole
// ms, `-` for an empty bucket. Read it as: how the chug's frame cost
// falls off over the first seconds of playback.
//
// SUSPECT MARKS — probe.mark(name, ms?) times the replay-open suspects
// (sfx preload / decodes / cue rebuilds, icon preload + setIcons, radar
// cache hit / miss (miss while the camera moves: radar.missMoving) + snapshot +
// the one-time prepared-level build (radar.prep), startEngine, world load, and the per-section
// draw() timers). Per name it keeps: n (calls), after (calls that landed
// AFTER the play start) and max/total of the timed calls. Omitting ms makes
// a count-only tally (shown as `-`). O(1) per call; the first call of a
// name allocates its entry, later calls do not. Marks are PAGE-LOAD scoped
// (reset() clears them; a new replay session does not), so pre-play loads
// are still counted. summary().marks and marksLine() carry them, and the
// HUD's second line shows the marks: `name n/after max total` per entry.
// showMarks = false hides that line. The draw() SECTION timers are the
// `draw.*` marks (radar, doors, trails, grenades, misc = deaths/drops/bomb,
// tracers, players, layout, hud, feed, chat; radar.blit / radar.snapshot
// and icons.tint are nested inside them). The HUD line lists only the TOP 3
// draw sections by total ms, then the other marks; the full set is in
// summary().marks. Sections are chained (each starts where the last ended),
// so unmeasured glue between them is attributed to the next section.
// READING IT: the phase segment says WHEN a frame cost lands (0-1 s vs
// later); the marks say WHICH part of the work it is (highest total wins).
//
// COST / ON-OFF STORY: collection is ALWAYS ON by default — per frame
// that is two performance.now() reads and O(1) ring writes (negligible).
// `__spectraFrameProbe.enabled = false` stops it: the draw call site
// then skips even its extra timestamp read, the record methods return
// before touching the clock, and the longtask observer (installed once
// at module load when the browser supports it) no-ops. The raster split
// samples only every `rasterEvery`-th draw (default 60) — two readbacks
// per sample, its cost quantified by the `readback` series itself — and
// `__spectraFrameProbe.rasterEvery = 0` disables the split entirely
// without touching the rest of the probe.

// TIMELINE — the per-frame record for stall correlation. After the play
// stamp, every rAF tick (recordFrame call) appends one entry:
//   { t, ms, draw, marks[, skip] }
//   t     — ms since play start, at the rAF tick
//   ms    — the raw rAF gap (same value the frame series sees; a resume
//           gap or quarantined frame carries skip: 'gap' | 'quarantined'
//           and is NOT in the frame series)
//   draw  — summed draw() JS ms that ran after this tick and before the
//           next (null = no draw call in that window)
//   marks — the marks that fired since the PREVIOUS tick, as {name, ms}
//           (ms null for a count-only mark): the work that ran in the
//           window that ended at this tick, i.e. what preceded the gap.
// markEvents is the flat log of every mark call after the play stamp:
// {t, name, ms} with t relative to play start. Both are bounded (TIMELINE_CAP,
// MARK_EVENT_CAP): entries past the cap are counted in `dropped`, never
// recorded. Nothing is collected before the play stamp, and a new session
// (beginSession/reset) clears them. Disabled = the record methods return
// before any of this runs.

// The percentile window: 4096 samples ≈ 68 s of 60 Hz frames — a
// 60-second measurement session is fully inside it.
import { expActive } from './expflags.js';

export const FRAME_PROBE_CAP = 4096;
// Resume-gap bound: a rAF gap beyond this is a tab-switch/background
// resume, not a frame (mirrors the dt clamp in engine.js loop()).
export const FRAME_GAP_MAX_MS = 250;
// Default raster-split sampling rate: every 60th draw (~1/s at 60 Hz) —
// 0 disables the split. Runtime-tunable:
//   __spectraFrameProbe.rasterEvery = 0 | 15 | 60 | …
export const RASTER_SAMPLE_EVERY = 60;
// Play-start phase buckets (see the header): upper edges in ms; the last
// bucket is open-ended. Labels are the line's bucket names.
export const PHASE_LABELS = ['0-1', '1-3', '3-10', '10+'];

// JANK — the headline stutter metric: frames at or above JANK_MS, counted
// over the play-timeline entries at or after JANK_AFTER_MS (the first
// seconds carry the play-start cost; the steady state is what the owner
// sees). Computed from the timeline (a skipped tick — quarantined or a
// gap — is not a frame and is left out), so it reads the same numbers the
// timeline carries. `share` is slow/frames (null with no frames).
export const JANK_AFTER_MS = 3000;
export const JANK_MS = 25;

// jankSummary(entries) — pure (tested): { afterMs, thresholdMs, frames,
// slow, share, p50, p95 } over the timeline entries. Nearest-rank p50/p95.
export function jankSummary(entries, afterMs = JANK_AFTER_MS, thresholdMs = JANK_MS) {
  const ms = [];
  let slow = 0;
  for (const e of entries) {
    if (e.skip || !(e.t >= afterMs)) continue;
    ms.push(e.ms);
    if (e.ms >= thresholdMs) slow++;
  }
  const frames = ms.length;
  ms.sort((a, b) => a - b);
  return {
    afterMs,
    thresholdMs,
    frames,
    slow,
    share: frames === 0 ? null : slow / frames,
    p50: frames === 0 ? null : nearestRank(ms, 50),
    p95: frames === 0 ? null : nearestRank(ms, 95),
  };
}
export const PHASE_EDGES_MS = [1000, 3000, 10000];
// Timeline bounds (see the TIMELINE header below): one entry per rAF tick
// after the play stamp, capped — a 60 s session at 60 Hz is ~3600 frames,
// so the cap is the hard memory bound, not a sampling rate. Mark events
// (the timestamped log of every mark call after play start) are capped
// separately; marks fire ~10x per frame in the draw sections.
export const TIMELINE_CAP = 4000;
export const MARK_EVENT_CAP = 8000;
// Marks buffered between two rAF ticks; beyond this a tick's mark list is
// truncated (counted in timeline.markOverflow, never silently lost).
export const PENDING_MARK_CAP = 512;

// phaseBucket(ms) — the bucket index of a time since play start, or -1 for
// a non-finite/negative input (a sample before the stamp is not bucketed).
export function phaseBucket(ms) {
  if (!(ms >= 0)) return -1;
  for (let i = 0; i < PHASE_EDGES_MS.length; i++) {
    if (ms < PHASE_EDGES_MS[i]) return i;
  }
  return PHASE_EDGES_MS.length;
}

// probeEnabled — THE ?probe=1 gate for the on-screen readout: true only
// for the literal value "1" on an ALREADY-PARSED route query (router.js
// parseHash's generic query — this module never parses a URL itself,
// so there is exactly one query parser in the app). App.svelte latches
// its HUD on this at boot and on any later navigation carrying the
// param; without it the strip never renders.
export function probeEnabled(query) {
  return query != null && query.probe === '1';
}

const f1 = (v) => (v == null ? 'n/a' : v.toFixed(1));

// nearest-rank percentile over an ASCENDING array: index ceil(p·n/100) − 1
// (clamped) — exact, no interpolation, no buckets.
function nearestRank(sorted, p) {
  const idx = Math.min(sorted.length - 1, Math.max(0, Math.ceil((p / 100) * sorted.length) - 1));
  return sorted[idx];
}

// createSeries — one measurement series (draw-ms or frame-ms): a fixed
// Float64Array ring of the last `cap` samples plus whole-session
// incremental totals. All state is closure-local (pure, injectable).
function createSeries(cap) {
  const size = Number.isFinite(cap) && cap >= 1 ? Math.floor(cap) : FRAME_PROBE_CAP;
  const ring = new Float64Array(size);
  let count = 0;
  let filled = 0;
  let head = 0; // next write slot; once wrapped it is also the OLDEST sample
  let sum = 0;
  let min = Infinity;
  let max = -Infinity;

  return {
    record(v) {
      count++;
      sum += v;
      if (v < min) min = v;
      if (v > max) max = v;
      ring[head] = v;
      head = (head + 1) % size;
      if (filled < size) filled++;
    },
    clear() {
      count = 0;
      filled = 0;
      head = 0;
      sum = 0;
      min = Infinity;
      max = -Infinity;
    },
    summary() {
      if (count === 0) {
        // No samples → nulls, never a fabricated zero (count says why).
        return {
          count: 0,
          min: null,
          mean: null,
          p50: null,
          p95: null,
          p99: null,
          max: null,
          windowed: false,
        };
      }
      const start = filled === size ? head : 0; // oldest retained sample
      const win = new Array(filled);
      for (let i = 0; i < filled; i++) win[i] = ring[(start + i) % size];
      win.sort((a, b) => a - b);
      return {
        count,
        min,
        mean: sum / count,
        p50: nearestRank(win, 50),
        p95: nearestRank(win, 95),
        p99: nearestRank(win, 99),
        max,
        windowed: count > size,
      };
    },
  };
}

// createFrameProbe — a stats accumulator over an injectable monotonic
// clock (the tests drive `now`; production uses performance.now()).
export function createFrameProbe({
  cap = FRAME_PROBE_CAP,
  gapMaxMs = FRAME_GAP_MAX_MS,
  now = () => performance.now(),
} = {}) {
  const draws = createSeries(cap);
  const frames = createSeries(cap);
  // raster split — two additive series (see the header's RASTER SPLIT):
  // flush = the forced getImageData (pending raster + readback, an upper
  // bound on raster), readback = the no-pending-work readback floor (the
  // probe's own cost). rasterCount drives the 1-in-rasterEvery sampling;
  // lastRasterAt arms the recordFrame quarantine (the gap measured by the
  // NEXT recordFrame is the only one whose window can contain the
  // forced cost); rasterQuarantined counts those dropped gap samples.
  const rasterFlush = createSeries(cap);
  const rasterReadback = createSeries(cap);
  let rasterCount = 0;
  let lastRasterAt = null;
  let rasterQuarantined = 0;
  let gaps = 0; // rejected frame samples (resume gaps / invalid values)
  let longTaskCount = 0;
  let longTaskTotalMs = 0;
  let firstAt = null; // clock stamp of the first recorded sample
  let lastAt = null; // …and of the latest — span = last − first
  // play-start phase buckets: one frame + one draw series per PHASE_LABELS
  // bucket; playStartAt is the session's first play stamp (null = none yet).
  const phaseFrames = PHASE_LABELS.map(() => createSeries(cap));
  const phaseDraws = PHASE_LABELS.map(() => createSeries(cap));
  let playStartAt = null;
  // suspect marks: name → { n, after, timed, max, total }. Entries are
  // created on a name's first call only.
  const marks = new Map();
  // timeline state (see TIMELINE above). pendName/pendMs are the marks
  // buffered since the last rAF tick (parallel arrays, reused: no
  // per-mark allocation); lastEntry is the entry draw() ms attach to.
  const timeline = [];
  let timelineDropped = 0;
  let lastEntry = null;
  const pendName = [];
  const pendMs = [];
  let pendOverflow = 0;
  const markEvents = [];
  let markEventsDropped = 0;

  const touch = (t) => {
    if (firstAt == null) firstAt = t;
    lastAt = t;
  };

  // markRows — the marks as plain rows, in insertion order (max/total are
  // null for a count-only mark, never a fabricated zero).
  const markRows = () => {
    const rows = [];
    for (const [name, m] of marks) {
      rows.push({
        name,
        n: m.n,
        after: m.after,
        timed: m.timed,
        max: m.timed ? m.max : null,
        total: m.timed ? m.total : null,
      });
    }
    return rows;
  };

  // phaseOf(t) — the bucket index for a sample stamped at clock t, or -1.
  const phaseOf = (t) => (playStartAt == null ? -1 : phaseBucket(t - playStartAt));
  const clearPhases = () => {
    for (const s of phaseFrames) s.clear();
    for (const s of phaseDraws) s.clear();
    playStartAt = null;
    // The timeline is relative to the play stamp, so it clears with it.
    timeline.length = 0;
    timelineDropped = 0;
    lastEntry = null;
    pendName.length = 0;
    pendMs.length = 0;
    pendOverflow = 0;
    markEvents.length = 0;
    markEventsDropped = 0;
  };

  // timelinePush(t, ms, skip) — one rAF tick → one timeline entry (caller
  // has checked the probe is enabled). Before the play stamp: nothing.
  const timelinePush = (t, ms, skip) => {
    if (playStartAt == null || !(t >= playStartAt)) return;
    const entry = { t: t - playStartAt, ms, draw: null, marks: [] };
    if (skip) entry.skip = skip;
    for (let i = 0; i < pendName.length; i++) {
      entry.marks.push({ name: pendName[i], ms: pendMs[i] });
    }
    pendName.length = 0;
    pendMs.length = 0;
    if (timeline.length >= TIMELINE_CAP) {
      timelineDropped++;
      lastEntry = null; // draw ms after a dropped tick have no entry
      return;
    }
    timeline.push(entry);
    lastEntry = entry;
  };

  const probe = {
    // ALWAYS ON by default (see the header); console: `__spectraFrameProbe.enabled = false`
    enabled: true,
    // The on-screen HUD's runtime toggle (App.svelte's 1 s tick reads
    // it): false hides the ?probe=1 strip without touching collection.
    showHud: true,
    // The HUD's second line (the suspect marks, marksLine()). Default ON
    // whenever the strip itself is up (?probe=1); false hides only this line.
    showMarks: true,
    // The ?probe=1 latch (App.svelte sets it): the report sink
    // (probereport.js) sends only when armed. Default false = no reports.
    armed: false,
    // Raster-split sampling rate: every rasterEvery-th draw is followed
    // by the forced-sync readback pair (renderer.js draw()). Default
    // RASTER_SAMPLE_EVERY (60 ≈ 1/s at 60 Hz); 0 disables the split
    // without touching anything else. Console: `__spectraFrameProbe.rasterEvery = 15`.
    rasterEvery: RASTER_SAMPLE_EVERY,
    // Set by installLongTaskTally when the browser supports
    // PerformanceObserver('longtask'); null = the tally measures nothing.
    longTaskObserver: null,

    // draw-ms: one call per renderer draw(). NaN/negative (impossible
    // with a monotonic clock) is dropped rather than poisoning the sums.
    recordDraw(ms) {
      if (!probe.enabled || !(ms >= 0)) return;
      const t = now();
      touch(t);
      draws.record(ms);
      const b = phaseOf(t);
      if (b >= 0) phaseDraws[b].record(ms);
      if (lastEntry !== null) lastEntry.draw = (lastEntry.draw ?? 0) + ms;
    },

    // notePlayStart() — called by engine play(). Only the session's FIRST
    // stamp counts; later plays (pause/resume) leave it alone.
    notePlayStart() {
      if (!probe.enabled || playStartAt != null) return;
      playStartAt = now();
    },

    // beginSession() — called by createEngine(): a new replay session. Clears
    // the phase buckets and the play stamp (marks are page-scoped; see the
    // header).
    beginSession() {
      try {
        clearPhases();
      } catch {
        // never throw from instrumentation
      }
    },

    // mark(name, ms?) — one suspect-timer sample. ms omitted = count-only.
    // Never throws; disabled = returns before the clock read.
    mark(name, ms) {
      try {
        if (!probe.enabled || typeof name !== 'string') return;
        const t = now();
        let m = marks.get(name);
        if (m === undefined) {
          m = { n: 0, after: 0, timed: false, max: 0, total: 0 };
          marks.set(name, m);
        }
        m.n++;
        const after = playStartAt != null && t >= playStartAt;
        if (after) m.after++;
        const timed = typeof ms === 'number' && ms >= 0;
        if (timed) {
          m.timed = true;
          m.total += ms;
          if (ms > m.max) m.max = ms;
        }
        if (after) {
          const v = timed ? ms : null;
          if (pendName.length < PENDING_MARK_CAP) {
            pendName.push(name);
            pendMs.push(v);
          } else {
            pendOverflow++;
          }
          if (markEvents.length < MARK_EVENT_CAP) {
            markEvents.push({ t: t - playStartAt, name, ms: v });
          } else {
            markEventsDropped++;
          }
        }
      } catch {
        // never throw from instrumentation
      }
    },

    // shouldSampleRaster — the draw-site gate for the raster split: true
    // on every rasterEvery-th ENABLED draw (a disabled probe doesn't
    // consume the schedule, so disabling/re-enabling resumes it). The
    // caller performs the readback pair and hands it to recordRaster.
    shouldSampleRaster() {
      if (!probe.enabled || !(probe.rasterEvery >= 1)) return false;
      rasterCount++;
      return rasterCount % probe.rasterEvery === 0;
    },

    // recordRaster(flushMs, readbackMs) — one forced-sync sample (see the
    // header): flush = the getImageData that completed pending drawing
    // (raster + readback), readback = the immediate re-read with nothing
    // pending (the probe's own cost). Arms the frame-gap quarantine.
    recordRaster(flushMs, readbackMs) {
      if (!probe.enabled || !(flushMs >= 0) || !(readbackMs >= 0)) return;
      const t = now();
      touch(t);
      rasterFlush.record(flushMs);
      rasterReadback.record(readbackMs);
      lastRasterAt = t;
    },

    // frame-ms: one call per engine playback rAF. Anything outside
    // [0, gapMaxMs] is not a frame — counted as a gap, not recorded.
    recordFrame(ms) {
      if (!probe.enabled) return;
      const invalid = !(ms >= 0) || ms > gapMaxMs;
      // timeline: every tick is an entry (see TIMELINE above); the skip tag
      // says why a tick is absent from the frame series.
      // Raster quarantine: this gap measures [now − ms, now] — the ONLY
      // window that can contain a sampled forced-flush (the probe runs
      // synchronously between two rAFs). A gap starting AFTER the sample
      // (play() reset lastT on a resume) contains none of its cost and
      // records normally; an invalid/resume gap still lands in `gaps`
      // (excluded from the series either way).
      if (lastRasterAt != null) {
        const t = now();
        const carries = lastRasterAt >= t - ms && lastRasterAt <= t;
        lastRasterAt = null;
        if (carries && !invalid) {
          rasterQuarantined++;
          if (playStartAt != null) timelinePush(t, ms, 'quarantined');
          return;
        }
      }
      if (invalid) {
        gaps++;
        if (playStartAt != null) timelinePush(now(), ms, 'gap');
        return;
      }
      const t = now();
      touch(t);
      frames.record(ms);
      const b = phaseOf(t);
      if (b >= 0) phaseFrames[b].record(ms);
      timelinePush(t, ms, null);
    },

    recordLongTask(ms) {
      if (!probe.enabled || !(ms >= 0)) return;
      touch(now());
      longTaskCount++;
      longTaskTotalMs += ms;
    },

    // reset() restarts the SAMPLES only: `enabled`, `rasterEvery` and
    // the longtask observer are the probe's wiring and survive a session
    // reset.
    reset() {
      draws.clear();
      frames.clear();
      rasterFlush.clear();
      rasterReadback.clear();
      rasterCount = 0;
      lastRasterAt = null;
      rasterQuarantined = 0;
      gaps = 0;
      longTaskCount = 0;
      longTaskTotalMs = 0;
      firstAt = null;
      lastAt = null;
      clearPhases();
      marks.clear();
    },

    // timelineSnapshot() — the bounded timeline and mark-event log as plain
    // data (copies: the caller may hold them across further samples).
    timelineSnapshot() {
      return {
        cap: TIMELINE_CAP,
        dropped: timelineDropped,
        markOverflow: pendOverflow,
        frames: timeline.slice(),
        markEvents: {
          cap: MARK_EVENT_CAP,
          dropped: markEventsDropped,
          events: markEvents.slice(),
        },
      };
    },

    summarize() {
      return {
        enabled: probe.enabled,
        sessionMs: firstAt == null ? 0 : lastAt - firstAt,
        draws: draws.summary(),
        frames: frames.summary(),
        gaps,
        longtasks: {
          supported: probe.longTaskObserver != null,
          count: longTaskCount,
          totalMs: longTaskTotalMs,
        },
        raster: {
          every: probe.rasterEvery,
          flush: rasterFlush.summary(),
          readback: rasterReadback.summary(),
          quarantined: rasterQuarantined,
        },
        phases: {
          labels: PHASE_LABELS.slice(),
          frame: phaseFrames.map((s) => s.summary()),
          draw: phaseDraws.map((s) => s.summary()),
        },
        marks: markRows(),
        jank: jankSummary(timeline),
        exp: expActive(),
      };
    },

    // marksLine() — the HUD's second line: `marks name n/after max total …`
    // (max/total `-` for a count-only mark). The draw sections (`draw.*`)
    // contribute only their TOP 3 by total ms; the full list is in
    // summary().marks. Then the other marks in insertion order.
    marksLine() {
      const rows = markRows();
      const sec = rows.filter((r) => r.name.startsWith('draw.'));
      sec.sort((a, b) => (b.total ?? 0) - (a.total ?? 0));
      const other = rows.filter((r) => !r.name.startsWith('draw.'));
      const parts = [...sec.slice(0, 3), ...other].map(
        (r) =>
          `${r.name} ${r.n}/${r.after} ${r.timed ? f1(r.max) : '-'} ${r.timed ? f1(r.total) : '-'}`,
      );
      return parts.length === 0 ? 'marks none' : `marks ${parts.join(' | ')}`;
    },

    line() {
      const s = probe.summarize();
      const seg = (name, x) =>
        `${name} n=${x.count} p50=${f1(x.p50)} p95=${f1(x.p95)} p99=${f1(x.p99)} max=${f1(x.max)}` +
        (x.windowed ? ' [windowed]' : '');
      const lt = s.longtasks.supported
        ? `longtasks n=${s.longtasks.count} total=${f1(s.longtasks.totalMs)}ms`
        : 'longtasks unsupported';
      // The raster segment appears only once a sample exists — with no
      // samples the line is byte-identical to the pre-split format (the
      // existing pins). `readback p50=` is the probe's own readback cost
      // beside the flush bound it qualifies.
      const rast =
        s.raster.flush.count > 0
          ? ` | ${seg('raster', s.raster.flush)} readback p50=${f1(s.raster.readback.p50)}`
          : '';
      // The phase segment is appended LAST and only once a bucket holds a
      // sample, so the line stays byte-identical to the earlier format
      // until a play start has been recorded.
      const hasPh =
        s.phases.frame.some((x) => x.count > 0) || s.phases.draw.some((x) => x.count > 0);
      const r0 = (v) => (v == null ? '-' : String(Math.round(v)));
      const ph = hasPh
        ? ' | ph f95 ' +
          PHASE_LABELS.map((lab, i) => `${lab}:${r0(s.phases.frame[i].p95)}`).join(' ') +
          ' d95 ' +
          PHASE_LABELS.map((lab, i) => `${lab}:${r0(s.phases.draw[i].p95)}`).join(' ')
        : '';
      return (
        `${seg('frame', s.frames)} | ${seg('draw', s.draws)}${rast} | ${lt}` +
        ` | gaps=${s.gaps} | span=${Math.round(s.sessionMs)}ms${ph}`
      );
    },

    // The human-facing dump: log the one-liner and hand it back.
    dump() {
      const out = probe.line();
      console.log(out);
      return out;
    },
  };
  return probe;
}

// installLongTaskTally — feature-detected, never throws: the observer is
// created only when the engine reports 'longtask' support (node does
// not, so tests see a plain no-op); an engine that reports support but
// refuses the observe() still lands in the catch and the tally stays
// `unsupported`. The callback no-ops while the probe is disabled.
function installLongTaskTally(probe) {
  try {
    if (typeof PerformanceObserver === 'undefined') return;
    const supported = PerformanceObserver.supportedEntryTypes;
    if (Array.isArray(supported) && !supported.includes('longtask')) return;
    const observer = new PerformanceObserver((list) => {
      for (const entry of list.getEntries()) probe.recordLongTask(entry.duration);
    });
    observer.observe({ entryTypes: ['longtask'] });
    probe.longTaskObserver = observer;
  } catch {
    // Unsupported engine (WebKit among them): the tally reports
    // `unsupported` instead of a misleading 0. Never throw.
  }
}

// THE session singleton — one page load = one probe. Importing this
// module (engine.js, renderer.js and App.svelte's HUD gate all do)
// installs the longtask tally and publishes the ONE console-accessible
// exposure:
//   __spectraFrameProbe.reset() / .dump() / .line() / .summary() /
//   .enabled = false   (stop collecting) /
//   .showHud = false   (hide the ?probe=1 strip; see probeEnabled) /
//   .rasterEvery = 0   (disable the raster split; = 15 samples denser)
export const frameProbe = createFrameProbe();

// probeTimed(name, fn) — run fn and record its synchronous duration as one
// timed mark. Disabled = a plain call (no clock read). Returns fn's value;
// exceptions propagate (the mark is still recorded).
export function probeTimed(name, fn) {
  if (!frameProbe.enabled) return fn();
  const t0 = performance.now();
  try {
    return fn();
  } finally {
    frameProbe.mark(name, performance.now() - t0);
  }
}
installLongTaskTally(frameProbe);
globalThis.__spectraFrameProbe = frameProbe;
