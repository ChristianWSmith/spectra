// jsdom driver for HeatEventsPreview: the popup a drag or click on a Profile or Maps heatmap
// opens. Pins the rows (kill feed shape with its killer and victim columns — chips retained on
// both, each side's stored zone and point, honest dashes for an absent side — and the throw-log
// shape), the truncation chip, the empty, loading and error states, and that a row's replay
// button opens the replay at its tick, following the attacker. The spectra handle is a stub
// that records navigations.
//
// jsdom is intentionally not a project dependency; from frontend/ run:
//   npm i --no-save jsdom
//   node --conditions browser test/heat-events-preview.dom.mjs
import './compile-worker-node.mjs';
import { registerHooks } from 'node:module';
import { copyClosure, fillServiceStub, freshCache } from './copy-closure.mjs';

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, { ...context, conditions: ['browser', ...(context.conditions || [])] });
    }
    return nextResolve(specifier, context);
  },
});

const { JSDOM } = await import('jsdom');
const { compile } = await import('svelte/compiler');
const { readFileSync, writeFileSync, mkdirSync } = await import('node:fs');
const { join } = await import('node:path');
const { pathToFileURL } = await import('node:url');

const dom = new JSDOM('<!doctype html><html><body></body></html>', { pretendToBeVisual: true, url: 'http://localhost/' });
for (const k of ['window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement', 'HTMLButtonElement',
  'Element', 'Node', 'Text', 'Comment', 'DocumentFragment', 'getComputedStyle', 'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements',
  'KeyboardEvent', 'MouseEvent', 'MutationObserver']) {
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

let failures = 0;
const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});
const check = (name, ok, detail = '') => {
  console.log(`  ${ok ? 'ok  ' : 'FAIL'} ${name}${ok ? '' : ` — ${detail}`}`);
  if (!ok) failures++;
};

// The spectra stub: navigate records the hash the replay opens.
const navigated = [];
globalThis.__spectra = { navigate: (h) => navigated.push(h), report: () => {}, track: (p) => p };

const dir = freshCache('heat-events-preview');
mkdirSync(join(dir, 'components'), { recursive: true });
// The Utility pins reader (reached through the throw-log rows) must answer an array, as the real
// loadUtilityPins does (`rows || []`); the generic services stub answers null, which refreshUtilPins
// cannot iterate. Script just that read; every other service name stays the no-op stub.
const servicesStub = fillServiceStub(
  'export function loadUtilityPins() { return Promise.resolve([]); }',
  readFileSync('src/lib/services.js', 'utf8'),
);
copyClosure({
  dir,
  entries: ['components/HeatEventsPreview.svelte', 'throwfacts.js', 'strings/index.js'],
  skip: new Map([['services.js', servicesStub]]),
});
writeFileSync(
  join(dir, 'harness.js'),
  compile(readFileSync('test/heat-events-preview.harness.svelte', 'utf8'), {
    filename: 'heat-events-preview.harness.svelte',
    generate: 'client',
  }).js.code,
);

const { mount, flushSync } = await import('svelte');
const mod = await import(pathToFileURL(join(dir, 'harness.js')).href);
const target = document.createElement('div');
document.body.appendChild(target);
mount(mod.default, { target });
const sleep = (ms = 40) => new Promise((r) => setTimeout(r, ms));
const set = async (p) => {
  globalThis.__setProps(p);
  flushSync();
  await sleep(5);
};
// The overlay portals to document.body (PreviewOverlay), so it is read from the document, not the target.
const overlay = () => document.querySelector('.preview-overlay');
const overlayText = () => overlay()?.textContent || '';
const rows = () => [...(overlay()?.querySelectorAll('tbody tr') || [])];

const killRow = {
  eventId: 11, matchId: 7, map: 'de_test', scoreCt: 13, scoreT: 7, ctName: 'Ninjas in Pyjamas', tName: 'FaZe Clan',
  extractedAt: '2026-03-03T10:00:00Z',
  round: 3, tick: 640, tickRate: 64,
  kind: 'kills', weapon: 'AK-47', headshot: true, wallbang: false, throughSmoke: false, attackerBlind: false,
  damage: 0, attacker: { steamId: '100', name: 'alpha', side: 'ct' }, victim: { steamId: '200', name: 'bravo', side: 't' },
  pos: { x: 100, y: 100, z: 10 },
  // Both parties' stored linkages and points (heatevents.go fills both roles for a
  // kill-shaped row): the killer and victim zone cells read these.
  attackerZone: 'mid', victimZone: 'b site',
  attackerPos: { x: 100, y: 100, z: 10 }, victimPos: { x: 50, y: 50, z: 5 },
};
// A death-shaped row with no recorded killer (a world or fall kill): the killer cell, its
// chip and its zone are the honest dash — never a guess — while the victim keeps hers.
const deathRow = {
  ...killRow, eventId: 13, kind: 'deaths', attacker: null,
  attackerZone: undefined, attackerPos: undefined,
  victimZone: 'b site', victimPos: { x: 50, y: 50, z: 5 },
};
const throwRow = {  // (kept for the shape of a throw row; the grenade section below mounts its own)
  eventId: 12, matchId: 8, map: 'de_test', extractedAt: '2026-03-04T10:00:00Z',
  round: 1, tick: 320, tickRate: 64,
  kind: 'smoke_thrown', weapon: 'Smoke Grenade', attacker: { steamId: '100', name: 'alpha', side: 'ct' },
  pos: { x: 60, y: 60, z: 20 }, detailJson: '{"strength":"full","crouch":false,"jump":false,"speed":0}',
};
// The cells of one row, whitespace-normalised: the popup's column order is
// [play][match][map][import date][round][killer][victim][event][killer zone][victim zone] —
// the play button first, the match cell the team score line, the map cell its page link, the
// date cell the import date, the round its own cell, and no clock anywhere.
const cellsOf = (tr) => [...tr.children].map((c) => c.textContent.replace(/\s+/g, ' ').trim());
const isClock = (t) => /^\d{1,2}:\d{2}$/.test(t);
// The import date of the standard's date cell: fmtDate's own locale format.
const shownDate = (iso) => new Date(iso).toLocaleString(undefined, { year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });

console.log('heat-events-preview');

await set({ result: { rows: [killRow], total: 1, truncated: false, limit: 500 } });
const title = document.querySelector('h2')?.textContent || '';
check('the title names the kind and the count', title.includes('kills') && title.includes('1 events in selection'), title);
check('a kill list renders its rows', rows().length === 1, String(rows().length));
check('no truncation chip when every row is listed', !overlayText().includes('showing'), overlayText().slice(0, 120));
check('the overlay is portalled to document.body (full screen, not trapped by the card)', !!overlay() && overlay().parentElement === document.body, overlay()?.parentElement?.tagName);
check('the kill row shows the attacker and the victim', rows()[0].textContent.includes('alpha') && rows()[0].textContent.includes('bravo'));
check('the kill row shows the weapon and the headshot flag', rows()[0].textContent.includes('AK-47') && rows()[0].textContent.includes('headshot'));
{
  const cells = cellsOf(rows()[0]);
  check('the kill row is play, match score line, map link, import date, round, killer, victim, event, killer zone, victim zone — play first, no clock',
    cells.length === 10 && cells[1] === 'Ninjas in Pyjamas 13–7 FaZe Clan' && cells[2] === 'de_test' &&
      cells[3] === shownDate('2026-03-03T10:00:00Z') && cells[4] === '3' && !cells.some(isClock),
    JSON.stringify(cells));
  const mapCell = rows()[0].children[2];
  check('the map cell is the map page link (its tooltip names the map)',
    !!mapCell.querySelector('button') && mapCell.querySelector('button').getAttribute('title') === 'Open de_test',
    mapCell.innerHTML.slice(0, 120));
  check('the play button sits in the row first cell', !!rows()[0].querySelector('td:first-child button'),
    rows()[0].children[0].outerHTML.slice(0, 80));
  check('the head row carries no Time column',
    ![...overlay().querySelectorAll('thead th')].some((th) => th.textContent.trim() === 'Time'),
    [...overlay().querySelectorAll('thead th')].map((th) => th.textContent.trim()).join('|'));
  check('the head row is play, Match, Map, Imported, Round, Killer, Victim, Event, Killer zone, Victim zone',
    [...overlay().querySelectorAll('thead th')].map((th) => th.textContent.trim()).join('|') ===
      '|Match|Map|Imported|Round|Killer|Victim|Event|Killer zone|Victim zone',
    [...overlay().querySelectorAll('thead th')].map((th) => th.textContent.trim()).join('|'));
}
// The killer and the victim are separate cells now, each keeping the CT/T chip the old
// single player cell drew (the same side source: the party's side that round).
{
  const killer = rows()[0].children[5];
  const victim = rows()[0].children[6];
  check('the killer cell keeps its CT/T chip beside the name',
    !!killer.querySelector('.chip.side.ct') && killer.textContent.includes('alpha'), killer.textContent);
  check('the victim cell keeps its CT/T chip beside the name',
    !!victim.querySelector('.chip.side.t') && victim.textContent.includes('bravo'), victim.textContent);
}

await set({ result: { rows: [killRow], total: 5, truncated: true, limit: 1 } });
check('a truncated list shows the showing chip', overlayText().includes('showing 1 of 5'), overlayText().slice(0, 160));

// The two zone cells read each party's STORED zone (event_zones): the label of that party's
// position beside that party's stored point, or the canonical dash when the linkage is
// unknown (no active zone set, no stored position for that party).
await set({ result: { rows: [killRow], total: 1, truncated: false, limit: 500 } });
{
  const cells = cellsOf(rows()[0]);
  check('the killer and victim zone cells each read their own stored zone and point',
    cells[8] === 'mid 100, 100' && cells[9] === 'b site 50, 50', JSON.stringify([cells[8], cells[9]]));
}
// A kill whose killer linkage is unknown keeps the victim's zone: each side is honest alone.
await set({ result: { rows: [{ ...killRow, attackerZone: undefined }], total: 1, truncated: false, limit: 500 } });
{
  const cells = cellsOf(rows()[0]);
  check('the killer zone cell draws the dash when its linkage is unknown, never a blank',
    cells[8] === '— 100, 100', cells[8]);
  check('the victim zone cell keeps its own zone when the killer has none',
    cells[9] === 'b site 50, 50', cells[9]);
}
await set({ result: { rows: [{ ...killRow, attackerZone: undefined, victimZone: undefined, victimPos: undefined }], total: 1, truncated: false, limit: 500 } });
{
  const cells = cellsOf(rows()[0]);
  check('a row with no stored zone draws the dash, never a blank',
    cells[8] === '— 100, 100', cells[8]);
}
// A death-shaped row with no recorded killer: no chip, no name, no zone — the dash on the
// killer side, while the victim keeps hers.
await set({ result: { rows: [deathRow], total: 1, truncated: false, limit: 500 } });
{
  const cells = cellsOf(rows()[0]);
  const killer = rows()[0].children[5];
  const victim = rows()[0].children[6];
  check('a death-shaped row with no recorded killer shows the dash, no chip',
    cells[5] === '—' && !killer.querySelector('.chip'), JSON.stringify([cells[5], cells[8]]));
  check('its victim cell keeps the CT/T chip and the name',
    !!victim.querySelector('.chip.side.t') && victim.textContent.includes('bravo'), victim.textContent);
  check('its killer zone cell draws the dash for the absent side',
    cells[8] === '—', cells[8]);
}

await set({ result: { rows: [], total: 0, truncated: false, limit: 500 } });
check('an empty selection says so', overlayText().includes('no events inside this selection'));

await set({ loading: true, result: null });
check('loading shows its line, no table', overlayText().includes('reading the events') && !overlay()?.querySelector('table'));

await set({ loading: false, error: 'boom', result: null });
check('an error shows its text', overlayText().includes('boom'));

await set({ result: { rows: [killRow], total: 1, truncated: false, limit: 500 }, error: '', loading: false });
rows()[0].querySelector('button').click();
flushSync();
check('the replay button navigates once', navigated.length === 1, String(navigated.length));
check('the replay opens the match at the event tick and follows the attacker',
  navigated[0] && navigated[0].includes('/replay/7') && navigated[0].includes('tick=640') && navigated[0].includes('follow=100'),
  navigated[0]);

// A grenade list: the throw log's shared row per grenade, the match cell in front, the copy button
// that puts the throw's setpos/setang pair on the clipboard (the same command the match throw log's
// copy gives for the same throw: setposCommand over the throw contract's pos and ang).
const copied = [];
Object.defineProperty(dom.window.navigator, 'clipboard', {
  value: { writeText: async (t) => copied.push(t) },
  configurable: true,
});
const throwDetail = '{"strength":"full","crouch":false,"jump":false,"speed":0,"dir":"f","pos":[60,60,20],"ang":[10,90]}';
const flashThrow = {
  eventId: 21, matchId: 8, map: 'de_test', scoreCt: 9, scoreT: 13, ctName: 'Ninjas in Pyjamas', tName: 'FaZe Clan',
  extractedAt: '2026-03-04T10:00:00Z',
  round: 1, tick: 320, tickRate: 64,
  kind: 'flash_thrown', weapon: 'Flashbang', attacker: { steamId: '100', name: 'alpha', side: 'ct' },
  pos: { x: 60, y: 60, z: 20 }, detPos: { x: 70, y: 70, z: 5 }, damage: 0, flashMs: 600, affected: '["200"]',
  detailJson: throwDetail,
};
const flashDet = {
  eventId: 22, matchId: 8, map: 'de_test', scoreCt: 9, scoreT: 13, ctName: 'Ninjas in Pyjamas', tName: 'FaZe Clan',
  extractedAt: '2026-03-04T10:00:00Z',
  round: 1, tick: 350, tickRate: 64,
  kind: 'flash_det', weapon: 'Flashbang', attacker: { steamId: '100', name: 'alpha', side: 'ct' },
  pos: { x: 70, y: 70, z: 5 }, throwTick: 320, throwPos: { x: 60, y: 60, z: 20 }, throwDetailJson: throwDetail,
  damage: 0, flashMs: 600, affected: '["200"]',
};
await set({ kind: 'flash_thrown', result: { rows: [flashThrow, flashDet], total: 2, truncated: false, limit: 500 } });
check('a grenade list renders one shared throw-log row per grenade', overlay()?.querySelectorAll('tr.util-nade').length === 2, String(overlay()?.querySelectorAll('tr.util-nade').length));
{
  const cells = cellsOf(rows()[0]);
  check('the grenade row is play, match score line, map link, import date, round, kind … — no inline round, no clock',
    cells.length === 12 && cells[1] === 'Ninjas in Pyjamas 9–13 FaZe Clan' && cells[2] === 'de_test' &&
      cells[3] === shownDate('2026-03-04T10:00:00Z') && cells[4] === '1' &&
      !cells.some((t) => /\bR1\b/.test(t) || isClock(t)),
    JSON.stringify(cells));
}
check('the detonation row shows its affected count', rows()[1].textContent.includes('1'));
const copyOf = (i) => rows()[i].querySelector('.util-pos button');
copyOf(0).click();
await sleep(5);
check('a throw row copy gives the setpos/setang pair of its throw',
  copied[0] === 'setpos_exact 60.000000 60.000000 20.000000;setang_exact 10.000000 90.000000 0.000000', copied[0]);
copyOf(1).click();
await sleep(5);
check('a detonation row copy gives the same pair as its throw (the match throw log text)',
  copied[1] === copied[0], String(copied[1]));
rows()[1].querySelector('button[title]').click();
flushSync();
check('a detonation row replays at its throw tick', navigated[navigated.length - 1].includes('tick=320'), navigated[navigated.length - 1]);
// Pagination: the card fetches one page (limit + offset into the same ordered
// selection); the overlay shows the window — its position and the two turns.
const turns = [];
await set({
  kind: 'kills',
  result: { rows: [killRow], total: 120, truncated: true, limit: 50, offset: 0 },
  offset: 0, pageSize: 50, onPage: (d) => turns.push(d),
});
const pageBtns = () => [...overlay().querySelectorAll('.toolbar button')];
check('a multi-page list shows its page position beside the showing chip',
  overlayText().includes('Page 1 of 3') && overlayText().includes('showing 1 of 120'), overlayText().slice(0, 200));
check('the first page cannot go back',
  pageBtns().some((b) => b.textContent.includes('Previous') && b.disabled),
  pageBtns().map((b) => b.textContent.trim()).join('|'));
pageBtns().find((b) => b.textContent.includes('Next')).click();
check('Next asks the card for the next page', JSON.stringify(turns) === '[1]', JSON.stringify(turns));
await set({
  kind: 'kills',
  result: { rows: [killRow], total: 101, truncated: false, limit: 50, offset: 100 },
  offset: 100, pageSize: 50, onPage: (d) => turns.push(d),
});
check('the last page is marked and cannot go forward',
  overlayText().includes('Page 3 of 3') && pageBtns().some((b) => b.textContent.includes('Next') && b.disabled) &&
    !overlayText().includes('showing'),
  overlayText().slice(0, 200));
await set({ offset: 0, pageSize: 0, onPage: null });
// A grenade row's two zones are the stored linkages of its two sides: the row's own point and
// the paired grenade event's (heatevents.go fills ThrowZone / DetZone beside ThrowPos / DetPos).
await set({
  kind: 'flash_thrown',
  result: {
    rows: [
      { ...flashThrow, zone: 'throw-a', detZone: 'blast-b' },
      { ...flashDet, zone: 'blast-b', throwZone: 'throw-a' },
    ],
    total: 2, truncated: false, limit: 500,
  },
});
check('a grenade row shows its stored throw and detonation zones',
  rows()[0].querySelector('.util-pos').textContent.includes('throw-a') &&
    rows()[0].querySelector('.util-zone').textContent.includes('blast-b') &&
    rows()[1].querySelector('.util-pos').textContent.includes('throw-a') &&
    rows()[1].querySelector('.util-zone').textContent.includes('blast-b'),
  rows().map((r) => `${r.querySelector('.util-pos').textContent}|${r.querySelector('.util-zone').textContent}`).join(' / '));
await set({ offset: 0, pageSize: 0, onPage: null });
check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
