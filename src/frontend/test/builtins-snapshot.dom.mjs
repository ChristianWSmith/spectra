// builtins-snapshot.dom.mjs — mount smoke for every built-in registry component
// (builtins/panels.js BUILTIN_PANELS, 27 ids).
//
// WHY THIS IS STILL HERE: the rendered-DOM snapshots (test/snapshots/builtins/<id>.html)
// were removed at the end of the built-in component campaign. Built-in panels are expected
// to change extensively, so a stored markup baseline recorded churn rather than
// regressions. What remains is the infrastructure a future baseline or smoke test needs:
// the mount of each registry id through the real ComponentFrame over the snapshot fixture
// (test/fixtures/snapshot-fixture.mjs), and the fixture itself. Re-add a comparison here
// if a future change needs one.
//
// Checks, per id:
//   - a second mount of the same id produces identical markup (determinism);
//   - nothing escapes the mount as an uncaught error.
//
// Run (from frontend/):  node test/builtins-snapshot.dom.mjs
// Exits 1 on any FAIL (the exit code is the verdict; the sweep also greps FAIL and UNCAUGHT).
import { boot } from './profile-harness.mjs';
import { snapshotReads, MATCH_ID, ALPHA } from './fixtures/snapshot-fixture.mjs';

const h = await boot('builtins-snapshot');
const reads = snapshotReads();
const ids = Object.keys(h.panels);

// The profile surface (the Profile view and its panels) is steam-scoped; every other
// registry id is match-scoped.
const contextFor = (id) =>
  id.startsWith('profile') ? { matchId: null, steamId: ALPHA, round: null } : { matchId: MATCH_ID, steamId: null, round: null };

// The frame's markup without Svelte's anchor comments and inter-tag whitespace.
const normalise = (el) => el.innerHTML.replace(/<!---->/g, '').replace(/>\s+</g, '><').trim() + '\n';

// The markup is read once it has stopped changing, not at a fixed instant. A panel may
// pre-mount hidden tabs and sub-panels on the adaptive warm walk (lib/warm.js), so a
// snapshot taken mid-walk holds however many steps happened to run by then: a wall-clock
// count, not a render. The walk's end state is the panel's markup. A mount is read when
// two reads QUIET_MS apart are identical; a markup still changing at CAP_MS is reported.
const QUIET_MS = 600;
const CAP_MS = 10000;
const POLL_MS = 100;

async function render(id) {
  const { target, cleanup } = await h.mountComponent(h.panels[id], contextFor(id), {}, reads);
  const start = performance.now();
  let html = normalise(target);
  let since = start;
  let settled = false;
  while (performance.now() - start < CAP_MS) {
    await h.settle(POLL_MS);
    const next = normalise(target);
    if (next !== html) {
      html = next;
      since = performance.now();
    } else if (performance.now() - since >= QUIET_MS) {
      settled = true;
      break;
    }
  }
  cleanup();
  return { html, settled };
}

let failures = 0;
const check = (name, ok, detail = '') => {
  if (ok) console.log(`  ok   ${name}`);
  else {
    failures++;
    console.log(`  FAIL ${name}${detail ? ' — ' + detail : ''}`);
  }
};

console.log(`Built-in mount smoke: ${ids.length} registry ids`);
for (const id of ids) {
  const first = await render(id);
  const second = await render(id);
  const why = !first.settled || !second.settled
    ? `the markup is still changing after ${CAP_MS} ms (a warm walk that never ends?)`
    : 'the markup depends on mount order or timing';
  check(`${id}: a second mount renders identically`, first.settled && second.settled && first.html === second.html, why);
}

check('no uncaught error escaped a mount', h.escaped.length === 0, h.escaped.map((e) => e && e.message).join('; '));
console.log(failures ? `\n${failures} FAILED` : '\nALL PASS');
// The exit code is the verdict too: a FAILED count exits non-zero (the sweep also greps FAIL lines).
process.exit(failures ? 1 : 0);
