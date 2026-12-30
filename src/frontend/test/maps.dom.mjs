// jsdom driver for the Maps directory view (views/Maps.svelte) — the
// top-level Maps tab's own chrome. The directory is one list read
// (services.loadMapNames → MapService.ListMaps, scripted below); what this
// driver pins is the header contract every top-level view header shares:
//   A. the header carries the shared `?` (HelpButton.svelte) — the
//      header's LAST element right of the .spacer, the shared labels +
//      question glyph, exactly one per header — with the title and the
//      directory hint still in place and the rows rendering beside it;
//   B. clicking it opens the guide at the maps section (openDocs);
//   C. each tile backgrounds itself with its own loading.png (the extracted,
//      pre-dimmed art — set inline with the assets tick, no CSS filter), and
//      an extraction announcement repaints the tiles with a fresh URL;
//   D. a map with no match is a disabled tile (its title says why, a click
//      opens nothing); a map with matches stays enabled, and the list is
//      ordered by map id;
//   E. no runtime errors over the whole run.
// The App-side half of the wiring (App hands the view its openDocs) is
// pinned in app-dock.dom.mjs, which mounts the view stubs.
//
// jsdom is a declared devDependency of frontend/ — a plain `npm ci`
// there provides it. From frontend/ run:
//   node test/maps.dom.mjs
import { boot } from './profile-harness.mjs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const h = await boot('maps');
const { dom, bindings, escaped, sleep, settle, services } = h;

// The directory's two reads: the library's maps with their counts, and the extracted maps.
// de_nuke is extracted with no match (a disabled tile); de_ancient has matches but no extraction (enabled).
bindings.handlers.ListMaps = () => [
  { map: 'de_mirage', matchCount: 3, roundCount: 60 },
  { map: 'de_ancient', matchCount: 1, roundCount: 24 },
];
bindings.handlers.ExtractedMaps = () => [
  { name: 'de_mirage', render: '', sourceUpp: 0 },
  { name: 'de_nuke', render: '', sourceUpp: 0 },
];

const { mount, unmount } = await import('svelte');
const mod = await import(pathToFileURL(h.bundle(resolve('src/lib/views/Maps.svelte'))).href);

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));

const opened = [];
const navigated = [];
const target = document.createElement('div');
document.body.appendChild(target);
const inst = mount(mod.default, {
  target,
  props: { nav: (p) => navigated.push(p), openDocs: (s) => opened.push(s) },
});
await settle();

console.log('A. the Maps header carries the shared `?`, right of the .spacer');
{
  const hdr = target.querySelector('.view-header');
  const help = hdr?.querySelector(':scope > button[aria-label="Help for this view"]');
  check(
    'the ? is the header’s LAST element, right of the .spacer, shared labels + question glyph',
    !!help &&
      hdr.lastElementChild === help &&
      !!hdr.querySelector(':scope > .spacer') &&
      help.getAttribute('title') === 'Help for this view' &&
      help.classList.contains('btn') &&
      !!help.querySelector('.codicon-question'),
    hdr ? [...hdr.children].map((c) => c.className || c.tagName).join(' | ') : 'no header',
  );
  check(
    'exactly one help button in the header (one per view header, primary chrome only)',
    hdr ? hdr.querySelectorAll('button[aria-label="Help for this view"]').length === 1 : false,
    hdr ? String(hdr.querySelectorAll('button[aria-label="Help for this view"]').length) : 'no header',
  );
  check(
    'the header keeps its title and directory hint beside the new affordance',
    !!hdr?.querySelector('h1') && !!hdr?.querySelector(':scope > span.muted'),
    hdr ? [...hdr.children].map((c) => c.className || c.tagName).join(' | ') : 'no header',
  );
  check(
    'the directory lists every library map and every extracted map (3: mirage, ancient, nuke)',
    target.querySelectorAll('.maps-list li').length === 3,
    `rows=${target.querySelectorAll('.maps-list li').length}`,
  );
}

console.log('B. clicking the `?` opens the guide at the maps section');
{
  const help = target.querySelector('.view-header > button[aria-label="Help for this view"]');
  if (help) click(help); // a missing button is reported by A's checks, never an abort
  await sleep(20);
  check(
    'clicking it opens the guide at the maps section (openDocs)',
    opened.length === 1 && opened[0] === 'maps',
    JSON.stringify(opened),
  );
}

console.log('C. every tile backgrounds itself with its own loading-screen file');
{
  // The background is set inline (the URL carries the assets tick, so an
  // extraction repaints it); read the attribute AND the CSSOM, because
  // jsdom serializes url() through cssstyle either way.
  const bg = (t) => `${t.getAttribute('style') || ''} ${t.style?.backgroundImage || ''}`;
  const tiles = [...target.querySelectorAll('.maps-tile')];
  check(
    'each tile carries its own map’s loading.png as a background image',
    tiles.length === 3 &&
      tiles.every((t) => {
        const name = t.querySelector('.maps-name')?.textContent.trim();
        return name && bg(t).includes(`/api/mappack/${name}/loading.png`);
      }),
    tiles.map((t) => bg(t)).join(' | '),
  );
  check(
    'the tile sets no CSS filter or dim — the extracted file ships blurred and dimmed',
    tiles.length === 3 && tiles.every((t) => !/filter|brightness|blur|opacity/.test(bg(t).toLowerCase())),
    tiles.map((t) => bg(t)).join(' | '),
  );
  // A first-run extraction WRITES these files, so the assets announcement
  // must repaint them (a plain list re-read would keep the same URL).
  bindings.handlers.ExtractAll = () => ({ cs2Dir: '', steps: [] });
  await services.extractAll('');
  await settle();
  check(
    'the assets announcement repaints the tiles with a fresh background URL',
    tiles.length === 3 && tiles.every((t) => bg(t).includes('?v=1')),
    tiles.map((t) => bg(t)).join(' | '),
  );
}

console.log('D. a map with no match is a disabled tile; a map with matches stays enabled');
{
  const tile = (name) => [...target.querySelectorAll('.maps-tile')].find((t) => t.querySelector('.maps-name')?.textContent.trim() === name);
  const nuke = tile('de_nuke');
  const ancient = tile('de_ancient');
  const mirage = tile('de_mirage');
  check(
    'the extracted map with no match is disabled, with the explanation as its title',
    !!nuke && nuke.disabled === true && nuke.getAttribute('title') === 'No matches on this map',
    nuke ? `disabled=${nuke.disabled} title=${nuke.getAttribute('title')}` : 'no tile',
  );
  check(
    'the extracted map shows zero counts, the way the other counts read',
    !!nuke && nuke.closest('li').textContent.includes('0 matches'),
    nuke ? nuke.closest('li').textContent.trim() : 'no tile',
  );
  check(
    'a map with matches but no extraction (de_ancient) stays enabled',
    !!ancient && ancient.disabled === false && ancient.getAttribute('title') === 'Open de_ancient',
    ancient ? `disabled=${ancient.disabled}` : 'no tile',
  );
  check('a map with matches (de_mirage) stays enabled', !!mirage && mirage.disabled === false, mirage ? `disabled=${mirage.disabled}` : 'no tile');
  check(
    'the order is the library order (by map id): ancient, mirage, nuke',
    [...target.querySelectorAll('.maps-name')].map((n) => n.textContent.trim()).join(',') === 'de_ancient,de_mirage,de_nuke',
    [...target.querySelectorAll('.maps-name')].map((n) => n.textContent.trim()).join(','),
  );
  if (nuke) click(nuke);
  await sleep(20);
  check('clicking the disabled tile opens nothing', navigated.length === 0, JSON.stringify(navigated));
}

console.log('E. no runtime errors');
check('no runtime errors', escaped.length === 0, escaped.join(' | '));

unmount(inst);
target.remove();

console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures ? 1 : 0);
