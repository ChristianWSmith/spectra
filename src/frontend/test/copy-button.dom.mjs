// copy-button.dom.mjs — the CopyButton contract the utility rows and the utility popup share: a
// successful write flashes the check and the "Copied" label, the check returns after its timer, and a
// refused write keeps the copy icon and reports the error. The clipboard is a stub on navigator.
// Run (from frontend/):  node test/copy-button.dom.mjs
// Then grep the log for FAIL and UNCAUGHT: the exit code is not the verdict.
import { boot } from './profile-harness.mjs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const h = await boot('copy-button');
const { mount, unmount, flushSync } = await import('svelte');
const Harness = (await import(pathToFileURL(h.bundle(resolve('test/copy-button.harness.svelte'))).href)).default;

let failures = 0;
const check = (name, ok, detail = '') => {
  if (ok) console.log(`  ok   ${name}`);
  else {
    failures++;
    console.log(`  FAIL ${name}${detail ? ' — ' + detail : ''}`);
  }
};

let writes = [];
let refuse = false;
Object.defineProperty(globalThis.navigator, 'clipboard', {
  configurable: true,
  value: {
    writeText: (t) => {
      writes.push(t);
      return refuse ? Promise.reject(new Error('refused')) : Promise.resolve();
    },
  },
});

const mountButton = async (props) => {
  const target = document.createElement('div');
  document.body.appendChild(target);
  const instance = mount(Harness, { target, props });
  await h.settle(20);
  return { target, button: target.querySelector('button'), cleanup: () => (unmount(instance), target.remove()) };
};
const icon = (b) => b.querySelector('.codicon')?.className || '';

// 1. A successful copy writes the text and shows the check and the done label, then the copy icon again.
{
  const errors = [];
  const { button, cleanup } = await mountButton({ onerror: (e) => errors.push(e) });
  check('the button starts on the copy icon with the copy label', icon(button).includes('codicon-copy') && button.title === 'Copy setup');
  button.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
  await h.settle(20);
  flushSync();
  check('the click writes the command to the clipboard', writes.length === 1 && writes[0] === 'setpos 1 2 3', JSON.stringify(writes));
  check('a successful copy shows the check', icon(button).includes('codicon-check'), icon(button));
  check('a successful copy relabels the button as done', button.title === 'Copied' && button.getAttribute('aria-label') === 'Copied');
  check('a successful copy reports no error', errors.length === 0);
  await new Promise((r) => setTimeout(r, 1600));
  flushSync();
  check('the check returns to the copy icon after its timer', icon(button).includes('codicon-copy') && button.title === 'Copy setup', icon(button));
  cleanup();
}

// 2. A refused write shows no check and reports the error.
{
  writes = [];
  refuse = true;
  const errors = [];
  const { button, cleanup } = await mountButton({ onerror: (e) => errors.push(e) });
  button.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
  await h.settle(20);
  flushSync();
  check('a refused copy keeps the copy icon', icon(button).includes('codicon-copy'), icon(button));
  check('a refused copy reports the error once', errors.length === 1 && errors[0].message === 'refused', String(errors.length));
  refuse = false;
  cleanup();
}

// 3. No text: the click does nothing and writes nothing.
{
  writes = [];
  const { button, cleanup } = await mountButton({ text: '' });
  button.dispatchEvent(new window.MouseEvent('click', { bubbles: true }));
  await h.settle(20);
  check('an empty command writes nothing', writes.length === 0);
  cleanup();
}

console.log(failures ? `\n${failures} FAILED` : '\nALL PASS');
process.exit(0);
