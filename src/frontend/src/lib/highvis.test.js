// High vis replay (lib/highvis.js): the one on/off setting. The pre-paint localStorage cache
// and the attribute on <html> move together; the kvstore pref is the durable copy and reconciles
// on boot (the kvstore wins). Run: node --test src/lib/highvis.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';

installEsmDirHook();
// services.js → the generated bindings: redirect them to the test stubs before the graph loads.
const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const bindings = await import('../../test/stubs/bindings.mjs');
const { getHighVis, applyHighVis, reconcileHighVis, normalizeHighVis } = await import('./highvis.js');

// A minimal <html> and localStorage: enough for the setAttribute/removeAttribute and get/set
// calls the module makes.
function installDom() {
  const attrs = new Map();
  const store = new Map();
  globalThis.document = {
    documentElement: {
      setAttribute: (k, v) => attrs.set(k, String(v)),
      removeAttribute: (k) => attrs.delete(k),
      hasAttribute: (k) => attrs.has(k),
      getAttribute: (k) => (attrs.has(k) ? attrs.get(k) : null),
    },
  };
  globalThis.localStorage = {
    getItem: (k) => (store.has(k) ? store.get(k) : null),
    setItem: (k, v) => store.set(k, String(v)),
    removeItem: (k) => store.delete(k),
  };
  return { attrs, store };
}

test('normalizeHighVis: only the boolean true is on; everything else is off', () => {
  assert.equal(normalizeHighVis(true), true);
  assert.equal(normalizeHighVis(false), false);
  assert.equal(normalizeHighVis(null), false);
  assert.equal(normalizeHighVis('on'), false);
  assert.equal(normalizeHighVis(undefined), false);
});

test('applyHighVis sets and clears data-highvis and mirrors the cache', () => {
  const { attrs, store } = installDom();
  assert.equal(getHighVis(), false, 'never set: off');
  assert.equal(applyHighVis(true), true);
  assert.equal(attrs.get('data-highvis'), 'on');
  assert.equal(store.get('spectra:highvis'), 'on');
  assert.equal(getHighVis(), true);
  assert.equal(applyHighVis(false), false);
  assert.equal(attrs.has('data-highvis'), false, 'off removes the attribute, not sets it to "off"');
  assert.equal(store.get('spectra:highvis'), 'off');
  assert.equal(getHighVis(), false);
});

test('getHighVis: a corrupt cache value reads as off', () => {
  const { store } = installDom();
  store.set('spectra:highvis', 'yes please');
  assert.equal(getHighVis(), false);
});

test('reconcileHighVis: the kvstore pref wins over the cache', async () => {
  const { attrs } = installDom();
  applyHighVis(false);
  bindings.handlers.GetPref = () => true;
  assert.equal(await reconcileHighVis(), true, 'the stored true is applied');
  assert.equal(attrs.get('data-highvis'), 'on');
  bindings.handlers.GetPref = () => false;
  assert.equal(await reconcileHighVis(), false, 'the stored false is applied');
  assert.equal(attrs.has('data-highvis'), false);
  bindings.handlers.GetPref = () => null;
  assert.equal(await reconcileHighVis(), false, 'never set reads as off');
  delete bindings.handlers.GetPref;
});
