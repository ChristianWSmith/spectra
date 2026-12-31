// tabgroup.test.js — the TabGroup primitive (components/TabGroup.svelte) and its pure parts
// (tabgroup.js). One primitive serves the top and the subtab level, so these pin:
//   (a) a one-sub item is a leaf: no strip, pane(id, null);
//   (b) the shown subtab is the caller's pick when it names a sub, else the first sub;
//   (c) the premount queue holds every tab not shown (the overview included when another is
//       shown) and every subtab pane not shown and not mounted, in order, tab then its subs;
//   (d) mounted records drop their steps from the queue;
//   (e) the component walks on its warm queue (one staggerWarm walk), keeps its panes (warm-hidden) and exports through
//       spectra/helpers and the BUILTIN_HELPERS allowlist.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { subsOf, shownSubOf, subPaneKey, tabWarmQueue } from './tabgroup.js';
import { BUILTIN_HELPERS } from './componentruntime/compile.js';

const read = (rel) => readFileSync(new URL('./' + rel, import.meta.url), 'utf8');

const TABS = [
  { id: 'overview' },
  { id: 'aim', subs: [{ id: 'speed' }, { id: 'weapons' }] },
  { id: 'scoreboard', subs: [{ id: 'only' }] },
  { id: 'combat', subs: [{ id: 'a' }, { id: 'b' }, { id: 'c' }] },
];

test('(a) a one-sub item is a leaf: no subtab strip', () => {
  assert.deepEqual(subsOf(TABS[2]), []);
  assert.equal(shownSubOf(TABS[2], 'only'), null);
  assert.equal(shownSubOf(TABS[0], undefined), null);
});

test('(b) the shown subtab is the pick when it is a sub, else the first sub', () => {
  assert.equal(shownSubOf(TABS[3], 'b'), 'b');
  assert.equal(shownSubOf(TABS[3], 'zzz'), 'a');
  assert.equal(shownSubOf(TABS[3], null), 'a');
  assert.equal(subPaneKey('combat', 'b'), 'combat/b');
});

test('(c) the queue: tabs not shown, overview included, each followed by its unshown subs', () => {
  const q = tabWarmQueue(TABS, { selected: 'aim', pick: () => null });
  assert.deepEqual(q, [
    { id: 'overview' },
    { id: 'aim', sub: 'weapons' },
    { id: 'scoreboard' },
    { id: 'combat' },
    { id: 'combat', sub: 'b' },
    { id: 'combat', sub: 'c' },
  ]);
});

test('(c) a deep-linked subtab is shown, so it leaves the queue', () => {
  const q = tabWarmQueue(TABS, { selected: 'combat', pick: (id) => (id === 'combat' ? 'b' : null) });
  assert.deepEqual(q, [
    { id: 'overview' },
    { id: 'aim' },
    { id: 'aim', sub: 'weapons' },
    { id: 'scoreboard' },
    { id: 'combat', sub: 'a' },
    { id: 'combat', sub: 'c' },
  ]);
});

test('(d) mounted records drop their steps', () => {
  const q = tabWarmQueue(TABS, {
    selected: 'aim',
    seen: { overview: true, combat: true },
    seenSub: { 'combat/b': true },
    pick: () => null,
  });
  assert.deepEqual(q, [{ id: 'aim', sub: 'weapons' }, { id: 'scoreboard' }, { id: 'combat', sub: 'c' }]);
});

test('(e) TabGroup walks on staggerWarm, keeps panes warm-hidden, and is exported', () => {
  const src = read('components/TabGroup.svelte');
  assert.match(src, /provideWarmQueue\(warm\);/);
  assert.match(src, /warm\.push\(\(\) => mountStep\(step\)\);/);
  assert.match(src, /"warm-hidden": it\.id !== selected/);
  assert.match(src, /tab-subpane/);
  assert.doesNotMatch(src, /from 'svelte'[^\n]*flushSync/);
  const barrel = read('builtinhelpers.js');
  assert.match(barrel, /export \{ default as TabGroup \} from '\.\/components\/TabGroup\.svelte';/);
  assert.ok(Object.hasOwn(BUILTIN_HELPERS['src/lib/builtinhelpers.js'].names, 'TabGroup'));
});

// (f) MapPanel is a tab group on TabGroup: no tab-level {#if} remount, one walk key (the map),
// its Positioning subtabs are the same primitive's, and no map-subpane class of its own.
test('(f) MapPanel draws its tabs and subtabs through TabGroup', () => {
  const map = read('builtins/map/MapPanel.svelte');
  assert.match(map, /<TabGroup\b/);
  assert.match(map, /walkKey=\{mapName\}/);
  assert.doesNotMatch(map, /\{#if current\.id/);
  assert.doesNotMatch(map, /map-subpane|SubTabs/);
});
