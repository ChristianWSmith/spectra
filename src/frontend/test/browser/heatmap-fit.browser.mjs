// Real-browser check of the heatmap radar's fit (lib/fitradar.js, style-m3a.css .heat-canvas-wrap): HeatmapCard
// mounted in the Match view's and the Profile view's real ancestors (the .content scroll area, the view header,
// a late warnings panel, the tab bar, the frame panels, warm hidden panes), at four window sizes. Headless
// Chromium runs in real time over the DevTools protocol: the card mounts in a hidden pane, the pane is shown,
// Generate runs, and the header fills in above the card. Asserts that after each of those the whole radar is on
// screen with the scroll area unscrollable, Generate is reachable, and no ResizeObserver loop error is raised.
// Run from src/frontend: node test/browser/heatmap-fit.browser.mjs. Starts and stops its own Vite and Chromium.
// Needs the generated bindings (wails3 build) and builtin sources (node scripts/gen-builtin-sources.mjs). Skips when no Chromium is found.
import { spawn } from 'node:child_process';
import { existsSync } from 'node:fs';

const CHROME = process.env.CHROME_BIN || '/usr/bin/chromium';
// Opt-in: this check needs a Chromium binary; without one it skips rather than fails.
if (!existsSync(CHROME)) {
  console.log(`SKIP: no Chromium at ${CHROME} (set CHROME_BIN)`);
  process.exit(0);
}
const PORT = 9317;
const BASE = `http://127.0.0.1:${PORT}`;
const SIZES = [
  [1280, 720],
  [1366, 768],
  [1920, 1080],
  [2560, 1440],
];
const VIEWS = ['match', 'profile'];
const SHOWN = ['shown, before Generate', 'after Generate', 'after header fills in'];
// The radar's floor (lib/fitradar.js RADAR_MIN_PX) plus the chrome below the radar: fit is asserted only when the room allows it.
const FLOOR = 220 + 16;
let failed = 0;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
function check(name, ok, detail = '') {
  if (!ok) failed++;
  console.log(`  ${ok ? 'ok  ' : 'FAIL'} ${name}${!ok && detail ? ' — ' + detail : ''}`);
}

// One page in one headless Chromium, driven over the DevTools protocol; resolves with the page's report.
async function runPage(url, w, h) {
  const chrome = spawn(CHROME, ['--headless', '--no-sandbox', '--disable-gpu', '--remote-debugging-port=0', 'about:blank'], {
    stdio: ['ignore', 'ignore', 'pipe'],
    detached: true,
  });
  try {
    const port = await new Promise((resolve, reject) => {
      const limit = setTimeout(() => reject(new Error('Chromium did not open its DevTools port')), 30000);
      let buf = '';
      chrome.stderr.on('data', (d) => {
        buf += d;
        const m = buf.match(/DevTools listening on ws:\/\/127\.0\.0\.1:(\d+)\//);
        if (m) {
          clearTimeout(limit);
          resolve(m[1]);
        }
      });
    });
    const list = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json();
    const ws = new WebSocket(list.find((t) => t.type === 'page').webSocketDebuggerUrl);
    await new Promise((r, j) => {
      ws.onopen = r;
      ws.onerror = j;
    });
    let seq = 0;
    const pending = new Map();
    ws.onmessage = (ev) => {
      const m = JSON.parse(ev.data);
      if (m.id && pending.has(m.id)) pending.get(m.id)(m);
    };
    const send = (method, params = {}) =>
      new Promise((r) => {
        const id = ++seq;
        pending.set(id, r);
        ws.send(JSON.stringify({ id, method, params }));
      });
    await send('Emulation.setDeviceMetricsOverride', { width: w, height: h, deviceScaleFactor: 1, mobile: false });
    await send('Page.enable');
    await send('Page.navigate', { url });
    for (let i = 0; i < 300; i++) {
      await sleep(200);
      const r = await send('Runtime.evaluate', {
        expression: "window.__done === true ? document.getElementById('out').textContent : ''",
        returnByValue: true,
      });
      const text = r.result?.result?.value;
      if (text) {
        ws.close();
        return JSON.parse(text);
      }
    }
    ws.close();
    throw new Error('the page did not report');
  } finally {
    process.kill(-chrome.pid, 'SIGKILL');
  }
}

const vite = spawn(process.execPath, ['node_modules/vite/bin/vite.js', '--port', String(PORT), '--strictPort', '--host', '127.0.0.1'], { stdio: 'ignore' });
let up = false;
for (let i = 0; i < 120 && !up; i++) {
  try {
    up = (await fetch(`${BASE}/test/browser/heatmap-fit.html`)).ok;
  } catch {
    await sleep(500);
  }
}

const rows = [];
try {
  if (!up) throw new Error('the Vite server did not start');
  for (const [w, h] of SIZES) {
    for (const view of VIEWS) {
      const o = await runPage(`${BASE}/test/browser/heatmap-fit.html?view=${view}`, w, h);
      for (const s of o.stages) rows.push({ view, ...s });
      const tag = `${view} ${w}x${h}`;
      console.log(`${tag}`);
      for (const s of o.stages.filter((x) => SHOWN.includes(x.stage))) {
        if (s.roomPx < FLOOR) {
          console.log(`  note ${s.stage}: room ${s.roomPx}px is under the 220px floor, scrolling allowed`);
          continue;
        }
        check(`${s.stage}: the whole radar is on screen`, s.radarOverBy <= 0.5, `radar ends ${s.radarOverBy}px below the scroll area`);
        check(`${s.stage}: the scroll area does not scroll`, s.scrollable <= 0, `${s.scrollable}px of scroll, lowest boxes: ${s.below.join('; ')}`);
        check(`${s.stage}: Generate is on screen and reachable`, s.generateVisible && s.generateReachable);
      }
      check(`${tag}: the cap settles (few writes)`, o.stages.at(-1).writes <= 12, `${o.stages.at(-1).writes} writes`);
      check(`${tag}: no ResizeObserver loop or other error`, o.errors.length === 0, o.errors.join(' | '));
    }
  }
} finally {
  vite.kill('SIGKILL');
}

console.log('\nstage                        view     size      contentBot  radarTop  radarBot  radarH  overBy  room  scrollable  generate  writes  --radar-h');
for (const r of rows) {
  console.log(
    `${r.stage.padEnd(28)} ${r.view.padEnd(8)} ${`${r.viewport[0]}x${r.viewport[1]}`.padEnd(9)} ${String(r.contentBottom).padEnd(11)} ${String(r.radarTop).padEnd(9)} ${String(r.radarBottom).padEnd(9)} ${String(r.radarHeight).padEnd(7)} ${String(r.radarOverBy).padEnd(7)} ${String(r.roomPx).padEnd(5)} ${String(r.scrollable).padEnd(11)} ${String(r.generateVisible && r.generateReachable).padEnd(9)} ${String(r.writes).padEnd(7)} ${r.radarH}`,
  );
}
console.log(failed ? `\n${failed} FAILED` : '\nALL PASS');
process.exit(failed ? 1 : 0);
