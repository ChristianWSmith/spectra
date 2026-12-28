// tile-detail.dom.mjs — the map detail selector in the CS2 data dialog: the four export steps
// finer than HD, the one short hint line, disabled while a read runs, and a failed save rolls
// the choice back with the reason on screen. The backend is not running here, so the reads and
// the save reject; the choice stays what the page showed.
// Run (from frontend/):  node test/tile-detail.dom.mjs
// Then grep the log for FAIL and UNCAUGHT: the exit code is not the verdict.
import { boot } from './profile-harness.mjs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const h = await boot('tile-detail');
const { mount, unmount, flushSync } = await import('svelte');
const Harness = (await import(pathToFileURL(h.bundle(resolve('test/tile-detail.harness.svelte'))).href)).default;

let failures = 0;
const check = (name, ok, detail = '') => {
  if (ok) console.log(`  ok   ${name}`);
  else {
    failures++;
    console.log(`  FAIL ${name}${detail ? ' — ' + detail : ''}`);
  }
};

const mountChoice = async (props) => {
  const target = document.createElement('div');
  document.body.appendChild(target);
  const instance = mount(Harness, { target, props });
  await h.settle(40);
  return { target, cleanup: () => (unmount(instance), target.remove()) };
};

// 1. Idle: the four steps in order, the labels of the export dialog, the hint line, enabled.
{
  const { target, cleanup } = await mountChoice({ disabled: false });
  const select = target.querySelector('select');
  const options = [...target.querySelectorAll('option')].map((o) => o.value);
  check('the selector offers the four steps finer than HD', JSON.stringify(options) === '["fhd","qhd","uhd4k","uhd8k"]', options.join(','));
  check('the labels are the export dialog labels', target.textContent.includes('FHD (1920x1080)') && target.textContent.includes('8K UHD (7680x4320)'));
  check('the hint line is shown', target.textContent.includes('More detail stays sharp when zooming in larger exports'));
  check('the selector is enabled when no read runs', select && !select.disabled);
  cleanup();
}

// 2. A read runs: the selector is disabled.
{
  const { target, cleanup } = await mountChoice({ disabled: true });
  const select = target.querySelector('select');
  check('the selector is disabled while a read runs', select && select.disabled);
  cleanup();
}

// 3. A save the backend refuses: the choice goes back and the reason shows.
{
  const { target, cleanup } = await mountChoice({ disabled: false });
  const select = target.querySelector('select');
  if (select) {
    select.value = 'uhd8k';
    select.dispatchEvent(new window.Event('change', { bubbles: true }));
    await h.settle(40);
    flushSync();
  }
  const err = target.querySelector('[role="alert"]');
  check('a refused save shows the reason', !!err && err.textContent.trim().length > 0);
  check('a refused save rolls the choice back', select && select.value === 'fhd', select && select.value);
  cleanup();
}

console.log(failures ? `\n${failures} FAILED` : '\nALL PASS');
process.exit(0);
