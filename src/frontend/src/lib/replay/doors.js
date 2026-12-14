// lib/replay/doors.js — the pure DOOR half of the replay's world: the
// two side-channel documents → the draw list the renderer paints.
//
//   · geometry  GET /api/doorgeom/<map>    (mappack/doorgeom.go): each
//     door's hinge origin, closed (lump) yaw and leaf footprint as a 2D
//     hull RELATIVE to the hinge — map-static, fetched with the radar
//     pack (preload.js loadPackStage).
//   · timeline  GET /api/sidecar/<id>/doors (sidecar doors.go): the
//     match's run-compressed pose timeline — observed absolute yaws per
//     tick run — fetched with the world side channels (world.js
//     loadDoors). Fail-soft on both sides: a missing document is null
//     and simply means "no timeline"/"no doors", never an error.
//   · state     the analysis stream's `doors` block (analysis.json): each
//     door's DESTROYED and DAMAGED spans, which the producer derives from
//     the raw door facts (doorrule.Derive). Pending analysis has none, and
//     Replay shows no door state then (analysisoverlay.js).
//
// The rules here are the sight-line occluder's, cited at each function
// (encounter/doors.go): identity is classname + origin within 1.0 u
// (DoorOriginTolerance), the POSE is truth — never a state→pose rule —
// and a tick no run covers reads the CLOSED lump pose (render_policy.go's
// PVS-gap default: "not transmitted" is never a pose). The pose lookup is
// encounter's poseAt (exact-tick step function, no interpolation — the
// demo transmits the leaf every frame of a swing).

// DOOR_ORIGIN_TOLERANCE — world units two origins may sit apart and
// still be the same physical door (encounter.DoorOriginTolerance: two
// orders of margin over the demo's cell+float transmission noise, far
// under the closest distinct door pair on any shipped map).
export const DOOR_ORIGIN_TOLERANCE = 1.0;

// parseDoorGeom — the geometry document → the door list, or null when
// there is none (404, malformed, or every entry unusable). A door needs
// a class, a 3-number origin, a finite closed yaw and a hull of ≥3
// 2-number points — anything less cannot be drawn honestly, so the entry
// is DROPPED (never a guessed leaf).
export function parseDoorGeom(doc) {
  const out = [];
  for (const d of (doc && doc.doors) || []) {
    if (!d || typeof d.c !== 'string' || !d.c) continue;
    if (!Array.isArray(d.o) || d.o.length !== 3 || !d.o.every(Number.isFinite)) continue;
    if (!Number.isFinite(d.y)) continue;
    if (!Array.isArray(d.p) || d.p.length < 3) continue;
    const hull = [];
    let ok = true;
    for (const pt of d.p) {
      if (!Array.isArray(pt) || pt.length !== 2 || !pt.every(Number.isFinite)) {
        ok = false;
        break;
      }
      hull.push([pt[0], pt[1]]);
    }
    if (!ok || hull.length < 3) continue;
    out.push({ c: d.c, o: [d.o[0], d.o[1], d.o[2]], y: d.y, p: hull });
  }
  return out.length ? out : null;
}

// parseSpans — a [[s, e], …] interval list → [{s, e}] keeping only finite,
// non-empty pairs; anything else (absent, junk) is none.
function parseSpans(list) {
  const out = [];
  for (const g of Array.isArray(list) ? list : []) {
    if (!Array.isArray(g) || g.length !== 2) continue;
    const [s, e] = g;
    if (![s, e].every(Number.isFinite) || e <= s) continue;
    out.push({ s, e });
  }
  return out;
}

// parseDoorRuns — the timeline document → the track list, or null when
// there is none (404 = a demo without door entities — the common case —
// or a parse before the stream existed). Each track keeps its class,
// origin and runs {s, e, st, y} (start, end, state, ABSOLUTE yaw),
// runs sorted by start tick (defensive: the writer already sorts).
// `st` (the transmitted m_eDoorState) rides along for provenance; the
// POSE (`y`) is what places a leaf. The door state spans are not in this
// document: withDoorSpans attaches them from the analysis stream.
export function parseDoorRuns(doc) {
  const out = [];
  for (const t of (doc && doc.doors) || []) {
    if (!t || typeof t.c !== 'string' || !t.c) continue;
    if (!Array.isArray(t.o) || t.o.length !== 3 || !t.o.every(Number.isFinite)) continue;
    if (!Array.isArray(t.r)) continue;
    const runs = [];
    for (const r of t.r) {
      if (!Array.isArray(r) || r.length !== 4) continue;
      const [s, e, st, y] = r;
      if (![s, e, y].every(Number.isFinite)) continue;
      if (e < s) continue;
      runs.push({ s, e, st, y });
    }
    if (!runs.length) continue;
    runs.sort((a, b) => a.s - b.s);
    out.push({ c: t.c, o: [t.o[0], t.o[1], t.o[2]], runs, gone: [], damaged: [] });
  }
  return out.length ? out : null;
}

// parseDoorSpans — the analysis stream's `doors` rows → the door state list
// [{c, o, gone, damaged}], or [] when there is none (pending, or no door with
// a destroyed or damaged span). Each row is [class, x, y, z, gone, damaged]
// with the span lists as [[start, end], …]; a malformed row is dropped.
export function parseDoorSpans(rows) {
  const out = [];
  for (const r of Array.isArray(rows) ? rows : []) {
    if (!Array.isArray(r) || r.length !== 6) continue;
    const [c, x, y, z, gone, damaged] = r;
    if (typeof c !== 'string' || !c || ![x, y, z].every(Number.isFinite)) continue;
    out.push({ c, o: [x, y, z], gone: parseSpans(gone), damaged: parseSpans(damaged) });
  }
  return out;
}

// withDoorSpans — the pose tracks with each door's destroyed and damaged spans
// attached, by identity: a span row joins the track with the same classname and
// an origin within DOOR_ORIGIN_TOLERANCE (the rule composeDoorDraws matches by).
// A span row with no pose track becomes a track with no runs, so its door still
// draws its state. Returns null when there is neither a track nor a span.
export function withDoorSpans(tracks, spans) {
  const out = Array.isArray(tracks) ? tracks.map((t) => ({ ...t, gone: [...t.gone], damaged: [...t.damaged] })) : [];
  for (const sp of spans || []) {
    if (!sp.gone.length && !sp.damaged.length) continue;
    const hit = out.find((t) => t.c === sp.c && dist3(t.o, sp.o) <= DOOR_ORIGIN_TOLERANCE);
    if (hit) {
      hit.gone.push(...sp.gone);
      hit.damaged.push(...sp.damaged);
    } else {
      out.push({ c: sp.c, o: sp.o, runs: [], gone: sp.gone, damaged: sp.damaged });
    }
  }
  return out.length ? out : null;
}

// composeDoorDraws — geometry + timeline → the draw list: each door
// with its MATCHED runs as yaw deltas from its closed pose and its
// matched destroyed spans. The match is
// the occluder's matchTracks (encounter/doors.go): same classname and an
// origin within DOOR_ORIGIN_TOLERANCE — by identity, never by index
// (the demo recycles entity indices). Several tracks may match one door
// (all runs of the same physical door under recycled ids) and are
// merged; a track matching no door is ignored. runs may be null (no
// timeline yet) — every door then draws at its closed pose.
export function composeDoorDraws(geom, runs) {
  if (!Array.isArray(geom) || !geom.length) return [];
  return geom.map((d) => {
    const matched = [];
    if (Array.isArray(runs)) {
      for (const t of runs) {
        if (t.c !== d.c) continue;
        if (dist3(t.o, d.o) > DOOR_ORIGIN_TOLERANCE) continue;
        for (const r of t.runs) matched.push({ s: r.s, e: r.e, dy: wrapYaw(r.y - d.y) });
      }
      matched.sort((a, b) => (a.s !== b.s ? a.s - b.s : a.e - b.e));
    }
    const gone = [];
    const damaged = [];
    if (Array.isArray(runs)) {
      for (const t of runs) {
        if (t.c !== d.c || dist3(t.o, d.o) > DOOR_ORIGIN_TOLERANCE) continue;
        for (const g of t.gone || []) gone.push(g);
        for (const g of t.damaged || []) damaged.push(g);
      }
    }
    return { c: d.c, o: d.o, y: d.y, p: d.p, runs: matched, gone, damaged };
  });
}

// doorYawAt — the leaf's yaw DELTA from its closed pose at tick, or 0
// when no run covers it. Encounter's poseAt, verbatim in JS: runs are
// exact-tick (the demo transmits the leaf every frame of a swing), so a
// covered tick reads its own sample as a STEP at the run boundary — no
// interpolation, because the pose is truth. A tick between runs (a PVS
// gap: the door left the entity stream) or outside every run falls to 0
// = the closed lump pose — THE default for every unknown.
export function doorYawAt(runs, tick) {
  if (!runs || !runs.length || !Number.isFinite(tick)) return 0;
  let lo = 0;
  let hi = runs.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (runs[mid].s > tick) hi = mid;
    else lo = mid + 1;
  }
  if (lo === 0) return 0;
  const p = runs[lo - 1];
  if (tick > p.e) return 0;
  return p.dy;
}

// doorSpanAt — whether a [s, e) span list covers tick (a pure function of
// the tick, so scrubbing backwards reads the same answer).
function doorSpanAt(spans, tick) {
  if (!spans || !spans.length || !Number.isFinite(tick)) return false;
  return spans.some((g) => tick >= g.s && tick < g.e);
}

// doorDestroyedAt — whether a destroyed span covers tick: a door is gone
// from the world over [s, e) (encounter's destroyedAt, verbatim in JS).
// A destroyed door is not drawn and blocks nothing.
export function doorDestroyedAt(gone, tick) {
  return doorSpanAt(gone, tick);
}

// doorDamagedAt — whether a damaged span covers tick: the door's model is
// not the one it was created with. Drawn yellow; still blocks nothing extra.
export function doorDamagedAt(damaged, tick) {
  return doorSpanAt(damaged, tick);
}

// doorLeafPoints — the door's hull at yaw delta, in WORLD XY: every
// vertex rotated about the hinge origin by delta, Source yaw convention
// (positive turns +X toward +Y — the occluder's rotateSegment, same
// signs). delta 0 returns the stored closed-pose hull (translated).
export function doorLeafPoints(door, delta) {
  const [ox, oy] = door.o;
  if (!delta) return door.p.map(([x, y]) => [ox + x, oy + y]);
  const r = (delta * Math.PI) / 180;
  const c = Math.cos(r);
  const s = Math.sin(r);
  return door.p.map(([x, y]) => [ox + x * c - y * s, oy + x * s + y * c]);
}

// doorLeafSegment — the leaf's MIDLINE as one segment: the hull's
// principal long axis, through the middle of its width. Any hull of 3+
// [x, y] points in ONE frame (closed-pose or posed points in, the same
// frame out) → [[x1, y1], [x2, y2]], ordered by x then y so the ends
// never swap as the leaf turns. The axis is the vertices' principal
// direction (closed-form 2×2 covariance, no iteration), so a rigid
// rotation of the hull rotates the segment rigidly; no axis-aligned box
// of the rotated leaf is used. Its extent is the hull's projection onto
// that axis; its offset is the midpoint of the projection onto the
// normal. A square has no long axis: the x axis is taken, deterministically.
export function doorLeafSegment(hull) {
  const n = hull.length;
  let cx = 0;
  let cy = 0;
  for (const [x, y] of hull) {
    cx += x;
    cy += y;
  }
  cx /= n;
  cy /= n;
  let sxx = 0;
  let syy = 0;
  let sxy = 0;
  for (const [x, y] of hull) {
    const dx = x - cx;
    const dy = y - cy;
    sxx += dx * dx;
    syy += dy * dy;
    sxy += dx * dy;
  }
  const th = 0.5 * Math.atan2(2 * sxy, sxx - syy);
  const ux = Math.cos(th);
  const uy = Math.sin(th);
  const vx = -uy;
  const vy = ux;
  let lo = Infinity;
  let hi = -Infinity;
  let nlo = Infinity;
  let nhi = -Infinity;
  for (const [x, y] of hull) {
    const a = (x - cx) * ux + (y - cy) * uy;
    const b = (x - cx) * vx + (y - cy) * vy;
    lo = Math.min(lo, a);
    hi = Math.max(hi, a);
    nlo = Math.min(nlo, b);
    nhi = Math.max(nhi, b);
  }
  const m = (nlo + nhi) / 2;
  const p1 = [cx + ux * lo + vx * m, cy + uy * lo + vy * m];
  const p2 = [cx + ux * hi + vx * m, cy + uy * hi + vy * m];
  return p2[0] < p1[0] || (p2[0] === p1[0] && p2[1] < p1[1]) ? [p2, p1] : [p1, p2];
}

// wrapYaw — a yaw difference into (-180, 180]: the two ends of one
// rotation, so a door whose closed yaw reads 180 and a demo that
// transmits −180 differ by 0, not 360 (encounter's wrapYaw).
export function wrapYaw(deg) {
  const w = deg % 360;
  if (w > 180) return w - 360;
  if (w <= -180) return w + 360;
  return w;
}

// dist3 — the Euclidean distance between two 3D points.
function dist3(a, b) {
  const dx = a[0] - b[0];
  const dy = a[1] - b[1];
  const dz = a[2] - b[2];
  return Math.sqrt(dx * dx + dy * dy + dz * dz);
}
