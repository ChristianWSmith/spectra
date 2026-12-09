// The Heatmaps card mounted inside the app's real ancestors (App's .content, the Match view's header, the
// late warnings, the tab bar, the frame panels; the Profile view's header and tabs), driven through a timeline:
// the card mounts in a warm hidden pane, is shown, generates, and the header fills in above it. Each stage
// records the scroll area, the radar canvas and the Generate button. Reports to <pre id="out"> as JSON.
import { mount } from 'svelte';
import HeatmapCard from '../../src/lib/components/HeatmapCard.svelte';

const wait = (ms) => new Promise((r) => setTimeout(r, ms));
const view = new URLSearchParams(location.search).get('view') || 'match';
const H = innerHeight;
const errors = [];
window.addEventListener('error', (e) => errors.push(e.message));
const stages = [];
// Writes to the radar's height cap, counted from the mount on: a settled layout writes no more.
let writes = 0;
new MutationObserver(() => writes++).observe(document.body, { attributes: true, attributeFilter: ['style'], subtree: true });

const MAP = 'de_nuke';
const grid = (kind) => ({
  kind,
  w: 4,
  h: 4,
  max: 16,
  samples: 100,
  minX: -2000,
  maxX: 2000,
  minY: -2000,
  maxY: 2000,
  cells: Array.from({ length: 16 }, (_, i) => i + 1),
});
const spectra = { track: (p) => p, report: (e) => errors.push(String(e)), saveCanvasPNG: async () => '' };
const generate = async (kind) => {
  await wait(40);
  return grid(kind);
};
const tall = (n) => `<div style="height:${n}px"></div>`;
const LATE = `
  <div class="panel content-panel" role="alert">
    <h2>Content</h2>
    <ul class="warning-list content-list"><li>Map pack note: one item</li><li>Second content note</li></ul>
  </div>
  <div class="panel warnings-panel">
    <div class="row-between"><h2>Import warnings</h2><button class="btn small" aria-label="Dismiss"><span class="codicon codicon-close"></span></button></div>
    <ul class="warning-list">${'<li>Parser warning line</li>'.repeat(6)}</ul>
  </div>`;

function chrome() {
  const views = document.getElementById('views');
  if (view === 'profile') {
    views.innerHTML = `
      <div class="view">
        <header class="view-header prof-head">
          <button class="btn">Back</button>
          <h1 class="prof-name">Player</h1>
          <span class="mono muted">7656119800000000</span>
          <div class="spacer"></div>
        </header>
        <div id="late-slot"></div>
        <div class="tabs" role="tablist">
          <button class="tab">Overview</button><button class="tab">Matches</button><button class="tab">Utility</button><button class="tab active">Positioning</button>
        </div>
        <div class="prof-tabpanel" id="prof-tabpanel" role="tabpanel">
          <div class="prof-premount warm-hidden" data-tab="overview">${tall(1500)}</div>
          <div class="prof-premount warm-hidden" data-tab="utility">${tall(1500)}</div>
          <div class="prof-premount" data-tab="positioning" style="display: contents">
            <section class="panel frame-panel" id="frame">
              <div class="prof-positioning"><h2>Positioning</h2></div>
            </section>
          </div>
        </div>
      </div>`;
    return { target: document.querySelector('.prof-positioning'), pane: null, late: document.getElementById('late-slot') };
  }
  views.innerHTML = `
    <div class="kept-match" style="display: contents">
      <div class="view match-view">
        <header class="view-header match-header">
          <div>
            <h1><span class="ct">CT Team</span> <span class="score">13–9</span> <span class="t">T Team</span></h1>
            <p class="muted match-sub"><button class="btn primary match-replay"><span class="codicon codicon-play" aria-hidden="true"></span> Watch replay</button> ${MAP} · 42:10 · patch 1.39</p>
          </div>
          <div class="match-logo"></div>
        </header>
        <div id="late-slot"></div>
        <section class="panel frame-panel" id="frame">
          <nav class="tabs" aria-label="Match sections">
            <button class="tab active">Overview</button><button class="tab">Scoreboard</button><button class="tab">Rounds</button><button class="tab">Economy</button><button class="tab">Combat</button><button class="tab">Utility</button><button class="tab">Aim</button><button class="tab">Positioning</button><button class="tab">Reports</button>
          </nav>
          <div class="tab-pane warm-hidden" data-tab="scoreboard">${tall(1400)}</div>
          <div class="tab-pane warm-hidden" data-tab="rounds">${tall(1400)}</div>
          <div class="tab-pane warm-hidden" data-tab="economy">${tall(1400)}</div>
          <div class="tab-pane warm-hidden" data-tab="utility">${tall(1400)}</div>
          <div class="tab-pane warm-hidden" data-tab="overview">${tall(900)}</div>
          <div class="tab-pane warm-hidden" data-tab="positioning" id="pos-pane">
            <div class="view comb-view tab-root">
              <div class="comb-sec heatmaps-sub">
                <section class="panel frame-panel" id="inner"></section>
              </div>
            </div>
          </div>
        </section>
      </div>
    </div>`;
  return { target: document.getElementById('inner'), pane: document.getElementById('pos-pane'), late: document.getElementById('late-slot') };
}

const frames = async (n = 3) => {
  for (let i = 0; i < n; i++) await wait(16);
};

async function measure(stage) {
  await frames();
  const c = document.getElementById('content');
  const cr = c.getBoundingClientRect();
  const cs = getComputedStyle(c);
  const bottomInside = cr.bottom - (parseFloat(cs.paddingBottom) || 0);
  const canvas = document.querySelector('canvas.heat-canvas');
  const wrap = document.querySelector('.heat-canvas-wrap');
  const r = canvas ? canvas.getBoundingClientRect() : { top: NaN, bottom: NaN, width: NaN, height: NaN };
  const gen = document.querySelector('.heat-generate').getBoundingClientRect();
  const hit = document.elementFromPoint(gen.left + gen.width / 2, gen.top + gen.height / 2);
  const section = document.querySelector('.heat-view section');
  stages.push({
    stage,
    viewport: [innerWidth, H],
    contentBottom: Math.round(cr.bottom * 10) / 10,
    radarTop: Math.round(r.top * 10) / 10,
    radarBottom: Math.round(r.bottom * 10) / 10,
    radarWidth: Math.round(r.width * 10) / 10,
    radarHeight: Math.round(r.height * 10) / 10,
    radarOverBy: Math.round((r.bottom - bottomInside) * 10) / 10,
    wrapBottom: Math.round(wrap.getBoundingClientRect().bottom * 10) / 10,
    radarH: section.style.getPropertyValue('--radar-h'),
    // The room under the card's top, less the chrome below the radar: the radar's own room (the floor is 220px).
    roomPx: Math.round(bottomInside - r.top),
    writes,
    scrollHeight: c.scrollHeight,
    clientHeight: c.clientHeight,
    scrollable: c.scrollHeight - c.clientHeight,
    generateVisible: gen.bottom <= bottomInside + 0.5 && gen.top >= cr.top,
    generateReachable: !!hit && !!hit.closest('.heat-generate'),
    // The boxes that reach below the scroll area's content edge, lowest first (what makes it scroll).
    below: [...c.querySelectorAll('*')].filter((el) => !el.closest('.warm-hidden'))
      .map((el) => [el.getBoundingClientRect().bottom, el])
      .filter(([b]) => b > bottomInside + 1)
      .sort((a, b) => b[0] - a[0])
      .slice(0, 3)
      .map(([b, el]) => `${el.tagName.toLowerCase()}.${String(el.className.baseVal ?? el.className).split(' ').join('.')} ${Math.round(b)}`),
  });
}

const { target, pane, late } = chrome();
mount(HeatmapCard, {
  target,
  props: {
    spectra,
    map: MAP,
    registryKey: view === 'profile' ? 'profile:harness:positioning:' + MAP : 'harness:match:heatmaps',
    players: [],
    roster: [],
    rounds: [],
    teamLabels: { ct: 'CT', t: 'T' },
    loaded: true,
    generate,
    onRegion: () => {},
    showMap: true,
    showTeam: view !== 'profile',
    showPlayer: view !== 'profile',
    defaultKind: view === 'profile' ? 'kills' : 'presence',
    reserveRadar: view === 'profile',
  },
});

await wait(900);
if (pane) {
  await measure('mounted in hidden pane');
  pane.classList.remove('warm-hidden');
  pane.style.display = 'contents';
}
await wait(400);
await measure('shown, before Generate');
document.querySelector('.heat-generate').click();
await wait(600);
await measure('after Generate');
late.innerHTML = LATE;
await wait(400);
await measure('after header fills in');

window.__done = true;
document.getElementById('out').textContent = JSON.stringify({ view, stages, errors });
