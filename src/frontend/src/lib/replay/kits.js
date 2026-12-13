// Defuse-kit lookup over the replay analysis stream. The RULE lives in the
// producer (internal/analytics/defusekits.go, DefuseKits: the buytime split,
// the nearest-death claim, the [from, to) windows, the per-player held
// intervals). The producer writes its result into analysis.json `kits`, and
// this module only answers lookups over that block. Replay applies no rule.
//
//   kits = { holds: [[steamId, from, to|null], ...],
//            windows: [[dropId, from, to|null], ...] }
//     holds    a player's [from, to) ticks holding a defuse kit (to null:
//              to the end of the match);
//     windows  the [from, to) ground ticks of each drawable kit death drop,
//              keyed by the drop's event id (to null: to the end).
//
// buildKitEvidence(rows, kits) returns { drops, hasKitAt } or null when there
// is no kits block (the analysis is pending, or the stream predates it). null
// is the unknown answer: the renderer draws no kit marker and the defuse ring
// keeps the 10 s duration, so an unknown is never drawn as a fact.
//
//   drops     Map<dropRow, {from, to}>: the window of every kit drop row, keyed
//             by the row object (the renderer's identity lookup).
//   hasKitAt  (steamId, tick) → true | false | null. null only for a call that
//             cannot answer (no player key, a non-finite tick).

// windowsById reads the windows block as a Map of id → {from, to}; an open end
// (null) is Infinity, the renderer's "until the match ends".
function windowsById(windows) {
  const out = new Map();
  for (const w of windows) {
    if (!Array.isArray(w) || !Number.isFinite(w[0]) || !Number.isFinite(w[1])) continue;
    out.set(w[0], { from: w[1], to: Number.isFinite(w[2]) ? w[2] : Infinity });
  }
  return out;
}

// holdsBySteam reads the holds block as a Map of steamId → [[from, to], ...].
function holdsBySteam(holds) {
  const out = new Map();
  for (const h of holds) {
    if (!Array.isArray(h) || typeof h[0] !== 'string' || !Number.isFinite(h[1])) continue;
    const list = out.get(h[0]) || [];
    list.push([h[1], Number.isFinite(h[2]) ? h[2] : Infinity]);
    out.set(h[0], list);
  }
  return out;
}

// buildKitEvidence — the lookup over one match's kits block (see the header).
// Pure: the same block and rows always give the same answers.
export function buildKitEvidence(rows, kits) {
  if (!kits || !Array.isArray(kits.holds) || !Array.isArray(kits.windows)) return null;
  const windows = windowsById(kits.windows);
  const holds = holdsBySteam(kits.holds);
  const drops = new Map();
  for (const r of rows || []) {
    if (!r || r.kind !== 'weapon_drop') continue;
    const w = windows.get(r.id);
    if (w) drops.set(r, w);
  }
  function hasKitAt(steamId, tick) {
    const sid = steamId == null ? '' : String(steamId);
    if (!sid || !Number.isFinite(tick)) return null;
    for (const [from, to] of holds.get(sid) || []) {
      if (tick >= from && tick < to) return true;
    }
    return false;
  }
  return { drops, hasKitAt };
}
