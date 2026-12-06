// lib/replay/firecells.js — the inferno CELL stream's read model: the
// sidecar's fires.json (sidecar/fires.go, extracted per frame in
// extract/firecells.go) parsed into the renderer's lookup shape and
// queried per playhead tick. Pure, no fetches, no app state — world.js
// loads the document (fail-soft 404) and the renderer calls cellsAt.
//
// Wire format (the file header of sidecar/fires.go is the statement):
//
//	{"fires":[{"r":<round>,"e":<entityId>,"s":[[tick,cell,x,y,z,burning],…],"o":<fireOutTick>},…]}
//
// fires ordered by (round, entity), samples by (tick, cell), `burning`
// 0/1, coordinates on the 0.1 u grid. The stream is change-compressed:
// a cell's events are its birth and each ignite/death (and any
// position move), so a cell's state at tick T is the last event at or
// before T — cells with no such event are not burning, cells past their
// recorded death simply stop being drawn (that IS the partial
// extinguish the replay finally shows). The optional `o` is the fire's
// FLAME-OUT tick (the frame its last cell died); a document written
// before the field existed carries no key and reads as absence.

// fireCellKey — the Map key of one inferno's cell stream: the stored
// round plus the INFERNO entity id (payload `entityid` of its
// inferno_startburn row — the world stamps it as `fireEntity`).
export function fireCellKey(round, entity) {
  return `${round}:${entity}`;
}

// FIRE_CELL_PITCH — CS2's firegrid nominal cell spacing, WORLD UNITS
// (~48 u, ≤ ~16 burning cells at once: CS2.md's inferno entry, measured
// from the same networked per-cell data this stream records —
// m_firePositions / m_fireXDelta/Y/ZDelta). The wire carries only
// absolute cell positions (extract/firecells.go quantizes at cellGrid
// = 0.1 u purely for change compression), so NO pitch constant exists
// in the recording itself; this is the documented grid spacing of the
// format the recording samples. Cell placement is position-hashed, not
// a strict lattice, so squares at half-pitch extent centred on each
// RECORDED position are the truthful drawn footprint. The renderer
// draws every burning cell as one shared path of these squares
// (filled once — no alpha stacking — with a voxel-grid outline),
// mirroring the smoke's VOX_CELL_U cell draw.
export const FIRE_CELL_PITCH = 48;

// parseFiresDoc — one fires.json document → Map<fireCellKey, cells>
// where each cell is {events: [[tick, x, y, z, burning], …]} in tick
// order. Fail-soft per field, never per document: a malformed fire or
// sample is dropped (unknown stays unknown — no fabricated sample), a
// malformed document (not an object, no `fires` array) yields null
// (absence, same answer as a 404). The document's ordering is trusted
// as written (the writer's determinism contract); events are kept in
// delivery order, which is (tick, cell) order.
export function parseFiresDoc(doc) {
  if (!doc || typeof doc !== 'object' || !Array.isArray(doc.fires)) return null;
  const out = new Map();
  for (const f of doc.fires) {
    if (!f || !Number.isFinite(f.r) || !Number.isFinite(f.e) || !Array.isArray(f.s)) continue;
    const key = fireCellKey(f.r, f.e);
    const cells = out.get(key) || [];
    // group this fire's flat (tick, cell, …) tuples per cell index
    const byCell = new Map();
    for (const s of f.s) {
      if (!Array.isArray(s) || s.length < 6) continue;
      const [tick, cell, x, y, z, b] = s;
      if (!Number.isFinite(tick) || !Number.isFinite(cell) || cell < 0) continue;
      if (!Number.isFinite(x) || !Number.isFinite(y) || !Number.isFinite(z)) continue;
      let ev = byCell.get(cell);
      if (!ev) {
        ev = [];
        byCell.set(cell, ev);
      }
      ev.push([tick, x, y, z, b === 1]);
    }
    // keep the cells in index order (deterministic draw order); a fire
    // whose every sample was malformed is NOT in the map at all (an
    // empty entry would read as "no burning cells" instead of falling
    // back to the fixed-radius circle — absence must stay absence)
    const indexes = [...byCell.keys()].sort((a, b2) => a - b2);
    for (const i of indexes) cells.push({ events: byCell.get(i) });
    if (cells.length) out.set(key, cells);
  }
  return out;
}

// parseFireOuts — the FLAME-OUT stamps of one fires.json document (the
// optional per-fire `o`, sidecar fires.go): Map<fireCellKey, tick>, the
// frame the fire's last cell died (events.InfernoFireOut). Fail-soft
// like parseFiresDoc — a malformed document answers null (absence, the
// same answer as a 404) — but per FIRE it is fail-ABSENT: a fire with no
// finite `o` (every fire of a document written before the field existed)
// is simply not in the map, and absence is the fallback signal the
// renderer's end logic already runs on (never a stamped 0). Independent
// projection of the same document: cells and stamps never constrain
// each other, so a fire's stamp survives a dropped malformed sample.
export function parseFireOuts(doc) {
  if (!doc || typeof doc !== 'object' || !Array.isArray(doc.fires)) return null;
  const out = new Map();
  for (const f of doc.fires) {
    if (!f || !Number.isFinite(f.r) || !Number.isFinite(f.e) || !Array.isArray(f.s)) continue;
    if (!Number.isFinite(f.o)) continue; // absent / malformed → no stamp
    out.set(fireCellKey(f.r, f.e), f.o);
  }
  return out;
}

// cellsAt — the cells of ONE inferno burning at tick T: for each cell,
// the last event at or before T (binary search over its tick-ordered
// events) that says `burning`. A cell with no event at/before T is not
// burning (never drawn before its birth); a cell whose last event is a
// death is not burning (it simply stops drawing — the partial
// extinguish). Returns fresh {x, y, z} objects; [] when the stream has
// nothing for the tick.
export function cellsAt(cells, tick) {
  if (!cells || !cells.length || !Number.isFinite(tick)) return null;
  const out = [];
  for (const cell of cells) {
    const ev = cell.events;
    if (!ev || !ev.length) continue;
    // last event with e[0] <= tick
    let lo = 0;
    let hi = ev.length - 1;
    let found = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (ev[mid][0] <= tick) {
        found = mid;
        lo = mid + 1;
      } else {
        hi = mid - 1;
      }
    }
    if (found < 0) continue;
    const e = ev[found];
    if (e[4]) out.push({ x: e[1], y: e[2], z: e[3] });
  }
  return out;
}
