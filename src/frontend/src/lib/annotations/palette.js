// The six telestration colours, by key. THE one definition: a mark stores its key ('c1'..'c6'),
// never a hex value, so changing a colour here changes every record that uses it.
//
// Chosen to read over the radar's dark backdrop and to stay clear of the team colours:
// T is amber (--t, #ba7f14 dark / #a26429 light), CT is blue (--ct, #4886fe dark / #2d76b6 light),
// and the team A and B colours (--team-a #d5e52a, --team-b #fec0f7) are yellow-green and pale pink.
// No colour here is white or black. High visibility (the outline) is not handled here: outline.js
// adds it at draw time, and it is never stored.

export const PALETTE = Object.freeze({
  c1: '#ff4fa0', // magenta
  c2: '#22e5d5', // aqua
  c3: '#3ee06a', // green
  c4: '#b57bff', // violet
  c5: '#ff5a4e', // red
  c6: '#facc15', // yellow
});

export const COLOR_KEYS = Object.freeze(Object.keys(PALETTE));

// colorFor(key) → the hex value for a palette key, or null for anything else (including a hex value).
export function colorFor(key) {
  return Object.hasOwn(PALETTE, key) ? PALETTE[key] : null;
}
