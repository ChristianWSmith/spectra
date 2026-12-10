// copyname.js — THE one rule for naming a copy of a saved element (metric,
// component, report template, zone set). The owner's convention:
//
//   profile → profile-copy → profile-copy-2 → profile-copy-3
//
// so a copy never becomes profile-copy-copy: the SOURCE name's own copy
// suffix (`-copy` or `-copy-N`) is detected and stripped before the next
// one is computed, which is what makes the sequence converge instead of
// stacking. The suffix is appended to the name as it stands (no case
// folding — metric names are lowercase and stay valid through it).
//
// `limit` is the element type's name cap in RUNES (0 = no cap): the base
// is what gets truncated, so the suffix always fits inside the cap.
const COPY_SUFFIX = /-copy(?:-(\d+))?$/;

// nextCopyName returns the name a copy of `name` is stored under.
export function nextCopyName(name, limit = 0) {
  const src = String(name ?? '');
  const m = COPY_SUFFIX.exec(src);
  // A name that IS its suffix (or starts with it) has no base left to
  // extend — treat it as an ordinary name rather than minting "-copy-2".
  let base;
  let n;
  if (m && m.index > 0) {
    base = src.slice(0, m.index);
    n = m[1] ? Number(m[1]) + 1 : 2;
  } else {
    base = src;
    n = 1;
  }
  const suffix = n === 1 ? '-copy' : `-copy-${n}`;
  if (limit > 0) {
    const room = limit - [...suffix].length;
    // The cap always leaves room for the suffix in practice (the caps are
    // 60+ characters and the suffix is at most 9). A cap that would eat
    // the whole base keeps the name as computed — the server's own
    // validation is the backstop behind it.
    if (room >= 1) base = [...base].slice(0, room).join('');
  }
  return base + suffix;
}
