// crash-notice.dom.mjs — the start-up notice after a session that ended during heavy work
// (CrashNotice.svelte, crashnotice.svelte.js): shown with its advice and the maps when it
// knows them, closable, and closed stays closed (a later ask does not reopen it); nothing
// is shown without a notice.
// Run (from frontend/):  node test/crash-notice.dom.mjs
// Then grep the log for FAIL and UNCAUGHT: the exit code is not the verdict.
import { boot } from './profile-harness.mjs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const h = await boot('crash-notice');
const { mount, unmount, flushSync } = await import('svelte');
const Harness = (await import(pathToFileURL(h.bundle(resolve('test/crash-notice.harness.svelte'))).href)).default;
const store = await import(pathToFileURL(h.bundle(resolve('src/lib/crashnotice.svelte.js'))).href);

let failures = 0;
const check = (name, ok, detail = '') => {
  if (ok) console.log(`  ok   ${name}`);
  else {
    failures++;
    console.log(`  FAIL ${name}${detail ? ' — ' + detail : ''}`);
  }
};

const mountNotice = async (props) => {
  const target = document.createElement('div');
  document.body.appendChild(target);
  const instance = mount(Harness, { target, props });
  await h.settle(20);
  return { target, cleanup: () => (unmount(instance), target.remove()) };
};

// 1. A notice with maps: one status line, the text, the advice, the maps, and a close button.
{
  const { target, cleanup } = await mountNotice({ show: true, jobs: ['de_dust2', 'de_nuke'] });
  const box = target.querySelector('.crash-notice[role="status"]');
  check('the notice is a status line', !!box);
  const text = box ? box.textContent : '';
  check('the notice says what happened', text.includes('Spectra closed unexpectedly while reading CS2 data. It may have run out of memory.'), text);
  check('the notice gives the advice', text.includes('Close other programs or lower Parallel work under Settings, then try again.'), text);
  check('the notice names the maps', text.includes('Maps being read: de_dust2, de_nuke.'), text);
  check('the notice has no em dash', !text.includes('\u2014'), text);
  const close = box && box.querySelector('button');
  check('the notice has a close button', !!close);
  close && close.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
  flushSync();
  await h.settle(5);
  check('closing removes the notice', !target.querySelector('.crash-notice'));
  check('closing clears the store', store.crashNotice.show === false);
  // 2. Closed stays closed: the start-up ask is already answered, a later ask does not reopen it.
  store.crashNotice.loaded = true;
  await store.loadCrashNotice();
  flushSync();
  check('a later ask does not reopen a closed notice', !target.querySelector('.crash-notice'));
  cleanup();
}

// 3. No notice: nothing is rendered, and no map line either.
{
  const { target, cleanup } = await mountNotice({ show: false, jobs: ['de_dust2'] });
  check('no notice renders nothing', !target.querySelector('.crash-notice'));
  cleanup();
}

// 4. A notice without maps: the maps line is absent.
{
  const { target, cleanup } = await mountNotice({ show: true, jobs: [] });
  const text = target.textContent;
  check('a notice without names has no maps line', !text.includes('Maps being read'), text);
  check('a notice without names still says what happened', text.includes('Spectra closed unexpectedly'), text);
  cleanup();
}

console.log(failures ? `\n${failures} FAILED` : '\nALL PASS');
process.exit(0);
