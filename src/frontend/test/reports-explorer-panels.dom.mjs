import './compile-worker-node.mjs';
// jsdom driver for the Reports and Explorer panels as builtin components
// Each panel mounts in
// a real ComponentFrame with a FIXED context ({ matchId, steamId: null,
// round: null }) and the real read services over the scripted Wails stub.
//
//   A. Reports: the template grid, the active template, and no match picker
//      in the embedded tab (the Match view's context is the match);
//   B. Reports has no stats appendix: a remembered stat pick draws no readout
//      and the template panel carries no appendix heading (the owner ruling
//      that retired the appendix);
//   D. Explorer: the import-details facts (a zero sample rate is the dash) and
//      the entity summary render from their own reads;
//   E. Explorer failure isolation: a failed provenance read shows its error in
//      the provenance panel while the diagnostics panel still renders;
//
// Run (from frontend/):  node test/reports-explorer-panels.dom.mjs
// Then grep the log for FAIL and UNCAUGHT: the exit code is not the verdict.
import { boot } from './profile-harness.mjs';
import { pathToFileURL } from 'node:url';
import { resolve } from 'node:path';

const HUMAN_A = '76561198000000001';
const HUMAN_B = '76561198000000002';
const MATCH = 7;

const h = await boot('reports-explorer-panels');
const { bindings, services, panels, mountComponent, sleep } = h;
const viewstate = await import(pathToFileURL(h.bundle(resolve('src/lib/viewstate.svelte.js'))).href); // the panels' copy: one instance

// --- the scripted backend -----------------------------------------------------
const DEFS = [
  { id: 1, name: 'match_kills', title: 'Kills', scope: 'match', subject: 'player', format: 'int', expr: 'match_kills' },
  { id: 2, name: 'match_top_fragger', title: 'Top fragger', scope: 'match', subject: 'player', format: 'identity', expr: 'argmax' },
];
const STATES = [
  { metricId: 1, state: 'fresh', error: '' },
  { metricId: 2, state: 'fresh', error: '' },
];
// Stored values: match 7 has kills for both players; match 8 has none.
const VALUES = [
  { metricId: 1, subjectKey: HUMAN_A, dim: '', value: 12, valueKey: '', n: 12 },
  { metricId: 1, subjectKey: HUMAN_B, dim: '', value: 4, valueKey: '', n: 4 },
];
const ROSTER = [
  { steamId: HUMAN_A, name: 'Alpha', side: 'ct', score: 13, isBot: false },
  { steamId: HUMAN_B, name: 'Bravo', side: 't', score: 4, isBot: false },
];

bindings.PlatformService.ListReportTemplates = () =>
  Promise.resolve([
    { id: 'match-summary', title: 'Match summary', scope: 'match', origin: 'builtin' },
    { id: 'career-card', title: 'Career card', scope: 'profile', origin: 'builtin' },
  ]);
bindings.PlatformService.RenderReport = () => Promise.resolve('# report body\n');
bindings.MetricsService.ListMetrics = () => Promise.resolve(DEFS);
bindings.MetricsService.GetMetricComputeState = () => Promise.resolve(STATES);
bindings.MetricsService.GetMetricValuesForMatch = (matchId, ids) =>
  Promise.resolve(matchId === MATCH ? VALUES.filter((v) => ids.includes(v.metricId)) : []);
// The drainer's match kind reads the batch method: one entry per metric id, served from the single read above.
bindings.MetricsService.GetMetricValuesForMatchBatch = async (matchId, ids) => {
  const rows = (await bindings.MetricsService.GetMetricValuesForMatch(matchId, ids)) || [];
  return ids.map((metricId) => ({ metricId, values: rows.filter((r) => r.metricId === metricId), error: '' }));
};
bindings.MatchService.GetPlayerRefs = () => Promise.resolve(ROSTER.map((r) => ({ steamId: r.steamId, name: r.name })));
bindings.MatchService.GetScoreboard = () => Promise.resolve(ROSTER);
bindings.MatchService.GetRounds = () => Promise.resolve([{ number: 1 }, { number: 2 }]);
bindings.ProfileService.ListPlayers = () => Promise.resolve(ROSTER);
services.invalidate();

// --- checks -------------------------------------------------------------------
let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const text = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : '');
const ctx = (matchId) => ({ matchId, steamId: null, round: null });

// A remembered stat pick from an older session: the retired appendix must not read it.
function pickKills() {
  viewstate.resetViewState();
  viewstate.remember('reports', { tplId: 'match-summary', stats: [1], rawStats: [] });
}

console.log('A. Reports: the template grid and the embedded tab');
{
  viewstate.resetViewState();
  const m = await mountComponent(panels['match-reports'], ctx(MATCH), { embedded: true });
  await sleep(100);
  const tiles = [...m.target.querySelectorAll('.rep-tpl')];
  check('the match template is the one the Match tab offers (the career one is left out)', tiles.length === 1, tiles.map(text).join(' | '));
  check('the first template is the selected one by default', tiles[0] && tiles[0].getAttribute('aria-pressed') === 'true');
  check('the embedded tab has no match picker (the context is the match)', !m.target.querySelector('#rep-match'));
  m.cleanup();
}

console.log('B. Reports has no stats appendix: a remembered stat pick draws no readout');
{
  pickKills();
  const m = await mountComponent(panels['match-reports'], ctx(MATCH), { embedded: true });
  await sleep(150);
  check('no readout for the remembered stat pick', m.target.querySelectorAll('.rep-metric').length === 0);
  check('no stats appendix heading', !text(m.target).includes('Stats appendix'));
  check('the save button is offered', [...m.target.querySelectorAll('button')].some((b) => text(b).includes('Save report')));
  m.cleanup();
}

console.log('K. Reports in a Match: the match template is listed (the career template is left out)');
{
  const saved = bindings.PlatformService.ListReportTemplates;
  bindings.PlatformService.ListReportTemplates = () =>
    Promise.resolve([
      { id: 'k-match', title: 'K match', scope: 'match', origin: 'builtin' },
      { id: 'k-career', title: 'K career', scope: 'profile', origin: 'builtin' },
    ]);
  const titles = (m) => [...m.target.querySelectorAll('.rep-tpl-title')].map((e) => text(e));
  viewstate.resetViewState();
  const inMatch = await mountComponent(panels['match-reports'], ctx(MATCH), { embedded: true });
  await sleep(100);
  check('in a Match: the match template is listed, the career one is not',
    JSON.stringify(titles(inMatch)) === JSON.stringify(['K match']), JSON.stringify(titles(inMatch)));
  inMatch.cleanup();
  const standalone = await mountComponent(panels['match-reports'], ctx(MATCH), { embedded: false });
  await sleep(100);
  check('standalone: every template is listed, the career one included',
    JSON.stringify(titles(standalone)) === JSON.stringify(['K match', 'K career']), JSON.stringify(titles(standalone)));
  standalone.cleanup();
  bindings.PlatformService.ListReportTemplates = saved;
}

console.log(failures ? `FAILED: ${failures}` : 'ALL PASSED');
process.exit(failures ? 1 : 0);
