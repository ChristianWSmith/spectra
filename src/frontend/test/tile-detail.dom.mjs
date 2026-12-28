// tile-detail.dom.mjs — the render resolution choice of the CS2 data dialog (TileDetailChoice): the three
// steps from SD to 4K, FHD by default, the one hint line, disabled while the dialog is locked, and a
// refused save rolls the choice back with the reason on screen. The backend is not running here, so the
// reads and the save reject; the choice stays what the page showed.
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

// 1. Idle, the backend not answering: FHD is the choice; the four steps from FHD up, in order, named with the
// export dialog labels; the hint line says what it applies to; enabled.
{
  const { target, cleanup } = await mountChoice({ disabled: false });
  const select = target.querySelector('select');
  const options = [...target.querySelectorAll('option')].map((o) => o.value);
  check('the selector offers the five steps from SD to 4K, in order', JSON.stringify(options) === '["sd","hd","fhd","qhd","uhd4k"]', options.join(','));
  check('the default choice is FHD', select && select.value === 'fhd', select && select.value);
  check('the steps are named with the export labels', target.textContent.includes('SD (720x480)') && target.textContent.includes('HD (1280x720)') && target.textContent.includes('FHD (1920x1080)') && target.textContent.includes('4K UHD (3840x2160)'));
  check('the hint line says it applies to the next render', target.textContent.includes('Applies to the next render. Renders you already made are kept.'));
  check('the game radar is not offered any more', !target.textContent.includes('Game radar') && !target.textContent.includes('Drawn by Spectra'));
  check('the selector is enabled when the dialog is not locked', select && !select.disabled);
  cleanup();
}

// 2. The dialog is locked (a read or renders run): the selector is disabled.
{
  const { target, cleanup } = await mountChoice({ disabled: true });
  const select = target.querySelector('select');
  check('the selector is disabled while the dialog is locked', select && select.disabled);
  cleanup();
}

// 3. A save the backend refuses: the choice goes back and the reason shows.
{
  const { target, cleanup } = await mountChoice({ disabled: false });
  const select = target.querySelector('select');
  if (select) {
    select.value = 'uhd4k';
    select.dispatchEvent(new window.Event('change', { bubbles: true }));
    await h.settle(40);
    flushSync();
  }
  const err = target.querySelector('[role="alert"]');
  check('a refused save shows the reason', !!err && err.textContent.trim().length > 0);
  check('a refused save rolls the choice back to FHD', select && select.value === 'fhd', select && select.value);
  cleanup();
}

console.log(failures ? `\n${failures} FAILED` : '\nALL PASS');
process.exit(0);
