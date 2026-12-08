// Theme rules (theme.js): the stored choice, the resolved theme on <html>, the OS follow and the
// fallbacks. Run: node --test src/lib/theme.test.js   (from src/frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

// A minimal DOM: <html> with a dataset, a localStorage map, and a matchMedia whose dark/light
// answers the test sets.
const env = { dark: false, light: false, store: new Map(), root: { dataset: {} } };
globalThis.document = { documentElement: env.root };
globalThis.localStorage = {
  getItem: (k) => (env.store.has(k) ? env.store.get(k) : null),
  setItem: (k, v) => env.store.set(k, String(v)),
};
const listeners = [];
globalThis.matchMedia = (q) => ({
  get matches() {
    if (q.includes('dark')) return env.dark;
    if (q.includes('light')) return env.light;
    return false;
  },
  addEventListener: (_, fn) => listeners.push(fn),
});

const T = await import('./theme.js');
const flush = () => new Promise((r) => setTimeout(r, 0));
const reset = () => {
  env.store.clear();
  env.dark = false;
  env.light = false;
  env.root.dataset = {};
};

test('normalizeTheme: the three choices pass, anything else is system', () => {
  assert.equal(T.normalizeTheme('light'), 'light');
  assert.equal(T.normalizeTheme('dark'), 'dark');
  assert.equal(T.normalizeTheme('system'), 'system');
  assert.equal(T.normalizeTheme(null), 'system');
  assert.equal(T.normalizeTheme('purple'), 'system');
});

test('resolveTheme: explicit choices stand, system follows the OS answer', () => {
  assert.equal(T.resolveTheme('light', true), 'light');
  assert.equal(T.resolveTheme('dark', false), 'dark');
  assert.equal(T.resolveTheme('system', true), 'dark');
  assert.equal(T.resolveTheme('system', false), 'light');
});

test('mediaSaysDark: dark query wins, light query is light, no preference is dark', () => {
  reset();
  assert.equal(T.mediaSaysDark(), true); // neither asked: the app default
  env.light = true;
  assert.equal(T.mediaSaysDark(), false);
  env.dark = true;
  assert.equal(T.mediaSaysDark(), true);
});

test('getTheme: an old cached light or dark counts as that choice; absent is system', () => {
  reset();
  assert.equal(T.getTheme(), 'system');
  env.store.set(T.CACHE_KEY, 'light');
  assert.equal(T.getTheme(), 'light');
  env.store.set(T.CACHE_KEY, 'bogus');
  assert.equal(T.getTheme(), 'system');
});

test('applyTheme: caches the choice, never the resolved value; paints the resolved one', () => {
  reset();
  env.dark = false;
  env.light = true;
  assert.equal(T.applyTheme('system'), 'system');
  assert.equal(env.store.get(T.CACHE_KEY), 'system');
  assert.equal(env.root.dataset.theme, 'light');
  assert.equal(T.applyTheme('dark'), 'dark');
  assert.equal(env.store.get(T.CACHE_KEY), 'dark');
  assert.equal(env.root.dataset.theme, 'dark');
});

test('reconcileTheme: a valid kvstore value wins; a missing or corrupt one keeps the choice', () => {
  reset();
  T.applyTheme('system');
  assert.equal(T.reconcileTheme(undefined), 'system');
  assert.equal(T.reconcileTheme('junk'), 'system');
  assert.equal(T.reconcileTheme('light'), 'light');
  assert.equal(T.applyTheme('light'), 'light');
  assert.equal(env.root.dataset.theme, 'light');
});

test('followSystemTheme: IsDarkMode is the authority in system mode and re-asked on the OS event', async () => {
  reset();
  let answer = true;
  let onEvent = null;
  T.applyTheme('system');
  T.followSystemTheme({
    isDarkMode: async () => answer,
    subscribe: (cb) => (onEvent = cb),
    query: null,
  });
  await flush();
  assert.equal(env.root.dataset.theme, 'dark');
  answer = false;
  onEvent();
  await flush();
  assert.equal(env.root.dataset.theme, 'light');
});

test('followSystemTheme: explicit choices ignore the OS', async () => {
  reset();
  let asked = 0;
  T.applyTheme('light');
  T.followSystemTheme({ isDarkMode: async () => (asked++, true), subscribe: () => {}, query: null });
  await flush();
  assert.equal(env.root.dataset.theme, 'light');
  assert.equal(asked, 0);
});

test('followSystemTheme: a rejecting IsDarkMode keeps the media query answer, never a stale one', async () => {
  reset();
  let mode = 'ok';
  let onEvent = null;
  env.dark = false;
  env.light = true;
  T.applyTheme('system');
  T.followSystemTheme({
    isDarkMode: async () => {
      if (mode === 'fail') throw new Error('no portal');
      return true;
    },
    subscribe: (cb) => (onEvent = cb),
    query: null,
  });
  await flush();
  assert.equal(env.root.dataset.theme, 'dark'); // the authority said dark
  mode = 'fail';
  onEvent();
  await flush();
  assert.equal(env.root.dataset.theme, 'light'); // the media query (light) answers after the failure
});

test('followSystemTheme: a live media change repaints at once and re-asks IsDarkMode', async () => {
  reset();
  let answer = false;
  T.applyTheme('system');
  T.followSystemTheme({ isDarkMode: async () => answer, subscribe: () => {}, query: { addEventListener: (_, fn) => listeners.push(fn) } });
  await flush();
  assert.equal(env.root.dataset.theme, 'light');
  answer = true;
  env.dark = true;
  listeners.at(-1)();
  await flush();
  assert.equal(env.root.dataset.theme, 'dark');
});
