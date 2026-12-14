// eventlabels.js — THE generic-event labeler (Replay's display text).
//
// A generic event's payload is an untyped JSON blob. Replay reads the stored
// payload (generic.json, the feed's kinds) and derives the row's who and label
// here, at read time: display text belongs to Replay, not to import (AGENTS
// "Where does a value live?"). The rules are the ones the import used to apply
// (the Go labeler it replaced, library/eventlabels.go): payload shapes vary by
// game build, and unparsable payloads degrade to the compact k=v fallback,
// never to an error.
//
// labelGenericEvent(name, payload) → { who, label }
//   who   = the payload's player name when it has one ("" otherwise);
//   label = a one-line detail for the known categories (server_cvar,
//           player_team) and the compact k=v rendering for everything else.
// Pure — unit-tested by src/lib/replay/eventlabels.test.js.

const WHO_KEYS = ['name', 'playername', 'player'];

// parsePayloadObject parses a payload into a plain object; anything that is not
// a JSON object reads as {} (labels degrade to "", never throw).
function parsePayloadObject(payload) {
  try {
    const m = JSON.parse(String(payload ?? ''));
    return m && typeof m === 'object' && !Array.isArray(m) ? m : {};
  } catch {
    return {};
  }
}

// valueString stringifies one JSON scalar the way the import's labeler did:
// strings as is, null as "", numbers and booleans as text, nested values as
// compact JSON.
function valueString(v) {
  if (typeof v === 'string') return v;
  if (v === null || v === undefined) return '';
  if (typeof v === 'number') return String(v);
  if (typeof v === 'boolean') return v ? 'true' : 'false';
  return JSON.stringify(v);
}

// firstString returns the first present, non-empty string-ish value among keys.
function firstString(m, keys) {
  for (const k of keys) {
    if (Object.prototype.hasOwnProperty.call(m, k)) {
      const s = valueString(m[k]);
      if (s !== '') return s;
    }
  }
  return '';
}

// compact renders every key except the skipped ones as "k=v" pairs, sorted (the
// fallback label). Nested values render as compact JSON.
function compact(m, skip) {
  const keys = Object.keys(m).filter((k) => !skip.includes(k));
  if (keys.length === 0) return '';
  return keys.map((k) => `${k}=${valueString(m[k])}`).sort().join(' ');
}

// convarPairs extracts (name, value) pairs from a server_cvar payload: the
// {"convars":{name:value}} map shape, or the single-pair shapes
// {"cvarname"|"name"|"cvar", "cvarvalue"|"value"}. Map pairs sort by name.
function convarPairs(m) {
  if (m.convars && typeof m.convars === 'object' && !Array.isArray(m.convars)) {
    return Object.keys(m.convars).sort().map((k) => [k, valueString(m.convars[k])]);
  }
  const name = firstString(m, ['cvarname', 'name', 'cvar']);
  if (name === '') return [];
  return [[name, firstString(m, ['cvarvalue', 'value'])]];
}

export function labelGenericEvent(name, payload) {
  const m = parsePayloadObject(payload);
  switch (name) {
    case 'server_cvar': {
      // No player attribution — "name" there is the convar name.
      const pairs = convarPairs(m);
      if (pairs.length > 0) {
        const label = pairs.length === 1
          ? `${pairs[0][0]} = ${pairs[0][1]}`
          : pairs.map(([k, v]) => `${k}=${v}`).join(', ');
        return { who: '', label };
      }
      return { who: '', label: compact(m, WHO_KEYS) };
    }
    case 'player_team': {
      const who = firstString(m, WHO_KEYS);
      const team = firstString(m, ['team', 'newteam']);
      if (team !== '') {
        const old = firstString(m, ['oldteam']);
        return { who, label: old !== '' ? `team ${old} → ${team}` : `team → ${team}` };
      }
      return { who, label: compact(m, WHO_KEYS) };
    }
    default:
      return { who: firstString(m, WHO_KEYS), label: compact(m, WHO_KEYS) };
  }
}
