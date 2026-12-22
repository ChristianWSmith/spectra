// utilitystill.js: the Utility library's Render tab reads one first-person still of a pinned throw
// (GET /api/utility-still/<map>?x=&y=&z=&yaw=&pitch=&crouched=, a 1280x720 PNG). The pin row carries
// pos [x, y, z] (the throw's feet origin) and ang [pitch, yaw] (degrees, pitch positive = looking down),
// but not the thrower's crouch: that is the grenade_throw row's detail_json "crouch" key, read by
// throwLookupSql. The query builders and the row parse are pure; the fetch takes an AbortSignal.
import { parseThrow } from './throwfacts.js';

// The weapon name each utility kind pairs with (the inverse of utilKindOfWeapon; molotov has two).
const WEAPON_OF_KIND = {
  flash: ['Flashbang'],
  smoke: ['Smoke Grenade'],
  he: ['HE Grenade'],
  molotov: ['Molotov', 'Incendiary Grenade'],
  decoy: ['Decoy Grenade'],
};

// stillQuery: the query string for a pin row. Crouched is omitted unless asked for (standing default).
export function stillQuery(pin, { crouched = false } = {}) {
  const pos = pin.pos || [];
  const ang = pin.ang || [];
  const q = new URLSearchParams({
    x: String(pos[0]),
    y: String(pos[1]),
    z: String(pos[2]),
    yaw: String(ang[1]),
    pitch: String(ang[0]),
  });
  if (crouched) q.set('crouched', '1');
  return q.toString();
}

// stillUrl: the route path for a pin row, its map as the path segment.
export function stillUrl(pin, opts) {
  return `/api/utility-still/${encodeURIComponent(pin.map)}?${stillQuery(pin, opts)}`;
}

// throwLookupSql: the grenade_throw row of a pin (match, tick, thrower and the kind's weapon name),
// selecting its detail_json. The ids are coerced to numbers and the thrower's quote is doubled, so
// the text is safe to send as a read.
export function throwLookupSql(pin) {
  const weapons = (WEAPON_OF_KIND[pin.kind] || [pin.kind]).map((w) => `'${String(w).replace(/'/g, "''")}'`).join(', ');
  const thrower = String(pin.thrower).replace(/'/g, "''");
  return (
    'SELECT detail_json FROM events ' +
    `WHERE match_id = ${Number(pin.matchId)} AND kind = 'grenade_throw' AND tick = ${Number(pin.throwTick)} ` +
    `AND attacker = '${thrower}' AND weapon IN (${weapons}) LIMIT 1`
  );
}

// crouchedOf: true when the lookup's first row says the thrower was ducked; false otherwise (standing,
// or no row, or a row that does not carry the key).
export function crouchedOf(res) {
  const json = res && Array.isArray(res.rows) && res.rows[0] ? res.rows[0][0] : null;
  return parseThrow(json)?.crouch === true;
}

// fetchUtilityStill: { url, blob, textured } for a pin row. url is an object URL the caller owns (revoke
// it); blob is the same PNG bytes, kept for the native save (an anchor download is silent in the desktop
// webview). textured is false when the server drew the untextured fallback (no CS2 install). Throws on a
// non-OK status or an abort; an aborted call never creates an object URL.
export async function fetchUtilityStill(pin, signal, opts) {
  const res = await fetch(stillUrl(pin, opts), { signal });
  if (!res.ok) throw new Error(`utility still: HTTP ${res.status}`);
  const blob = await res.blob();
  if (signal && signal.aborted) throw Object.assign(new Error('aborted'), { name: 'AbortError' });
  return {
    url: URL.createObjectURL(blob),
    blob,
    textured: res.headers.get('X-Utility-Still-Textured') !== 'false',
  };
}
