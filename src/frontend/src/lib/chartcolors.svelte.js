// chartcolors.svelte.js: the reactive wrapper over chartcolors.js. A theme or colorblind switch bumps `version`,
// and a derivation that called chartToken re-runs with the new palette. The token reader itself
// lives in the plain chartcolors.js so node-loaded modules (the replay renderer) can import it.
import { chartToken as readChartToken, colorblindOn, onChartThemeChange } from './chartcolors.js';

let version = $state(0);

onChartThemeChange((v) => {
  version = v;
});

// chartToken returns the computed value of one token, or the fallback. Call it inside a $derived
// so a theme switch re-reads.
export function chartToken(name, fallback = '') {
  void version;
  return readChartToken(name, fallback);
}

// colorblindActive is the reactive colorblind flag: a derivation that calls it re-runs on a switch.
export function colorblindActive() {
  void version;
  return colorblindOn();
}
