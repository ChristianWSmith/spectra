// throwfacts.js — pure reads of a grenade_throw row's throw contract (extract writes
// it into events.detail_json; every key is absent when the demo cannot say). Also the
// command that reproduces a throw. No DOM, so node --test imports it raw.

// The utility kind a grenade weapon name pairs as (mirrors models.utilityWeaponKinds).
const UTIL_KIND_OF_WEAPON = {
  'HE Grenade': 'he',
  Flashbang: 'flash',
  'Smoke Grenade': 'smoke',
  Molotov: 'molotov',
  'Incendiary Grenade': 'molotov',
  'Decoy Grenade': 'decoy',
};

export function utilKindOfWeapon(weapon) {
  const w = String(weapon || '');
  return UTIL_KIND_OF_WEAPON[w] || w.toLowerCase();
}

// The join key of a throw row and a utility row: the throw tick, the thrower and the kind.
export function throwKey(tick, thrower, kind) {
  return `${Number(tick) || 0}|${thrower || ''}|${kind || ''}`;
}

const STRENGTHS = new Set(['left', 'middle', 'right']);
const DIRS = new Set(['f', 'fl', 'l', 'bl', 'b', 'br', 'r', 'fr']);

const finite3 = (v) => Array.isArray(v) && v.length >= 3 && v.slice(0, 3).every(Number.isFinite);
const finite2 = (v) => Array.isArray(v) && v.length >= 2 && v.slice(0, 2).every(Number.isFinite);

// parseThrow reads one detail_json into the contract's fields. A field the row does
// not carry (or carries malformed) is null, never a guess.
export function parseThrow(json) {
  if (!json) return null;
  let d;
  try {
    d = JSON.parse(json);
  } catch {
    return null;
  }
  if (!d || typeof d !== 'object') return null;
  return {
    strength: STRENGTHS.has(d.strength) ? d.strength : null,
    crouch: typeof d.crouch === 'boolean' ? d.crouch : null,
    jump: typeof d.jump === 'boolean' ? d.jump : null,
    speed: Number.isFinite(d.speed) ? d.speed : null,
    dir: DIRS.has(d.dir) ? d.dir : null,
    pos: finite3(d.pos) ? [d.pos[0], d.pos[1], d.pos[2]] : null,
    ang: finite2(d.ang) ? [d.ang[0], d.ang[1]] : null,
  };
}

// movementOf classifies the horizontal speed: 0 is still, up to 130 walking, above 130 running.
export function movementOf(speed) {
  if (!Number.isFinite(speed)) return null;
  if (speed === 0) return 'still';
  return speed <= 130 ? 'walking' : 'running';
}

// throwChips lists the chips a throw shows, one per known aspect. The direction chip is
// only for a throw that moves (speed > 0 with a dir).
export function throwChips(t) {
  if (!t) return [];
  const out = [];
  if (t.strength) out.push({ aspect: 'strength', value: t.strength });
  if (typeof t.crouch === 'boolean') out.push({ aspect: 'stance', value: t.crouch ? 'crouching' : 'standing' });
  if (t.jump === true) out.push({ aspect: 'jump', value: 'jumping' });
  const move = movementOf(t.speed);
  if (move) out.push({ aspect: 'movement', value: move });
  if (move && move !== 'still' && t.dir) out.push({ aspect: 'direction', value: t.dir });
  return out;
}

// dirGlyph maps a direction code to its codicon and rotation (degrees, clockwise).
// Codicons have no diagonal arrow, so the diagonals rotate the up arrow.
const DIR_GLYPHS = {
  f: { icon: 'arrow-up', deg: 0 },
  fr: { icon: 'arrow-up', deg: 45 },
  r: { icon: 'arrow-right', deg: 0 },
  br: { icon: 'arrow-up', deg: 135 },
  b: { icon: 'arrow-down', deg: 0 },
  bl: { icon: 'arrow-up', deg: -135 },
  l: { icon: 'arrow-left', deg: 0 },
  fl: { icon: 'arrow-up', deg: -45 },
};

export function dirGlyph(dir) {
  const g = DIR_GLYPHS[dir];
  if (!g) return null;
  return { icon: g.icon, deg: g.deg, transform: g.deg ? `rotate(${g.deg}deg)` : null };
}

// setposCommand is the console pair that puts a player at a throw: the feet origin and
// the view angles, six decimals each. Null when either is missing.
export function setposCommand(pos, ang) {
  if (!finite3(pos) || !finite2(ang)) return null;
  const f = (n) => Number(n).toFixed(6);
  return `setpos_exact ${f(pos[0])} ${f(pos[1])} ${f(pos[2])};setang_exact ${f(ang[0])} ${f(ang[1])} 0.000000`;
}

// throwsByKey maps each grenade throw row (tick, thrower, weapon, detail JSON) by its throwKey; the first
// row of a key wins.
export function throwsByKey(rows) {
  const m = new Map();
  for (const row of rows || []) {
    const key = throwKey(row[0], row[1], utilKindOfWeapon(row[2]));
    if (!m.has(key)) m.set(key, parseThrow(row[3]));
  }
  return m;
}

// The grenade kinds in their display order; an unknown kind sorts after them, by name.
const KIND_ORDER = ['smoke', 'molotov', 'flash', 'he', 'decoy', 'incendiary'];
const kindRank = (k) => (KIND_ORDER.indexOf(k) < 0 ? KIND_ORDER.length : KIND_ORDER.indexOf(k));

// kindMix counts a list of throws by kind: [kind, count] for each kind present, in KIND_ORDER.
export function kindMix(list) {
  const counts = new Map();
  for (const r of list) if (r.kind) counts.set(r.kind, (counts.get(r.kind) || 0) + 1);
  return [...counts.entries()].sort((a, b) => kindRank(a[0]) - kindRank(b[0]) || a[0].localeCompare(b[0]));
}
