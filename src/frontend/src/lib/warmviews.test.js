// warmviews.test.js — the pre-warm set is pinned mechanically: which views mount
// hidden at startup (lib/warm.js WARM_VIEWS), that App.svelte renders a pane for
// every one of them, and that no route ships cold (neither warm nor kept-mounted).
// WARM_VIEWS itself is imported — warm.js is plain JS; App.svelte and router.js are
// read as text because they link the Wails bindings.
//   (a) WARM_VIEWS is the decided list — the Maps directory (#/maps) and the Zone
//       sets editor (#/zones) among them, so both have read their lists before the
//       first click;
//   (b) App.svelte's warm-pane block has a branch for EVERY warm view: a name
//       without one mounts an empty pane and warms nothing;
//   (c) every route parseHash can return is warm, kept-mounted (the detail pages)
//       or deliberately excluded (Replay): a new route fails here until its
//       pre-warm decision is made;
//   (d) every kept-mounted view has its kept block in App.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { WARM_VIEWS } from './warm.js';

const read = (rel) => readFileSync(new URL(rel, import.meta.url), 'utf8');
const stripComments = (s) => s.replace(/\/\*[\s\S]*?\*\//g, '').replace(/^\s*\/\/.*$/gm, '');

// The decided set (lib/warm.js). Kept-mounted are the detail pages: App's kept-*
// blocks remember the last id across navigation (match, player, map) — the same
// treatment the match and profile got when they left the warm pass, so a detail
// page never mounts cold and never mounts at boot either.
const KEPT = { match: 'kept-match', player: 'kept-player', map: 'kept-map' };
// Excluded on purpose (lib/warm.js header): Replay plays audio.
const EXCLUDED = ['replay'];

test('(a) WARM_VIEWS is the decided list, with the Maps directory and the Zone sets editor', () => {
  assert.deepEqual(
    [...WARM_VIEWS],
    ['library', 'profiles', 'maps', 'utilitylibrary', 'settings', 'sql', 'builder', 'reportbuilder', 'componentbuilder', 'zones'],
    'WARM_VIEWS changed — re-decide the order and the exclusions, then re-pin here',
  );
});

test('(b) App.svelte renders a warm pane for every warm view', () => {
  const app = stripComments(read('../App.svelte'));
  for (const name of WARM_VIEWS) {
    assert.ok(app.includes(`name === '${name}'`), `App.svelte has no warm-pane branch for '${name}'`);
  }
});

test('(c) every parsed route is warm, kept-mounted or deliberately excluded', () => {
  const router = stripComments(read('./router.js'));
  const routes = [...new Set([...router.matchAll(/name: '([a-z]+)'/g)].map((m) => m[1]))];
  assert.ok(routes.includes('maps'), 'the router parses #/maps');
  assert.ok(routes.includes('zones'), 'the router parses #/zones');
  const decided = new Set([...WARM_VIEWS, ...Object.keys(KEPT), ...EXCLUDED]);
  const cold = routes.filter((r) => !decided.has(r));
  assert.deepEqual(cold, [], `routes with no pre-warm decision (warm, kept or excluded): ${cold.join(', ')}`);
});

test('(d) every kept-mounted view has its kept block in App', () => {
  const app = stripComments(read('../App.svelte'));
  for (const cls of Object.values(KEPT)) {
    assert.match(app, new RegExp(`class=(?:\\{\\[)?"${cls}"`), `App.svelte has no .${cls} kept block`);
  }
});
