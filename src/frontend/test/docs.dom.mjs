// jsdom driver for the manual (DocsPopup over DocBlocks and the real Dialog). The guide is ELEVEN
// documents, one per tab: the strip under the header picks the tab, the left column lists THAT
// tab's sections, the header search marks matches in the body and steps through them as ONE cursor
// across the tabs (a step past a tab's last mark lands on the next tab's first, skipping the empty
// tabs; a step back past the first lands on the previous tab's last), Escape that clears the query
// before it closes, and in-manual links that stay in the popup.
//
// Counts come from the registry, not from pins, so adding a section does not touch this file.
// jsdom has no layout: a fixed offsetTop model is mocked per element (headings 500px apart, marks
// 30px apart), and the mocks must be RE-APPLIED after every tab switch — the keyed {#each} creates
// fresh elements that drop them.
//
// From frontend/ run:
//   node --conditions browser test/docs.dom.mjs
// (must be run with frontend/ as the working directory)
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync, rmSync, cpSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

// svelte's package exports pick the SERVER build without the `browser` condition; the driver adds it.
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, {
        ...context,
        conditions: ['browser', ...(context.conditions || [])],
      });
    }
    return nextResolve(specifier, context);
  },
});

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement', 'HTMLInputElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment', 'NodeFilter',
  'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver', 'DOMParser',
]) {
  if (!(k in dom.window)) continue;
  try {
    globalThis[k] = dom.window[k];
  } catch {
    Object.defineProperty(globalThis, k, { value: dom.window[k], configurable: true, writable: true });
  }
}
globalThis.window = dom.window;
globalThis.document = dom.window.document;
globalThis.navigator = dom.window.navigator;

// Uncaught errors end the run loudly: a stray rejection must not look like a clean pass.
let failures = 0;
const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  process.exitCode = 1;
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  process.exitCode = 1;
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

// --- build: the lib tree is copied into the cache so the popup and the registry share one module instance.
const dir = join('.dom-cache', 'docs');
rmSync(dir, { recursive: true, force: true });
mkdirSync(dir, { recursive: true });
cpSync('src/lib', join(dir, 'lib'), { recursive: true });

const compileTo = (src, filename, out) => {
  writeFileSync(out, compile(src, { filename, generate: 'client' }).js.code);
};
const comp = (name) => join(dir, 'lib', 'components', name);
compileTo(readFileSync('src/lib/components/Dialog.svelte', 'utf8'), 'Dialog.svelte', comp('Dialog.js'));
compileTo(readFileSync('src/lib/components/DocBlocks.svelte', 'utf8'), 'DocBlocks.svelte', comp('DocBlocks.js'));
compileTo(
  readFileSync('src/lib/components/DocsPopup.svelte', 'utf8')
    .replace("from './Dialog.svelte'", "from './Dialog.js'")
    .replace("from './DocBlocks.svelte'", "from './DocBlocks.js'"),
  'DocsPopup.svelte',
  comp('DocsPopup.js'),
);
compileTo(readFileSync('test/docs.harness.svelte', 'utf8').replace("'./lib/components/DocsPopup.js'", `'${pathToFileURL(comp('DocsPopup.js')).href}'`), 'harness.svelte', join(dir, 'harness.js'));

const { mount, flushSync } = await import('svelte');
const registry = await import(pathToFileURL(join(dir, 'lib', 'docs', 'registry.js')).href);
const harness = await import(pathToFileURL(join(dir, 'harness.js')).href);

const docs = registry.listDocs();
const target = document.createElement('div');
document.body.appendChild(target);
mount(harness.default, { target });

const sleep = (ms = 20) => new Promise((r) => setTimeout(r, ms));
const settle = async () => {
  await sleep();
  flushSync();
  await sleep();
};
const check = (name, cond, detail = '') => {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
};
const $ = (sel) => [...document.querySelectorAll(sel)];
const $$ = $;
const q = (sel) => document.querySelector(sel);
const tocItems = () => $('.doc-toc-item');
const tocCurrent = () => document.querySelector('.doc-toc-item.active');
const body = () => q('.doc-body');
const searchBox = () => q('.doc-search');
// The strip: the canonical tabs element — the active .tab's index IS the open tab (docs are the
// strip, in registration order).
const stripSel = '.doc-panel [role="tablist"] .tab';
const activeIdx = () => $$(stripSel).findIndex((b) => b.classList.contains('active'));
const curDoc = () => docs[activeIdx()];
// A tab's strip index, by id: a tab added to the strip (the Utility library, fe5a7d03) shifts every later index.
const tabAt = (id) => docs.findIndex((d) => d.id === id);
const tabOf = (sectionId) => docs.find((d) => d.sections.some((s) => s.id === sectionId));
const titleOf = (sectionId) => tabOf(sectionId).sections.find((s) => s.id === sectionId).title;
const headingOf = (sectionId) => q('#' + registry.sectionAnchor(tabOf(sectionId).id, sectionId));
const type = async (value) => {
  const box = searchBox();
  box.value = value;
  box.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
  await settle();
};
const key = (el, k, shift = false) => {
  el.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: k, shiftKey: shift, bubbles: true, cancelable: true }));
};
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
// jsdom has no layout: each section heading sits 500px below the previous one. RE-RUN after every
// tab switch — the keyed {#each} re-creates the headings and drops the mocks.
const layoutHeadings = () =>
  $('.doc-section h2').forEach((h, i) => Object.defineProperty(h, 'offsetTop', { value: i * 500, configurable: true }));
// The search marks: 30px apart, same mock rule (fresh elements after every rebuild/switch).
const hitMarks = () => $$('.doc-body mark.doc-hit');
const currentHit = () => hitMarks().findIndex((m) => m.classList.contains('current'));
const mockMarks = () =>
  hitMarks().forEach((m, i) => Object.defineProperty(m, 'offsetTop', { value: 300 + i * 30, configurable: true }));
// Step in `dir` until the cursor sits on the open tab's last (dir 1) or first (dir -1) mark — the
// step before the cross-tab boundary. Fresh queries every press (marks can be rebuilt mid-loop).
const stepToEnd = async (dir) => {
  for (;;) {
    const marks = hitMarks();
    const at = currentHit();
    if (at < 0 || at + dir < 0 || at + dir >= marks.length) return;
    key(searchBox(), 'Enter', dir < 0);
    await settle();
  }
};

// A word that the guide's body text contains, so the search has real hits to mark: the first long
// word of the first section — it matches the OPEN tab, so typing it must NOT move tabs.
const needle = (() => {
  for (const d of docs) {
    for (const s of d.sections) {
      const m = (s.blocks || '').match(/\b[a-z]{6,}\b/i);
      if (m) return m[0].toLowerCase();
    }
  }
  return '';
})();
// The cross-tab needle: matches EXACTLY three tabs — match (2), metric-builder (8),
// analysis-primitives (9) — so every boundary in section E skips empty tabs, and the open tab
// (Overview) has none of it, so typing it exercises the query-advance rule.
const eNeedle = 'threshold';
// Pinned against the 12-tab strip (the Utility library tab sits at index 5): the hits are at 2, 8 and 9.
const ePattern = docs
  .map((d) => (d.sections.some((s) => ((s.title || '') + ' ' + (s.blocks || '')).toLowerCase().includes(eNeedle)) ? '1' : '0'))
  .join('');

console.log('A. the guide opens on the Overview tab: the strip, that tab\'s contents, its first section');
globalThis.__set({ open: true, section: null, token: 0 });
await settle();
check('the sheet is open', !!q('.doc-panel'));
check('the header carries the open tab\'s title', q('.doc-head h1')?.textContent === docs[0].title, q('.doc-head h1')?.textContent);
const tablist = q('.doc-panel [role="tablist"]');
check(
  'the strip is the canonical tabs element (div.tabs[role=tablist], named)',
  !!tablist && tablist.classList.contains('tabs') && !!tablist.getAttribute('aria-label'),
  tablist ? `${tablist.className} / ${tablist.getAttribute('aria-label')}` : 'no tablist',
);
const strip = tablist ? [...tablist.querySelectorAll('.tab')] : [];
check('one tab element per guide tab', strip.length === docs.length, `${strip.length} vs ${docs.length}`);
check(
  'every strip item is a role=tab button (no plain-button strip)',
  strip.length > 0 &&
    strip.every((b) => b.tagName === 'BUTTON' && b.getAttribute('role') === 'tab') &&
    !q('.doc-switch') &&
    !q('.doc-switch-btn'),
  strip.map((b) => `${b.tagName}/${b.getAttribute('role')}`).join(','),
);
check('the strip lists the tabs in order', strip.map((b) => b.textContent).join('|') === docs.map((d) => d.title).join('|'));
check(
  'exactly the active tab wears aria-selected (the first here)',
  strip.filter((b) => b.getAttribute('aria-selected') === 'true').length === 1 &&
    strip[0].getAttribute('aria-selected') === 'true',
  strip.map((b) => b.getAttribute('aria-selected')).join(','),
);
check(
  "the active tab is the strip's only tab stop (roving tabindex)",
  strip[0]?.getAttribute('tabindex') === '0' && strip.slice(1).every((b) => b.getAttribute('tabindex') === '-1'),
  strip.map((b) => b.getAttribute('tabindex')).join(','),
);
check('the first tab is active', activeIdx() === 0, String(activeIdx()));
key(strip[0], 'ArrowRight');
await settle();
check('an arrow key moves the strip selection (the roving keyboard)', activeIdx() === 1, String(activeIdx()));
key(strip[1], 'ArrowLeft');
await settle();
check('a back arrow returns it to the first tab', activeIdx() === 0, String(activeIdx()));
check('one list entry per Overview section', tocItems().length === docs[0].sections.length, `${tocItems().length} vs ${docs[0].sections.length}`);
check('one body section per Overview section', $('.doc-section').length === docs[0].sections.length);
check('the first section is current', tocCurrent()?.textContent === docs[0].sections[0].title, tocCurrent()?.textContent);
click(strip[2]);
await settle();
check('a strip click switches to that tab and its contents', activeIdx() === 2 && tocItems().length === docs[2].sections.length, `tab ${activeIdx()}, ${tocItems().length} entries`);
click(strip[0]);
await settle();
layoutHeadings();

console.log('B. a list click scrolls its heading to the top and moves focus there');
const k = 1;
click(tocItems()[k]);
await settle();
check('the clicked entry is current', tocCurrent() === tocItems()[k], tocCurrent()?.textContent);
check('the body scrolled to that heading (offsetTop − 8)', body().scrollTop === k * 500 - 8, String(body().scrollTop));
check('focus moved to the heading', document.activeElement === headingOf(docs[0].sections[k].id), document.activeElement?.tagName);

console.log('C. a requested section opens on its OWNING tab, wherever it lives');
globalThis.__set({ section: 'reports', token: 1 });
await settle();
check('the requested section is current', tocCurrent()?.textContent === titleOf('reports'), tocCurrent()?.textContent);
check('the request switched to the section\'s owning tab (Match)', curDoc().id === 'match', curDoc().id);
globalThis.__set({ section: 'metric-language', token: 2 });
await settle();
check('the Builder ? target opens on the Metric builder tab', curDoc().id === 'metric-builder' && tocCurrent()?.textContent === 'Metric language', `${curDoc().id}/${tocCurrent()?.textContent}`);
// A repeat request re-targets within the open tab — the tab was just built, so mock its headings
// first and the scroll is assertable.
layoutHeadings();
globalThis.__set({ section: 'worked-examples', token: 3 });
await settle();
const workedIdx = docs[tabAt('metric-builder')].sections.findIndex((s) => s.id === 'worked-examples');
check(
  'a same-tab request re-targets and scrolls to it',
  tocCurrent()?.textContent === titleOf('worked-examples') && body().scrollTop === workedIdx * 500 - 8,
  `idx ${workedIdx}, scrollTop ${body().scrollTop}`,
);
globalThis.__set({ section: 'no-such-section', token: 4 });
await settle();
check(
  'an unknown section lands at the guide top (Overview, first section)',
  activeIdx() === 0 && tocCurrent()?.textContent === docs[0].sections[0].title && body().scrollTop === 0,
  `tab ${activeIdx()}, ${tocCurrent()?.textContent}, scroll ${body().scrollTop}`,
);

console.log('D. search marks the matches in the open tab without filtering the list');
check('a needle exists in the guide text', needle.length > 0, needle);
await type(needle);
const marks = hitMarks();
check('the search marks at least one body match', marks.length > 0, String(marks.length));
check('every mark is the needle', marks.every((m) => m.textContent.toLowerCase() === needle));
check('the list is not filtered (it stays the open tab\'s sections)', tocItems().length === docs[activeIdx()].sections.length, String(tocItems().length));
check('the find buttons are on', !q('.doc-find-btn')?.disabled);
check('a needle the open tab matches starts in that tab — no advance', activeIdx() === 0, String(activeIdx()));

console.log('E. cross-tab search: one cursor over every tab, empty tabs skipped, both directions');
check('the cross-tab needle matches exactly three tabs (pinned data)', ePattern === '001000001100', ePattern);
await type(eNeedle);
check('a needle the open tab does not match advances to the first tab that does', activeIdx() === 2, `tab ${activeIdx()}`);
check('the first match of that tab is current', currentHit() === 0, String(currentHit()));
await stepToEnd(1);
key(searchBox(), 'Enter');
await settle();
check(
  'a step past the last match lands on the NEXT matching tab (empty tabs skipped)',
  activeIdx() === tabAt('metric-builder') && currentHit() === 0,
  `tab ${activeIdx()}, match ${currentHit()}`,
);
check('the contents list shows the new tab\'s sections', tocItems().length === docs[tabAt('metric-builder')].sections.length, String(tocItems().length));
key(searchBox(), 'Enter');
await settle();
check('the following boundary keeps walking to the next matching tab', activeIdx() === tabAt('analysis-primitives') && currentHit() === 0, `tab ${activeIdx()}`);
mockMarks();
const t8 = hitMarks();
check('the landing tab holds several matches to step through', t8.length > 1, String(t8.length));
key(searchBox(), 'Enter');
await settle();
check('Enter steps to the next match and scrolls the body to it', currentHit() === 1 && body().scrollTop === 300 + 30 - 8, `match ${currentHit()}, scroll ${body().scrollTop}`);
await stepToEnd(1);
check('the tab\'s last match is current', currentHit() === hitMarks().length - 1, `${currentHit()}/${hitMarks().length}`);
key(searchBox(), 'Enter');
await settle();
check(
  'a step past the last match wraps to the FIRST matching tab (empty tabs skipped)',
  activeIdx() === 2 && currentHit() === 0,
  `tab ${activeIdx()}, match ${currentHit()}`,
);
key(searchBox(), 'Enter', true);
await settle();
check(
  'a step back past the first match lands on the PREVIOUS matching tab\'s LAST match',
  activeIdx() === tabAt('analysis-primitives') && currentHit() === hitMarks().length - 1,
  `tab ${activeIdx()}, match ${currentHit()}/${hitMarks().length}`,
);
await stepToEnd(-1);
check('stepping back walks the tab to its first match', currentHit() === 0, String(currentHit()));
key(searchBox(), 'Enter', true);
await settle();
check(
  'a step back past the first match wraps to the previous matching tab',
  activeIdx() === tabAt('metric-builder') && currentHit() === 0,
  `tab ${activeIdx()}, match ${currentHit()}`,
);
check('the sheet stays open while stepping', !!q('.doc-panel'));

console.log('F. Escape clears a query first, and only an empty box lets it close the sheet');
const closedBefore = globalThis.__closed;
key(searchBox(), 'Escape');
await settle();
check('the first Escape clears the query', searchBox().value === '', JSON.stringify(searchBox().value));
check('the first Escape does not close the sheet', globalThis.__closed === closedBefore);
key(searchBox(), 'Escape');
await settle();
check('an empty box lets Escape close the sheet', globalThis.__closed > closedBefore, String(globalThis.__closed));

console.log('G. the Close button closes the sheet');
const beforeClose = globalThis.__closed;
click(q('.doc-head .btn:last-child'));
await settle();
check('Close calls onClose', globalThis.__closed > beforeClose);

console.log('H. an in-manual link stays in the popup and moves the list to its section');
globalThis.__set({ open: true, section: 'component-builder', token: 10 });
await settle();
layoutHeadings();
const inManual = $('.doc-body a.doc-link')[0];
check('the Component builder tab has an in-manual link', !!inManual);
if (inManual) {
  const dest = inManual.getAttribute('href').slice(1); // a bare section id, never a composed anchor
  const destSection = curDoc().sections.find((s) => s.id === dest || registry.sectionAnchor(curDoc().id, s.id) === dest);
  const hashBefore = dom.window.location.hash;
  click(inManual);
  await settle();
  check('the link leaves the hash alone (the popup is the router)', dom.window.location.hash === hashBefore);
  check('the list moves to the linked section', !!destSection && tocCurrent()?.textContent === destSection.title, `${tocCurrent()?.textContent} vs ${destSection?.title}`);
}
// The cross-tab leg of the same rule: the shipped prose links all stay inside their own tab, so a
// bare id naming ANOTHER tab's section is composed here (goTo's global path — a link can never
// dead-end). The block is restored immediately: the registry is shared state.
const intro = docs[0].sections.find((s) => s.id === 'introduction');
const introBlocks = intro.blocks;
intro.blocks = `${introBlocks}\n\nSee [the SQL console](#sql-console).`;
globalThis.__set({ section: 'introduction', token: 11 });
await settle();
const crossLink = $('.doc-body a.doc-link').find((a) => a.getAttribute('href') === '#sql-console');
check('a bare-id link naming another tab\'s section renders', !!crossLink);
if (crossLink) {
  click(crossLink);
  await settle();
  check(
    'the link switches to the OWNING tab and moves the list there',
    curDoc().id === 'sql-console' && tocCurrent()?.textContent === titleOf('sql-console'),
    `${curDoc().id}/${tocCurrent()?.textContent}`,
  );
}
intro.blocks = introBlocks;

console.log('I. external links open in a new tab, with no opener');
const external = $('.doc-body a[target="_blank"]')[0];
if (external) {
  check('external links carry rel="noopener noreferrer"', external.getAttribute('rel') === 'noopener noreferrer');
} else {
  // The renderer test (docsrender.test.js) pins the external-link attributes; this tab has none to click here.
  console.log('  skip the open tab has no external link to check here');
}

console.log(failures || errors.length ? `\n${failures} failure(s), ${errors.length} uncaught` : '\nall checks passed');
process.exitCode = failures || errors.length ? 1 : 0;
